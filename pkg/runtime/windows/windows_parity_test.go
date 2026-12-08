//go:build windows

package windows_test

import (
	"reflect"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

func TestWindowsLifecycleOptionsAndDispatch(t *testing.T) {
	guitest.Require(t)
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

func TestWindowsWebViewSecurityOptionsAndCOMLayout(t *testing.T) {
	guitest.Require(t)
	policy := &ipc.IPCPolicy{
		Rules: []ipc.CapabilityRule{
			{
				Windows:         []string{"main"},
				AllowedOrigins:  []string{"gouri://*"},
				AllowedCommands: []string{"ping"},
			},
		},
	}

	app, err := winrt.NewApp(
		winrt.WithUserAgent("GouriTest/0.4"),
		winrt.WithOnNavigation(func(req core.NavigationRequest) bool { return true }),
		winrt.WithOnPageLoad(func(ev core.PageLoadEvent) {}),
		winrt.WithOnDownload(func(ev core.DownloadEvent) core.DownloadDecision { return core.DownloadDecision{} }),
		winrt.WithIPCPolicy(policy),
	)
	if err != nil {
		t.Fatalf("NewApp with v0.4 options failed: %v", err)
	}
	app.SetIPCPolicy(policy)

	ptrSize := unsafe.Sizeof(uintptr(0))
	if got := unsafe.Offsetof(winrt.ICoreWebView2Settings2Vtbl{}.PutUserAgent); got != 22*ptrSize {
		t.Fatalf("PutUserAgent offset = %d, want %d", got, 22*ptrSize)
	}
	if got := unsafe.Offsetof(winrt.ICoreWebView2_4Vtbl{}.AddDownloadStarting); got != 75*ptrSize {
		t.Fatalf("AddDownloadStarting offset = %d, want %d", got, 75*ptrSize)
	}
	if got := unsafe.Offsetof(winrt.ICoreWebView2NavigationStartingEventArgsVtbl{}.PutCancel); got != 8*ptrSize {
		t.Fatalf("NavigationStarting.PutCancel offset = %d, want %d", got, 8*ptrSize)
	}
	if got := unsafe.Offsetof(winrt.ICoreWebView2DownloadStartingEventArgsVtbl{}.PutResultFilePath); got != 7*ptrSize {
		t.Fatalf("DownloadStarting.PutResultFilePath offset = %d, want %d", got, 7*ptrSize)
	}
	if got := unsafe.Offsetof(winrt.ICoreWebView2DownloadOperationVtbl{}.GetState); got != 16*ptrSize {
		t.Fatalf("DownloadOperation.GetState offset = %d, want %d", got, 16*ptrSize)
	}
	if winrt.IIDCoreWebView2_4.String() != "{20D02D59-6DF2-42DC-BD06-F98A694B1302}" {
		t.Fatalf("unexpected IIDCoreWebView2_4: %s", winrt.IIDCoreWebView2_4.String())
	}
	if winrt.IIDCoreWebView2Settings2.String() != "{EE9A0F68-F46C-4E32-AC23-EF8CAC224D2A}" {
		t.Fatalf("unexpected IIDCoreWebView2Settings2: %s", winrt.IIDCoreWebView2Settings2.String())
	}
}
