package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
)

// Compile-time interface contract assertions.
type mockWindow struct{}

func (mockWindow) ID() string           { return "main" }
func (mockWindow) SetTitle(string)      {}
func (mockWindow) SetSize(int, int)     {}
func (mockWindow) Eval(string) error    { return nil }
func (mockWindow) LoadURL(string) error { return nil }
func (mockWindow) Close() error         { return nil }

type mockApp struct{}

func (mockApp) Configure(core.Config) error                          { return nil }
func (mockApp) Bind(string, core.InvokeHandler)                      {}
func (mockApp) BindStruct(any) error                                 { return nil }
func (mockApp) Emit(string, any) error                               { return nil }
func (mockApp) CreateWindow(core.WindowOptions) (core.Window, error) { return mockWindow{}, nil }
func (mockApp) Run() error                                           { return nil }
func (mockApp) Quit()                                                {}

type mockAssetProvider struct {
	fsys fs.FS
}

func (m mockAssetProvider) ServeAsset(string) ([]byte, string, error) {
	return nil, "application/octet-stream", nil
}
func (m mockAssetProvider) FS() fs.FS { return m.fsys }

var (
	_ core.App             = mockApp{}
	_ core.Window          = mockWindow{}
	_ core.AssetProvider   = mockAssetProvider{}
	_ core.FSAssetProvider = mockAssetProvider{}
	_ core.InvokeHandler   = func(ctx context.Context, payload json.RawMessage) (any, error) {
		return nil, nil
	}
)

func TestLoadRootConfig(t *testing.T) {
	cfgPath := filepath.Join("..", "..", "gouri.conf.json")
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig(%q) unexpected error: %v", cfgPath, err)
	}

	if cfg.Schema != "https://gouri.dev/schema/v1.json" {
		t.Errorf("Schema = %q, want https://gouri.dev/schema/v1.json", cfg.Schema)
	}
	if cfg.ProductName != "GouriSmokeApp" {
		t.Errorf("ProductName = %q, want GouriSmokeApp", cfg.ProductName)
	}
	if cfg.Version != "0.1.0" {
		t.Errorf("Version = %q, want 0.1.0", cfg.Version)
	}
	if cfg.Identifier != "io.github.choism4.gouri.smoke" {
		t.Errorf("Identifier = %q, want io.github.choism4.gouri.smoke", cfg.Identifier)
	}
	if cfg.Build.DevURL != "http://localhost:5173" {
		t.Errorf("Build.DevURL = %q, want http://localhost:5173", cfg.Build.DevURL)
	}
	if cfg.Build.FrontendDist != "./dist" {
		t.Errorf("Build.FrontendDist = %q, want ./dist", cfg.Build.FrontendDist)
	}
	if len(cfg.App.Windows) != 1 {
		t.Fatalf("len(App.Windows) = %d, want 1", len(cfg.App.Windows))
	}

	win := cfg.App.Windows[0]
	if win.Label != "main" || win.Title != "Gouri App" || win.Width != 1024 || win.Height != 768 || !win.Resizable {
		t.Errorf("unexpected window options: %+v", win)
	}
	if !win.IsVisible() {
		t.Errorf("win.IsVisible() = false, want true by default")
	}
	if cfg.App.Security.CSP != "default-src 'self' gouri: 'unsafe-inline'" {
		t.Errorf("Security.CSP = %q", cfg.App.Security.CSP)
	}

	cfg.Assets = fstest.MapFS{"index.html": {Data: []byte("<h1>ok</h1>")}}
	if cfg.Assets == nil {
		t.Fatal("expected Assets fs.FS to be assignable")
	}
}

func TestParseConfigDefaultsAndValidation(t *testing.T) {
	t.Run("minimal valid config applies defaults", func(t *testing.T) {
		cfg, err := core.ParseConfig([]byte(`{
			"productName": "Demo",
			"identifier": "com.example.demo"
		}`))
		if err != nil {
			t.Fatalf("ParseConfig error: %v", err)
		}
		if cfg.Version != core.DefaultVersion {
			t.Errorf("Version = %q, want %q", cfg.Version, core.DefaultVersion)
		}
		if cfg.Build.FrontendDist != core.DefaultFrontendDist {
			t.Errorf("FrontendDist = %q, want %q", cfg.Build.FrontendDist, core.DefaultFrontendDist)
		}
		if len(cfg.App.Windows) != 1 {
			t.Fatalf("len(Windows) = %d, want 1", len(cfg.App.Windows))
		}
		w := cfg.App.Windows[0]
		if w.Label != core.DefaultWindowLabel || w.Title != "Demo" || w.Width != core.DefaultWindowWidth || w.Height != core.DefaultWindowHeight || !w.Resizable {
			t.Errorf("unexpected default window: %+v", w)
		}
	})

	t.Run("missing productName fails", func(t *testing.T) {
		if _, err := core.ParseConfig([]byte(`{"identifier":"com.example.demo"}`)); err == nil {
			t.Fatal("expected error for missing productName")
		}
	})

	t.Run("missing identifier fails", func(t *testing.T) {
		if _, err := core.ParseConfig([]byte(`{"productName":"Demo"}`)); err == nil {
			t.Fatal("expected error for missing identifier")
		}
	})

	t.Run("duplicate window labels fail", func(t *testing.T) {
		_, err := core.ParseConfig([]byte(`{
			"productName": "Demo",
			"identifier": "com.example.demo",
			"app": {
				"windows": [
					{"label": "main"},
					{"label": "main"}
				]
			}
		}`))
		if err == nil {
			t.Fatal("expected error for duplicate window label")
		}
	})

	t.Run("negative dimensions fail", func(t *testing.T) {
		_, err := core.ParseConfig([]byte(`{
			"productName": "Demo",
			"identifier": "com.example.demo",
			"app": {"windows": [{"label": "main", "width": -100, "height": 400}]}
		}`))
		if err == nil {
			t.Fatal("expected error for negative width")
		}
	})

	t.Run("invalid json fails", func(t *testing.T) {
		if _, err := core.ParseConfig([]byte(`{invalid`)); err == nil {
			t.Fatal("expected error for malformed JSON")
		}
	})

	t.Run("window optional URL is preserved", func(t *testing.T) {
		cfg, err := core.ParseConfig([]byte(`{
			"productName": "Demo",
			"identifier": "com.example.demo",
			"app": {"windows": [{"label": "settings", "url": "gouri://localhost/settings.html"}]}
		}`))
		if err != nil {
			t.Fatalf("ParseConfig error: %v", err)
		}
		if cfg.App.Windows[0].URL != "gouri://localhost/settings.html" {
			t.Errorf("URL = %q", cfg.App.Windows[0].URL)
		}
		if !cfg.App.Windows[0].IsVisible() {
			t.Errorf("default IsVisible() = false, want true")
		}
	})

	t.Run("multi-window visibility overlay minSize and transparent options", func(t *testing.T) {
		cfg, err := core.ParseConfig([]byte(`{
			"productName": "AcmeApp",
			"identifier": "com.example.acme",
			"app": {
				"windows": [
					{
						"label": "main",
						"title": "AcmeApp",
						"width": 1280,
						"height": 800,
						"minWidth": 960,
						"minHeight": 640,
						"resizable": true,
						"visible": false,
						"titleBarStyle": "Overlay",
						"hiddenTitle": true,
						"transparent": true
					},
					{
						"label": "project-manager",
						"title": "Projects",
						"width": 900,
						"height": 600,
						"resizable": true,
						"titleBarStyle": "Transparent"
					}
				]
			}
		}`))
		if err != nil {
			t.Fatalf("ParseConfig error: %v", err)
		}
		if len(cfg.App.Windows) != 2 {
			t.Fatalf("len(Windows) = %d, want 2", len(cfg.App.Windows))
		}

		mainWin := cfg.App.Windows[0]
		if mainWin.IsVisible() {
			t.Errorf("mainWin.IsVisible() = true, want false")
		}
		if mainWin.MinWidth != 960 || mainWin.MinHeight != 640 {
			t.Errorf("mainWin min size = %dx%d, want 960x640", mainWin.MinWidth, mainWin.MinHeight)
		}
		if mainWin.TitleBarStyle != "Overlay" || !mainWin.HiddenTitle || !mainWin.Transparent {
			t.Errorf("unexpected mainWin titlebar/transparency opts: %+v", mainWin)
		}

		pmWin := cfg.App.Windows[1]
		if !pmWin.IsVisible() {
			t.Errorf("pmWin.IsVisible() = false, want true when visible omitted")
		}
		if pmWin.TitleBarStyle != "Transparent" || pmWin.HiddenTitle || pmWin.Transparent {
			t.Errorf("unexpected pmWin opts: %+v", pmWin)
		}
	})

	t.Run("negative min dimensions fail", func(t *testing.T) {
		for _, raw := range []string{
			`{"productName":"Demo","identifier":"com.example.demo","app":{"windows":[{"label":"main","minWidth":-1}]}}`,
			`{"productName":"Demo","identifier":"com.example.demo","app":{"windows":[{"label":"main","minHeight":-10}]}}`,
		} {
			if _, err := core.ParseConfig([]byte(raw)); err == nil {
				t.Fatalf("expected error for negative min dimension in %s", raw)
			}
		}
	})
}

func TestIPCMessagesJSON(t *testing.T) {
	t.Run("InvokeRequest round-trip", func(t *testing.T) {
		raw := `{"id":"req-1","cmd":"greet","args":{"name":"Gouri"}}`
		var req core.InvokeRequest
		if err := json.Unmarshal([]byte(raw), &req); err != nil {
			t.Fatalf("unmarshal InvokeRequest: %v", err)
		}
		if req.ID != "req-1" || req.Cmd != "greet" {
			t.Fatalf("unexpected request: %+v", req)
		}
		var args map[string]string
		if err := json.Unmarshal(req.Args, &args); err != nil {
			t.Fatalf("unmarshal Args: %v", err)
		}
		if args["name"] != "Gouri" {
			t.Errorf("args[name] = %q, want Gouri", args["name"])
		}
	})

	t.Run("InvokeResponse success and error", func(t *testing.T) {
		okResp := core.NewInvokeResponse("req-1", map[string]string{"greeting": "hello"})
		b, err := json.Marshal(okResp)
		if err != nil {
			t.Fatalf("marshal okResp: %v", err)
		}
		var decoded core.InvokeResponse
		if err := json.Unmarshal(b, &decoded); err != nil {
			t.Fatalf("unmarshal okResp: %v", err)
		}
		if decoded.ID != "req-1" || !decoded.OK || decoded.Error != "" {
			t.Errorf("unexpected decoded okResp: %+v", decoded)
		}

		errResp := core.NewInvokeErrorResponse("req-2", errors.New("boom"))
		b, err = json.Marshal(errResp)
		if err != nil {
			t.Fatalf("marshal errResp: %v", err)
		}
		var decodedErr core.InvokeResponse
		if err := json.Unmarshal(b, &decodedErr); err != nil {
			t.Fatalf("unmarshal errResp: %v", err)
		}
		if decodedErr.ID != "req-2" || decodedErr.OK || decodedErr.Error != "boom" {
			t.Errorf("unexpected decoded errResp: %+v", decodedErr)
		}
	})

	t.Run("InvokeResponse preserves explicit JSON null for nil data", func(t *testing.T) {
		nilResp := core.NewInvokeResponse("req-nil", nil)
		b, err := json.Marshal(nilResp)
		if err != nil {
			t.Fatalf("marshal nilResp: %v", err)
		}
		var rawMap map[string]any
		if err := json.Unmarshal(b, &rawMap); err != nil {
			t.Fatalf("unmarshal nilResp to map: %v", err)
		}
		val, exists := rawMap["data"]
		if !exists {
			t.Fatalf("expected \"data\" key to be present for nil Data, got %s", string(b))
		}
		if val != nil {
			t.Fatalf("expected \"data\" value to be null, got %#v (%s)", val, string(b))
		}

		rawNullResp := core.NewInvokeResponse("req-raw-null", json.RawMessage("null"))
		bRaw, err := json.Marshal(rawNullResp)
		if err != nil {
			t.Fatalf("marshal rawNullResp: %v", err)
		}
		var rawNullMap map[string]any
		if err := json.Unmarshal(bRaw, &rawNullMap); err != nil {
			t.Fatalf("unmarshal rawNullResp to map: %v", err)
		}
		valRaw, existsRaw := rawNullMap["data"]
		if !existsRaw || valRaw != nil {
			t.Fatalf("expected \"data\":null for json.RawMessage(\"null\"), got %s", string(bRaw))
		}
	})

	t.Run("EventMessage round-trip", func(t *testing.T) {
		ev := core.EventMessage{
			Event:   "window:ready",
			Payload: map[string]any{"label": "main"},
		}
		b, err := json.Marshal(ev)
		if err != nil {
			t.Fatalf("marshal EventMessage: %v", err)
		}
		var decoded core.EventMessage
		if err := json.Unmarshal(b, &decoded); err != nil {
			t.Fatalf("unmarshal EventMessage: %v", err)
		}
		if decoded.Event != "window:ready" {
			t.Errorf("Event = %q, want window:ready", decoded.Event)
		}
	})
}

func TestNativeMenuCallbackJSON(t *testing.T) {
	item := core.MenuItem{ID: "add", Icon: &core.MenuItemIcon{Native: "Add"}, Handler: func(core.ActivatedMenuItem, string) {}}
	data, err := json.Marshal(item)
	if err != nil || string(data) != `{"id":"add"}` {
		t.Fatal(string(data), err)
	}
}

func TestMenuBuilderAndJSON(t *testing.T) {
	disabled := false
	menu := core.NewMenuBuilder().
		Submenu("File",
			core.MenuItem{ID: "file.new", Label: "New Project", Accelerator: "CmdOrCtrl+N"},
			core.MenuItem{Role: "separator"},
			core.MenuItem{ID: "file.export", Label: "Export", Accelerator: "Shift+Cmd+E", Enabled: &disabled},
		).
		Submenu("Edit",
			core.NewMenuBuilder().
				RoleItem("undo", "Undo", "Cmd+Z").
				RoleItem("redo", "Redo", "Shift+Cmd+Z").
				Separator().
				Item("edit.prefs", "Preferences", "Cmd+,").
				Build()...,
		).
		Add(core.MenuItem{
			Label: "Help",
			Submenu: []core.MenuItem{
				{ID: "help.docs", Label: "Documentation"},
			},
		}).
		Build()

	if len(menu) != 3 {
		t.Fatalf("len(menu) = %d, want 3", len(menu))
	}
	if menu[0].Label != "File" || len(menu[0].Submenu) != 3 {
		t.Fatalf("unexpected File submenu: %+v", menu[0])
	}
	if !menu[0].Submenu[0].IsEnabled() {
		t.Error("expected default IsEnabled() == true")
	}
	if menu[0].Submenu[2].IsEnabled() {
		t.Error("expected explicit disabled item IsEnabled() == false")
	}
	if menu[1].Submenu[3].ID != "edit.prefs" || menu[1].Submenu[3].Accelerator != "Cmd+," {
		t.Fatalf("unexpected Preferences item: %+v", menu[1].Submenu[3])
	}

	raw, err := json.Marshal(menu)
	if err != nil {
		t.Fatalf("json.Marshal(menu) error: %v", err)
	}
	var decoded []core.MenuItem
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(menu) error: %v", err)
	}
	if len(decoded) != 3 || decoded[0].Submenu[0].ID != "file.new" || decoded[0].Submenu[2].IsEnabled() {
		t.Fatalf("unexpected decoded menu: %+v", decoded)
	}

	def := core.DefaultMenu("AcmeApp")
	var labels []string
	for _, m := range def {
		labels = append(labels, m.Label)
	}
	if strings.Join(labels, " ") != "AcmeApp File Edit View Window Help" || def[5].Submenu == nil {
		t.Fatalf("unexpected DefaultMenu(AcmeApp): %+v", def)
	}
	defEmpty := core.DefaultMenu("")
	if len(defEmpty) != 6 || defEmpty[0].Label != "Gouri" {
		t.Fatalf("unexpected DefaultMenu(\"\"): %+v", defEmpty)
	}
}

func TestWindowOptionsAndMenuItemCheckedHelpers(t *testing.T) {
	f := false
	tr := true
	wo := core.WindowOptions{
		Label:       "main",
		Decorations: &f,
		AlwaysOnTop: true,
		SkipTaskbar: true,
		Shadow:      &f,
		Maximizable: &f,
		Minimizable: &f,
		Center:      true,
		Theme:       "dark",
		TrafficLightPosition: &core.Position{
			X: 12,
			Y: 16,
		},
		Vibrancy:   "sidebar",
		DisableIPC: true,
	}
	if wo.HasDecorations() || wo.HasShadow() || wo.IsMaximizable() || wo.IsMinimizable() {
		t.Fatalf("expected false accessors on explicit false pointers, got %+v", wo)
	}
	var defWo core.WindowOptions
	if !defWo.HasDecorations() || !defWo.HasShadow() || !defWo.IsMaximizable() || !defWo.IsMinimizable() {
		t.Fatalf("expected nil pointer accessors to default true, got %+v", defWo)
	}
	checkedItem := core.MenuItem{ID: "view.sidebar", Label: "Sidebar", Checked: &tr}
	var uncheckedItem core.MenuItem
	if !checkedItem.IsChecked() || uncheckedItem.IsChecked() {
		t.Fatalf("MenuItem.IsChecked mismatch: checked=%v unchecked=%v", checkedItem.IsChecked(), uncheckedItem.IsChecked())
	}
}

func TestWindowOptionsDragDropEnabledDefaultsTrue(t *testing.T) {
	var def core.WindowOptions
	if !def.IsDragDropEnabled() {
		t.Fatal("dragDropEnabled must default to true (Tauri default)")
	}
	var parsed core.WindowOptions
	if err := json.Unmarshal([]byte(`{"label":"main","dragDropEnabled":false}`), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.IsDragDropEnabled() {
		t.Fatal(`"dragDropEnabled": false was not honoured`)
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"dragDropEnabled":false`) {
		t.Fatalf("marshalled options %s lack dragDropEnabled", out)
	}
}

func TestWindowLogicalSizeAndIntegerEdits(t *testing.T) {
	var w core.WindowOptions
	if err := json.Unmarshal([]byte(`{"width":665.75,"height":493.3,"minWidth":440.75,"minHeight":0,"userAgent":""}`), &w); err != nil {
		t.Fatal(err)
	}
	if w.Width != 666 || w.Height != 493 || w.MinWidth != 441 || w.MinHeight != 0 {
		t.Fatalf("unexpected integer size %+v", w)
	}
	size := w.LogicalSize()
	if *size.Width != 665.75 || *size.Height != 493.3 || *size.MinWidth != 440.75 || *size.MinHeight != 0 {
		t.Fatalf("lost logical dimensions %+v", size)
	}
	w.Width, w.MinWidth = 900, 0
	data, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result["width"] != 900.0 || result["height"] != 493.3 || result["minWidth"] != nil || result["minHeight"] != 0.0 || result["userAgent"] != "" {
		t.Fatalf("unexpected JSON after Go edits %s", data)
	}
	if err := json.Unmarshal([]byte(`{"height":512.75}`), &w); err != nil {
		t.Fatal(err)
	}
	if w.Width != 900 || *w.LogicalSize().Height != 512.75 || *size.Height != 493.3 {
		t.Fatalf("partial update changed an unrelated size %+v", w)
	}
}

func TestWindowLogicalSizeNativeDefaults(t *testing.T) {
	parse := func(fields string) (core.Config, error) {
		return core.ParseConfig([]byte(`{"productName":"Viewer","identifier":"org.example.viewer","app":{"windows":[{` + fields + `}]}}`))
	}
	cfg, err := parse(`"width":0,"height":0,"minWidth":0,"minHeight":0`)
	if err != nil {
		t.Fatal(err)
	}
	w := cfg.App.Windows[0]
	if w.Width != core.DefaultWindowWidth || w.Height != core.DefaultWindowHeight || w.ExactSize != (core.WindowDimensions{}) {
		t.Fatalf("changed native defaults %+v", w)
	}
	for _, key := range []string{"width", "height", "minWidth", "minHeight"} {
		if _, err := parse(`"` + key + `":-0.25`); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("negative %s: %v", key, err)
		}
	}
}
