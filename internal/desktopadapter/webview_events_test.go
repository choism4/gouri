//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"runtime"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
)

type pageTestRuntime struct {
	*runtimetest.Fake
	loop *runtimetest.FakeRuntime
}

func (f *pageTestRuntime) New(args rt.RuntimeInitArgs) (rt.Runtime, error) {
	loop, err := f.Fake.New(args)
	if err == nil {
		f.loop = loop.(*runtimetest.FakeRuntime)
	}
	return loop, err
}

func TestNativePageNotifications(t *testing.T) {
	guitest.Headless(t, "webviews and navigation use runtimetest.Fake")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fake := &pageTestRuntime{Fake: &runtimetest.Fake{}}
	var got []string
	views := map[string]*rt.PendingWebview{}
	a := &App{opts: Options{Hooks: NewHooks(Callbacks{
		WebviewEvents: []func(*tauri.Webview, tauri.WebviewEvent){
			func(v *tauri.Webview, e tauri.WebviewEvent) {
				if _, ok := e.(rt.WebviewEventDragDrop); !ok {
					t.Errorf("unexpected event %T", e)
				}
				got = append(got, "first "+v.Label())
			},
			func(v *tauri.Webview, _ tauri.WebviewEvent) { got = append(got, "second "+v.Label()) },
		},
		OnWebviewPageLoad: func(w *tauri.Webview, e core.PageLoadEvent) {
			got = append(got, "app "+w.Label()+" "+e.WindowLabel+" "+string(e.Event)+" "+e.URL)
		},
	})}}
	b, err := a.connectWebviewEvents(tauri.AdapterBuilderForTest(fake))
	if err != nil {
		t.Fatal(err)
	}
	b, err = b.Plugin(&tauri.Plugin{Name: "example", OnPageLoad: func(w *tauri.Webview, _ tauri.PageLoadPayload) { got = append(got, "plugin "+w.Label()) }})
	if err != nil {
		t.Fatal(err)
	}
	b, err = b.PrepareWebviews(func(p *rt.PendingWebview, _ func() *tauri.Webview) { views[p.Label] = p })
	if err != nil {
		t.Fatal(err)
	}
	app, err := b.Build(&tauri.Context{})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	builder := NewWebviewWindowBuilder(nil, "main", "index.html").
		OnNavigation(func(u NavigationURL) bool { return u.Path() != "/deny" && u.HasHost() && u.HostStr() == "localhost" }).
		OnPageLoad(func(*ManagedWebviewWindow, core.PageLoadEvent) { t.Error("replaced callback") }).
		OnPageLoad(func(w *ManagedWebviewWindow, e core.PageLoadEvent) {
			got = append(got, "window "+w.Label()+" "+string(e.Event))
		}).
		OnDocumentTitleChanged(func(w *ManagedWebviewWindow, title string) { got = append(got, "title "+w.Label()+" "+title) })
	win, err := builder.start(app.Handle(), &tauriutils.WindowConfig{Label: "main", URL: tauriutils.DefaultWebviewUrl()})
	if err != nil {
		t.Fatal(err)
	}
	pair, err := win.Build()
	if err != nil {
		t.Fatal(err)
	}
	side, err := pair.Window.AddChild(tauri.NewWebviewBuilder("panel", tauriutils.DefaultWebviewUrl()), dpi.LogicalPosition{}, dpi.LogicalSize{Width: 128, Height: 128})
	if err != nil {
		t.Fatal(err)
	}
	main, child := views["main"], views["panel"]
	from := func(raw string) *url.URL {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	u := from("tauri://localhost/notes")
	if main == nil || child == nil || main.NavigationHandler(from("tauri://localhost/deny")) || !main.NavigationHandler(u) {
		t.Fatal("policy or webview registration")
	}
	main.OnPageLoadHandler(u, rt.PageLoadEventStarted)
	main.DocumentTitleChangedHandler("文書")
	main.OnPageLoadHandler(u, rt.PageLoadEventFinished)
	child.OnPageLoadHandler(u, rt.PageLoadEventFinished)
	want := []string{
		"app main main started tauri://localhost/notes", "plugin main", "window main started",
		"title main 文書",
		"app main main finished tauri://localhost/notes", "plugin main", "window main finished",
		"app panel main finished tauri://localhost/notes", "plugin panel",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("notification order %v", got)
	}
	got = nil
	// Register the posted webview listeners before sending a synchronous event.
	if err := app.RunIteration(nil); err != nil {
		t.Fatal(err)
	}
	target := rt.DetachedWebview{Label: side.Label(), Dispatcher: side.Dispatcher()}
	if err := fake.loop.SendWebviewEvent(target, rt.WebviewEventDragDrop{Event: rt.DragDropEventLeave{}}); err != nil {
		t.Fatal(err)
	}
	if err := app.RunIteration(func(*tauri.AppHandle, tauri.RunEvent) {}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"first panel", "second panel"}) {
		t.Fatalf("child listeners %v", got)
	}
}
