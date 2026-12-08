package sql

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// MemoryDriverName is the database/sql driver name of Gouri's built-in Pure Go in-memory SQL driver.
const MemoryDriverName = "gouri_memory"

func init() {
	if !isStdDriverRegistered(MemoryDriverName) {
		sql.Register(MemoryDriverName, &memoryDriver{
			stores: make(map[string]*memDatabase),
		})
	}
}

type memoryDriver struct {
	mu     sync.Mutex
	stores map[string]*memDatabase
}

func (d *memoryDriver) Open(name string) (sqldriver.Conn, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed == ":memory:" {
		return &memConn{db: newMemDatabase()}, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	store, ok := d.stores[trimmed]
	if !ok {
		store = newMemDatabase()
		d.stores[trimmed] = store
	}
	return &memConn{db: store}, nil
}

type memTable struct {
	name    string
	columns []string
	pkCol   string
	nextID  int64
	rows    []map[string]any
}

func (t *memTable) clone() *memTable {
	cp := &memTable{
		name:    t.name,
		columns: append([]string(nil), t.columns...),
		pkCol:   t.pkCol,
		nextID:  t.nextID,
		rows:    make([]map[string]any, len(t.rows)),
	}
	for i, r := range t.rows {
		rowCopy := make(map[string]any, len(r))
		for k, v := range r {
			rowCopy[k] = v
		}
		cp.rows[i] = rowCopy
	}
	return cp
}

type memDatabase struct {
	mu     sync.Mutex
	tables map[string]*memTable
}

func newMemDatabase() *memDatabase {
	return &memDatabase{
		tables: make(map[string]*memTable),
	}
}

func (m *memDatabase) snapshotLocked() map[string]*memTable {
	cp := make(map[string]*memTable, len(m.tables))
	for k, v := range m.tables {
		cp[k] = v.clone()
	}
	return cp
}

type memConn struct {
	db         *memDatabase
	inTx       bool
	txSnapshot map[string]*memTable
}

func (c *memConn) Prepare(query string) (sqldriver.Stmt, error) {
	return &memStmt{conn: c, query: query}, nil
}

func (c *memConn) Close() error { return nil }

func (c *memConn) Begin() (sqldriver.Tx, error) {
	return c.BeginTx(context.Background(), sqldriver.TxOptions{})
}

func (c *memConn) BeginTx(_ context.Context, _ sqldriver.TxOptions) (sqldriver.Tx, error) {
	c.db.mu.Lock()
	defer c.db.mu.Unlock()
	if c.inTx {
		return nil, errors.New("memory sql: nested transaction not supported")
	}
	c.inTx = true
	c.txSnapshot = c.db.snapshotLocked()
	return &memTx{conn: c}, nil
}

func (c *memConn) Ping(_ context.Context) error { return nil }

func (c *memConn) ExecContext(_ context.Context, query string, args []sqldriver.NamedValue) (sqldriver.Result, error) {
	vals := namedValuesToAny(args)
	return c.exec(query, vals)
}

func (c *memConn) QueryContext(_ context.Context, query string, args []sqldriver.NamedValue) (sqldriver.Rows, error) {
	vals := namedValuesToAny(args)
	return c.query(query, vals)
}

type memTx struct {
	conn *memConn
	done bool
}

func (t *memTx) Commit() error {
	t.conn.db.mu.Lock()
	defer t.conn.db.mu.Unlock()
	if t.done {
		return errors.New("memory sql: transaction already closed")
	}
	t.done = true
	t.conn.inTx = false
	t.conn.txSnapshot = nil
	return nil
}

func (t *memTx) Rollback() error {
	t.conn.db.mu.Lock()
	defer t.conn.db.mu.Unlock()
	if t.done {
		return errors.New("memory sql: transaction already closed")
	}
	t.done = true
	if t.conn.txSnapshot != nil {
		t.conn.db.tables = t.conn.txSnapshot
	}
	t.conn.inTx = false
	t.conn.txSnapshot = nil
	return nil
}

type memStmt struct {
	conn  *memConn
	query string
}

func (s *memStmt) Close() error { return nil }
func (s *memStmt) NumInput() int {
	return -1
}
func (s *memStmt) Exec(args []sqldriver.Value) (sqldriver.Result, error) {
	vals := make([]any, len(args))
	for i, a := range args {
		vals[i] = a
	}
	return s.conn.exec(s.query, vals)
}
func (s *memStmt) Query(args []sqldriver.Value) (sqldriver.Rows, error) {
	vals := make([]any, len(args))
	for i, a := range args {
		vals[i] = a
	}
	return s.conn.query(s.query, vals)
}

type memResult struct {
	lastID       int64
	rowsAffected int64
}

func (r memResult) LastInsertId() (int64, error) { return r.lastID, nil }
func (r memResult) RowsAffected() (int64, error) { return r.rowsAffected, nil }

type memRows struct {
	cols []string
	rows [][]any
	idx  int
}

func (r *memRows) Columns() []string { return r.cols }
func (r *memRows) Close() error      { return nil }
func (r *memRows) Next(dest []sqldriver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	row := r.rows[r.idx]
	r.idx++
	for i := range dest {
		if i < len(row) {
			dest[i] = row[i]
		} else {
			dest[i] = nil
		}
	}
	return nil
}

func namedValuesToAny(args []sqldriver.NamedValue) []any {
	vals := make([]any, len(args))
	for i, a := range args {
		vals[i] = a.Value
	}
	return vals
}

func (c *memConn) exec(rawQuery string, args []any) (sqldriver.Result, error) {
	q := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rawQuery), ";"))
	upper := strings.ToUpper(q)

	c.db.mu.Lock()
	defer c.db.mu.Unlock()

	switch {
	case strings.HasPrefix(upper, "CREATE TABLE"):
		return c.execCreateTable(q)
	case strings.HasPrefix(upper, "DROP TABLE"):
		return c.execDropTable(q)
	case strings.HasPrefix(upper, "INSERT INTO"):
		return c.execInsert(q, args)
	case strings.HasPrefix(upper, "UPDATE "):
		return c.execUpdate(q, args)
	case strings.HasPrefix(upper, "DELETE FROM"):
		return c.execDelete(q, args)
	default:
		return nil, fmt.Errorf("memory sql: unsupported statement %q", rawQuery)
	}
}

func (c *memConn) execCreateTable(q string) (sqldriver.Result, error) {
	rest := strings.TrimSpace(q[len("CREATE TABLE"):])
	ifNotExists := false
	if strings.HasPrefix(strings.ToUpper(rest), "IF NOT EXISTS") {
		ifNotExists = true
		rest = strings.TrimSpace(rest[len("IF NOT EXISTS"):])
	}
	openIdx := strings.IndexByte(rest, '(')
	closeIdx := strings.LastIndexByte(rest, ')')
	if openIdx <= 0 || closeIdx <= openIdx {
		return nil, fmt.Errorf("memory sql: invalid CREATE TABLE syntax: %q", q)
	}
	tableName := unquoteIdent(strings.TrimSpace(rest[:openIdx]))
	key := strings.ToLower(tableName)
	if _, exists := c.db.tables[key]; exists {
		if ifNotExists {
			return memResult{}, nil
		}
		return nil, fmt.Errorf("memory sql: table %q already exists", tableName)
	}

	colDefs := splitTopLevelCSV(rest[openIdx+1 : closeIdx])
	cols := make([]string, 0, len(colDefs))
	pkCol := ""
	for _, def := range colDefs {
		fields := strings.Fields(def)
		if len(fields) == 0 {
			continue
		}
		upperFirst := strings.ToUpper(fields[0])
		if upperFirst == "PRIMARY" || upperFirst == "CONSTRAINT" || upperFirst == "UNIQUE" || upperFirst == "FOREIGN" {
			continue
		}
		colName := unquoteIdent(fields[0])
		cols = append(cols, colName)
		upperDef := strings.ToUpper(def)
		if strings.Contains(upperDef, "PRIMARY KEY") && pkCol == "" {
			pkCol = colName
		}
	}
	if len(cols) == 0 {
		return nil, fmt.Errorf("memory sql: CREATE TABLE %q requires at least one column", tableName)
	}
	c.db.tables[key] = &memTable{
		name:    tableName,
		columns: cols,
		pkCol:   pkCol,
	}
	return memResult{}, nil
}

func (c *memConn) execDropTable(q string) (sqldriver.Result, error) {
	rest := strings.TrimSpace(q[len("DROP TABLE"):])
	ifExists := false
	if strings.HasPrefix(strings.ToUpper(rest), "IF EXISTS") {
		ifExists = true
		rest = strings.TrimSpace(rest[len("IF EXISTS"):])
	}
	tableName := unquoteIdent(strings.TrimSpace(rest))
	key := strings.ToLower(tableName)
	if _, exists := c.db.tables[key]; !exists {
		if ifExists {
			return memResult{}, nil
		}
		return nil, fmt.Errorf("memory sql: table %q does not exist", tableName)
	}
	delete(c.db.tables, key)
	return memResult{}, nil
}

func (c *memConn) execInsert(q string, args []any) (sqldriver.Result, error) {
	rest := strings.TrimSpace(q[len("INSERT INTO"):])
	upperRest := strings.ToUpper(rest)
	valIdx := strings.Index(upperRest, "VALUES")
	if valIdx < 0 {
		return nil, fmt.Errorf("memory sql: INSERT missing VALUES: %q", q)
	}
	targetPart := strings.TrimSpace(rest[:valIdx])
	valuesPart := strings.TrimSpace(rest[valIdx+len("VALUES"):])

	var tableName string
	var cols []string
	if parenIdx := strings.IndexByte(targetPart, '('); parenIdx > 0 {
		endParen := strings.LastIndexByte(targetPart, ')')
		if endParen <= parenIdx {
			return nil, fmt.Errorf("memory sql: malformed INSERT column list: %q", q)
		}
		tableName = unquoteIdent(strings.TrimSpace(targetPart[:parenIdx]))
		for _, cName := range splitTopLevelCSV(targetPart[parenIdx+1 : endParen]) {
			cols = append(cols, unquoteIdent(strings.TrimSpace(cName)))
		}
	} else {
		tableName = unquoteIdent(targetPart)
	}

	tbl, ok := c.db.tables[strings.ToLower(tableName)]
	if !ok {
		return nil, fmt.Errorf("memory sql: table %q does not exist", tableName)
	}
	if len(cols) == 0 {
		cols = tbl.columns
	}

	vOpen := strings.IndexByte(valuesPart, '(')
	vClose := strings.LastIndexByte(valuesPart, ')')
	if vOpen < 0 || vClose <= vOpen {
		return nil, fmt.Errorf("memory sql: malformed VALUES clause: %q", q)
	}
	valTokens := splitTopLevelCSV(valuesPart[vOpen+1 : vClose])
	if len(valTokens) != len(cols) {
		return nil, fmt.Errorf("memory sql: INSERT column count (%d) != value count (%d)", len(cols), len(valTokens))
	}

	row := make(map[string]any, len(tbl.columns))
	for _, tc := range tbl.columns {
		row[tc] = nil
	}

	argCursor := 0
	for i, col := range cols {
		val, nextCursor, err := evalExprToken(valTokens[i], args, argCursor)
		if err != nil {
			return nil, err
		}
		argCursor = nextCursor
		row[col] = val
	}

	tbl.nextID++
	lastID := tbl.nextID
	if tbl.pkCol != "" {
		if row[tbl.pkCol] == nil {
			row[tbl.pkCol] = lastID
		} else if idVal, ok := toInt64(row[tbl.pkCol]); ok {
			lastID = idVal
			if idVal > tbl.nextID {
				tbl.nextID = idVal
			}
		}
	}

	tbl.rows = append(tbl.rows, row)
	return memResult{lastID: lastID, rowsAffected: 1}, nil
}

func (c *memConn) execUpdate(q string, args []any) (sqldriver.Result, error) {
	rest := strings.TrimSpace(q[len("UPDATE "):])
	upperRest := strings.ToUpper(rest)
	setIdx := strings.Index(upperRest, " SET ")
	if setIdx < 0 {
		return nil, fmt.Errorf("memory sql: UPDATE missing SET: %q", q)
	}
	tableName := unquoteIdent(strings.TrimSpace(rest[:setIdx]))
	tbl, ok := c.db.tables[strings.ToLower(tableName)]
	if !ok {
		return nil, fmt.Errorf("memory sql: table %q does not exist", tableName)
	}

	afterSet := strings.TrimSpace(rest[setIdx+len(" SET "):])
	var setClause, whereClause string
	if wIdx := indexKeyword(afterSet, "WHERE"); wIdx >= 0 {
		setClause = strings.TrimSpace(afterSet[:wIdx])
		whereClause = strings.TrimSpace(afterSet[wIdx+len("WHERE"):])
	} else {
		setClause = afterSet
	}

	assigns := splitTopLevelCSV(setClause)
	type setOp struct {
		col string
		val any
	}
	ops := make([]setOp, 0, len(assigns))
	argCursor := 0
	for _, a := range assigns {
		eqIdx := strings.IndexByte(a, '=')
		if eqIdx <= 0 {
			return nil, fmt.Errorf("memory sql: invalid SET assignment %q", a)
		}
		col := unquoteIdent(strings.TrimSpace(a[:eqIdx]))
		val, nextCursor, err := evalExprToken(strings.TrimSpace(a[eqIdx+1:]), args, argCursor)
		if err != nil {
			return nil, err
		}
		argCursor = nextCursor
		ops = append(ops, setOp{col: col, val: val})
	}

	preds, _, err := parseWhereClause(whereClause, args, argCursor)
	if err != nil {
		return nil, err
	}

	var affected int64
	for _, row := range tbl.rows {
		if matchPredicates(row, preds) {
			for _, op := range ops {
				row[op.col] = op.val
			}
			affected++
		}
	}
	return memResult{rowsAffected: affected}, nil
}

func (c *memConn) execDelete(q string, args []any) (sqldriver.Result, error) {
	rest := strings.TrimSpace(q[len("DELETE FROM"):])
	var tableName, whereClause string
	if wIdx := indexKeyword(rest, "WHERE"); wIdx >= 0 {
		tableName = unquoteIdent(strings.TrimSpace(rest[:wIdx]))
		whereClause = strings.TrimSpace(rest[wIdx+len("WHERE"):])
	} else {
		tableName = unquoteIdent(strings.TrimSpace(rest))
	}
	tbl, ok := c.db.tables[strings.ToLower(tableName)]
	if !ok {
		return nil, fmt.Errorf("memory sql: table %q does not exist", tableName)
	}

	preds, _, err := parseWhereClause(whereClause, args, 0)
	if err != nil {
		return nil, err
	}

	kept := make([]map[string]any, 0, len(tbl.rows))
	var affected int64
	for _, row := range tbl.rows {
		if matchPredicates(row, preds) {
			affected++
			continue
		}
		kept = append(kept, row)
	}
	tbl.rows = kept
	return memResult{rowsAffected: affected}, nil
}

func (c *memConn) query(rawQuery string, args []any) (sqldriver.Rows, error) {
	q := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rawQuery), ";"))
	if !strings.HasPrefix(strings.ToUpper(q), "SELECT ") {
		return nil, fmt.Errorf("memory sql: unsupported query %q", rawQuery)
	}
	rest := strings.TrimSpace(q[len("SELECT "):])
	fromIdx := indexKeyword(rest, "FROM")
	if fromIdx < 0 {
		return nil, fmt.Errorf("memory sql: SELECT missing FROM: %q", q)
	}

	selectColsRaw := strings.TrimSpace(rest[:fromIdx])
	afterFrom := strings.TrimSpace(rest[fromIdx+len("FROM"):])

	var whereClause, orderClause, limitClause string
	tableEnd := len(afterFrom)
	wIdx := indexKeyword(afterFrom, "WHERE")
	oIdx := indexKeyword(afterFrom, "ORDER BY")
	lIdx := indexKeyword(afterFrom, "LIMIT")

	for _, idx := range []int{wIdx, oIdx, lIdx} {
		if idx >= 0 && idx < tableEnd {
			tableEnd = idx
		}
	}
	tableName := unquoteIdent(strings.TrimSpace(afterFrom[:tableEnd]))

	if wIdx >= 0 {
		end := len(afterFrom)
		for _, idx := range []int{oIdx, lIdx} {
			if idx > wIdx && idx < end {
				end = idx
			}
		}
		whereClause = strings.TrimSpace(afterFrom[wIdx+len("WHERE") : end])
	}
	if oIdx >= 0 {
		end := len(afterFrom)
		if lIdx > oIdx {
			end = lIdx
		}
		orderClause = strings.TrimSpace(afterFrom[oIdx+len("ORDER BY") : end])
	}
	if lIdx >= 0 {
		limitClause = strings.TrimSpace(afterFrom[lIdx+len("LIMIT"):])
	}

	c.db.mu.Lock()
	defer c.db.mu.Unlock()

	tbl, ok := c.db.tables[strings.ToLower(tableName)]
	if !ok {
		return nil, fmt.Errorf("memory sql: table %q does not exist", tableName)
	}

	var selectedCols []string
	if selectColsRaw == "*" {
		selectedCols = append([]string(nil), tbl.columns...)
	} else {
		for _, col := range splitTopLevelCSV(selectColsRaw) {
			selectedCols = append(selectedCols, unquoteIdent(strings.TrimSpace(col)))
		}
	}

	preds, argCursor, err := parseWhereClause(whereClause, args, 0)
	if err != nil {
		return nil, err
	}

	matched := make([]map[string]any, 0, len(tbl.rows))
	for _, row := range tbl.rows {
		if matchPredicates(row, preds) {
			matched = append(matched, row)
		}
	}

	if orderClause != "" {
		parts := strings.Fields(orderClause)
		orderCol := unquoteIdent(parts[0])
		desc := len(parts) > 1 && strings.EqualFold(parts[1], "DESC")
		sort.SliceStable(matched, func(i, j int) bool {
			cmp := compareValues(matched[i][orderCol], matched[j][orderCol])
			if desc {
				return cmp > 0
			}
			return cmp < 0
		})
	}

	if limitClause != "" {
		limitVal, _, err := evalExprToken(limitClause, args, argCursor)
		if err != nil {
			return nil, err
		}
		if n, ok := toInt64(limitVal); ok && int(n) < len(matched) && n >= 0 {
			matched = matched[:n]
		}
	}

	outRows := make([][]any, 0, len(matched))
	for _, row := range matched {
		vals := make([]any, len(selectedCols))
		for i, col := range selectedCols {
			vals[i] = row[col]
		}
		outRows = append(outRows, vals)
	}
	return &memRows{cols: selectedCols, rows: outRows}, nil
}

type wherePredicate struct {
	col string
	op  string
	val any
}

func parseWhereClause(clause string, args []any, argCursor int) ([]wherePredicate, int, error) {
	trimmed := strings.TrimSpace(clause)
	if trimmed == "" {
		return nil, argCursor, nil
	}
	parts := splitByKeyword(trimmed, "AND")
	preds := make([]wherePredicate, 0, len(parts))
	for _, p := range parts {
		op := "="
		opIdx := -1
		for _, candidate := range []string{"!=", "<>", ">=", "<=", "=", ">", "<"} {
			if idx := strings.Index(p, candidate); idx > 0 {
				op = candidate
				opIdx = idx
				break
			}
		}
		if opIdx < 0 {
			return nil, argCursor, fmt.Errorf("memory sql: unsupported WHERE predicate %q", p)
		}
		col := unquoteIdent(strings.TrimSpace(p[:opIdx]))
		val, nextCursor, err := evalExprToken(strings.TrimSpace(p[opIdx+len(op):]), args, argCursor)
		if err != nil {
			return nil, argCursor, err
		}
		argCursor = nextCursor
		preds = append(preds, wherePredicate{col: col, op: op, val: val})
	}
	return preds, argCursor, nil
}

func matchPredicates(row map[string]any, preds []wherePredicate) bool {
	for _, pred := range preds {
		cmp := compareValues(row[pred.col], pred.val)
		switch pred.op {
		case "=":
			if cmp != 0 {
				return false
			}
		case "!=", "<>":
			if cmp == 0 {
				return false
			}
		case ">":
			if cmp <= 0 {
				return false
			}
		case ">=":
			if cmp < 0 {
				return false
			}
		case "<":
			if cmp >= 0 {
				return false
			}
		case "<=":
			if cmp > 0 {
				return false
			}
		}
	}
	return true
}

func evalExprToken(tok string, args []any, argCursor int) (any, int, error) {
	trimmed := strings.TrimSpace(tok)
	if trimmed == "?" {
		if argCursor >= len(args) {
			return nil, argCursor, fmt.Errorf("memory sql: missing bind argument #%d", argCursor+1)
		}
		return args[argCursor], argCursor + 1, nil
	}
	if strings.EqualFold(trimmed, "NULL") {
		return nil, argCursor, nil
	}
	if strings.EqualFold(trimmed, "TRUE") {
		return true, argCursor, nil
	}
	if strings.EqualFold(trimmed, "FALSE") {
		return false, argCursor, nil
	}
	if len(trimmed) >= 2 && trimmed[0] == '\'' && trimmed[len(trimmed)-1] == '\'' {
		inner := trimmed[1 : len(trimmed)-1]
		return strings.ReplaceAll(inner, "''", "'"), argCursor, nil
	}
	if i64, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return i64, argCursor, nil
	}
	if f64, err := strconv.ParseFloat(trimmed, 64); err == nil {
		return f64, argCursor, nil
	}
	return trimmed, argCursor, nil
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		return int64(n), true
	default:
		return 0, false
	}
}

func compareValues(a, b any) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	if ai, okA := toFloat64(a); okA {
		if bi, okB := toFloat64(b); okB {
			switch {
			case ai < bi:
				return -1
			case ai > bi:
				return 1
			default:
				return 0
			}
		}
	}
	as := fmt.Sprint(a)
	bs := fmt.Sprint(b)
	return strings.Compare(as, bs)
}

func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	default:
		return 0, false
	}
}

func unquoteIdent(s string) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) >= 2 {
		if (trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"') ||
			(trimmed[0] == '`' && trimmed[len(trimmed)-1] == '`') {
			return trimmed[1 : len(trimmed)-1]
		}
	}
	return trimmed
}

func splitTopLevelCSV(s string) []string {
	var parts []string
	depth := 0
	inSingle := false
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inSingle {
			if ch == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
				} else {
					inSingle = false
				}
			}
			continue
		}
		switch ch {
		case '\'':
			inSingle = true
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if tail := strings.TrimSpace(s[start:]); tail != "" {
		parts = append(parts, tail)
	}
	return parts
}

func indexKeyword(s, kw string) int {
	upper := strings.ToUpper(s)
	upperKW := strings.ToUpper(kw)
	inSingle := false
	for i := 0; i+len(upperKW) <= len(upper); i++ {
		if s[i] == '\'' {
			if inSingle && i+1 < len(s) && s[i+1] == '\'' {
				i++
				continue
			}
			inSingle = !inSingle
			continue
		}
		if inSingle {
			continue
		}
		if upper[i:i+len(upperKW)] == upperKW {
			beforeOK := i == 0 || isSQLSpace(upper[i-1])
			afterIdx := i + len(upperKW)
			afterOK := afterIdx == len(upper) || isSQLSpace(upper[afterIdx])
			if beforeOK && afterOK {
				return i
			}
		}
	}
	return -1
}

func splitByKeyword(s, kw string) []string {
	var out []string
	rem := s
	for {
		idx := indexKeyword(rem, kw)
		if idx < 0 {
			if trimmed := strings.TrimSpace(rem); trimmed != "" {
				out = append(out, trimmed)
			}
			break
		}
		if part := strings.TrimSpace(rem[:idx]); part != "" {
			out = append(out, part)
		}
		rem = rem[idx+len(kw):]
	}
	return out
}

func isSQLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}
