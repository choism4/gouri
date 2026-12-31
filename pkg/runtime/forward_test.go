//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/tauripluginref"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type fixtureAssetProvider struct{}

func (fixtureAssetProvider) ServeAsset(string) ([]byte, string, error) { return nil, "", nil }

type fixtureTask struct {
	desktopapp.SchemeTask
	status int
}

func (*fixtureTask) WindowLabel() string        { return "tools" }
func (*fixtureTask) Method() string             { return "GET" }
func (*fixtureTask) URL() string                { return "asset://localhost/item" }
func (*fixtureTask) Headers() map[string]string { return nil }
func (*fixtureTask) Body() []byte               { return nil }
func (t *fixtureTask) Respond(status int, _ map[string]string, _ []byte) error {
	t.status = status
	return nil
}

func TestPortableOptions(t *testing.T) {
	if collectOptions().Scheme != "gouri" {
		t.Error("default scheme")
	}
	var calls []string
	handler := func(ctx context.Context, _ string, _ string, _ map[string]string, _ []byte) (int, map[string]string, []byte) {
		calls = append(calls, ipc.WindowLabelFromContext(ctx))
		return 201, nil, nil
	}
	o := collectOptions(nil,
		WithInitScript("first"), WithInitScript("second"), WithSmokeTest(0),
		WithOnReopen(func(bool) bool { return true }), WithUserAgent("fixture"),
		WithOnWindowCloseRequested(func(string) bool { calls = append(calls, "close"); return false }),
		WithOnWindowDestroyed(func(string) { calls = append(calls, "destroyed") }),
		WithWindowLifecycleHooks(core.WindowLifecycleHooks{OnResized: func(string, int, int) { calls = append(calls, "resize") }}),
	)
	if !o.SmokeTest || o.SmokeTimeout != 10*time.Second {
		t.Error("smoke timeout")
	}
	if !reflect.DeepEqual(o.InitScripts, []string{"first", "second"}) {
		t.Error("script order")
	}
	if o.OnWindowCloseRequested == nil || o.OnWindowDestroyed == nil || o.OnWindowResized == nil || o.OnReopen == nil {
		t.Error("merged hooks")
	} else {
		if o.OnWindowCloseRequested("tools") {
			t.Error("close hook return value changed")
		}
		o.OnWindowDestroyed("tools")
		o.OnWindowResized("tools", 1, 2)
		if !reflect.DeepEqual(calls, []string{"close", "destroyed", "resize"}) {
			t.Error(calls)
		}
	}
	calls = nil
	protocols := collectOptions(WithProtocolHandler("", handler), WithProtocolHandler(" Asset ", handler))
	if protocols.ProtocolHandler == nil || protocols.ExtraProtocolHandlers["asset"] == nil || protocols.Scheme != "gouri" {
		t.Error("protocol registration")
	}
	task := &fixtureTask{}
	schemeAdapter(handler, false)(task)
	if task.status != 201 || !reflect.DeepEqual(calls, []string{"tools"}) {
		t.Fatal(calls, task.status)
	}
}

func TestAllAppOptionsForwarded(t *testing.T) {
	noopProto := func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte) {
		return 200, nil, nil
	}
	full := AppOptions{
		OnPermissionRequest:          collectOptions(WithOnPermissionRequest(func(*ManagedWebview, PermissionKind) PermissionResponse { return PermissionResponseDeny })).OnPermissionRequest,
		ChannelInterceptor:           collectOptions(WithChannelInterceptor(func(Webview, uint32, int, InvokeResponseBody) bool { return true })).ChannelInterceptor,
		Startup:                      collectOptions(WithInvokeInitializationScript("one")).Startup,
		URISchemes:                   map[string]AsyncURIHandler{"custom-app": func(URISchemeContext, URIRequest, URISchemeResponder) {}},
		RunEvent:                     func(AppHandle, RunEvent) {},
		States:                       collectOptions(WithState("fixture")).States,
		Setup:                        func(core.App) error { return nil },
		SlimSetup:                    func(SlimApp) error { return nil },
		Logger:                       slog.New(slog.NewTextHandler(io.Discard, nil)),
		InitScripts:                  []string{"s1", "s2"},
		Router:                       func(context.Context, []byte) (string, error) { return "", nil },
		DirectIPCHandler:             func(context.Context, core.InvokeRequest) core.InvokeResponse { return core.InvokeResponse{} },
		MainThreadCommands:           []string{"now"},
		TauriRequestCommands:         []string{"upload"},
		Scheme:                       "custom",
		AssetProvider:                fixtureAssetProvider{},
		ProtocolHandler:              noopProto,
		ExtraProtocolHandlers:        map[string]ProtocolHandlerFunc{"asset": noopProto},
		SmokeTest:                    true,
		SmokeTimeout:                 5 * time.Second,
		DevMode:                      true,
		AppMenu:                      &AppMenu{ID: "test"},
		MenuItems:                    []core.MenuItem{{ID: "m1", Label: "File"}},
		MenuHandler:                  func(string) {},
		MenuEvents:                   []MenuEventHandler{func(MenuApp, string) {}},
		TrayIconEvents:               []TrayIconEventHandler{func(TrayApp, TrayIconEvent) {}},
		WindowEvents:                 []WindowEventHandler{func(EventWindow, WindowEvent) {}},
		WebviewEvents:                []WebviewEventHandler{func(Webview, WebviewEvent) {}},
		OnWebviewPageLoad:            func(Webview, PageLoadEvent) {},
		OnWebviewProcessTerminate:    collectOptions(WithOnWebviewProcessTerminate(func(Webview) {})).OnWebviewProcessTerminate,
		OnWindowCloseRequested:       func(string) bool { return true },
		OnExitRequested:              func() bool { return true },
		OnOpenURLs:                   func([]string) {},
		OnReopen:                     func(bool) bool { return true },
		UserAgent:                    "ua-fixture",
		OnNavigation:                 func(core.NavigationRequest) bool { return true },
		OnPageLoad:                   func(core.PageLoadEvent) {},
		OnDownload:                   func(core.DownloadEvent) core.DownloadDecision { return core.DownloadDecision{} },
		OnWindowFocusChanged:         func(string, bool) {},
		OnWindowResized:              func(string, int, int) {},
		OnWindowMoved:                func(string, int, int) {},
		OnWindowDestroyed:            func(string) {},
		OnWindowLiveResize:           func(string, bool) {},
		OnWindowDPIChanged:           func(string, float64) {},
		OnWebContentProcessTerminate: func(string) {},
		DirectComposition:            true,
		DataDirectory:                "/data",
		LocalOrigins:                 []string{"http://127.0.0.1:8080"},
		TauriPlugins:                 []tauripluginref.Plugin{{Name: "x"}},
		IPCPolicy:                    &ipc.IPCPolicy{DefaultDeny: true},
		CapabilityRouter:             ipc.NewRouter(),
	}

	// Every field alone makes an option more. internal/desktopapp has the tests of what each does.
	needs := map[string]AppOptions{
		"SmokeTimeout":    {SmokeTest: true},
		"Scheme":          {ProtocolHandler: noopProto},
		"AssetProvider":   {Scheme: "custom"},
		"ProtocolHandler": {Scheme: "custom"},
	}
	fields := reflect.TypeFor[AppOptions]()
	for i := range fields.NumField() {
		name := fields.Field(i).Name
		o := needs[name]
		bare := len(platformOptions(o))
		reflect.ValueOf(&o).Elem().Field(i).Set(reflect.ValueOf(full).Field(i))
		more := len(platformOptions(o)) - bare
		switch {
		case name == "SmokeTimeout" || name == "Scheme": // an argument of another option
		case name == "DirectComposition" && runtime.GOOS != "windows":
			if more != 0 {
				t.Errorf("%s is documented to do nothing on %s", name, runtime.GOOS)
			}
		case more < 1:
			t.Errorf("AppOptions.%s does not reach the application", name)
		}
	}
	if platformOptions(AppOptions{}) != nil {
		t.Error("no option at all makes some")
	}
}

func TestSetupAndSlimSetupLaterWins(t *testing.T) {
	fullFn := func(core.App) error { return nil }
	slimFn := func(SlimApp) error { return nil }

	a := collectOptions(WithSetup(fullFn), WithSlimSetup(slimFn))
	if a.Setup != nil || a.SlimSetup == nil {
		t.Fatalf("WithSetup then WithSlimSetup: Setup=%v SlimSetup=%v", a.Setup != nil, a.SlimSetup != nil)
	}
	b := collectOptions(WithSlimSetup(slimFn), WithSetup(fullFn))
	if b.SlimSetup != nil || b.Setup == nil {
		t.Fatalf("WithSlimSetup then WithSetup: Setup=%v SlimSetup=%v", b.Setup != nil, b.SlimSetup != nil)
	}
	c := collectOptions(WithSlimSetup(slimFn), WithSetup(nil))
	if c.SlimSetup != nil || c.Setup != nil {
		t.Fatalf("WithSlimSetup then WithSetup(nil): Setup=%v SlimSetup=%v", c.Setup != nil, c.SlimSetup != nil)
	}
	d := collectOptions(WithSetup(fullFn), WithSlimSetup(nil))
	if d.SlimSetup != nil || d.Setup != nil {
		t.Fatalf("WithSetup then WithSlimSetup(nil): Setup=%v SlimSetup=%v", d.Setup != nil, d.SlimSetup != nil)
	}
}

func TestAppMenuSelection(t *testing.T) {
	native := WithAppMenu(AppMenu{ID: "bar", Items: []core.MenuItem{{ID: "empty", Submenu: []core.MenuItem{}}}})
	legacy := WithMenu([]core.MenuItem{{ID: "legacy"}})
	a := collectOptions(legacy, native)
	if a.MenuItems != nil || a.AppMenu == nil || a.AppMenu.ID != "bar" || a.AppMenu.Items[0].Submenu == nil {
		t.Fatalf("native menu %#v", a.AppMenu)
	}
	b := collectOptions(native, legacy)
	if b.AppMenu != nil || len(b.MenuItems) != 1 || b.MenuItems[0].ID != "legacy" {
		t.Fatalf("Go menu %#v", b.MenuItems)
	}
	if collectOptions(WithAppMenu(AppMenu{})).AppMenu == nil {
		t.Error("explicit empty menu removed")
	}
}

func TestMenuEventHandlers(t *testing.T) {
	var calls []string
	opts := collectOptions(WithOnMenuEvent(func(_ MenuApp, id string) { calls = append(calls, "first:"+id) }), WithOnMenuEvent(nil), WithOnMenuEvent(func(_ MenuApp, id string) { calls = append(calls, "second:"+id) }))
	for _, fn := range opts.MenuEvents {
		fn(nil, "open")
	}
	if !reflect.DeepEqual(calls, []string{"first:open", "second:open"}) {
		t.Errorf("handlers ran in order %v", calls)
	}
}

type menuTarget struct {
	core.App
	got AppMenu
}

func (a *menuTarget) SetNativeAppMenu(menu AppMenu) error {
	a.got = menu
	return io.ErrClosedPipe
}

func TestSetAppMenu(t *testing.T) {
	if SetAppMenu(nil, AppMenu{}) == nil {
		t.Fatal("no desktop app")
	}
	a := &menuTarget{}
	for _, menu := range []AppMenu{
		{ID: "bar", Items: []core.MenuItem{{ID: "file", Submenu: []core.MenuItem{}}}},
		{Default: true},
		{},
	} {
		if err := SetAppMenu(a, menu); err != io.ErrClosedPipe || !reflect.DeepEqual(a.got, menu) {
			t.Fatalf("got %#v, %v; want %#v and the native error", a.got, err, menu)
		}
	}
}

func TestOnMenuEventBeforeStartup(t *testing.T) {
	if OnMenuEvent(nil, nil) == nil || OnMenuEvent(nil, func(MenuApp, string) {}) == nil {
		t.Fatal("no handler or running desktop application")
	}
}

func TestTrayEventHandlers(t *testing.T) {
	var calls []string
	f := func(_ TrayApp, e TrayIconEvent) { calls = append(calls, e.ID) }
	opts := collectOptions(WithOnTrayIconEvent(f), WithOnTrayIconEvent(nil), WithOnTrayIconEvent(f))
	for _, fn := range opts.TrayIconEvents {
		fn(nil, TrayIconEvent{ID: "icon"})
	}
	if !reflect.DeepEqual(calls, []string{"icon", "icon"}) {
		t.Errorf("tray calls %v", calls)
	}
	if OnTrayIconEvent(nil, nil) == nil || OnTrayIconEvent(nil, f) == nil {
		t.Error("missing handler or application")
	}
}
