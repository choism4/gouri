//go:build linux

package linux_test

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	linuxrt "github.com/choism4/gouri/pkg/runtime/linux"
)

func TestLinuxCompileTimeInterfaces(t *testing.T) {
	var _ core.App = (*linuxrt.App)(nil)
	var _ core.Window = (*linuxrt.Window)(nil)
	var _ plugin.WindowController = (*linuxrt.App)(nil)
	var _ plugin.WindowDragController = (*linuxrt.App)(nil)
	var _ plugin.WindowListController = (*linuxrt.App)(nil)
	var _ plugin.WindowCreateController = (*linuxrt.App)(nil)
	var _ plugin.WindowFocusController = (*linuxrt.App)(nil)
	var _ plugin.WindowVisibilityController = (*linuxrt.App)(nil)
	var _ plugin.WindowEventController = (*linuxrt.App)(nil)
	var _ plugin.WindowGeometryController = (*linuxrt.App)(nil)
	var _ plugin.WindowStateController = (*linuxrt.App)(nil)
	var _ plugin.WindowMetricsController = (*linuxrt.App)(nil)
	var _ plugin.WindowOuterPositionController = (*linuxrt.App)(nil)
	var _ plugin.WindowThemeController = (*linuxrt.App)(nil)
	var _ plugin.WindowChromeController = (*linuxrt.App)(nil)
	var _ plugin.WindowFlagsController = (*linuxrt.App)(nil)
	var _ plugin.FullWindowController = (*linuxrt.App)(nil)
	var _ func(*linuxrt.App) string = (*linuxrt.App).AppIdentifier
	var _ func(*linuxrt.App, []byte) error = (*linuxrt.App).SetAppIcon
	var _ func(*linuxrt.App, string, []byte, int, int) error = (*linuxrt.App).SetWindowIcon
	var _ func(*linuxrt.App, string, []byte) error = (*linuxrt.App).SetWindowIconBytes
	var _ func(*linuxrt.Window, []byte, int, int) error = (*linuxrt.Window).SetIcon
	var _ func(*linuxrt.Window, []byte) error = (*linuxrt.Window).SetIconBytes
	var _ func([]byte) linuxrt.Option = linuxrt.WithIcon
}

func TestLinuxLifecycleOptionsAndHelpers(t *testing.T) {
	// Verify option constructors and method signatures compile cleanly even without GTK loaded.
	var opened []string
	var reopenVal *bool
	opts := []linuxrt.Option{
		linuxrt.WithOnWindowCloseRequested(func(label string) bool { return label != "pinned" }),
		linuxrt.WithOnExitRequested(func() bool { return false }),
		linuxrt.WithOnOpenURLs(func(urls []string) { opened = append([]string(nil), urls...) }),
		linuxrt.WithOnReopen(func(hasVisible bool) bool {
			reopenVal = &hasVisible
			return true
		}),
	}
	if len(opts) != 4 {
		t.Fatalf("expected 4 lifecycle options, got %d", len(opts))
	}

	var app linuxrt.App
	for _, opt := range opts {
		opt(&app)
	}

	if got := app.RequestExit(); got {
		t.Fatalf("RequestExit() = true, want false when OnExitRequested cancels")
	}

	app.DispatchOpenURLs([]string{"gouri://open/alpha", "gouri://open/beta"})
	want := []string{"gouri://open/alpha", "gouri://open/beta"}
	if !reflect.DeepEqual(opened, want) {
		t.Fatalf("opened = %v, want %v", opened, want)
	}

	if !app.HandleReopen(false) {
		t.Fatalf("HandleReopen(false) = false, want true")
	}
	if reopenVal == nil || *reopenVal != false {
		t.Fatalf("reopenVal = %v, want false", reopenVal)
	}

	if wins := app.Windows(); len(wins) != 0 {
		t.Fatalf("Windows() len = %d, want 0", len(wins))
	}
	if _, ok := app.GetWindow("main"); ok {
		t.Fatalf("GetWindow(main) = true on empty app")
	}
	var _ func(core.WindowOptions) (core.Window, error) = app.NewWindow

	for _, tc := range []struct {
		name string
		fn   func() error
	}{
		{"MinimizeWindow", func() error { return app.MinimizeWindow("missing") }},
		{"UnminimizeWindow", func() error { return app.UnminimizeWindow("missing") }},
		{"MaximizeWindow", func() error { return app.MaximizeWindow("missing") }},
		{"UnmaximizeWindow", func() error { return app.UnmaximizeWindow("missing") }},
		{"SetWindowFullscreen", func() error { return app.SetWindowFullscreen("missing", true) }},
		{"CenterWindow", func() error { return app.CenterWindow("missing") }},
		{"SetWindowResizable", func() error { return app.SetWindowResizable("missing", false) }},
		{"SetWindowMinSize", func() error { return app.SetWindowMinSize("missing", 320, 240) }},
		{"SetWindowTheme", func() error { return app.SetWindowTheme("missing", "dark") }},
		{"SetWindowAlwaysOnTop", func() error { return app.SetWindowAlwaysOnTop("missing", true) }},
		{"SetWindowDecorations", func() error { return app.SetWindowDecorations("missing", false) }},
		{"SetWindowIcon", func() error { return app.SetWindowIcon("missing", make([]byte, 4), 1, 1) }},
		{"SetWindowIconBytes", func() error { return app.SetWindowIconBytes("missing", nil) }},
	} {
		if err := tc.fn(); err == nil {
			t.Errorf("%s(missing) = nil, want error", tc.name)
		}
	}
}

func TestLinuxWebViewSecurityOptions(t *testing.T) {
	policy := &ipc.IPCPolicy{
		Rules: []ipc.CapabilityRule{
			{
				Windows:         []string{"main"},
				AllowedOrigins:  []string{"gouri://*"},
				AllowedCommands: []string{"ping"},
			},
		},
	}

	opts := []linuxrt.Option{
		linuxrt.WithUserAgent("GouriTest/0.4"),
		linuxrt.WithOnNavigation(func(req core.NavigationRequest) bool { return true }),
		linuxrt.WithOnPageLoad(func(ev core.PageLoadEvent) {}),
		linuxrt.WithOnDownload(func(ev core.DownloadEvent) core.DownloadDecision { return core.DownloadDecision{} }),
		linuxrt.WithIPCPolicy(policy),
	}
	var app linuxrt.App
	for _, opt := range opts {
		opt(&app)
	}
	app.SetIPCPolicy(policy)
}
