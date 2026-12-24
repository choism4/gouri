//go:build !gouri_port && ((darwin && !ios) || windows || linux)

package runtime

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type fixtureAssetProvider struct{}

func (fixtureAssetProvider) ServeAsset(string) ([]byte, string, error) { return nil, "", nil }

type fixtureTask struct {
	fixtureTaskBase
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
	var a fixtureDesktop
	for _, apply := range platformOptions(o) {
		apply(&a)
	}
	v := reflect.ValueOf(&a).Elem()
	if v.FieldByName("userAgent").String() != "fixture" {
		t.Error("user agent")
	}
	if v.FieldByName("onReopen").IsNil() {
		t.Error("reopen callback")
	}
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
		Logger:                       slog.New(slog.NewTextHandler(io.Discard, nil)),
		InitScripts:                  []string{"s1", "s2"},
		Router:                       func(context.Context, []byte) (string, error) { return "", nil },
		DirectIPCHandler:             func(context.Context, core.InvokeRequest) core.InvokeResponse { return core.InvokeResponse{} },
		Scheme:                       "custom",
		AssetProvider:                fixtureAssetProvider{},
		ProtocolHandler:              noopProto,
		ExtraProtocolHandlers:        map[string]ProtocolHandlerFunc{"asset": noopProto},
		SmokeTest:                    true,
		SmokeTimeout:                 5 * time.Second,
		DevMode:                      true,
		MenuItems:                    []core.MenuItem{{ID: "m1", Label: "File"}},
		MenuHandler:                  func(string) {},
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
		OnWindowDestroyed:            func(string) {},
		OnWindowLiveResize:           func(string, bool) {},
		OnWindowDPIChanged:           func(string, float64) {},
		OnWebContentProcessTerminate: func(string) {},
		DirectComposition:            true,
		LocalOrigins:                 []string{"http://127.0.0.1:8080"},
		IPCPolicy:                    &ipc.IPCPolicy{DefaultDeny: true},
	}

	newFixture := func() *fixtureDesktop {
		var d fixtureDesktop
		sf := reflect.ValueOf(&d).Elem().FieldByName("schemeHandlers")
		reflect.NewAt(sf.Type(), sf.Addr().UnsafePointer()).Elem().Set(reflect.MakeMap(sf.Type()))
		return &d
	}
	a := newFixture()
	for _, apply := range platformOptions(full) {
		apply(a)
	}
	v := reflect.ValueOf(a).Elem()
	schemes := v.FieldByName("schemeHandlers")

	// Fields with no desktop counterpart on the current OS, with reason.
	noCounterpart := map[string]string{}
	if runtime.GOOS != "windows" {
		noCounterpart["DirectComposition"] = "Windows-only DirectComposition hosting; no-op on darwin and linux"
	}

	checks := map[string]func() bool{
		"Logger":                       func() bool { return !v.FieldByName("logger").IsNil() },
		"InitScripts":                  func() bool { return v.FieldByName("initScripts").Len() == 2 },
		"Router":                       func() bool { return !v.FieldByName("router").IsNil() },
		"DirectIPCHandler":             func() bool { return !v.FieldByName("directIPC").IsNil() },
		"Scheme":                       func() bool { return schemes.MapIndex(reflect.ValueOf("custom")).IsValid() },
		"AssetProvider":                func() bool { return schemes.MapIndex(reflect.ValueOf("custom")).IsValid() },
		"ProtocolHandler":              func() bool { return schemes.MapIndex(reflect.ValueOf("custom")).IsValid() },
		"ExtraProtocolHandlers":        func() bool { return schemes.MapIndex(reflect.ValueOf("asset")).IsValid() },
		"SmokeTest":                    func() bool { return v.FieldByName("smokeTest").Bool() },
		"SmokeTimeout":                 func() bool { return v.FieldByName("smokeTimeout").Int() == int64(5*time.Second) },
		"DevMode":                      func() bool { return v.FieldByName("devMode").Bool() },
		"MenuItems":                    func() bool { return v.FieldByName("menuItems").Len() == 1 },
		"MenuHandler":                  func() bool { return !v.FieldByName("menuHandler").IsNil() },
		"OnWindowCloseRequested":       func() bool { return !v.FieldByName("onWindowCloseRequested").IsNil() },
		"OnExitRequested":              func() bool { return !v.FieldByName("onExitRequested").IsNil() },
		"OnOpenURLs":                   func() bool { return !v.FieldByName("onOpenURLs").IsNil() },
		"OnReopen":                     func() bool { return !v.FieldByName("onReopen").IsNil() },
		"UserAgent":                    func() bool { return v.FieldByName("userAgent").String() == "ua-fixture" },
		"OnNavigation":                 func() bool { return !v.FieldByName("onNavigation").IsNil() },
		"OnPageLoad":                   func() bool { return !v.FieldByName("onPageLoad").IsNil() },
		"OnDownload":                   func() bool { return !v.FieldByName("onDownload").IsNil() },
		"OnWindowFocusChanged":         func() bool { return !v.FieldByName("onWindowFocusChanged").IsNil() },
		"OnWindowResized":              func() bool { return !v.FieldByName("onWindowResized").IsNil() },
		"OnWindowDestroyed":            func() bool { return !v.FieldByName("onWindowDestroyed").IsNil() },
		"OnWindowLiveResize":           func() bool { return !v.FieldByName("onWindowLiveResize").IsNil() },
		"OnWindowDPIChanged":           func() bool { return !v.FieldByName("onWindowDPIChanged").IsNil() },
		"OnWebContentProcessTerminate": func() bool { return !v.FieldByName("onWebContentProcessTerminate").IsNil() },
		"DirectComposition":            func() bool { return v.FieldByName("useDirectComposition").Bool() },
		"LocalOrigins":                 func() bool { return v.FieldByName("localOrigins").Len() == 1 },
		"IPCPolicy":                    func() bool { return !v.FieldByName("ipcPolicy").IsNil() },
	}

	optType := reflect.TypeOf(AppOptions{})
	for i := 0; i < optType.NumField(); i++ {
		name := optType.Field(i).Name
		if reason, ok := noCounterpart[name]; ok {
			t.Logf("skipping %s: %s", name, reason)
			continue
		}
		check, ok := checks[name]
		if !ok {
			t.Errorf("AppOptions.%s has no forwarding assertion and no no-counterpart reason", name)
			continue
		}
		if !check() {
			t.Errorf("AppOptions.%s was not forwarded to desktop App", name)
		}
	}
	// Verify AssetProvider and ProtocolHandler independently register Scheme.
	a2 := newFixture()
	for _, apply := range platformOptions(AppOptions{Scheme: "onlyasset", AssetProvider: fixtureAssetProvider{}}) {
		apply(a2)
	}
	if !reflect.ValueOf(a2).Elem().FieldByName("schemeHandlers").MapIndex(reflect.ValueOf("onlyasset")).IsValid() {
		t.Error("AppOptions.AssetProvider alone was not forwarded")
	}
	a3 := newFixture()
	for _, apply := range platformOptions(AppOptions{Scheme: "onlyproto", ProtocolHandler: noopProto}) {
		apply(a3)
	}
	if !reflect.ValueOf(a3).Elem().FieldByName("schemeHandlers").MapIndex(reflect.ValueOf("onlyproto")).IsValid() {
		t.Error("AppOptions.ProtocolHandler alone was not forwarded")
	}
}
