//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

func TestWebviewNativePolicies(t *testing.T) {
	guitest.Headless(t, "test webview decisions on an in-memory window")
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	pair, err := tauri.NewWebviewWindowBuilder(app.Handle(), "destination", tauriutils.DefaultWebviewUrl()).Build()
	if err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse("tauri://localhost/document?item=1")
	if err != nil {
		t.Fatal(err)
	}
	features := rt.NewWindowFeatures{}
	window := &ManagedWebviewWindow{pair}
	fn := NewWindowPolicy(func(u NavigationURL, _ rt.NewWindowFeatures) NewWindowResponse {
		if u.Path() != "/document" {
			t.Errorf("url %s", u)
		}
		return NewWindowCreate{Window: window}
	})
	if got, ok := fn(target, features).(tauri.NewWindowCreate); !ok || got.Window != pair {
		t.Fatalf("wrong destination %+v", got)
	}
	for _, resp := range []NewWindowResponse{NewWindowDeny{}, NewWindowCreate{}, nil} {
		f := NewWindowPolicy(func(NavigationURL, rt.NewWindowFeatures) NewWindowResponse { return resp })
		if _, ok := f(target, features).(tauri.NewWindowDeny); !ok {
			t.Errorf("accepted %+v", resp)
		}
	}
	dest := "suggested"
	download := DownloadPolicy(func(view *ManagedWebview, e rt.DownloadEvent) bool {
		if view.Label() != "destination" {
			t.Error(view.Label())
		}
		d := e.(rt.DownloadEventRequested)
		*d.Destination = "changed"
		return true
	})
	if !download(pair.Webview, rt.DownloadEventRequested{URL: target, Destination: &dest}) || dest != "changed" {
		t.Fatal("lost download decision")
	}
	for _, decision := range []rt.PermissionResponse{rt.PermissionResponseDeny, rt.PermissionResponseAllow, rt.PermissionResponseDefault} {
		f := PermissionPolicy(func(v *ManagedWebview, kind rt.PermissionKind) rt.PermissionResponse {
			if kind != rt.PermissionKindNotifications || v.Webview != pair.Webview {
				t.Errorf("unexpected view or permission %v", kind)
			}
			return decision
		})
		if got := f(pair.Webview, rt.PermissionKindNotifications); got != decision {
			t.Errorf("permission %s, want %s", got, decision)
		}
	}
	f := PermissionPolicy(func(*ManagedWebview, rt.PermissionKind) rt.PermissionResponse { panic("handler failed") })
	if f(pair.Webview, rt.PermissionKindCamera) != rt.PermissionResponseDeny {
		t.Error("failed policy granted permission")
	}
}

func TestAppPermissionRequestFallback(t *testing.T) {
	guitest.Headless(t, "dispatch simulated permission requests to registered webviews")
	var trace []string
	a := &App{opts: Options{Hooks: NewHooks(Callbacks{
		OnPermissionRequest: func(v *ManagedWebview, kind rt.PermissionKind) rt.PermissionResponse {
			trace = append(trace, "app "+v.Label())
			switch kind {
			case rt.PermissionKindNotifications:
				return rt.PermissionResponseDeny
			case rt.PermissionKindCamera:
				return rt.PermissionResponseDefault
			case rt.PermissionKindMicrophone:
				panic("app error")
			default:
				return rt.PermissionResponse(255)
			}
		},
	})}}
	b, err := a.connectWebviewEvents(tauri.AdapterBuilderForTest(&runtimetest.Fake{}))
	if err != nil {
		t.Fatal(err)
	}
	views := map[string]*rt.PendingWebview{}
	b, err = b.PrepareWebviews(func(p *rt.PendingWebview, _ func() *tauri.Webview) { views[p.Label] = p })
	if err != nil {
		t.Fatal(err)
	}
	app, err := b.Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	win, err := tauri.NewWebviewWindowBuilder(app.Handle(), "main", tauriutils.DefaultWebviewUrl()).Build()
	if err != nil {
		t.Fatal(err)
	}
	child := tauri.NewWebviewBuilder("pane", tauriutils.DefaultWebviewUrl()).OnPermissionRequest(PermissionPolicy(func(v *ManagedWebview, k rt.PermissionKind) rt.PermissionResponse {
		trace = append(trace, "local "+v.Label())
		if k == rt.PermissionKindCamera {
			return rt.PermissionResponseDeny
		}
		if k == rt.PermissionKindGeolocation {
			return rt.PermissionResponseAllow
		}
		return rt.PermissionResponseDefault
	}))
	if _, err := win.Window.AddChild(child, dpi.LogicalPosition{}, dpi.LogicalSize{Width: 100, Height: 100}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		view  string
		kind  rt.PermissionKind
		want  rt.PermissionResponse
		order string
	}{
		{"main", rt.PermissionKindNotifications, rt.PermissionResponseDeny, "app main"},
		{"main", rt.PermissionKindCamera, rt.PermissionResponseDefault, "app main"},
		{"pane", rt.PermissionKindNotifications, rt.PermissionResponseDeny, "local pane,app pane"},
		{"pane", rt.PermissionKindCamera, rt.PermissionResponseDeny, "local pane"},
		{"pane", rt.PermissionKindGeolocation, rt.PermissionResponseAllow, "local pane"},
		{"pane", rt.PermissionKindMicrophone, rt.PermissionResponseDeny, "local pane,app pane"},
		{"pane", rt.PermissionKindOther, rt.PermissionResponseDeny, "local pane,app pane"},
	} {
		trace = nil
		p := views[tc.view]
		if p == nil || p.PermissionRequestHandler == nil {
			t.Fatal("missing callback", tc.view)
		}
		got := p.PermissionRequestHandler(tc.kind)
		if got != tc.want || strings.Join(trace, ",") != tc.order {
			t.Errorf("%s kind %v: got %v via %v", tc.view, tc.kind, got, trace)
		}
	}
}

type recordedOpener struct {
	clones, releases int
	expired          bool
}

func (o *recordedOpener) CloneNativeRef() rt.NativeRef {
	if o.expired {
		return rt.NativeRef{}
	}
	o.clones++
	return rt.NewNativeRef(o, nil, func() { o.releases++ })
}

func TestWindowOpenerLifetime(t *testing.T) {
	guitest.Headless(t, "in-memory builders and reference counters")
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	cfg := &tauriutils.WindowConfig{Label: "child", URL: tauriutils.DefaultWebviewUrl()}
	o := new(recordedOpener)
	f := rt.NewWindowOpener{WebView: o, Environment: o, TargetConfiguration: o}
	builder := NewWebviewWindowBuilder(nil, "child", "index.html").WithOpener(f).WithOpener(f)
	if o.clones != 0 {
		t.Fatal("cloned before build")
	}
	child, err := builder.start(app.Handle(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if o.clones != 2 || o.releases != 1 {
		t.Fatalf("replaced reference: %+v", o)
	}
	child.Close()
	child.Close()
	if o.releases != 2 {
		t.Fatal(o.releases)
	}
	view, err := ApplyOpener(tauri.NewWebviewBuilder("page", cfg.URL), f)
	if err != nil {
		t.Fatal(err)
	}
	view.Close()
	if o.clones != 3 || o.releases != 3 {
		t.Fatalf("child view: %+v", o)
	}
	o.expired = true
	if window, err := builder.start(app.Handle(), cfg); err == nil || window != nil {
		t.Fatal("created window from expired opener", err)
	}
}
