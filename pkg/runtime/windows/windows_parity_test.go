//go:build windows

package windows_test

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

func TestWindowsLifecycleOptionsAndDispatch(t *testing.T) {
	var openedURLs []string
	var reopenArg *bool
	closeCalled := false
	exitAllowed := false

	app, err := winrt.NewApp(
		winrt.WithOnWindowCloseRequested(func(label string) bool {
			closeCalled = true
			return label != "keep-open"
		}),
		winrt.WithOnExitRequested(func() bool {
			return exitAllowed
		}),
		winrt.WithOnOpenURLs(func(urls []string) {
			openedURLs = append([]string(nil), urls...)
		}),
		winrt.WithOnReopen(func(hasVisible bool) bool {
			reopenArg = &hasVisible
			return true
		}),
	)
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}

	if got := app.RequestExit(); got {
		t.Fatalf("RequestExit() = true, want false when OnExitRequested returns false")
	}

	app.DispatchOpenURLs([]string{"myapp://open/1", "myapp://open/2"})
	wantURLs := []string{"myapp://open/1", "myapp://open/2"}
	if !reflect.DeepEqual(openedURLs, wantURLs) {
		t.Fatalf("openedURLs = %v, want %v", openedURLs, wantURLs)
	}

	if !app.HandleReopen(false) {
		t.Fatalf("HandleReopen(false) = false, want true")
	}
	if reopenArg == nil || *reopenArg != false {
		t.Fatalf("reopenArg = %v, want false", reopenArg)
	}

	// Verify multi-window lookup helpers on empty app.
	if wins := app.Windows(); len(wins) != 0 {
		t.Fatalf("Windows() len = %d, want 0", len(wins))
	}
	if _, ok := app.GetWindow("main"); ok {
		t.Fatalf("GetWindow(main) = true on empty app")
	}
	// Ensure NewWindow method signature matches core.WindowOptions -> (core.Window, error).
	var _ func(core.WindowOptions) (core.Window, error) = app.NewWindow

	// Extended window methods return clean errors for missing windows.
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
	} {
		if err := tc.fn(); err == nil {
			t.Errorf("%s(missing) = nil, want error", tc.name)
		}
	}

	_ = closeCalled
	exitAllowed = true
	if got := app.RequestExit(); !got {
		t.Fatalf("RequestExit() = false, want true when OnExitRequested returns true")
	}
}
