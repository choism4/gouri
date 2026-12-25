// Package sql provides a Zero-Cgo, @tauri-apps/plugin-sql compatible database plugin
// backed by Go's standard database/sql interface. Applications can plug in any Pure Go
// database/sql driver (such as modernc.org/sqlite, pgx, or go-sql-driver/mysql) without Cgo,
// or use the built-in lightweight "memory:" driver for tests and ephemeral state.
package sql

import (
	"bytes"
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// PluginName is the identifier of the built-in SQL plugin.
	PluginName = "sql"

	// CmdLoad opens or returns a pooled database connection for a DSN string.
	CmdLoad = "plugin:sql|load"
	// CmdExecute executes a DDL/DML SQL statement with bound parameters.
	CmdExecute = "plugin:sql|execute"
	// CmdSelect executes a SELECT query with bound parameters and returns rows as JSON objects.
	CmdSelect = "plugin:sql|select"
	// CmdClose closes a specific database connection pool (or all pools when db is omitted).
	CmdClose = "plugin:sql|close"

	// ErrCodeInvalidArgs is prefixed on invalid IPC payload errors.
	ErrCodeInvalidArgs = "ERR_INVALID_ARGS"
	// ErrCodePermissionDenied is prefixed on disallowed scheme or access errors.
	ErrCodePermissionDenied = "ERR_PERMISSION_DENIED"
	// ErrCodeNotFound is prefixed when referencing an unloaded database alias.
	ErrCodeNotFound = "ERR_NOT_FOUND"
	// ErrCodeInternal is prefixed on SQL driver or execution failures.
	ErrCodeInternal = "ERR_INTERNAL"
)

// PlaceholderStyle selects the SQL bind parameter syntax expected by a database/sql driver.
type PlaceholderStyle int

const (
	// PlaceholderQuestion rewrites $1, $2, ... placeholders into ? (SQLite, MySQL, memory).
	PlaceholderQuestion PlaceholderStyle = iota
	// PlaceholderDollar rewrites ? placeholders into $1, $2, ... (PostgreSQL / pgx).
	PlaceholderDollar
)

// DriverConfig maps a Tauri-style DSN scheme prefix (e.g., "sqlite", "postgres", "mysql", "memory")
// to a Go database/sql driver name and placeholder convention.
type DriverConfig struct {
	DriverName       string
	PlaceholderStyle PlaceholderStyle
	StripScheme      bool
}

// QueryResult matches the exact @tauri-apps/plugin-sql execute return contract.
type QueryResult struct {
	RowsAffected int64 `json:"rowsAffected"`
	LastInsertID int64 `json:"lastInsertId"`
}

// CommandBinder abstracts command registration on core.App and *ipc.Router.
type CommandBinder interface {
	Bind(command string, handler core.InvokeHandler)
}

var (
	globalDriversMu sync.RWMutex
	globalDrivers   = map[string]DriverConfig{
		"memory": {
			DriverName:       MemoryDriverName,
			PlaceholderStyle: PlaceholderQuestion,
			StripScheme:      true,
		},
		"sqlite": {
			DriverName:       "sqlite",
			PlaceholderStyle: PlaceholderQuestion,
			StripScheme:      true,
		},
		"sqlite3": {
			DriverName:       "sqlite3",
			PlaceholderStyle: PlaceholderQuestion,
			StripScheme:      true,
		},
		"postgres": {
			DriverName:       "pgx",
			PlaceholderStyle: PlaceholderDollar,
			StripScheme:      false,
		},
		"postgresql": {
			DriverName:       "pgx",
			PlaceholderStyle: PlaceholderDollar,
			StripScheme:      false,
		},
		"mysql": {
			DriverName:       "mysql",
			PlaceholderStyle: PlaceholderQuestion,
			StripScheme:      true,
		},
	}
)

// RegisterDriver globally maps a DSN scheme (e.g. "sqlite", "postgres", "mysql")
// to a Go database/sql driver name.
func RegisterDriver(scheme, driverName string) {
	s := normalizeScheme(scheme)
	d := strings.TrimSpace(driverName)
	if s == "" || d == "" {
		return
	}
	style := PlaceholderQuestion
	strip := true
	if s == "postgres" || s == "postgresql" || d == "pgx" || d == "postgres" {
		style = PlaceholderDollar
		strip = false
	}
	RegisterDriverConfig(s, DriverConfig{
		DriverName:       d,
		PlaceholderStyle: style,
		StripScheme:      strip,
	})
}

// RegisterDriverConfig globally registers a full DriverConfig for a DSN scheme.
func RegisterDriverConfig(scheme string, cfg DriverConfig) {
	s := normalizeScheme(scheme)
	if s == "" || strings.TrimSpace(cfg.DriverName) == "" {
		return
	}
	globalDriversMu.Lock()
	globalDrivers[s] = cfg
	globalDriversMu.Unlock()
}

// RegisterSQLDriver registers drv with Go's standard database/sql (if not already registered)
// and maps scheme to driverName globally.
func RegisterSQLDriver(scheme, driverName string, drv sqldriver.Driver) {
	d := strings.TrimSpace(driverName)
	if d != "" && drv != nil && !isStdDriverRegistered(d) {
		sql.Register(d, drv)
	}
	RegisterDriver(scheme, d)
}

// Option configures a SQL Plugin instance.
type Option func(*Plugin)

// WithDriver maps a DSN scheme to a database/sql driver name on this Plugin instance.
func WithDriver(scheme, driverName string) Option {
	return func(p *Plugin) {
		p.RegisterDriver(scheme, driverName)
	}
}

// WithDriverConfig registers a full DriverConfig for a DSN scheme on this Plugin instance.
func WithDriverConfig(scheme string, cfg DriverConfig) Option {
	return func(p *Plugin) {
		s := normalizeScheme(scheme)
		if s != "" && strings.TrimSpace(cfg.DriverName) != "" {
			p.drivers[s] = cfg
		}
	}
}

// WithPreload configures one or more DSNs to pre-open when Preload() or Register() is called.
func WithPreload(dsns ...string) Option {
	return func(p *Plugin) {
		for _, dsn := range dsns {
			if trimmed := strings.TrimSpace(dsn); trimmed != "" {
				p.preloadDSNs = append(p.preloadDSNs, trimmed)
			}
		}
	}
}

// WithBaseDir sets the base directory used to resolve relative file-backed SQLite DSNs
// (e.g., "sqlite:app.db" -> "<baseDir>/app.db"). In-memory DSNs are unaffected.
func WithBaseDir(dir string) Option {
	return func(p *Plugin) {
		p.baseDir = strings.TrimSpace(dir)
	}
}

// WithAllowedSchemes restricts plugin:sql|load to the listed DSN schemes (e.g., "sqlite", "memory").
func WithAllowedSchemes(schemes ...string) Option {
	return func(p *Plugin) {
		if p.allowedSchemes == nil {
			p.allowedSchemes = make(map[string]bool)
		}
		for _, s := range schemes {
			if norm := normalizeScheme(s); norm != "" {
				p.allowedSchemes[norm] = true
			}
		}
	}
}

type dbEntry struct {
	db     *sql.DB
	driver DriverConfig
	dsn    string
}

// Plugin exposes @tauri-apps/plugin-sql compatible commands backed by database/sql.
type Plugin struct {
	mu             sync.RWMutex
	drivers        map[string]DriverConfig
	dbs            map[string]*dbEntry
	preloadDSNs    []string
	baseDir        string
	allowedSchemes map[string]bool
}

// New creates a new SQL Plugin configured with opts.
func New(opts ...Option) *Plugin {
	p := &Plugin{
		drivers: make(map[string]DriverConfig),
		dbs:     make(map[string]*dbEntry),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns the plugin identifier ("sql").
func (p *Plugin) Name() string {
	return PluginName
}

// RegisterDriver maps a DSN scheme to a database/sql driver name on this Plugin instance.
func (p *Plugin) RegisterDriver(scheme, driverName string) {
	s := normalizeScheme(scheme)
	d := strings.TrimSpace(driverName)
	if s == "" || d == "" {
		return
	}
	style := PlaceholderQuestion
	strip := true
	if s == "postgres" || s == "postgresql" || d == "pgx" || d == "postgres" {
		style = PlaceholderDollar
		strip = false
	}
	p.mu.Lock()
	p.drivers[s] = DriverConfig{
		DriverName:       d,
		PlaceholderStyle: style,
		StripScheme:      strip,
	}
	p.mu.Unlock()
}

// Preload opens any configured WithPreload DSNs plus extraDSNs.
func (p *Plugin) Preload(ctx context.Context, extraDSNs ...string) error {
	p.mu.RLock()
	targets := append([]string(nil), p.preloadDSNs...)
	p.mu.RUnlock()
	targets = append(targets, extraDSNs...)

	for _, dsn := range targets {
		if strings.TrimSpace(dsn) == "" {
			continue
		}
		if _, err := p.Load(ctx, dsn); err != nil {
			return err
		}
	}
	return nil
}

// Register preloads configured databases and binds plugin:sql|* commands onto app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", ErrCodeInvalidArgs)
	}
	if err := p.Preload(context.Background()); err != nil {
		return err
	}
	return p.registerOn(app)
}

// RegisterOnRouter preloads configured databases and binds plugin:sql|* commands onto r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", ErrCodeInvalidArgs)
	}
	if err := p.Preload(context.Background()); err != nil {
		return err
	}
	return p.registerOn(r)
}

func (p *Plugin) registerOn(b CommandBinder) error {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdLoad, p.handleLoad)
	b.Bind(CmdExecute, p.handleExecute)
	b.Bind(CmdSelect, p.handleSelect)
	b.Bind(CmdClose, p.handleClose)
	return nil
}

// DB returns the underlying *sql.DB pool for dbAlias, if loaded.
func (p *Plugin) DB(dbAlias string) (*sql.DB, bool) {
	p.mu.RLock()
	entry, ok := p.dbs[strings.TrimSpace(dbAlias)]
	p.mu.RUnlock()
	if !ok || entry == nil {
		return nil, false
	}
	return entry.db, true
}

// Load opens (or reuses) a database/sql pool for rawDSN and returns its alias key.
func (p *Plugin) Load(ctx context.Context, rawDSN string) (string, error) {
	alias := strings.TrimSpace(rawDSN)
	if alias == "" {
		return "", fmt.Errorf("%s: sql load requires non-empty \"db\" connection string", ErrCodeInvalidArgs)
	}

	p.mu.RLock()
	if _, exists := p.dbs[alias]; exists {
		p.mu.RUnlock()
		return alias, nil
	}
	allowed := p.allowedSchemes
	baseDir := p.baseDir
	p.mu.RUnlock()

	scheme, rest, err := splitDSN(alias)
	if err != nil {
		return "", fmt.Errorf("%s: %v", ErrCodeInvalidArgs, err)
	}
	if len(allowed) > 0 && !allowed[scheme] {
		return "", fmt.Errorf("%s: sql scheme %q is not allowed", ErrCodePermissionDenied, scheme)
	}

	drvCfg, err := p.resolveDriver(scheme)
	if err != nil {
		return "", err
	}

	openDSN := alias
	if drvCfg.StripScheme {
		openDSN = rest
	}
	if (scheme == "sqlite" || scheme == "sqlite3") && baseDir != "" && isRelativeFileSQLiteDSN(openDSN) {
		openDSN = filepath.Join(baseDir, openDSN)
	}

	db, err := sql.Open(drvCfg.DriverName, openDSN)
	if err != nil {
		return "", fmt.Errorf("%s: sql open %q (%s): %v", ErrCodeInternal, alias, drvCfg.DriverName, err)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return "", fmt.Errorf("%s: sql ping %q: %v", ErrCodeInternal, alias, err)
	}

	p.mu.Lock()
	if _, exists := p.dbs[alias]; exists {
		p.mu.Unlock()
		_ = db.Close()
		return alias, nil
	}
	p.dbs[alias] = &dbEntry{
		db:     db,
		driver: drvCfg,
		dsn:    openDSN,
	}
	p.mu.Unlock()
	return alias, nil
}

// Execute runs a non-query SQL statement with positional parameter binding ($1/$2 or ?).
func (p *Plugin) Execute(ctx context.Context, dbAlias, query string, values []any) (QueryResult, error) {
	entry, err := p.lookupDB(dbAlias)
	if err != nil {
		return QueryResult{}, err
	}
	if strings.TrimSpace(query) == "" {
		return QueryResult{}, fmt.Errorf("%s: sql execute requires non-empty \"query\"", ErrCodeInvalidArgs)
	}

	rewritten, bound, err := RewritePlaceholders(query, values, entry.driver.PlaceholderStyle)
	if err != nil {
		return QueryResult{}, fmt.Errorf("%s: %v", ErrCodeInvalidArgs, err)
	}

	res, err := entry.db.ExecContext(ctx, rewritten, bound...)
	if err != nil {
		return QueryResult{}, fmt.Errorf("%s: sql execute: %v", ErrCodeInternal, err)
	}

	var rowsAffected, lastInsertID int64
	if ra, raErr := res.RowsAffected(); raErr == nil {
		rowsAffected = ra
	}
	if li, liErr := res.LastInsertId(); liErr == nil {
		lastInsertID = li
	}
	return QueryResult{
		RowsAffected: rowsAffected,
		LastInsertID: lastInsertID,
	}, nil
}

// Select executes a SQL query and returns all rows as JSON-ready []map[string]any.
func (p *Plugin) Select(ctx context.Context, dbAlias, query string, values []any) ([]map[string]any, error) {
	entry, err := p.lookupDB(dbAlias)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("%s: sql select requires non-empty \"query\"", ErrCodeInvalidArgs)
	}

	rewritten, bound, err := RewritePlaceholders(query, values, entry.driver.PlaceholderStyle)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", ErrCodeInvalidArgs, err)
	}

	rows, err := entry.db.QueryContext(ctx, rewritten, bound...)
	if err != nil {
		return nil, fmt.Errorf("%s: sql select: %v", ErrCodeInternal, err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("%s: sql columns: %v", ErrCodeInternal, err)
	}

	result := make([]map[string]any, 0)
	scanVals := make([]any, len(cols))
	scanPtrs := make([]any, len(cols))
	for i := range scanVals {
		scanPtrs[i] = &scanVals[i]
	}

	for rows.Next() {
		if err := rows.Scan(scanPtrs...); err != nil {
			return nil, fmt.Errorf("%s: sql scan: %v", ErrCodeInternal, err)
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			row[col] = normalizeSQLValue(scanVals[i])
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: sql rows: %v", ErrCodeInternal, err)
	}
	return result, nil
}

// WithTx executes fn inside a database/sql transaction on dbAlias, rolling back on error or panic.
func (p *Plugin) WithTx(ctx context.Context, dbAlias string, fn func(tx *sql.Tx) error) error {
	if fn == nil {
		return fmt.Errorf("%s: transaction callback must not be nil", ErrCodeInvalidArgs)
	}
	entry, err := p.lookupDB(dbAlias)
	if err != nil {
		return err
	}
	tx, err := entry.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: sql begin tx: %v", ErrCodeInternal, err)
	}
	defer func() {
		if r := recover(); r != nil {
			_ = tx.Rollback()
			panic(r)
		}
	}()
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: sql commit tx: %v", ErrCodeInternal, err)
	}
	return nil
}

// Close closes the database pool matching dbAlias, or all open pools when dbAlias is empty.
func (p *Plugin) Close(dbAlias string) error {
	alias := strings.TrimSpace(dbAlias)
	if alias == "" {
		p.mu.Lock()
		entries := make([]*dbEntry, 0, len(p.dbs))
		for k, e := range p.dbs {
			entries = append(entries, e)
			delete(p.dbs, k)
		}
		p.mu.Unlock()

		var firstErr error
		for _, e := range entries {
			if err := e.db.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	}

	p.mu.Lock()
	entry, ok := p.dbs[alias]
	if ok {
		delete(p.dbs, alias)
	}
	p.mu.Unlock()
	if !ok {
		return fmt.Errorf("%s: sql database %q is not loaded", ErrCodeNotFound, alias)
	}
	return entry.db.Close()
}

type sqlLoadArgs struct {
	DB string `json:"db"`
}

type sqlQueryArgs struct {
	DB     string `json:"db"`
	Query  string `json:"query"`
	Values []any  `json:"values"`
}

type sqlCloseArgs struct {
	DB string `json:"db"`
}

func (p *Plugin) handleLoad(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, fmt.Errorf("%s: sql load requires \"db\"", ErrCodeInvalidArgs)
	}
	var args sqlLoadArgs
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &args.DB); err != nil {
			return nil, fmt.Errorf("%s: sql load db string: %v", ErrCodeInvalidArgs, err)
		}
	} else if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, fmt.Errorf("%s: sql load payload: %v", ErrCodeInvalidArgs, err)
	}
	return p.Load(ctx, args.DB)
}

func (p *Plugin) handleExecute(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodeQueryArgs(payload, "execute")
	if err != nil {
		return nil, err
	}
	return p.Execute(ctx, args.DB, args.Query, args.Values)
}

func (p *Plugin) handleSelect(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodeQueryArgs(payload, "select")
	if err != nil {
		return nil, err
	}
	return p.Select(ctx, args.DB, args.Query, args.Values)
}

func (p *Plugin) handleClose(_ context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	var args sqlCloseArgs
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if trimmed[0] == '"' {
			if err := json.Unmarshal(trimmed, &args.DB); err != nil {
				return nil, fmt.Errorf("%s: sql close db string: %v", ErrCodeInvalidArgs, err)
			}
		} else if err := json.Unmarshal(trimmed, &args); err != nil {
			return nil, fmt.Errorf("%s: sql close payload: %v", ErrCodeInvalidArgs, err)
		}
	}
	if err := p.Close(args.DB); err != nil {
		return nil, err
	}
	return true, nil
}

func decodeQueryArgs(payload json.RawMessage, op string) (sqlQueryArgs, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return sqlQueryArgs{}, fmt.Errorf("%s: sql %s requires \"db\" and \"query\"", ErrCodeInvalidArgs, op)
	}
	var args sqlQueryArgs
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&args); err != nil {
		return sqlQueryArgs{}, fmt.Errorf("%s: sql %s payload: %v", ErrCodeInvalidArgs, op, err)
	}
	if strings.TrimSpace(args.DB) == "" {
		return sqlQueryArgs{}, fmt.Errorf("%s: sql %s requires non-empty \"db\"", ErrCodeInvalidArgs, op)
	}
	if strings.TrimSpace(args.Query) == "" {
		return sqlQueryArgs{}, fmt.Errorf("%s: sql %s requires non-empty \"query\"", ErrCodeInvalidArgs, op)
	}
	for i, v := range args.Values {
		args.Values[i] = normalizeBindValue(v)
	}
	return args, nil
}

func normalizeBindValue(v any) any {
	if num, ok := v.(json.Number); ok {
		if i64, err := num.Int64(); err == nil {
			return i64
		}
		if f64, err := num.Float64(); err == nil {
			return f64
		}
		return num.String()
	}
	return v
}

func normalizeSQLValue(v any) any {
	switch val := v.(type) {
	case nil:
		return nil
	case []byte:
		if utf8.Valid(val) {
			return string(val)
		}
		out := make([]int, len(val))
		for i, b := range val {
			out[i] = int(b)
		}
		return out
	case time.Time:
		return val.Format(time.RFC3339Nano)
	default:
		return val
	}
}

func (p *Plugin) lookupDB(dbAlias string) (*dbEntry, error) {
	alias := strings.TrimSpace(dbAlias)
	if alias == "" {
		return nil, fmt.Errorf("%s: database alias must not be empty", ErrCodeInvalidArgs)
	}
	p.mu.RLock()
	entry, ok := p.dbs[alias]
	p.mu.RUnlock()
	if !ok || entry == nil {
		return nil, fmt.Errorf("%s: sql database %q is not loaded (call plugin:sql|load first)", ErrCodeNotFound, alias)
	}
	return entry, nil
}

func (p *Plugin) resolveDriver(scheme string) (DriverConfig, error) {
	p.mu.RLock()
	cfg, ok := p.drivers[scheme]
	p.mu.RUnlock()

	if !ok {
		globalDriversMu.RLock()
		cfg, ok = globalDrivers[scheme]
		globalDriversMu.RUnlock()
	}
	if !ok {
		return DriverConfig{}, fmt.Errorf("%s: unsupported sql scheme %q (register a database/sql driver via sql.RegisterDriver)", ErrCodeInvalidArgs, scheme)
	}

	// Auto-fallback between common Pure Go driver registrations for sqlite & postgres.
	if !isStdDriverRegistered(cfg.DriverName) {
		switch scheme {
		case "sqlite", "sqlite3":
			for _, candidate := range []string{"sqlite", "sqlite3"} {
				if isStdDriverRegistered(candidate) {
					cfg.DriverName = candidate
					break
				}
			}
		case "postgres", "postgresql":
			for _, candidate := range []string{"pgx", "pgx/v5", "postgres"} {
				if isStdDriverRegistered(candidate) {
					cfg.DriverName = candidate
					break
				}
			}
		}
	}
	if !isStdDriverRegistered(cfg.DriverName) {
		return DriverConfig{}, fmt.Errorf("%s: database/sql driver %q for scheme %q is not registered (import a Pure Go driver such as modernc.org/sqlite or pgx)", ErrCodeInternal, cfg.DriverName, scheme)
	}
	return cfg, nil
}

func isStdDriverRegistered(name string) bool {
	for _, registered := range sql.Drivers() {
		if registered == name {
			return true
		}
	}
	return false
}

func normalizeScheme(scheme string) string {
	s := strings.ToLower(strings.TrimSpace(scheme))
	s = strings.TrimSuffix(s, "://")
	s = strings.TrimSuffix(s, ":")
	return s
}

func splitDSN(dsn string) (scheme string, rest string, err error) {
	idx := strings.IndexByte(dsn, ':')
	if idx <= 0 {
		return "", "", errors.New("connection string must begin with a scheme prefix (e.g., \"sqlite:app.db\", \"postgres://...\", \"memory:test\")")
	}
	scheme = strings.ToLower(strings.TrimSpace(dsn[:idx]))
	rest = dsn[idx+1:]
	if strings.HasPrefix(rest, "//") && (scheme == "sqlite" || scheme == "sqlite3" || scheme == "memory" || scheme == "mysql") {
		rest = strings.TrimPrefix(rest, "//")
	}
	return scheme, rest, nil
}

func isRelativeFileSQLiteDSN(dsn string) bool {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" || trimmed == ":memory:" || strings.HasPrefix(trimmed, "file:") {
		return false
	}
	return !filepath.IsAbs(trimmed)
}

// RewritePlaceholders normalizes SQL bind placeholders ($1, $2, ... vs ?) to match style
// while preserving string literals ('...') and quoted identifiers ("...").
func RewritePlaceholders(query string, values []any, style PlaceholderStyle) (string, []any, error) {
	var out strings.Builder
	out.Grow(len(query))

	var bound []any
	qIdx := 0
	inSingle := false
	inDouble := false
	usedDollar := false
	usedQuestion := false

	for i := 0; i < len(query); i++ {
		ch := query[i]
		if inSingle {
			out.WriteByte(ch)
			if ch == '\'' {
				if i+1 < len(query) && query[i+1] == '\'' {
					i++
					out.WriteByte('\'')
				} else {
					inSingle = false
				}
			}
			continue
		}
		if inDouble {
			out.WriteByte(ch)
			if ch == '"' {
				if i+1 < len(query) && query[i+1] == '"' {
					i++
					out.WriteByte('"')
				} else {
					inDouble = false
				}
			}
			continue
		}

		switch ch {
		case '\'':
			inSingle = true
			out.WriteByte(ch)
		case '"':
			inDouble = true
			out.WriteByte(ch)
		case '?':
			usedQuestion = true
			qIdx++
			if qIdx > len(values) {
				return "", nil, fmt.Errorf("placeholder ? #%d exceeds provided values length (%d)", qIdx, len(values))
			}
			if style == PlaceholderDollar {
				out.WriteByte('$')
				out.WriteString(strconv.Itoa(qIdx))
			} else {
				out.WriteByte('?')
			}
			bound = append(bound, values[qIdx-1])
		case '$':
			// Parse $N if followed by ASCII digits.
			j := i + 1
			for j < len(query) && query[j] >= '0' && query[j] <= '9' {
				j++
			}
			if j == i+1 {
				out.WriteByte(ch)
				continue
			}
			idx, err := strconv.Atoi(query[i+1 : j])
			if err != nil || idx <= 0 || idx > len(values) {
				return "", nil, fmt.Errorf("placeholder %s out of range for %d value(s)", query[i:j], len(values))
			}
			usedDollar = true
			if style == PlaceholderQuestion {
				out.WriteByte('?')
				bound = append(bound, values[idx-1])
			} else {
				out.WriteString(query[i:j])
			}
			i = j - 1
		default:
			out.WriteByte(ch)
		}
	}

	if usedDollar && style == PlaceholderDollar && !usedQuestion {
		return out.String(), append([]any(nil), values...), nil
	}
	if !usedDollar && !usedQuestion {
		return out.String(), append([]any(nil), values...), nil
	}
	return out.String(), bound, nil
}
