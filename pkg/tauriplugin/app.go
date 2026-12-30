package tauriplugin

import (
	"errors"
	"time"
)

// The functions of this file are for Go code of an application that has added the plugins, as StoreExt, GlobalShortcutExt
// and WindowExt are for Rust code. They need an application that is built: call them after its first CreateWindow, or
// while it runs.

// Manager is the application or a native desktop handle for its plugins.
// Pass the core.App from runtime.NewApp, a runtime.AppHandle, Window,
// Webview or WebviewWindow. They all use the same plugin state.
type Manager interface {
	Emit(name string, payload any) error
}

// OpenURLEvent carries the listener ID and ordered URLs of one launch.
// Pass ID to runtime.AppHandle.Unlisten to remove just this listener.
type OpenURLEvent struct {
	ID   uint32
	URLs []string
}

// ErrNotBuilt means that the application has nothing native yet.
var ErrNotBuilt = errors.New("tauriplugin: the application is not built yet; call this after its first CreateWindow or while it runs")

// ScopeEventKind distinguishes a grant from a denial.
type ScopeEventKind uint8

const (
	PathAllowed ScopeEventKind = iota
	PathForbidden
)

// ScopeEvent reports the path passed to one of the scope's change methods.
type ScopeEvent struct {
	Kind ScopeEventKind
	Path string
}

// FileScope is the live file scope used by FSScope or AssetProtocolScope.
// The two scopes are independent. Denials take precedence over grants.
// Use paths chosen by the user or otherwise trusted by the backend.
type FileScope interface {
	AllowFile(path string) error
	AllowDirectory(path string, recursive bool) error
	ForbidFile(path string) error
	ForbidDirectory(path string, recursive bool) error
	IsAllowed(path string) bool
	IsForbidden(path string) bool
	// Pattern lists are snapshots. Editing a returned slice does not change the scope.
	AllowedPatterns() []string
	ForbiddenPatterns() []string
	Listen(func(ScopeEvent)) uint32
	Once(func(ScopeEvent)) uint32
	Unlisten(id uint32)
}

// StoreFile is a store of the plugin Store. Pages that load the same path have the same values, and get an event for
// each change. The file is written shortly after a change, and when the application ends.
type StoreFile interface {
	// Get puts the value of the key into the variable that into points to, as json.Unmarshal does. It returns false if
	// there is no such key.
	Get(key string, into any) (bool, error)
	// Set keeps an owned JSON value. Native floats follow serde_json::Value,
	// including null for nonfinite numbers. JSON codecs and byte slices
	// retain their encoding/json representations.
	Set(key string, value any) error
	// Has reports whether the key is present, including when its value is null.
	Has(key string) bool
	// Delete reports whether the key was there.
	Delete(key string) bool
	// Clear deletes all keys. Reset goes back to the defaults, or clears a store that has none.
	Clear()
	Reset()
	// Keys returns the keys in their alphabetical order.
	Keys() []string
	// Entries and Values return independent snapshots in the same order as Keys.
	Entries() []StoreEntry
	Values() []any
	Length() int
	IsEmpty() bool
	// Save writes the file now. Reload reads it again.
	Save() error
	Reload() error
	// ReloadIgnoreDefaults replaces the in-memory contents with those of the file.
	ReloadIgnoreDefaults() error
	// Close saves what is not saved yet and lets the store go. OpenStore then reads the file again.
	Close()

	sealed()
}

// StoreEntry is one key and JSON value from a StoreFile.
type StoreEntry struct {
	Key   string
	Value any
}

// StoreSerializer writes a snapshot of a store as bytes. The snapshot
// includes nested arrays and maps. Changes to it do not affect the store.
type StoreSerializer func(map[string]any) ([]byte, error)

// StoreDeserializer reads the file into a map of JSON values.
type StoreDeserializer func([]byte) (map[string]any, error)

// StoreCodecs corresponds to the defaults and named functions registered
// on tauri_plugin_store::Builder. The page selects named functions using
// serializeFnName and deserializeFnName. Unset defaults use JSON.
// Callbacks run while the store is locked. They must not call back into
// that store, and different stores can call them concurrently.
type StoreCodecs struct {
	DefaultSerialize   StoreSerializer
	DefaultDeserialize StoreDeserializer
	Serialize          map[string]StoreSerializer
	Deserialize        map[string]StoreDeserializer
}

// StoreSerialize overrides serialization for a file opened by OpenStore.
func StoreSerialize(fn StoreSerializer) StoreOption {
	return func(o *storeOptions) { o.serialize = fn }
}

// StoreDeserialize overrides deserialization for a file opened by OpenStore.
func StoreDeserialize(fn StoreDeserializer) StoreOption {
	return func(o *storeOptions) { o.deserialize = fn }
}

// StoreOption is an option of OpenStore.
type StoreOption func(*storeOptions)

type storeOptions struct {
	serialize        StoreSerializer
	deserialize      StoreDeserializer
	defaults         map[string]any
	autoSave         *time.Duration
	manual           bool
	createNew        bool
	overrideDefaults bool
}

// StoreCreateNew makes OpenStore replace any open store for this path and skip loading the file.
// The new store starts with its defaults. Saving it will overwrite the file.
func StoreCreateNew() StoreOption {
	return func(o *storeOptions) { o.createNew = true }
}

// StoreOverrideDefaults makes a successful file load replace the defaults instead of
// merging them. Reset still restores the defaults.
func StoreOverrideDefaults() StoreOption {
	return func(o *storeOptions) { o.overrideDefaults = true }
}

// StoreDefaults are the values of the keys that the file does not have.
func StoreDefaults(defaults map[string]any) StoreOption {
	return func(o *storeOptions) { o.defaults = defaults }
}

// StoreAutoSave says how long after the last change the file is written. The default is 100 ms, and 0 writes it with each
// change.
func StoreAutoSave(after time.Duration) StoreOption {
	return func(o *storeOptions) { o.autoSave, o.manual = &after, false }
}

// StoreManualSave leaves writing the file to Save and to the end of the application.
func StoreManualSave() StoreOption {
	return func(o *storeOptions) { o.manual = true }
}

// Arguments are what the plugin CLI has found in a command line. Args has an entry for each argument of plugins.cli, or
// only "help" with the text as its value, or only "version".
// The JSON shape matches tauri_plugin_cli::Matches, so an application
// command can return this value directly to the original frontend.
type Arguments struct {
	Args       map[string]Argument `json:"args"`
	Subcommand *Subcommand         `json:"subcommand"` // nil if there was none
}

// Argument is an argument of a command line. Value is a bool for one that takes no value, a []string for one with
// "multiple", and else a string, or nil if it was not there.
type Argument struct {
	Value       any `json:"value"`
	Occurrences int `json:"occurrences"`
}

// Subcommand is the subcommand of a command line with its own arguments.
type Subcommand struct {
	Name      string `json:"name"`
	Arguments `json:"matches"`
}

// SQLMigration is a step in the history of a database, see SQLMigrations. A step that is Down is only for the reader:
// Tauri never runs it either.
type SQLMigration struct {
	Version          int64
	Description, SQL string
	Down             bool
}

// SQLMigrations are the steps that the plugin SQL runs when a page or Go code loads this database, each of them once in
// the life of the database file. db is the name with which it is loaded, for example "sqlite:app.db". The text of a step
// that an application has shipped must not change any more. The database notes them as Tauri does, so an application that
// was written with Tauri goes on with the steps that it has.
func SQLMigrations(db string, migrations ...SQLMigration) SQLOption {
	return func(o *sqlOptions) {
		if o.migrations == nil {
			o.migrations = map[string][]SQLMigration{}
		}
		o.migrations[db] = migrations
	}
}

// SQLDrivers enables only these Cargo-equivalent database drivers. For example,
// SQL(SQLDrivers(SQLite(), sqlpostgres.Driver())) enables SQLite and PostgreSQL.
func SQLDrivers(drivers ...SQLDriver) SQLOption {
	return func(o *sqlOptions) { o.drivers = append([]SQLDriver{}, drivers...) }
}

// SQLLibrary is the path of a SQLite that comes with the application, for example a sqlite3.dll. Without it the plugin
// uses that of the system, whose version is what the system has.
func SQLLibrary(path string) SQLOption {
	return func(o *sqlOptions) { o.library = path }
}

// SQLDatabase is a database of the plugin SQL, see OpenSQL. Values for a query are nil, a bool, a number, a string or a
// []byte, and stand for ? or $1 in it.
type SQLDatabase interface {
	// Execute runs a query that gives no rows.
	Execute(query string, values ...any) (SQLResult, error)
	// Select returns the rows. Their values are nil, int64, float64, string or []byte.
	Select(query string, values ...any) ([]map[string]any, error)

	sealed()
}

// SQLResult reports affected rows and the last inserted ID. PostgreSQL uses zero for the Go field and null in the page API.
type SQLResult struct{ RowsAffected, LastInsertID int64 }

// Position is a place for a window, see MoveWindow.
type Position uint16

// The positions of Tray are beside the icon in the tray, the others are on the screen that has the window.
const (
	TopLeft Position = iota
	TopRight
	BottomLeft
	BottomRight
	TopCenter
	BottomCenter
	LeftCenter
	RightCenter
	Center
	TrayLeft
	TrayBottomLeft
	TrayRight
	TrayBottomRight
	TrayCenter
	TrayBottomCenter
)
