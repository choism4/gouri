//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"encoding/json"
	"errors"
	"github.com/choism4/gouri/internal/port/globalhotkey"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

type builtApp struct {
	core.App
	handle any
}

func (a builtApp) TauriHandle() any { return a.handle }

// build makes an application on the fake system, with the window "main".
func build(t *testing.T, plugins ...Plugin) core.App {
	t.Helper()
	app, err := buildWith(t, nil, plugins...)
	if err != nil {
		t.Fatal(err)
	}
	return app
}

// buildWith is build with the section "plugins" of the configuration.
func buildWith(t *testing.T, config tauriutils.PluginConfig, plugins ...Plugin) (core.App, error) {
	t.Helper()
	return buildWithDirectory(t, config, "", plugins...)
}

func buildWithDirectory(t *testing.T, config tauriutils.PluginConfig, dir string, plugins ...Plugin) (core.App, error) {
	t.Helper()
	runtime.LockOSThread()
	b := tauri.AdapterBuilderForTest(&runtimetest.Fake{})
	for _, p := range plugins {
		var err error
		if b, err = b.Plugin(p.Port.(*tauri.Plugin)); err != nil {
			t.Fatal(err)
		}
	}
	c := &tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "App", Version: "1.0.0"}}
	c.Config.Plugins = config
	if dir != "" {
		c.Config.App.AppDirectoriesOverride = &tauriutils.AppDirectoriesOverride{
			IsDirectories: true, Directories: tauriutils.AppDirectoryOverrides{Config: &dir},
		}
	}
	c.Config.Identifier = "com.example.app"
	c.Config.App.Windows = []tauriutils.WindowConfig{tauriutils.DefaultWindowConfig()}
	app, err := b.Build(c)
	if err != nil {
		runtime.UnlockOSThread()
		return nil, err
	}
	t.Cleanup(func() { app.Close(); runtime.UnlockOSThread() })
	if err := app.RunIteration(func(*tauri.AppHandle, tauri.RunEvent) {}); err != nil { // makes the window
		t.Fatal(err)
	}
	return builtApp{handle: app.Handle()}, nil
}

func TestStoreNativeNumbers(t *testing.T) {
	app := build(t, Store())
	path := filepath.Join(t.TempDir(), "values.json")
	s, err := OpenStore(app, path, StoreManualSave(), StoreDefaults(map[string]any{"zoom": 0.9999999999999999}))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	want := func(key, text string) {
		t.Helper()
		var got json.RawMessage
		if ok, err := s.Get(key, &got); err != nil || !ok || string(got) != text {
			t.Fatalf("%s = %s, %v %v, want %s", key, got, ok, err, text)
		}
	}
	want("zoom", "0.9999999999999999")
	numbers := []float64{1, 1e-25, 1e19}
	if err := s.Set("scale", numbers); err != nil {
		t.Fatal(err)
	}
	numbers[0] = 3
	want("scale", `[1.0,1e-25,1e+19]`)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	want("zoom", "1.0")
	want("scale", `[1.0,9.999999999999999e-26,1e+19]`)
	s.Reset()
	want("zoom", "0.9999999999999999")
}

func TestOpenStore(t *testing.T) {
	app := build(t, Store())
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := OpenStore(app, path, StoreDefaults(map[string]any{"size": 3}), StoreManualSave())
	if err != nil {
		t.Fatal(err)
	}
	type window struct {
		Title string  `json:"title"`
		Scale float64 `json:"scale"`
	}
	in := window{"한국어", 1.5}
	if err := s.Set("window", in); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("bad", func() {}); err == nil {
		t.Error("a function was taken")
	}
	var out window
	var size int
	if ok, err := s.Get("window", &out); !ok || err != nil || out != in {
		t.Errorf("%+v %t %v", out, ok, err)
	}
	if ok, err := s.Get("size", &size); !ok || err != nil || size != 3 {
		t.Error(size, ok, err)
	}
	if ok, err := s.Get("size", &out); !ok || err == nil {
		t.Error("a number became a struct", ok, err)
	}
	if ok, err := s.Get("none", &size); ok || err != nil {
		t.Error(ok, err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{\n  \"size\": 3,\n  \"window\": {\n    \"scale\": 1.5,\n    \"title\": \"한국어\"\n  }\n}" {
		t.Errorf("%s %v", data, err)
	}
	// The same path is the same store, also for a page.
	other, err := OpenStore(app, path)
	if err != nil {
		t.Fatal(err)
	}
	if !other.Delete("size") || other.Delete("size") || !reflect.DeepEqual(s.Keys(), []string{"window"}) {
		t.Error(s.Keys())
	}
	if err := s.Reload(); err != nil || len(s.Keys()) != 2 {
		t.Error(s.Keys(), err)
	}
	s.Reset()
	if !reflect.DeepEqual(s.Keys(), []string{"size"}) {
		t.Error(s.Keys())
	}
	if s.Clear(); len(s.Keys()) != 0 {
		t.Error(s.Keys())
	}
	s.Close()
	s.Close()
	if s, err = OpenStore(app, path, StoreAutoSave(0)); err != nil || len(s.Keys()) != 2 {
		t.Fatal(s, err)
	}
	if err := s.Set("size", 4); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), `"size": 4`) {
		t.Errorf("it is not written with the change: %s %v", data, err)
	}
}

func TestGetStoreOnlyReturnsOpenFiles(t *testing.T) {
	app := build(t, Store())
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{"title":"from disk","nested":[{"value":"one"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	absent := func(p string) {
		t.Helper()
		if store, err := GetStore(app, p); err != nil || store != nil {
			t.Fatalf("unexpected lookup of %q: %v %v", p, store, err)
		}
	}
	absent(path)
	defaults := StoreDefaults(map[string]any{"untitled": nil})
	start, err := OpenStore(app, path, StoreManualSave(), defaults, StoreOverrideDefaults())
	if err != nil {
		t.Fatal(err)
	}
	if start.Length() != 2 || start.Has("untitled") {
		t.Error(start.Entries())
	}
	if err := start.Set("title", "unsaved"); err != nil {
		t.Fatal(err)
	}
	store, err := GetStore(app, path)
	if err != nil || store == nil {
		t.Fatal(store, err)
	}
	absent(path + ".other")
	if got := store.Values(); len(got) != 2 || got[1] != "unsaved" {
		t.Fatal(got)
	}
	entries := store.Entries()
	if entries[0].Key != "nested" || entries[1].Key != "title" {
		t.Fatal(entries)
	}
	entries[0].Value.([]any)[0].(map[string]any)["value"] = "modified"
	if got := start.Values()[0].([]any)[0].(map[string]any)["value"]; got != "one" {
		t.Fatal(got)
	}
	store.Reset()
	if !start.Has("untitled") || start.IsEmpty() || start.Length() != 1 {
		t.Fatal(start.Entries())
	}
	if err := store.Reload(); err != nil || store.Length() != 3 {
		t.Fatal(err, store.Entries())
	}
	if err := store.ReloadIgnoreDefaults(); err != nil || store.Length() != 2 {
		t.Fatal(err, store.Entries())
	}
	fresh, err := OpenStore(app, path, StoreManualSave(), StoreCreateNew())
	if err != nil || !fresh.IsEmpty() {
		t.Fatal(err, fresh)
	}
	if got, err := GetStore(app, path); err != nil || got != fresh {
		t.Fatal(err, got)
	}
	fresh.Close()
	absent(path)
	if _, err := GetStore(nil, path); err == nil {
		t.Error("no application")
	}
}

func TestOpenSQL(t *testing.T) {
	home := t.TempDir() // Loading a database makes the config folder.
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	if runtime.GOOS == "windows" {
		if config, err := os.UserConfigDir(); err == nil {
			defer os.Remove(filepath.Join(config, "com.example.app")) // if it is empty
		}
	}
	const db = "sqlite:file:app?mode=memory&cache=shared"
	steps := []SQLMigration{{Version: 1, Description: "people", SQL: "CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT UNIQUE, data BLOB, size REAL)"},
		{Version: 2, Description: "undo", SQL: "DROP TABLE people", Down: true}}
	app := build(t, SQL(SQLMigrations(db, steps...)))
	people, err := OpenSQL(app, db)
	if err != nil {
		t.Fatal(err)
	}
	type name string
	r, err := people.Execute("INSERT INTO people (name, data, size) VALUES ($1, $2, $3), (?4, ?5, ?6)", name("한국어"), []byte{1, 0}, float32(1.5), true, nil, uint8(7))
	if err != nil || r != (SQLResult{RowsAffected: 2, LastInsertID: 2}) {
		t.Errorf("%+v %v", r, err)
	}
	got, err := people.Select("SELECT * FROM people ORDER BY id")
	if want := []map[string]any{{"id": int64(1), "name": "한국어", "data": []byte{1, 0}, "size": 1.5}, {"id": int64(2), "name": "1", "data": nil, "size": 7.0}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%#v %v", got, err)
	}
	// It is the same database as before, and no rows are no error.
	again, err := OpenSQL(app, db)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := again.Select("SELECT * FROM people WHERE id > 2"); got == nil || len(got) != 0 || err != nil {
		t.Errorf("%#v %v", got, err)
	}
	if _, err := again.Execute("INSERT INTO people (name) VALUES (1)"); SQLErrorCode(err) != 2067 || SQLErrorCode(errors.New("x")) != 0 {
		t.Errorf("%d %v", SQLErrorCode(err), err)
	}
	for _, bad := range []any{struct{}{}, uint64(1 << 63), []int{1}, &r} {
		if _, err := again.Execute("SELECT ?", bad); err == nil {
			t.Errorf("%T was taken", bad)
		}
		if _, err := again.Select("SELECT ?", bad); err == nil {
			t.Errorf("%T was taken", bad)
		}
	}
	if _, err := again.Select("SELECT"); SQLErrorCode(err) != 1 {
		t.Error(err)
	}
	if _, err := OpenSQL(app, "postgres://localhost/a"); err == nil || err.Error() != "invalid connection url: postgres://localhost/a" {
		t.Error(err)
	}
	if _, err := OpenSQL(build(t), db); err == nil || !strings.Contains(err.Error(), "does not have the plugin sql") {
		t.Error(err)
	}
	if _, err := OpenSQL(build(t, SQL(SQLLibrary("/no/sqlite3"))), "sqlite::memory:"); err == nil || !strings.Contains(err.Error(), "SQLite cannot be loaded") {
		t.Error(err)
	}
}

func TestStoreOptions(t *testing.T) {
	app := build(t, Store())
	for name, c := range map[string]struct {
		opts   []StoreOption
		writes bool // when the store closes
	}{
		"default": {nil, true},
		"later":   {[]StoreOption{StoreManualSave(), StoreAutoSave(time.Hour)}, true},
		"manual":  {[]StoreOption{StoreAutoSave(0), StoreManualSave()}, false},
	} {
		path := filepath.Join(t.TempDir(), name+".json")
		s, err := OpenStore(app, path, c.opts...)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Set("a", 1); err != nil {
			t.Fatal(err)
		}
		s.Close()
		if _, err := os.Stat(path); (err == nil) != c.writes {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNativeWindowState(t *testing.T) {
	dir := t.TempDir()
	const file = "layouts.json"
	path := filepath.Join(dir, file)
	data := []byte(`{"editor":{"width":893,"height":621,"x":16,"y":25,"prev_x":4,"prev_y":9,"maximized":false,"visible":true,"decorated":true,"fullscreen":false}}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	app, err := buildWithDirectory(t, nil, dir, WindowState(
		// The fake sends Exit at the end of RunIteration. Its automatic
		// save must leave both position and size for the manual calls.
		StateFilename(file), SaveOnly(StateMaximized), SkipInitialState("editor"),
		MapLabel(func(string) string { return "editor" }),
	))
	if err != nil {
		t.Fatal(err)
	}
	if name, err := WindowStateFilename(app); err != nil || name != file {
		t.Fatalf("%q: %v", name, err)
	}
	w := app.(builtApp).handle.(*tauri.AppHandle).GetWindow("main")
	checkSize := func(width, height uint32) {
		t.Helper()
		if size, err := w.InnerSize(); err != nil || size.Width != width || size.Height != height {
			t.Fatalf("size %+v: %v", size, err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(RestoreWindowState(app, "main", StateSize))
	checkSize(893, 621)
	must(w.SetSize(dpi.PhysicalSize{Width: 752, Height: 480}))
	must(SaveWindowState(app, StateSize))
	saved, err := os.ReadFile(path)
	must(err)
	var layouts map[string]map[string]any
	must(json.Unmarshal(saved, &layouts))
	got := layouts["editor"]
	if len(layouts) != 1 || got["width"] != 752.0 || got["height"] != 480.0 || got["x"] != 16.0 || got["y"] != 25.0 || got["prev_x"] != 4.0 || got["visible"] != true {
		t.Fatalf("unexpected values after saving only the size: %s", saved)
	}
	must(w.SetSize(dpi.PhysicalSize{Width: 320, Height: 240}))
	must(RestoreWindowState(app, "main", StatePosition))
	if pos, err := w.OuterPosition(); err != nil || pos.X != 16 || pos.Y != 25 {
		t.Fatalf("position %+v: %v", pos, err)
	}
	checkSize(320, 240)
	must(RestoreWindowState(app, "main", StateSize))
	checkSize(752, 480)
	if err := RestoreWindowState(app, "missing", StateAll); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Errorf("missing window: %v", err)
	}
	if err := SaveWindowState(app, 1<<31); err == nil {
		t.Error("accepted invalid save flags")
	}
	if err := RestoreWindowState(app, "main", StateAll|64); err == nil {
		t.Error("accepted invalid restore flags")
	}
	unchanged, err := os.ReadFile(path)
	must(err)
	if !slices.Equal(unchanged, saved) {
		t.Error("invalid request rewrote the file")
	}
}

func TestMoveWindowWithoutTrayPlugin(t *testing.T) {
	// WindowExt can use a screen position without init() when compiled
	// without the tray-icon feature.
	app := build(t)
	if err := MoveWindow(app, "main", BottomRight); err != nil {
		t.Fatal(err)
	}
	got, err := app.(builtApp).handle.(*tauri.AppHandle).GetWindow("main").OuterPosition()
	if err != nil || got.X != 1120 || got.Y != 480 {
		t.Errorf("position = %v, %v", got, err)
	}
	if err := MoveWindow(app, "main", TrayCenter); err == nil || !strings.Contains(err.Error(), "does not have the plugin positioner") {
		t.Errorf("tray without plugin: %v", err)
	}
}

func TestPositionerTrayBounds(t *testing.T) {
	app := build(t, Positioner())
	w := app.(builtApp).handle.(*tauri.AppHandle).GetWindow("main")
	var event tauri.TrayIconEvent
	event.Position = dpi.PhysicalPositionF64{X: 14, Y: 22}
	event.Rect.Size = dpi.PhysicalSize{Width: 25, Height: 23}
	for i, kind := range []tauri.TrayIconEventType{tauri.TrayIconEventEnter, tauri.TrayIconEventClick, tauri.TrayIconEventMove, tauri.TrayIconEventLeave, tauri.TrayIconEventDoubleClick} {
		event.Type = kind
		event.Rect.Position = dpi.PhysicalPosition{X: 800 + int32(i)*100, Y: 770}
		if err := OnTrayEvent(app, event); err != nil {
			t.Fatal(err)
		}
		if err := MoveWindow(app, "main", TrayCenter); err != nil {
			t.Fatal(err)
		}
		pos, err := w.OuterPosition()
		if err != nil || pos.X != 412+int32(min(i, 3))*100 || pos.Y != 170 {
			t.Errorf("%s: %v %v", kind, pos, err)
		}
	}
	event.Type = tauri.TrayIconEventClick
	event.Rect.Position = dpi.LogicalPosition{X: 4, Y: 7}
	event.Rect.Size = dpi.LogicalSize{Width: 22, Height: 15}
	if err := OnTrayEvent(app, event); err != nil {
		t.Fatal(err)
	}
	if err := MoveWindow(app, "main", TrayBottomRight); err != nil {
		t.Fatal(err)
	}
	pos, err := w.OuterPosition()
	if err != nil || pos.X != 26 || pos.Y != 7 {
		t.Errorf("logical coordinates: %v %v", pos, err)
	}
	event.Rect.Size = nil
	if err = OnTrayEvent(app, event); err == nil {
		t.Error("incomplete tray bounds accepted")
	}
}

func TestMoveWindow(t *testing.T) {
	app := build(t, Positioner())
	at := func() [2]int32 {
		p, err := app.(builtApp).handle.(*tauri.AppHandle).GetWindow("main").OuterPosition()
		if err != nil {
			t.Fatal(err)
		}
		return [2]int32{p.X, p.Y}
	}
	check := func(want [2]int32, err error) {
		t.Helper()
		if got := at(); err != nil || got != want {
			t.Errorf("%v, want %v: %v", got, want, err)
		}
	}
	// The screen of the fake has 1920 x 1080 pixels, its window 800 x 600.
	check([2]int32{1120, 480}, MoveWindow(app, "main", BottomRight))
	if err := MoveWindow(app, "main", TrayCenter); err == nil || err.Error() != "Tray position not set" {
		t.Error(err)
	}
	if err := TrayIconAt(app, 1800, 1040, 24, 24); err != nil {
		t.Fatal(err)
	}
	check([2]int32{1412, 440}, MoveWindow(app, "main", TrayCenter))
	check([2]int32{1120, 440}, MoveWindowConstrained(app, "main", TrayCenter))
	if MoveWindow(app, "other", Center) == nil || MoveWindow(app, "main", TrayBottomCenter+1) == nil {
		t.Error("a wrong window or position was taken")
	}
}

func TestAutostart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test of autolaunch uses the registry with a name of its own")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, "Library"), 0o700); err != nil {
		t.Fatal(err)
	}
	app := build(t, Autostart(AutostartName("Other"), AutostartArgs("a", "b"), AutostartArgs("c")))
	for _, on := range []bool{true, false} {
		if err := SetAutostart(app, on); err != nil {
			t.Fatal(err)
		}
		if got, err := AutostartEnabled(app); got != on || err != nil {
			t.Error(got, err)
		}
		files, _ := filepath.Glob(home + "/Library/LaunchAgents/Other.plist")
		linux, _ := filepath.Glob(home + "/.config/autostart/Other.desktop")
		if (len(files)+len(linux) == 1) != on {
			t.Error(on, files, linux)
		}
	}
}

func TestDeepLinks(t *testing.T) {
	app := build(t, DeepLink())
	var heard [][]string
	if err := OnOpenURLs(app, func(urls []string) { heard = append(heard, urls) }); err != nil {
		t.Fatal(err)
	}
	handle := app.(interface{ TauriHandle() any }).TauriHandle().(*tauri.AppHandle)
	var once []OpenURLEvent
	id, err := ListenOpenURLs(app, func(e OpenURLEvent) {
		once = append(once, e)
		handle.Unlisten(e.ID)
		e.URLs[0] = "changed"
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, payload := range []any{nil, []string{"my-app://a"}, []string{"my-app://b"}} {
		if err := handle.Emit("deep-link://new-url", payload); err != nil {
			t.Fatal(err)
		}
	}
	if len(once) != 1 || once[0].ID != id {
		t.Errorf("subscription %d: %+v", id, once)
	}
	if _, err := ListenOpenURLs(app, nil); err == nil {
		t.Fatal("accepted nil handler")
	}
	if len(heard) != 2 || !slices.Equal(heard[1], []string{"my-app://b"}) || !slices.Equal(heard[0], []string{"my-app://a"}) {
		t.Error(heard)
	}
	if urls, err := OpenedURLs(app); urls != nil || err != nil {
		t.Error(urls, err)
	}
	if err := RegisterSchemes(app); err != nil { // there are none
		t.Error(err)
	}
}

func TestCommandLine(t *testing.T) {
	config := func(s string) tauriutils.PluginConfig { return tauriutils.PluginConfig{"cli": json.RawMessage(s)} }
	app, err := buildWith(t, config(`{"args": [{"name": "quiet", "short": "q"}, {"name": "file", "index": 1, "takesValue": true, "multiple": true}],
		"subcommands": {"run": {"args": [{"name": "mode", "takesValue": true}]}}}`), CLI())
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseCommandLine(app, []string{"app", "-qq", "a", "b"})
	if want := (Arguments{Args: map[string]Argument{"quiet": {true, 2}, "file": {[]string{"a", "b"}, 2}}}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	got, err = ParseCommandLine(app, []string{"app", "run", "--mode", "x"})
	run := &Subcommand{"run", Arguments{Args: map[string]Argument{"mode": {"x", 1}}}}
	if want := (Arguments{map[string]Argument{"quiet": {false, 0}, "file": {nil, 0}}, run}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := ParseCommandLine(app, []string{"app", "--what"}); err == nil || !strings.HasPrefix(err.Error(), "failed to parse arguments: error: unexpected argument '--what' found\n") {
		t.Error(err)
	}
	saved := os.Args
	defer func() { os.Args = saved }()
	os.Args = []string{"app", "-q"}
	if got, err := CommandLine(app); err != nil || got.Args["quiet"].Occurrences != 1 {
		t.Errorf("%+v, %v", got, err)
	}
}

type testAssetScope struct{ *scope.Scope }

func (testAssetScope) SafePath(name string) (string, error) { return name, nil }
func (s testAssetScope) FsScope() *scope.Scope              { return s.Scope }

func TestFileScope(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, err := AssetProtocolScope(builtApp{}); !errors.Is(err, ErrNotBuilt) {
		t.Fatalf("unbuilt app: %v", err)
	}
	if _, err := AssetProtocolScope(build(t)); err == nil {
		t.Fatal("asset protocol disabled")
	}

	assets, err := scope.New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(FS().Port.(*tauri.Plugin))
	if err != nil {
		t.Fatal(err)
	}
	ctx := &tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "App"}, AssetProtocol: &protocol.AssetOptions{Scope: testAssetScope{assets}}}
	ctx.Config.Identifier = "org.example.books"
	app, err := b.Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	a := builtApp{handle: app.Handle()}
	fs, err := FSScope(a)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := AssetProtocolScope(a)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "file [3].txt")
	if err := os.WriteFile(path, []byte("book"), 0600); err != nil {
		t.Fatal(err)
	}
	var events, once []ScopeEvent
	id := fs.Listen(func(e ScopeEvent) { events = append(events, e) })
	fs.Once(func(e ScopeEvent) { once = append(once, e) })
	if err := fs.AllowFile(path); err != nil {
		t.Fatal(err)
	}
	patterns := fs.AllowedPatterns()
	if len(patterns) == 0 {
		t.Fatal("missing grant")
	}
	patterns[0] = ""
	if !fs.IsAllowed(path) || asset.IsAllowed(path) || fs.AllowedPatterns()[0] == "" {
		t.Fatal("scopes or pattern snapshots share changes")
	}
	if err := asset.AllowDirectory(root, true); err != nil {
		t.Fatal(err)
	}
	if !assets.IsAllowed(path) {
		t.Fatal("grant did not reach the live protocol")
	}
	if err := fs.ForbidFile(path); err != nil {
		t.Fatal(err)
	}
	fs.Unlisten(id)
	if err := fs.AllowFile(path); err != nil {
		t.Fatal(err)
	}
	if fs.IsAllowed(path) || !fs.IsForbidden(path) || len(fs.ForbiddenPatterns()) == 0 || !asset.IsAllowed(path) {
		t.Fatal("denial should override the grant in the file plugin only")
	}
	want := []ScopeEvent{{PathAllowed, path}, {PathForbidden, path}}
	if !slices.Equal(events, want) || !slices.Equal(once, want[:1]) {
		t.Fatalf("events: %v, once: %v", events, once)
	}
}

func TestAppWithoutThePlugin(t *testing.T) {
	app := build(t)
	calls := map[string]func(core.App) error{
		"dialog":            func(a core.App) error { _, err := DialogFor(a); return err },
		"shell":             func(a core.App) error { _, err := ShellFor(a); return err },
		"opener":            func(a core.App) error { _, err := OpenerFor(a); return err },
		"notification":      func(a core.App) error { _, err := NotificationFor(a); return err },
		"clipboard-manager": func(a core.App) error { _, err := ClipboardFor(a); return err },
		"fs": func(a core.App) error {
			_, scopeErr := FSScope(a)
			_, fsErr := FSFor(a)
			if fsErr == nil {
				t.Error("FSFor returned an unregistered plugin")
			}
			return scopeErr
		},
		"cli":       func(a core.App) error { _, err := CommandLine(a); return err },
		"autostart": func(a core.App) error { _, err := AutostartEnabled(a); return errors.Join(err, SetAutostart(a, true)) },
		"deep-link": func(a core.App) error {
			_, opened := OpenedURLs(a)
			_, registered := SchemeRegistered(a, "x")
			return errors.Join(opened, registered, OnOpenURLs(a, nil), RegisterScheme(a, "x"), RegisterSchemes(a), UnregisterScheme(a, "x"))
		},
		"store": func(a core.App) error { _, err := OpenStore(a, "x.json"); return err },
		"window-state": func(a core.App) error {
			_, err := WindowStateFilename(a)
			return errors.Join(err, SaveWindowState(a, StateAll), RestoreWindowState(a, "main", StateAll))
		},
		"global-shortcut": func(a core.App) error {
			_, registered := IsShortcutRegistered(a, "F5")
			return errors.Join(RegisterShortcut(a, "F5", nil), UnregisterShortcut(a, "F5"), registered, RegisterShortcutEvents(a, []string{"F5"}, nil), RegisterShortcuts(a, []string{"F5"}, nil), UnregisterShortcuts(a, []string{"F5"}), UnregisterAllShortcuts(a))
		},
		"updater": func(a core.App) error {
			_, checked := CheckUpdate(t.Context(), a)
			_, restored := RestoreUpdate(a, nil)
			return errors.Join(checked, restored)
		},
		"positioner": func(a core.App) error {
			return errors.Join(TrayIconAt(a, 0, 0, 0, 0), MoveWindow(a, "main", TrayCenter))
		},
	}
	for plugin, call := range calls {
		if err := call(app); err == nil || !strings.Contains(err.Error(), "does not have the plugin "+plugin) {
			t.Errorf("%s: %v", plugin, err)
		}
		if err := call(builtApp{}); !errors.Is(err, ErrNotBuilt) {
			t.Errorf("%s before the start: %v", plugin, err)
		}
		if err := call(nil); err == nil {
			t.Errorf("%s without an application", plugin)
		}
	}
}

func TestStoreCodecs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings")
	backing := map[string]any{"list": []any{"disk"}}
	read := func(raw []byte) (map[string]any, error) {
		if string(raw) != "encoded" {
			return nil, errors.New("bad prefix")
		}
		return backing, nil
	}
	write := func(cache map[string]any) ([]byte, error) {
		if fail, ok := cache["fail"].(bool); ok && fail {
			return nil, errors.New("encoding refused")
		}
		if items, ok := cache["list"].([]any); ok {
			items[0] = "edited"
		}
		return []byte("encoded"), nil
	}
	app := build(t, StoreWithCodecs(StoreCodecs{DefaultSerialize: write, DefaultDeserialize: read}))
	s, err := OpenStore(app, path, StoreManualSave())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("list", []string{"live"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		var items []string
		if ok, err := s.Get("list", &items); err != nil || !ok || !slices.Equal(items, []string{want}) {
			t.Errorf("list=%v, err=%v, want [%s]", items, err, want)
		}
	}
	check("live")
	if err := s.Set("fail", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err == nil || err.Error() != "Failed to serialize store. encoding refused" {
		t.Errorf("save: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "encoded" {
		t.Fatalf("retained bytes: %q %v", got, err)
	}
	if err := s.ReloadIgnoreDefaults(); err != nil {
		t.Fatal(err)
	}
	backing["list"].([]any)[0] = "changed after load"
	check("disk")
	if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.ReloadIgnoreDefaults(); err == nil || err.Error() != "Failed to deserialize store. bad prefix" {
		t.Errorf("reload: %v", err)
	}
	check("disk")
	s.Close()

	s, err = OpenStore(app, path, StoreManualSave(),
		StoreSerialize(func(map[string]any) ([]byte, error) { return []byte("custom"), nil }),
		StoreDeserialize(func(data []byte) (map[string]any, error) { return map[string]any{"list": []string{string(data)}}, nil }))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check("corrupt")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	check("custom")
}

func TestShortcutEventOptions(t *testing.T) {
	var seen []ShortcutEvent
	seenSimple := false
	simple := OnShortcut(func(key string, pressed bool) { seenSimple = key == "shift+control+KeyK" && pressed })
	app := new(tauri.AppHandle)
	full := OnShortcutEvent(func(manager Manager, e ShortcutEvent) {
		if manager != app {
			t.Fatal("wrong manager")
		}
		seen = append(seen, e)
	})
	key, err := globalhotkey.Parse("Ctrl+Shift+K")
	if err != nil {
		t.Fatal(err)
	}
	handler := nativeShortcutHandler(collect([]GlobalShortcutOption{simple, full}).handler)
	for _, pressed := range []bool{true, false} {
		handler(app, key, globalhotkey.Event{ID: key.ID, Pressed: pressed})
	}
	if seenSimple || len(seen) != 2 || seen[0].Shortcut != "shift+control+KeyK" || seen[0].ID != key.ID || !seen[0].Pressed || seen[1].Pressed || seen[1].ID != key.ID {
		t.Fatalf("callback events: %+v", seen)
	}
	nativeShortcutHandler(collect([]GlobalShortcutOption{full, simple}).handler)(app, key, globalhotkey.Event{ID: key.ID, Pressed: true})
	if !seenSimple || len(seen) != 2 {
		t.Fatal("last callback did not replace its predecessor")
	}
	if nativeShortcutHandler(collect([]GlobalShortcutOption{full, OnShortcut(nil)}).handler) != nil {
		t.Fatal("nil callback kept the earlier handler")
	}
}

func TestNativeWindowStateFilenames(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name     string
		opts     []WindowStateOption
		filename string
		saveErr  bool
	}{
		{"unset", nil, ".window-state.json", false},
		{"empty", []WindowStateOption{StateFilename("")}, "", true},
		{"replace", []WindowStateOption{StateFilename("old.json"), StateFilename("")}, "", true},
		{"absolute", []WindowStateOption{StateFilename(filepath.Join(dir, "배치 화면.json"))}, filepath.Join(dir, "배치 화면.json"), false},
		{"parent absent", []WindowStateOption{StateFilename("missing/panes.json")}, "missing/panes.json", true},
		{"trailing separator", []WindowStateOption{StateFilename("panes.json/")}, "panes.json/", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := t.TempDir()
			app, err := buildWithDirectory(t, nil, config, WindowState(tc.opts...))
			if err != nil {
				t.Fatal(err)
			}
			if got, err := WindowStateFilename(app); err != nil || got != tc.filename {
				t.Fatalf("filename %q, %v", got, err)
			}
			err = SaveWindowState(app, StateSize)
			if tc.saveErr {
				if err == nil || strings.Contains(err.Error(), config) || !strings.Contains(err.Error(), "(os error ") {
					t.Fatalf("expected native IO error, got %v", err)
				}
				if _, err := os.Stat(filepath.Join(config, ".window-state.json")); !os.IsNotExist(err) {
					t.Fatal("wrote default file despite custom name")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			saved := tc.filename
			if !filepath.IsAbs(saved) {
				saved = filepath.Join(config, saved)
			}
			data, err := os.ReadFile(saved)
			if err != nil || !json.Valid(data) {
				t.Fatalf("saved window state: %s, %v", data, err)
			}
		})
	}
}

// Apps often forward CliExt::matches() or matches_from() from their own
// command. Keep the same result as the plugin's guest command, including
// the outer name/matches wrapper on every subcommand.
func TestCommandLineResponse(t *testing.T) {
	app, err := buildWith(t, tauriutils.PluginConfig{"cli": json.RawMessage(`{
   "args":[{"name":"verbose","short":"v","global":true},{"name":"tag","takesValue":true,"multiple":true}],
   "subcommands":{"book":{"subcommands":{"open":{"args":[{"name":"file","takesValue":true,"index":1}]}}}}
 }`)}, CLI())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		argv []string
		want string
	}{
		{[]string{"app"}, `{"args":{"verbose":{"value":false,"occurrences":0},"tag":{"value":null,"occurrences":0}},"subcommand":null}`},
		{[]string{"app", "--tag", "첫", "--tag", "second", "book", "open", "문서.md", "-vv"}, `{
   "args":{"verbose":{"value":true,"occurrences":2},"tag":{"value":["첫","second"],"occurrences":2}},
   "subcommand":{"name":"book","matches":{"args":{},"subcommand":{"name":"open","matches":{"args":{"file":{"value":"문서.md","occurrences":1}},"subcommand":null}}}}
  }`},
		{[]string{"app", "--version"}, `{"args":{"version":{"value":null,"occurrences":0}},"subcommand":null}`},
	} {
		got, err := ParseCommandLine(app, test.argv)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var value, want any
		if err := json.Unmarshal(data, &value); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(test.want), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(value, want) {
			t.Errorf("arguments %q produced %s, want %s", test.argv, data, test.want)
		}
	}
}
