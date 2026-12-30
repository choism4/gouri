//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"

	"github.com/choism4/gouri/internal/port/autolaunch"
	"github.com/choism4/gouri/internal/port/globalhotkey"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/sqlx"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	"github.com/choism4/gouri/internal/port/tauriplugincli"
	"github.com/choism4/gouri/internal/port/tauriplugindeeplink"
	"github.com/choism4/gouri/internal/port/tauripluginfs"
	"github.com/choism4/gouri/internal/port/tauripluginglobalshortcut"
	"github.com/choism4/gouri/internal/port/tauripluginpositioner"
	"github.com/choism4/gouri/internal/port/tauripluginsql"
	"github.com/choism4/gouri/internal/port/tauripluginstore"
	"github.com/choism4/gouri/internal/port/tauripluginwindowstate"
)

func applicationHandle(app Manager) (*tauri.AppHandle, error) {
	if app == nil || (reflect.ValueOf(app).Kind() == reflect.Pointer && reflect.ValueOf(app).IsNil()) {
		return nil, ErrNotBuilt
	}
	var handle *tauri.AppHandle
	switch v := app.(type) {
	case interface{ TauriHandle() any }:
		handle, _ = v.TauriHandle().(*tauri.AppHandle)
	case interface{ AppHandle() *tauri.AppHandle }:
		handle = v.AppHandle()
	default:
		return nil, fmt.Errorf("tauriplugin: %T is not a desktop application or native handle", app)
	}
	if handle == nil {
		return nil, ErrNotBuilt
	}
	return handle, nil
}

// find returns what the plugin has left with the application.
func find[T any](app Manager, plugin string) (state T, handle *tauri.AppHandle, err error) {
	handle, err = applicationHandle(app)
	if err != nil {
		return state, nil, err
	}
	s, ok := tauri.TryState[T](handle)
	if !ok {
		return state, nil, missingPlugin(plugin)
	}
	return *s.Inner(), handle, nil
}

func missingPlugin(plugin string) error {
	return fmt.Errorf("tauriplugin: the application does not have the plugin %s; add it with runtime.WithTauriPlugins", plugin)
}

// FSScope returns the scope used by the fs plugin (Rust FsExt::fs_scope).
// The invoking page must still have permission to call the fs command.
func FSScope(app Manager) (FileScope, error) {
	h, err := applicationHandle(app)
	if err != nil {
		return nil, err
	}
	s := tauripluginfs.Scope(h)
	if s == nil {
		return nil, missingPlugin("fs")
	}
	return fileScope{s}, nil
}

// AssetProtocolScope returns the scope used by asset:// (Rust Manager::asset_protocol_scope).
// It is available when app.security.assetProtocol.enable is true.
func AssetProtocolScope(app Manager) (FileScope, error) {
	h, err := applicationHandle(app)
	if err != nil {
		return nil, err
	}
	s, ok := h.AssetProtocolScope().(interface{ FsScope() *scope.Scope })
	if !ok || s.FsScope() == nil {
		return nil, errors.New("tauriplugin: AssetProtocolScope requires app.security.assetProtocol.enable")
	}
	return fileScope{s.FsScope()}, nil
}

type fileScope struct{ *scope.Scope }

func (s fileScope) AllowedPatterns() []string   { return s.AllowedPatternStrings() }
func (s fileScope) ForbiddenPatterns() []string { return s.ForbiddenPatternStrings() }

func scopeListener(f func(ScopeEvent)) func(scope.Event) {
	return func(ev scope.Event) {
		f(ScopeEvent{Kind: ScopeEventKind(ev.Kind), Path: ev.Path})
	}
}

func (s fileScope) Listen(f func(ScopeEvent)) uint32 { return s.Scope.Listen(scopeListener(f)) }
func (s fileScope) Once(f func(ScopeEvent)) uint32   { return s.Scope.Once(scopeListener(f)) }

// SaveWindowState writes the selected properties of the open windows to the
// WindowState file. Use this before hiding a window to persist its visible
// position. The call uses flags even if the plugin has a different SaveOnly
// selection for automatic saves.
func SaveWindowState(app Manager, flags StateFlags) error {
	s, handle, err := find[*tauripluginwindowstate.States](app, "window-state")
	if err != nil {
		return err
	}
	return s.Save(handle, uint32(flags))
}

// RestoreWindowState applies the selected properties from the WindowState
// plugin's cache to an open window. The label is the window's own label,
// including when the plugin uses MapLabel to share its stored position.
func RestoreWindowState(app Manager, label string, flags StateFlags) error {
	s, handle, err := find[*tauripluginwindowstate.States](app, "window-state")
	if err != nil {
		return err
	}
	return s.Restore(handle, label, uint32(flags))
}

// WindowStateFilename returns the configured filename, by default ".window-state.json".
func WindowStateFilename(app Manager) (string, error) {
	s, _, err := find[*tauripluginwindowstate.States](app, "window-state")
	if err != nil {
		return "", err
	}
	return s.Filename(), nil
}

// SetAutostart says with the plugin Autostart whether the application starts when the person logs in.
func SetAutostart(app Manager, on bool) error {
	a, _, err := find[*autolaunch.AutoLaunch](app, "autostart")
	switch {
	case err != nil:
		return err
	case on:
		return a.Enable()
	}
	return a.Disable()
}

// AutostartEnabled reports whether the application starts when the person logs in.
func AutostartEnabled(app Manager) (bool, error) {
	a, _, err := find[*autolaunch.AutoLaunch](app, "autostart")
	if err != nil {
		return false, err
	}
	return a.IsEnabled()
}

// CommandLine returns the arguments that the application was started with, as the plugin CLI knows them. An error has the
// text for the person who has written them.
func CommandLine(app Manager) (Arguments, error) { return ParseCommandLine(app, os.Args) }

// ParseCommandLine is CommandLine for other arguments, for example those of a second instance. The first is the program.
func ParseCommandLine(app Manager, args []string) (Arguments, error) {
	c, _, err := find[*tauriplugincli.CLI](app, "cli")
	if err != nil {
		return Arguments{}, err
	}
	m, err := c.MatchesFrom(args)
	if err != nil {
		return Arguments{}, err
	}
	return arguments(m), nil
}

func arguments(m tauriplugincli.Matches) Arguments {
	a := Arguments{Args: make(map[string]Argument, len(m.Args))}
	for name, arg := range m.Args {
		a.Args[name] = Argument{arg.Value, int(arg.Occurrences)}
	}
	if m.Subcommand != nil {
		a.Subcommand = &Subcommand{m.Subcommand.Name, arguments(m.Subcommand.Matches)}
	}
	return a
}

// OpenedURLs returns the URLs that the application was last opened with, as the plugin DeepLink knows them, or nil.
func OpenedURLs(app Manager) ([]string, error) {
	d, _, err := find[*tauriplugindeeplink.DeepLink](app, "deep-link")
	if err != nil {
		return nil, err
	}
	return d.Current(), nil
}

// OnOpenURLs calls opened each time that the running application is asked to open URLs of its schemes. A URL that has
// started the application is in OpenedURLs.
func OnOpenURLs(app Manager, opened func(urls []string)) error {
	d, _, err := find[*tauriplugindeeplink.DeepLink](app, "deep-link")
	if err != nil {
		return err
	}
	return d.OnOpenURL(opened)
}

// ListenOpenURLs returns the ID of this subscription to running-app
// launches. The initial URL, if any, is available from OpenedURLs.
func ListenOpenURLs(app Manager, opened func(OpenURLEvent)) (uint32, error) {
	d, _, err := find[*tauriplugindeeplink.DeepLink](app, "deep-link")
	if err != nil {
		return 0, err
	}
	if opened == nil {
		return 0, errors.New("tauriplugin: missing URL handler")
	}
	return d.ListenOpenURL(func(id uint32, urls []string) {
		opened(OpenURLEvent{ID: id, URLs: urls})
	})
}

// RegisterScheme makes the application the one that opens URLs of the scheme, which is a name without "://". It is an
// error on macOS, where the schemes of the configuration are in the bundle.
func RegisterScheme(app Manager, scheme string) error {
	d, _, err := find[*tauriplugindeeplink.DeepLink](app, "deep-link")
	if err != nil {
		return err
	}
	return d.Register(scheme)
}

// RegisterSchemes registers all schemes of the configuration, for an application that no installer has registered.
func RegisterSchemes(app Manager) error {
	d, _, err := find[*tauriplugindeeplink.DeepLink](app, "deep-link")
	if err != nil {
		return err
	}
	return d.RegisterAll()
}

// UnregisterScheme undoes RegisterScheme.
func UnregisterScheme(app Manager, scheme string) error {
	d, _, err := find[*tauriplugindeeplink.DeepLink](app, "deep-link")
	if err != nil {
		return err
	}
	return d.Unregister(scheme)
}

// SchemeRegistered reports whether the application is the one that opens URLs of the scheme.
func SchemeRegistered(app Manager, scheme string) (bool, error) {
	d, _, err := find[*tauriplugindeeplink.DeepLink](app, "deep-link")
	if err != nil {
		return false, err
	}
	return d.IsRegistered(scheme)
}

// OpenSQL returns a database of the plugin SQL. It loads it, as Database.load of a page does, if that is not done yet.
func OpenSQL(app Manager, db string) (SQLDatabase, error) {
	s, _, err := find[*tauripluginsql.Instances](app, "sql")
	if err != nil {
		return nil, err
	}
	if !s.Loaded(db) {
		if err := s.Load(db, true); err != nil {
			return nil, err
		}
	}
	return sqlDatabase{s, db}, nil
}

// SQLErrorCode is the extended result code of an error that comes from SQLite itself, for example 2067 for a value that
// has to be unique and is not. It is 0 for other errors.
func SQLErrorCode(err error) int {
	var e *sqlx.SQLiteError
	if errors.As(err, &e) {
		return e.Code
	}
	return 0
}

type sqlDatabase struct {
	instances *tauripluginsql.Instances
	name      string
}

func (sqlDatabase) sealed() {}

func (d sqlDatabase) Execute(query string, values ...any) (SQLResult, error) {
	values, err := d.sqlValues(values)
	if err != nil {
		return SQLResult{}, err
	}
	r, err := d.instances.Run(d.name, sqlx.Query{SQL: query, Args: values, AsyncDrop: true})
	return SQLResult{int64(r.RowsAffected), r.LastInsertID}, err //nolint:gosec // SQLite counts with an int
}

func (d sqlDatabase) Select(query string, values ...any) ([]map[string]any, error) {
	values, err := d.sqlValues(values)
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	_, err = d.instances.Run(d.name, sqlx.Query{SQL: query, Args: values, AsyncDrop: true, Row: func(r *sqlx.Row) error {
		row := make(map[string]any, len(r.Columns()))
		for i, name := range r.Columns() {
			row[name] = r.Value(i)
		}
		rows = append(rows, row)
		return nil
	}})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// sqlValues makes the types that sqlx.Pool knows.
func (d sqlDatabase) sqlValues(values []any) ([]any, error) {
	scheme, _, _ := strings.Cut(d.name, ":")
	out := make([]any, len(values))
	for i, value := range values {
		if value == nil {
			continue
		}
		v := reflect.ValueOf(value)
		switch {
		case v.Kind() == reflect.Bool && scheme == "postgres":
			out[i] = v.Bool()
		case v.Kind() == reflect.Bool:
			n := int64(0)
			if v.Bool() {
				n = 1
			}
			out[i] = n
		case v.CanInt():
			out[i] = v.Int()
		case v.CanUint() && scheme == "mysql":
			out[i] = v.Uint()
		case v.CanUint() && v.Uint() <= math.MaxInt64:
			out[i] = int64(v.Uint())
		case v.CanFloat():
			out[i] = v.Float()
		case v.Kind() == reflect.String:
			out[i] = v.String()
		case v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8:
			out[i] = v.Bytes()
		default:
			name := map[string]string{"sqlite": "SQLite", "mysql": "MySQL", "postgres": "PostgreSQL"}[scheme]
			return nil, fmt.Errorf("tauriplugin: %s has no type for value %d, %T", name, i+1, value)
		}
	}
	return out, nil
}

// StoreWithCodecs installs the Store plugin with application-defined file
// formats. Existing JavaScript load options select the registered names.
func StoreWithCodecs(c StoreCodecs) Plugin {
	b := tauripluginstore.NewBuilder()
	if c.DefaultSerialize != nil {
		b.DefaultSerializeFn(storeSerializeFn(c.DefaultSerialize))
	}
	if c.DefaultDeserialize != nil {
		b.DefaultDeserializeFn(storeDeserializeFn(c.DefaultDeserialize, b.ValuesFromGo))
	}
	for name, fn := range c.Serialize {
		if fn != nil {
			b.RegisterSerializeFn(name, storeSerializeFn(fn))
		}
	}
	for name, fn := range c.Deserialize {
		if fn != nil {
			b.RegisterDeserializeFn(name, storeDeserializeFn(fn, b.ValuesFromGo))
		}
	}
	return plugin(b.Build())
}

// Rust passes an immutable map to a serializer and takes ownership of
// deserialized values. Keep Go callbacks isolated on both sides.
func storeSerializeFn(fn StoreSerializer) tauripluginstore.SerializeFn {
	return func(data map[string]any) ([]byte, error) {
		return fn(cloneStoreValue(data).(map[string]any))
	}
}

func storeDeserializeFn(fn StoreDeserializer, own func(map[string]any) (map[string]any, error)) tauripluginstore.DeserializeFn {
	return func(data []byte) (map[string]any, error) {
		values, err := fn(data)
		if err != nil {
			return nil, err
		}
		return own(values)
	}
}

// GetStore returns the store already opened by a page or by OpenStore.
// It returns (nil, nil) when there is no open store, even if the file exists.
// An error means the application or the Store plugin is unavailable.
func GetStore(app Manager, path string) (StoreFile, error) {
	stores, _, err := find[*tauripluginstore.Stores](app, "store")
	if err != nil {
		return nil, err
	}
	s := stores.GetStore(path)
	if s == nil {
		return nil, nil
	}
	return storeFile{s}, nil
}

// OpenStore opens a store of the plugin Store. A path that is not absolute is in the data folder of the application. A
// store that a page or Go code has opened before is returned as it is unless StoreCreateNew is set.
func OpenStore(app Manager, path string, opts ...StoreOption) (StoreFile, error) {
	stores, _, err := find[*tauripluginstore.Stores](app, "store")
	if err != nil {
		return nil, err
	}
	o := collect(opts)
	b := stores.Builder(path)
	if o.serialize != nil {
		b.Serialize(storeSerializeFn(o.serialize))
	}
	if o.deserialize != nil {
		b.Deserialize(storeDeserializeFn(o.deserialize, b.ValuesFromGo))
	}
	if o.createNew {
		b.CreateNew()
	}
	if o.overrideDefaults {
		b.OverrideDefaults()
	}
	if o.defaults != nil {
		defaults, err := b.ValuesFromGo(o.defaults)
		if err != nil {
			return nil, err
		}
		b.Defaults(defaults)
	}
	switch {
	case o.manual:
		b.DisableAutoSave()
	case o.autoSave != nil:
		b.AutoSave(max(0, *o.autoSave))
	}
	s, err := b.Build()
	if err != nil {
		return nil, err
	}
	return storeFile{s}, nil
}

type storeFile struct{ *tauripluginstore.Store }

func (storeFile) sealed() {}

func (s storeFile) Close() { s.Store.CloseResource() }

func (s storeFile) Reload() error { return s.Store.Reload(false) }

func (s storeFile) ReloadIgnoreDefaults() error { return s.Store.Reload(true) }

func (s storeFile) IsEmpty() bool { return s.Length() == 0 }

func (s storeFile) Has(key string) bool {
	_, ok := s.Store.Get(key)
	return ok
}

func (s storeFile) Entries() []StoreEntry {
	entries := s.Store.Entries()
	out := make([]StoreEntry, len(entries))
	for i, e := range entries {
		out[i] = StoreEntry{Key: e[0].(string), Value: cloneStoreValue(e[1])}
	}
	return out
}

func (s storeFile) Values() []any {
	entries := s.Store.Entries()
	out := make([]any, len(entries))
	for i, e := range entries {
		out[i] = cloneStoreValue(e[1])
	}
	return out
}

// Pages and Go code share the same store. Rust clones each JsonValue before
// handing it to a caller, including nested arrays and objects.
func cloneStoreValue(value any) any {
	switch x := value.(type) {
	case *serdejson.Object, serdejson.Number:
		return serdejson.Generic(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = cloneStoreValue(v)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = cloneStoreValue(v)
		}
		return out
	default:
		return x
	}
}

func (s storeFile) Get(key string, into any) (bool, error) {
	data, ok, err := s.Store.GetJSON(key)
	if !ok || err != nil {
		return ok, err
	}
	return true, json.Unmarshal(data, into)
}

func (s storeFile) Set(key string, value any) error {
	return s.Store.SetGo(key, value)
}

// RegisterShortcut takes a shortcut from the system. fn runs before OnShortcut,
// on the main thread on macOS and Windows. Pass nil to register without a callback.
func RegisterShortcut(app Manager, name string, fn func(pressed bool)) error {
	var handler func(string, bool)
	if fn != nil {
		handler = func(_ string, pressed bool) { fn(pressed) }
	}
	return RegisterShortcuts(app, []string{name}, handler)
}

// RegisterShortcuts corresponds to on_shortcuts, or register_multiple with
// a nil handler. All names are parsed before registration. A later OS error
// leaves the keys already registered in place. The callback receives the
// canonical shortcut name and true for press or false for release.
func RegisterShortcuts(app Manager, names []string, fn func(shortcut string, pressed bool)) error {
	return RegisterShortcutEvents(app, names, shortcutCallback(fn))
}

// RegisterShortcutEvents passes the owning app and event ID to the
// per-registration callback, matching on_shortcut and on_shortcuts.
func RegisterShortcutEvents(app Manager, names []string, fn ShortcutHandler) error {
	plugin, _, err := find[*tauripluginglobalshortcut.GlobalShortcut](app, "global-shortcut")
	if err != nil {
		return err
	}
	keys, err := tauripluginglobalshortcut.ParseShortcuts(names)
	if err != nil {
		return err
	}
	return plugin.Register(keys, nativeShortcutHandler(fn))
}

// UnregisterShortcut gives a shortcut back to the system, including one registered by a page.
func UnregisterShortcut(app Manager, name string) error {
	plugin, _, err := find[*tauripluginglobalshortcut.GlobalShortcut](app, "global-shortcut")
	if err != nil {
		return err
	}
	shortcut, err := globalhotkey.Parse(name)
	if err != nil {
		return err
	}
	return plugin.UnregisterOne(shortcut)
}

// UnregisterShortcuts corresponds to unregister_multiple. Invalid names
// leave all shortcuts untouched.
func UnregisterShortcuts(app Manager, names []string) error {
	plugin, _, err := find[*tauripluginglobalshortcut.GlobalShortcut](app, "global-shortcut")
	if err != nil {
		return err
	}
	keys, err := tauripluginglobalshortcut.ParseShortcuts(names)
	if err != nil {
		return err
	}
	return plugin.Unregister(keys)
}

// UnregisterAllShortcuts releases every shortcut registered by the app.
func UnregisterAllShortcuts(app Manager) error {
	plugin, _, err := find[*tauripluginglobalshortcut.GlobalShortcut](app, "global-shortcut")
	if err != nil {
		return err
	}
	return plugin.UnregisterAll()
}

// IsShortcutRegistered checks this app's registry. As with the Rust method,
// an invalid shortcut is absent. An unavailable plugin returns an error.
func IsShortcutRegistered(app Manager, name string) (bool, error) {
	plugin, _, err := find[*tauripluginglobalshortcut.GlobalShortcut](app, "global-shortcut")
	if err != nil {
		return false, err
	}
	key, err := globalhotkey.Parse(name)
	if err != nil {
		return false, nil
	}
	return plugin.IsRegistered(key), nil
}

// TrayIconEvent is the same native event delivered to runtime tray callbacks.
type TrayIconEvent = tauri.TrayIconEvent

// OnTrayEvent records the icon bounds used by the positioner plugin.
// Pass the tray event itself, not the mouse position. As in the Rust plugin,
// a double click leaves the previous rectangle unchanged.
func OnTrayEvent(app Manager, event TrayIconEvent) error {
	switch event.Type {
	case tauri.TrayIconEventClick, tauri.TrayIconEventEnter, tauri.TrayIconEventMove, tauri.TrayIconEventLeave:
	default:
		return nil
	}
	if event.Rect.Position == nil || event.Rect.Size == nil {
		return errors.New("tauriplugin: missing tray icon bounds")
	}
	pos, err := event.Rect.Position.ToPhysicalF64(1)
	if err != nil {
		return err
	}
	size, err := event.Rect.Size.ToPhysicalF64(1)
	if err != nil {
		return err
	}
	return TrayIconAt(app, pos.X, pos.Y, size.Width, size.Height)
}

// TrayIconAt tells the plugin Positioner where the icon in the tray is, in physical pixels. Call it with the Rect of
// each event of the icon.
func TrayIconAt(app Manager, x, y, width, height float64) error {
	tray, _, err := find[*tauripluginpositioner.Tray](app, "positioner")
	if err == nil {
		tray.Set(tauripluginpositioner.PhysicalPosition{X: x, Y: y}, tauripluginpositioner.PhysicalSize{Width: width, Height: height})
	}
	return err
}

// MoveWindow moves a window on its current screen. Positions beside the
// tray require Positioner and a previous TrayIconAt or handleIconState call.
func MoveWindow(app Manager, label string, to Position) error {
	return moveWindow(app, label, to, false)
}

// MoveWindowConstrained is MoveWindow, but keeps a window beside the tray on the screen that has the icon.
func MoveWindowConstrained(app Manager, label string, to Position) error {
	return moveWindow(app, label, to, true)
}

func moveWindow(app Manager, label string, to Position, constrained bool) error {
	handle, err := applicationHandle(app)
	if err != nil {
		return err
	}
	window := handle.GetWindow(label)
	if window == nil {
		return fmt.Errorf("tauriplugin: there is no window %q", label)
	}
	if to > TrayBottomCenter {
		return fmt.Errorf("tauriplugin: %d is not a position", to)
	}
	// The WindowExt trait is available without registering the guest API.
	// Only positions relative to a tray icon need state from the plugin.
	if to <= Center {
		var screen tauripluginpositioner.Tray
		return screen.MoveWindow(window, tauripluginpositioner.Position(to), false)
	}
	tray, ok := tauri.TryState[*tauripluginpositioner.Tray](handle)
	if !ok {
		return missingPlugin("positioner")
	}
	return (*tray.Inner()).MoveWindow(window, tauripluginpositioner.Position(to), constrained)
}
