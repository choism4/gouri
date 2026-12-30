//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"errors"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

type builderApp struct {
	core.App
	host *App
}

func (a *builderApp) configuredWindow(index int) (core.WindowOptions, error) {
	return a.host.configuredWindow(index)
}

func (a *builderApp) BuildWindow(o core.WindowOptions, fn WindowBuilder) (core.Window, error) {
	w, err := a.host.BuildWindow(o, fn)
	if err != nil {
		return nil, err
	}
	return w, nil
}

func TestWebviewWindowBuilder(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake only, without a native window system")
	desktopowner.ReleaseForTest(t)
	if _, err := NewWebviewWindowBuilder(nil, "none", "index.html").Build(); !errors.Is(err, desktopowner.ErrUnavailable) {
		t.Fatalf("missing desktop app: %v", err)
	}
	app := &builderApp{}
	fake := &runtimetest.Fake{}
	views := map[string]*tauri.WebviewWindow{}
	disabled := false
	panel := core.WindowOptions{Label: "panel", Title: "Panel", Width: 407, Height: 264, Visible: &disabled, Create: &disabled, URL: "panel.html"}
	cfg := core.Config{ProductName: "Builder", Identifier: "org.example.builder", Version: "1.0.0"}
	cfg.App.TauriWindowDefaults = true
	cfg.App.UseTauriOrigin = true
	fromIndex := panel
	fromIndex.Label = "details"
	fromIndex.Title = "By index"
	cfg.App.Windows = []core.WindowOptions{panel, fromIndex}
	prepared := 0
	factory := Factory{Prepare: func(_ *tauri.AppHandle, b *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error) {
		prepared++
		return b, nil
	}}
	setup := func() error {
		for _, icon := range []WindowIcon{nil, (*image.Image)(nil)} {
			if w, err := NewWebviewWindowBuilder(app, "optional-icon", "index.html").Icon(icon).BuildOptional(); err == nil || w != nil {
				t.Errorf("ignored missing icon: %v %v", w, err)
			}
		}
		newWindow := NewWebviewWindowBuilder(app, "first", "index.html")
		first, err := newWindow.Build()
		if err != nil {
			return err
		}
		if first.ID() != "first" {
			t.Errorf("wrong label %s", first.ID())
		}
		firstView := WebviewWindowFor(first)
		if firstView == nil {
			return errors.New("missing parent handle")
		}
		for _, missing := range []*ManagedWebviewWindow{nil, {}} {
			if got, err := NewWebviewWindowBuilder(app, "orphan", "index.html").Parent(missing).BuildOptional(); err == nil || got != nil {
				t.Errorf("optional missing parent = %v, %v", got, err)
			}
		}
		if got, err := NewWebviewWindowBuilder(app, "invalid", "index.html").ProxyURL("relative").BuildOptional(); err == nil || got != nil {
			t.Errorf("invalid proxy returned %v, %v", got, err)
		}
		if got, err := NewWebviewWindowBuilder(app, "orphan", "index.html").Owner(nil).Parent(firstView).BuildOptional(); err == nil || got != nil {
			t.Errorf("an earlier parent error was lost: %v, %v", got, err)
		}
		var duplicate *tauri.Error
		if _, err := newWindow.Build(); !errors.As(err, &duplicate) || duplicate.Kind != tauri.ErrKindWebviewLabelAlreadyExists || duplicate.Arg0 != "first" {
			t.Errorf("duplicate label failed with %v", err)
		}
		if _, err := app.BuildWindow(core.WindowOptions{Label: "first"}, nil); err == nil || err.Error() != `window "first" already exists` {
			t.Errorf("CreateWindow changed its error to %v", err)
		}
		for _, index := range []int{-1, 2} {
			if got, err := WebviewWindowBuilderFromConfigIndex(app, index).BuildOptional(); err == nil || got != nil {
				t.Errorf("bad app.windows[%d] = %v, %v", index, got, err)
			}
		}
		details, err := WebviewWindowBuilderFromConfigIndex(app, 1).BuildManaged()
		if err != nil {
			return err
		}
		if details.Label() != "details" {
			t.Errorf("wrong configured label %s", details.Label())
		}
		if got, err := newWindow.BuildOptional(); err != nil || got != nil {
			t.Errorf("optional duplicate = %v, %v", got, err)
		}
		noParent := panel
		missing := "missing"
		noParent.Parent = &missing
		if got, err := WebviewWindowBuilderFromConfig(app, noParent).BuildOptional(); err == nil || got != nil {
			t.Errorf("missing parent = %v, %v", got, err)
		}
		child := WebviewWindowBuilderFromConfig(app, panel).Title("old")
		if runtime.GOOS == "darwin" {
			// The fake has no AppKit handle. Obtaining a parent fails
			// before build, even when a build failure would be optional.
			var native *tauri.Error
			got, err := WebviewWindowBuilderFromConfig(app, panel).Parent(firstView).BuildOptional()
			if !errors.As(err, &native) || native.Kind != tauri.ErrKindInvalidWindowHandle || got != nil {
				t.Errorf("parent handle = %v, %v", got, err)
			}
		} else {
			// The fake provides GTKWindow on Linux and a uintptr that
			// HWND accepts on Windows. Both should build the child once.
			child.Parent(firstView)
		}
		if got, err := child.Title("changed").BuildOptional(); err != nil {
			return err
		} else if got == nil || got.ID() != "panel" {
			t.Errorf("parented builder returned %v", got)
		}
		_, err = NewWebviewWindowBuilder(app, "other", "panel.html").Title("Other").InnerSize(320, 200).Visible(false).Resizable(false).Build()
		return err
	}
	host, err := New(func() (Options, error) {
		return Options{
			Runtime: fake, Builder: func(tauriruntime.RuntimeType) *tauri.Builder { return tauri.AdapterBuilderForTest(fake) },
			Thread: func() (uint64, bool) { return 1, true },
			Windows: func(h *tauri.AppHandle, w Window) (*tauri.WebviewWindow, error) {
				v, err := factory.Build(h, w)
				if err == nil {
					views[v.Label()] = v
				}
				return v, err
			},
			Hooks: NewHooks(Callbacks{}), Setup: setup,
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	app.host = host
	if err := host.Configure(cfg); err != nil {
		t.Fatal(err)
	}
	host.SetRunEventObserver(func(e tauri.RunEvent) {
		if _, ready := e.Runtime.(tauriruntime.RunEventReady); !ready {
			return
		}
		defer host.Quit()
		for _, test := range []struct {
			label, title       string
			width, height      uint32
			visible, resizable bool
		}{
			{"first", "default", 800, 600, true, true},
			{"details", "By index", 407, 264, false, false},
			{"panel", "changed", 407, 264, false, false},
			{"other", "Other", 320, 200, false, false},
		} {
			w := views[test.label]
			if _, ok := host.WindowByLabel(test.label); !ok || w == nil {
				t.Errorf("missing window %s", test.label)
				continue
			}
			title, e1 := w.Title()
			size, e2 := w.InnerSize()
			visible, e3 := w.IsVisible()
			resizable, e4 := w.IsResizable()
			if err := errors.Join(e1, e2, e3, e4); err != nil {
				t.Error(err)
			}
			if title != test.title || size.Width != test.width || size.Height != test.height || visible != test.visible || resizable != test.resizable {
				t.Errorf("%s got %q %v visible=%v resizable=%v", test.label, title, size, visible, resizable)
			}
		}
	})
	if err := host.Run(); err != nil {
		t.Fatal(err)
	}
	if prepared != 4 {
		t.Errorf("factory prepared %d windows", prepared)
	}
}

func TestWebviewWindowLookup(t *testing.T) {
	guitest.Headless(t, "in-memory native window and webviews")
	n, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	pair, err := tauri.NewWebviewWindowBuilder(n.Handle(), "editor", tauriutils.DefaultWebviewUrl()).Build()
	if err != nil {
		t.Fatal(err)
	}
	a := &App{native: n, phase: running, opts: Options{Hooks: NewHooks(Callbacks{})}}
	a.adopt(pair.Window)
	w, ok := a.WindowByLabel("editor")
	if !ok {
		t.Fatal("missing window")
	}
	if got := WebviewWindowFor(w); got == nil || got.Window != pair.Window || got.Webview != pair.Webview {
		t.Fatal("wrong webview window")
	}
	child, err := pair.Window.AddChild(tauri.NewWebviewBuilder("side", tauriutils.DefaultWebviewUrl()), dpi.LogicalPosition{}, dpi.LogicalSize{Width: 50, Height: 50})
	if err != nil {
		t.Fatal(err)
	}
	if WebviewWindowFor(w) != nil {
		t.Fatal("lookup presented a multi-view parent as a single webview window")
	}
	if err := child.Close(); err != nil {
		t.Fatal(err)
	}
	if got := WebviewWindowFor(w); got == nil || got.Window != pair.Window {
		t.Fatal("missing window after closing child")
	}
	if err := pair.Webview.Close(); err != nil {
		t.Fatal(err)
	}
	if WebviewWindowFor(w) != nil || WebviewWindowFor(nil) != nil {
		t.Fatal("lookup succeeded without a webview")
	}
}

func TestWebviewWindowParentKeepsIdentity(t *testing.T) {
	guitest.Headless(t, "in-memory windows with matching labels")
	var parent *ManagedWebviewWindow
	for i := 0; i < 2; i++ {
		app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{})
		if err != nil {
			t.Fatal(err)
		}
		defer app.Close()
		pair, err := tauri.NewWebviewWindowBuilder(app.Handle(), "owner", tauriutils.DefaultWebviewUrl()).Build()
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			parent = &ManagedWebviewWindow{pair}
			continue
		}
		builder := NewWebviewWindowBuilder(nil, "child", "index.html").Parent(parent)
		cfg := &tauriutils.WindowConfig{Label: "child", URL: tauriutils.DefaultWebviewUrl()}
		got, err := builder.start(app.Handle(), cfg)
		var native *tauri.Error
		if got != nil {
			got.Close()
		}
		if !errors.As(err, &native) || native.Kind != tauri.ErrKindWindowNotFound || got != nil {
			t.Errorf("accepted another window under the same label: %v, %v", got, err)
		}
	}
}

func TestWindowIconSnapshot(t *testing.T) {
	px := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	snapshot, err := SnapshotWindowIcon(image.New(px, 1, 2))
	if err != nil {
		t.Fatal(err)
	}
	px[1] = 17
	if snapshot.RGBA()[1] != 2 || snapshot.Width() != 1 || snapshot.Height() != 2 {
		t.Fatalf("snapshot: %v", snapshot)
	}
}

func TestMenuItemImages(t *testing.T) {
	guitest.Headless(t, "read application image metadata through a recording runtime")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx := &tauri.Context{HostCreatesWindows: true}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h := app.Handle()
	opt := &core.MenuItemIcon{DefaultWindowIcon: true}
	if _, _, err := menuImages(h, opt, nil); err == nil {
		t.Error("missing mandatory image")
	}
	opt.AllowMissing = true
	if custom, native, err := menuImages(h, opt, nil); err != nil || custom != nil || native != nil {
		t.Fatal(custom, native, err)
	}
	withImage, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{
		HostCreatesWindows: true, DefaultIcon: &tauriruntime.Icon{RGBA: []byte{15, 17, 3, 255}, Width: 1, Height: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer withImage.Close()
	if custom, native, err := menuImages(withImage.Handle(), opt, nil); err != nil || native != nil || custom == nil || custom.Width() != 1 || custom.RGBA()[0] != 15 {
		t.Fatal(custom, native, err)
	}
	if _, native, err := menuImages(h, &core.MenuItemIcon{Native: "Folder"}, nil); err != nil || native == nil || *native != tauri.NativeIconFolder {
		t.Fatal(native, err)
	}
	for _, spec := range []core.MenuItemIcon{{Native: "Unknown"}, {Native: "Add", DefaultWindowIcon: true}} {
		if _, _, err := menuImages(h, &spec, nil); err == nil {
			t.Error("invalid image accepted", spec)
		}
	}
}

func TestMenuItemsSnapshot(t *testing.T) {
	on := true
	src := []core.MenuItem{
		{ID: "file", Submenu: []core.MenuItem{{ID: "active", Checked: &on, Enabled: &on}}},
		{ID: "empty", Submenu: []core.MenuItem{}},
		{ID: "add", Icon: &core.MenuItemIcon{Native: "Add"}, Handler: func(core.ActivatedMenuItem, string) {}},
	}
	copy := CloneMenuItems(src)
	src[0].Submenu[0].ID = "changed"
	src[2].Icon.Native = "Remove"
	src[2].Handler = nil
	if copy[2].Icon.Native != "Add" || copy[2].Handler == nil {
		t.Fatal("menu snapshot lost icon or handler")
	}
	on = false
	leaf := copy[0].Submenu[0]
	if leaf.ID != "active" || !leaf.IsChecked() || !leaf.IsEnabled() || leaf.Submenu != nil || copy[1].Submenu == nil {
		t.Fatal("menu snapshot lost an item, its state or the empty submenu")
	}
}

func TestExplicitWebviewWindowURL(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake only")
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	cfg := &tauriutils.WindowConfig{Label: "preview", URL: tauriutils.DefaultWebviewUrl()}
	for _, target := range []tauriutils.WebviewUrl{
		{Kind: tauriutils.WebviewUrlExternal, Value: "about:blank#preview"},
		{Kind: tauriutils.WebviewUrlCustomProtocol, Value: "https://example.test/doc"},
	} {
		got, err := BuilderURL(target)
		if err != nil || got != target {
			t.Fatalf("URL %#v became %#v, %v", target, got, err)
		}
	}
	for _, target := range []tauriutils.WebviewUrl{
		{Kind: tauriutils.WebviewUrlExternal, Value: "relative"},
		{Kind: tauriutils.WebviewUrlCustomProtocol, Value: "relative"},
		{Kind: -1, Value: "about:blank"},
	} {
		if _, err := NewWebviewWindowBuilderWithURL(nil, cfg.Label, target).start(app.Handle(), cfg); err == nil {
			t.Errorf("accepted %#v", target)
		}
	}
	target := tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlExternal, Value: "about:blank#미리보기"}
	b, err := NewWebviewWindowBuilderWithURL(nil, cfg.Label, target).start(app.Handle(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	v, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := v.Webview.URL(); err != nil || got.AsStr() != "about:blank#%EB%AF%B8%EB%A6%AC%EB%B3%B4%EA%B8%B0" {
		t.Fatal(got, err)
	}
	if cfg.URL != tauriutils.DefaultWebviewUrl() {
		t.Fatal("builder changed the source configuration")
	}
}
