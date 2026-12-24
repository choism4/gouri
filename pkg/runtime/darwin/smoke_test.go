//go:build darwin && !ios

package darwin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopcontract"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestMain(m *testing.M) {
	// Re-executed native regression child (see native_regression_test.go); the
	// parent test calls guitest.Require before starting it.
	if os.Getenv(nativeChildEnv) != "" {
		os.Exit(runNativeChild(os.Getenv(nativeChildEnv)))
	}
	switch os.Getenv("GOURI_DARWIN_SMOKE_CHILD") {
	case "ipc":
		os.Exit(runSmokeIPCChild())
	case "timeout":
		os.Exit(runSmokeTimeoutChild())
	case "scheme":
		os.Exit(runSmokeSchemeChild())
	case "emit_router":
		os.Exit(runSmokeEmitRouterChild())
	case "window_options":
		os.Exit(runSmokeWindowOptionsChild())
	case "main_menu":
		os.Exit(runSmokeMainMenuChild())
	case "custom_menu":
		os.Exit(runSmokeCustomMenuChild())
	case "multi_window":
		os.Exit(runSmokeMultiWindowChild())
	default:
		os.Exit(m.Run())
	}
}

func runSmokeIPCChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	app, err := NewApp(
		WithLogger(logger),
		WithSmokeTest(5*time.Second),
	)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		return 1
	}

	verified := false
	app.Bind("ping", func(_ context.Context, payload json.RawMessage) (any, error) {
		var args struct {
			Msg string `json:"msg"`
		}
		if err := json.Unmarshal(payload, &args); err != nil {
			return nil, err
		}
		return "pong: " + args.Msg, nil
	})
	app.Bind("done", func(_ context.Context, payload json.RawMessage) (any, error) {
		var args struct {
			Received string `json:"received"`
		}
		if err := json.Unmarshal(payload, &args); err != nil {
			logger.Error("done_decode_failed", "error", err.Error())
			app.Quit()
			return nil, err
		}
		if args.Received == "pong: hello" {
			verified = true
			logger.Info("smoke_ipc_verified", "received", args.Received)
		} else {
			logger.Error("smoke_ipc_mismatch", "received", args.Received)
		}
		app.Quit()
		return map[string]any{"status": "ok"}, nil
	})

	win, err := app.CreateWindow(core.WindowOptions{
		Label:     "smoke",
		Title:     "Gouri Smoke IPC",
		Width:     480,
		Height:    320,
		Resizable: true,
	})
	if err != nil {
		logger.Error("create_window_failed", "error", err.Error())
		return 1
	}

	html := invokekey.Script(`<!doctype html>
<html>
<head><meta charset="utf-8"><title>Smoke</title></head>
<body>
<script>
window.__GOURI_INTERNALS__.onResolve = function(resp) {
  if (resp && resp.id === "req_1") {
    window.webkit.messageHandlers.gouri.postMessage(JSON.stringify({
      __GOURI_INVOKE_KEY__: "__GOURI_INVOKE_KEY_VALUE__",
      id: "req_2",
      cmd: "done",
      args: { received: resp.ok ? resp.data : ("ERR:" + resp.error) }
    }));
  }
};
window.webkit.messageHandlers.gouri.postMessage(JSON.stringify({
  __GOURI_INVOKE_KEY__: "__GOURI_INVOKE_KEY_VALUE__",
  id: "req_1",
  cmd: "ping",
  args: { msg: "hello" }
}));
</script>
</body>
</html>`)
	if err := win.(*Window).LoadHTML(html, ""); err != nil {
		logger.Error("load_html_failed", "error", err.Error())
		return 1
	}

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		return 1
	}
	if !verified {
		logger.Error("smoke_ipc_not_verified")
		return 1
	}
	return 0
}

func runSmokeTimeoutChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	app, err := NewApp(
		WithLogger(logger),
		WithSmokeTest(250*time.Millisecond),
	)
	if err != nil {
		return 1
	}
	if _, err := app.CreateWindow(core.WindowOptions{
		Label:  "timeout",
		Title:  "Gouri Smoke Timeout",
		Width:  320,
		Height: 240,
	}); err != nil {
		return 1
	}
	err = app.Run()
	if err == nil {
		return 1
	}
	fmt.Fprintln(os.Stdout, "TIMEOUT_ERR:", err.Error())
	return 0
}

type staticMapAssets map[string]struct {
	mime string
	body []byte
}

func (m staticMapAssets) ServeAsset(p string) ([]byte, string, error) {
	item, ok := m[p]
	if !ok {
		return nil, "", os.ErrNotExist
	}
	return item.body, item.mime, nil
}

type schemeSmokeAPI struct {
	app      *App
	verified *bool
}

func (s *schemeSmokeAPI) Greet(_ context.Context, args struct {
	Who string `json:"who"`
}) string {
	return "hi " + args.Who
}

func (s *schemeSmokeAPI) Finish(_ context.Context, args struct {
	OK bool `json:"ok"`
}) {
	*s.verified = args.OK
	s.app.Quit()
}

func runSmokeSchemeChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	assets := staticMapAssets{
		"index.html": {
			mime: "text/html; charset=utf-8",
			body: []byte(`<!doctype html>
<html><body>
<script>
(async function() {
  try {
    const msg = await window.__GOURI_INTERNALS__.invoke("greet", { who: "Agent3" });
    await window.__GOURI_INTERNALS__.invoke("finish", { ok: msg === "hi Agent3" && window.__GOURI_INIT_OK__ === true });
  } catch (e) {
    await window.__GOURI_INTERNALS__.invoke("finish", { ok: false });
  }
})();
</script>
</body></html>`),
		},
	}

	app, err := NewApp(
		WithLogger(logger),
		WithAssetProvider("gouri", assets),
		WithInitScript("window.__GOURI_INIT_OK__ = true;"),
		WithSmokeTest(5*time.Second),
	)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		return 1
	}

	verified := false
	if err := app.BindStruct(&schemeSmokeAPI{app: app, verified: &verified}); err != nil {
		logger.Error("bind_struct_failed", "error", err.Error())
		return 1
	}

	if _, err := app.CreateWindow(core.WindowOptions{
		Label:  "scheme",
		Title:  "Gouri Scheme Smoke",
		Width:  400,
		Height: 300,
		URL:    "gouri://localhost/index.html",
	}); err != nil {
		logger.Error("create_window_failed", "error", err.Error())
		return 1
	}

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		return 1
	}
	if !verified {
		logger.Error("scheme_smoke_not_verified")
		return 1
	}
	logger.Info("smoke_scheme_verified")
	return 0
}

func TestDarwinWebViewIPCRoundtrip(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}

	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_DARWIN_SMOKE_CHILD=ipc")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("smoke IPC child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), `"smoke_ipc_verified"`) {
		t.Fatalf("expected smoke_ipc_verified in JSON logs, got:\n%s", string(out))
	}
	t.Logf("IPC smoke output:\n%s", strings.TrimSpace(string(out)))
}

func TestDarwinWebViewSchemeAndBindStruct(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}

	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_DARWIN_SMOKE_CHILD=scheme")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("smoke scheme child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), `"smoke_scheme_verified"`) {
		t.Fatalf("expected smoke_scheme_verified in JSON logs, got:\n%s", string(out))
	}
	t.Logf("Scheme smoke output:\n%s", strings.TrimSpace(string(out)))
}

func TestDarwinSmokeTestTimeout(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}

	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_DARWIN_SMOKE_CHILD=timeout")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("smoke timeout child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), `"smoke_test_timeout"`) || !strings.Contains(string(out), "TIMEOUT_ERR:") {
		t.Fatalf("expected smoke_test_timeout log and TIMEOUT_ERR output, got:\n%s", string(out))
	}
}

func runSmokeEmitRouterChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	var app *App
	var win core.Window
	verified := false

	router := func(_ context.Context, raw []byte) (string, error) {
		var req core.InvokeRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			return "", err
		}
		switch req.Cmd {
		case "triggerEmit":
			win.SetTitle("Updated Smoke Title")
			win.SetSize(512, 384)
			if err := app.Emit("boot_event", map[string]string{"ok": "yes"}); err != nil {
				return "", err
			}
			return fmt.Sprintf("window.__GOURI_INTERNALS__.resolve(%s);", `{"id":"`+req.ID+`","ok":true,"data":"emitted"}`), nil
		case "eventReceived":
			var args struct {
				Val string `json:"val"`
			}
			_ = json.Unmarshal(req.Args, &args)
			verified = args.Val == "yes"
			app.Quit()
			return "", nil
		default:
			return "", fmt.Errorf("unexpected cmd %q", req.Cmd)
		}
	}

	var err error
	app, err = NewApp(
		WithLogger(logger),
		WithRouter(router),
		WithSmokeTest(5*time.Second),
	)
	if err != nil {
		return 1
	}

	win, err = app.CreateWindow(core.WindowOptions{
		Label:     "emit",
		Title:     "Initial",
		Width:     400,
		Height:    300,
		Resizable: false,
	})
	if err != nil {
		return 1
	}

	const html = `<!doctype html>
<html><body>
<script>
window.addEventListener("gouri://boot_event", function(e) {
  window.__GOURI_INTERNALS__.invoke("eventReceived", { val: e.detail && e.detail.ok });
});
window.__GOURI_INTERNALS__.invoke("triggerEmit", null);
</script>
</body></html>`
	if err := win.(*Window).LoadHTML(html, ""); err != nil {
		return 1
	}

	if err := app.Run(); err != nil {
		logger.Error("emit_router_run_failed", "error", err.Error())
		return 1
	}
	if !verified {
		logger.Error("emit_router_not_verified")
		return 1
	}
	// Closing an already-closed window (after Run cleanup) must be idempotent,
	// and Eval on a closed window must return ErrWindowClosed.
	if err := win.Close(); err != nil {
		return 1
	}
	if err := win.Eval("1+1"); err != ErrWindowClosed {
		return 1
	}
	logger.Info("smoke_emit_router_verified")
	return 0
}

func TestDarwinWebViewEmitAndRouter(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}

	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_DARWIN_SMOKE_CHILD=emit_router")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("smoke emit_router child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), `"smoke_emit_router_verified"`) {
		t.Fatalf("expected smoke_emit_router_verified in JSON logs, got:\n%s", string(out))
	}
	t.Logf("Emit/Router smoke output:\n%s", strings.TrimSpace(string(out)))
}

func runSmokeWindowOptionsChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	app, err := NewApp(
		WithLogger(logger),
		WithSmokeTest(5*time.Second),
	)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		return 1
	}

	hidden := false
	winCore, err := app.CreateWindow(core.WindowOptions{
		Label:         "hidden-overlay",
		Title:         "Hidden Overlay",
		Width:         640,
		Height:        480,
		MinWidth:      420,
		MinHeight:     310,
		Resizable:     true,
		Visible:       &hidden,
		TitleBarStyle: "Overlay",
		HiddenTitle:   true,
		Transparent:   true,
	})
	if err != nil {
		logger.Error("create_window_failed", "error", err.Error())
		return 1
	}
	win := winCore.(*Window)
	if err := desktopcontract.CheckWindowDefaults(app); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := desktopcontract.CheckLabelReuse(app, false); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := desktopcontract.CheckConfiguredDisableIPC(app, func(w core.Window) bool { return w.(*Window).disableIPC }, false); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := desktopcontract.CheckWindowControls(app, "darwin"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := desktopcontract.CheckChildView(app, "darwin"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	if gotWin, ok := app.WindowByLabel("hidden-overlay"); !ok || gotWin != win {
		logger.Error("window_by_label_failed")
		return 1
	}
	if len(app.Windows()) != 1 {
		logger.Error("windows_len_failed", "len", len(app.Windows()))
		return 1
	}
	if !app.WindowExists("hidden-overlay") || app.WindowExists("missing") {
		logger.Error("window_exists_failed")
		return 1
	}

	// Verify initial hidden state and NSWindow properties directly on main thread.
	nsWin := win.nsWindow
	if nsWin == 0 {
		logger.Error("nswindow_nil")
		return 1
	}
	if objc.SendBool(nsWin, objc.Sel("isVisible")) {
		logger.Error("expected_hidden_window_not_visible")
		return 1
	}
	styleMask := objc.SendUintptr(nsWin, objc.Sel("styleMask"))
	if styleMask&nsWindowStyleMaskFullSizeContentView == 0 {
		logger.Error("missing_full_size_content_view_style_mask", "styleMask", styleMask)
		return 1
	}
	if !objc.SendBool(nsWin, objc.Sel("titlebarAppearsTransparent")) {
		logger.Error("expected_titlebar_appears_transparent")
		return 1
	}
	if objc.SendUintptr(nsWin, objc.Sel("titleVisibility")) != nsWindowTitleHidden {
		logger.Error("expected_title_visibility_hidden")
		return 1
	}
	if objc.SendBool(nsWin, objc.Sel("isOpaque")) {
		logger.Error("expected_non_opaque_transparent_window")
		return 1
	}
	if !objc.RespondsToSelector(nsWin, objc.Sel("setContentMinSize:")) {
		logger.Error("nswindow_missing_setContentMinSize")
		return 1
	}
	if !objc.SendBool(nsWin, objc.Sel("isMovable")) {
		logger.Error("expected_window_movable")
		return 1
	}
	if objc.SendBool(nsWin, objc.Sel("isMovableByWindowBackground")) {
		logger.Error("expected_window_not_movable_by_background")
		return 1
	}
	wkCfg := win.webView.Send(objc.Sel("configuration"))
	if wkCfg == 0 {
		logger.Error("wkwebview_configuration_nil")
		return 1
	}
	if objc.RespondsToSelector(wkCfg, objc.Sel("mediaTypesRequiringUserActionForPlayback")) {
		if mediaTypes := objc.SendUintptr(wkCfg, objc.Sel("mediaTypesRequiringUserActionForPlayback")); mediaTypes != 0 {
			logger.Error("expected_media_types_requiring_user_action_none", "mediaTypes", mediaTypes)
			return 1
		}
	}
	if !win.tryHandleMainThreadWindowIPC([]byte(`{"id":"drag_1","cmd":"plugin:window|start_dragging"}`)) {
		logger.Error("expected_fastpath_start_dragging_handled")
		return 1
	}
	if win.tryHandleMainThreadWindowIPC([]byte(`{"id":"other_1","cmd":"ping"}`)) {
		logger.Error("unexpected_fastpath_non_window_cmd")
		return 1
	}

	// Verify Show/Hide/SetTitle/Close from background goroutine while NSApplication runs.
	checkErrCh := make(chan error, 1)
	go func() {
		defer app.Quit()

		if err := app.ShowWindow("hidden-overlay"); err != nil {
			checkErrCh <- err
			return
		}
		var visibleAfterShow bool
		objc.DispatchMainSync(func() {
			visibleAfterShow = objc.SendBool(nsWin, objc.Sel("isVisible"))
		})
		if !visibleAfterShow {
			checkErrCh <- fmt.Errorf("expected window to be visible after ShowWindow")
			return
		}

		if err := app.HideWindow("hidden-overlay"); err != nil {
			checkErrCh <- err
			return
		}
		var visibleAfterHide bool
		objc.DispatchMainSync(func() {
			visibleAfterHide = objc.SendBool(nsWin, objc.Sel("isVisible"))
		})
		if visibleAfterHide {
			checkErrCh <- fmt.Errorf("expected window to be hidden after HideWindow")
			return
		}

		if err := app.SetWindowTitle("hidden-overlay", "Renamed Overlay"); err != nil {
			checkErrCh <- err
			return
		}
		var gotTitle string
		objc.DispatchMainSync(func() {
			gotTitle = objc.GoString(nsWin.Send(objc.Sel("title")))
		})
		if gotTitle != "Renamed Overlay" {
			checkErrCh <- fmt.Errorf("title = %q, want Renamed Overlay", gotTitle)
			return
		}

		if err := app.StartDragging("hidden-overlay"); err != nil {
			checkErrCh <- err
			return
		}
		if err := app.ToggleMaximize("hidden-overlay"); err != nil {
			checkErrCh <- err
			return
		}

		if err := app.CloseWindow("hidden-overlay"); err != nil {
			checkErrCh <- err
			return
		}
		if app.WindowExists("hidden-overlay") || len(app.Windows()) != 0 {
			checkErrCh <- fmt.Errorf("expected window to be removed after CloseWindow")
			return
		}
		checkErrCh <- nil
	}()

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		return 1
	}
	if err := <-checkErrCh; err != nil {
		logger.Error("window_options_check_failed", "error", err.Error())
		return 1
	}
	logger.Info("smoke_window_options_verified")
	return 0
}

func TestDarwinWindowOptionsVisibilityOverlayMinSize(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}

	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_DARWIN_SMOKE_CHILD=window_options")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("window_options child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), `"smoke_window_options_verified"`) {
		t.Fatalf("expected smoke_window_options_verified in JSON logs, got:\n%s", string(out))
	}
	t.Logf("Window options smoke output:\n%s", strings.TrimSpace(string(out)))
}

func runSmokeCustomMenuChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	disabled := false
	initialMenu := core.NewMenuBuilder().
		Submenu("GouriTest",
			core.MenuItem{Role: "about", Label: "About GouriTest"},
			core.MenuItem{Role: "quit", Label: "Quit GouriTest", Accelerator: "Cmd+Q"},
		).
		Submenu("File",
			core.MenuItem{ID: "file.export", Label: "Export Video", Accelerator: "Shift+Cmd+E"},
			core.MenuItem{ID: "file.disabled", Label: "Disabled Action", Enabled: &disabled},
		).
		Submenu("Edit",
			core.MenuItem{Role: "copy", Label: "Copy", Accelerator: "Cmd+C"},
		).
		Submenu("View",
			core.MenuItem{Role: "toggleFullscreen", Label: "Toggle Full Screen", Accelerator: "Ctrl+Cmd+F"},
		).
		Submenu("Window",
			core.MenuItem{Role: "minimize", Label: "Minimize", Accelerator: "Cmd+M"},
		).
		Submenu("Help",
			core.MenuItem{ID: "help.docs", Label: "Docs"},
		).
		Build()

	handlerCh := make(chan string, 1)
	webEventCh := make(chan string, 1)

	var app *App
	var err error
	app, err = NewApp(
		WithLogger(logger),
		WithMenu(initialMenu),
		WithMenuHandler(func(id string) {
			select {
			case handlerCh <- id:
			default:
			}
		}),
		WithSmokeTest(5*time.Second),
	)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		return 1
	}

	readyCh := make(chan struct{}, 1)
	app.Bind("menuReady", func(_ context.Context, _ json.RawMessage) (any, error) {
		select {
		case readyCh <- struct{}{}:
		default:
		}
		return true, nil
	})
	app.Bind("menuEventSeen", func(_ context.Context, payload json.RawMessage) (any, error) {
		var args struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(payload, &args)
		select {
		case webEventCh <- args.ID:
		default:
		}
		return true, nil
	})

	win, err := app.CreateWindow(core.WindowOptions{
		Label:  "main",
		Title:  "Menu Smoke",
		Width:  400,
		Height: 300,
	})
	if err != nil {
		logger.Error("create_window_failed", "error", err.Error())
		return 1
	}

	const html = `<!doctype html>
<html><body>
<script>
window.addEventListener("gouri://menu-event", function(e) {
  window.__GOURI_INTERNALS__.invoke("menuEventSeen", e.detail);
});
window.__GOURI_INTERNALS__.invoke("menuReady", {});
</script>
</body></html>`
	if err := win.(*Window).LoadHTML(html, ""); err != nil {
		logger.Error("load_html_failed", "error", err.Error())
		return 1
	}

	errCh := make(chan error, 1)
	go func() {
		defer app.Quit()

		select {
		case <-readyCh:
		case <-time.After(3 * time.Second):
			errCh <- fmt.Errorf("timed out waiting for webview ready")
			return
		}

		// Verify NSMenu structure, accelerators, WindowsMenu, HelpMenu, and trigger custom click.
		var inspectErr error
		objc.DispatchMainSync(func() {
			mainMenu := app.nsApp.Send(objc.Sel("mainMenu"))
			if mainMenu == 0 {
				inspectErr = fmt.Errorf("mainMenu is nil")
				return
			}
			if got := objc.SendUintptr(mainMenu, objc.Sel("numberOfItems")); got != 6 {
				inspectErr = fmt.Errorf("mainMenu items = %d, want 6", got)
				return
			}
			if app.nsApp.Send(objc.Sel("windowsMenu")) == 0 {
				inspectErr = fmt.Errorf("NSApp windowsMenu not wired")
				return
			}
			if app.nsApp.Send(objc.Sel("helpMenu")) == 0 {
				inspectErr = fmt.Errorf("NSApp helpMenu not wired")
				return
			}

			fileItem := mainMenu.Send(objc.Sel("itemAtIndex:"), uintptr(1))
			fileSub := fileItem.Send(objc.Sel("submenu"))
			exportItem := fileSub.Send(objc.Sel("itemAtIndex:"), uintptr(0))
			if key := objc.GoString(exportItem.Send(objc.Sel("keyEquivalent"))); key != "e" {
				inspectErr = fmt.Errorf("export keyEquivalent = %q, want e", key)
				return
			}
			wantMask := nsEventModifierFlagCommand | nsEventModifierFlagShift
			if mask := objc.SendUintptr(exportItem, objc.Sel("keyEquivalentModifierMask")); mask != wantMask {
				inspectErr = fmt.Errorf("export modifierMask = %#x, want %#x", mask, wantMask)
				return
			}

			disabledItem := fileSub.Send(objc.Sel("itemAtIndex:"), uintptr(1))
			if objc.SendBool(disabledItem, objc.Sel("isEnabled")) {
				inspectErr = fmt.Errorf("expected disabled menu item to have isEnabled=false")
				return
			}

			// Trigger custom menu click through AppKit NSMenu.
			fileSub.Send(objc.Sel("performActionForItemAtIndex:"), uintptr(0))
		})
		if inspectErr != nil {
			errCh <- inspectErr
			return
		}

		select {
		case gotID := <-handlerCh:
			if gotID != "file.export" {
				errCh <- fmt.Errorf("menuHandler got %q, want file.export", gotID)
				return
			}
		case <-time.After(2 * time.Second):
			errCh <- fmt.Errorf("timed out waiting for menuHandler")
			return
		}

		select {
		case gotWebID := <-webEventCh:
			if gotWebID != "file.export" {
				errCh <- fmt.Errorf("webview menu-event got %q, want file.export", gotWebID)
				return
			}
		case <-time.After(2 * time.Second):
			errCh <- fmt.Errorf("timed out waiting for webview gouri://menu-event")
			return
		}

		// Verify SetMenu after Run() updates mainMenu dynamically.
		updated := core.NewMenuBuilder().
			Submenu("App", core.MenuItem{Role: "quit", Label: "Quit", Accelerator: "Cmd+Q"}).
			Submenu("Tools", core.MenuItem{ID: "tools.run", Label: "Run", Accelerator: "Cmd+R"}).
			Build()
		if err := app.SetMenu(updated); err != nil {
			errCh <- fmt.Errorf("SetMenu after Run failed: %w", err)
			return
		}
		var updatedCount uintptr
		objc.DispatchMainSync(func() {
			updatedCount = objc.SendUintptr(app.nsApp.Send(objc.Sel("mainMenu")), objc.Sel("numberOfItems"))
		})
		if updatedCount != 2 {
			errCh <- fmt.Errorf("updated mainMenu items = %d, want 2", updatedCount)
			return
		}

		errCh <- nil
	}()

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		return 1
	}
	if err := <-errCh; err != nil {
		logger.Error("custom_menu_check_failed", "error", err.Error())
		return 1
	}
	logger.Info("smoke_custom_menu_verified")
	return 0
}

func runSmokeMultiWindowChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	assets := staticMapAssets{
		"index.html": {
			mime: "text/html; charset=utf-8",
			body: []byte(`<!doctype html>
<html><body>
<script>
(function() {
  const label = window.__GOURI_WINDOW_LABEL__;
  window.addEventListener("gouri://targeted", function(e) {
    window.__GOURI_INTERNALS__.invoke("targetedReceived", {
      window: label,
      msg: e.detail && e.detail.msg
    });
  });
  window.__GOURI_INTERNALS__.invoke("windowReady", {
    label: label,
    internalsLabel: window.__GOURI_INTERNALS__.currentWindowLabel(),
    tauriInternalsPresent: "__TAURI_INTERNALS__" in window,
    tauriLabel: window.__TAURI_INTERNALS__ && window.__TAURI_INTERNALS__.metadata && window.__TAURI_INTERNALS__.metadata.currentWindow && window.__TAURI_INTERNALS__.metadata.currentWindow.label,
    search: window.location.search,
    path: window.location.pathname
  });
})();
</script>
</body></html>`),
		},
	}

	hidden := false
	visible := true
	cfg := core.Config{
		ProductName: "MultiWinTest",
		Identifier:  "io.github.choism4.gouri.multiwin",
		Version:     "0.1.0",
		App: core.AppConfig{
			Windows: []core.WindowOptions{
				{
					Label:   "main",
					Title:   "Main Hidden",
					Width:   640,
					Height:  480,
					Visible: &hidden,
					URL:     "/index.html",
				},
				{
					Label:   "hub",
					Title:   "Project Hub",
					Width:   500,
					Height:  400,
					Visible: &visible,
					URL:     "?window=hub",
				},
			},
		},
	}

	app, err := NewApp(
		WithLogger(logger),
		WithAssetProvider("gouri", assets),
		WithSmokeTest(5*time.Second),
	)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		return 1
	}
	if err := app.Configure(cfg); err != nil {
		logger.Error("configure_failed", "error", err.Error())
		return 1
	}

	type readyReport struct {
		Label                 string `json:"label"`
		InternalsLabel        string `json:"internalsLabel"`
		TauriInternalsPresent bool   `json:"tauriInternalsPresent"`
		TauriLabel            string `json:"tauriLabel"`
		CtxLabel              string `json:"-"`
		Search                string `json:"search"`
		Path                  string `json:"path"`
	}
	readyMu := make(chan readyReport, 4)
	targetedCh := make(chan string, 4)

	app.Bind("windowReady", func(ctx context.Context, payload json.RawMessage) (any, error) {
		var r readyReport
		_ = json.Unmarshal(payload, &r)
		r.CtxLabel = ipc.WindowLabelFromContext(ctx)
		readyMu <- r
		return true, nil
	})
	app.Bind("targetedReceived", func(_ context.Context, payload json.RawMessage) (any, error) {
		var r struct {
			Window string `json:"window"`
			Msg    string `json:"msg"`
		}
		_ = json.Unmarshal(payload, &r)
		targetedCh <- r.Window + ":" + r.Msg
		return true, nil
	})

	errCh := make(chan error, 1)
	go func() {
		defer app.Quit()

		seen := make(map[string]readyReport)
		deadline := time.After(4 * time.Second)
		for len(seen) < 2 {
			select {
			case r := <-readyMu:
				seen[r.Label] = r
			case <-deadline:
				errCh <- fmt.Errorf("timed out waiting for both windows ready, got %v", seen)
				return
			}
		}

		if seen["main"].InternalsLabel != "main" || seen["hub"].InternalsLabel != "hub" {
			errCh <- fmt.Errorf("label injection mismatch: %+v", seen)
			return
		}
		if !seen["main"].TauriInternalsPresent || !seen["hub"].TauriInternalsPresent ||
			seen["main"].TauriLabel != "main" || seen["hub"].TauriLabel != "hub" {
			errCh <- fmt.Errorf("__TAURI_INTERNALS__ mismatch: %+v", seen)
			return
		}
		if seen["main"].CtxLabel != "main" || seen["hub"].CtxLabel != "hub" {
			errCh <- fmt.Errorf("WindowLabelFromContext mismatch: %+v", seen)
			return
		}
		if seen["hub"].Search != "?window=hub" {
			errCh <- fmt.Errorf("hub search = %q, want ?window=hub", seen["hub"].Search)
			return
		}

		// Verify container NSView wrapping WKWebView and WindowNSView/WindowIsVisible getters.
		mainViewPtr := app.WindowNSView("main")
		hubViewPtr := app.WindowNSView("hub")
		if mainViewPtr == 0 || hubViewPtr == 0 || mainViewPtr == hubViewPtr {
			errCh <- fmt.Errorf("unexpected WindowNSView handles: main=%#x hub=%#x", mainViewPtr, hubViewPtr)
			return
		}
		if app.WindowNSView("unknown") != 0 || app.WindowIsVisible("unknown") {
			errCh <- fmt.Errorf("expected 0/false for unknown label")
			return
		}
		var containerCheckErr error
		objc.DispatchMainSync(func() {
			mw, _ := app.WindowByLabel("main")
			cv := mw.nsWindow.Send(objc.Sel("contentView"))
			sv := mw.webView.Send(objc.Sel("superview"))
			mask := objc.SendUintptr(cv, objc.Sel("autoresizingMask"))
			if uintptr(cv) != mainViewPtr {
				containerCheckErr = fmt.Errorf("NSWindow.contentView=%#x, want WindowNSView=%#x", uintptr(cv), mainViewPtr)
				return
			}
			if uintptr(sv) != mainViewPtr {
				containerCheckErr = fmt.Errorf("WKWebView.superview=%#x, want container=%#x", uintptr(sv), mainViewPtr)
				return
			}
			if mask != (nsViewWidthSizable | nsViewHeightSizable) {
				containerCheckErr = fmt.Errorf("container autoresizingMask=%#x, want %#x", mask, nsViewWidthSizable|nsViewHeightSizable)
				return
			}
		})
		if containerCheckErr != nil {
			errCh <- containerCheckErr
			return
		}

		// Verify initial visibility: main=false, hub=true.
		if vis, err := app.IsWindowVisible("main"); err != nil || vis || app.WindowIsVisible("main") {
			errCh <- fmt.Errorf("main IsWindowVisible = (%v, %v), want (false, nil)", vis, err)
			return
		}
		if vis, err := app.IsWindowVisible("hub"); err != nil || !vis || !app.WindowIsVisible("hub") {
			errCh <- fmt.Errorf("hub IsWindowVisible = (%v, %v), want (true, nil)", vis, err)
			return
		}

		labels := app.ListWindows()
		if len(labels) != 2 {
			errCh <- fmt.Errorf("ListWindows = %v, want 2 entries", labels)
			return
		}

		// Verify EmitTo sends ONLY to hub and NOT to main.
		if err := app.EmitTo("hub", "targeted", map[string]string{"msg": "only-hub"}); err != nil {
			errCh <- fmt.Errorf("EmitTo(hub) failed: %w", err)
			return
		}
		select {
		case got := <-targetedCh:
			if got != "hub:only-hub" {
				errCh <- fmt.Errorf("targeted event got %q, want hub:only-hub", got)
				return
			}
		case <-time.After(2 * time.Second):
			errCh <- fmt.Errorf("timed out waiting for EmitTo(hub)")
			return
		}
		select {
		case extra := <-targetedCh:
			errCh <- fmt.Errorf("unexpected extra targeted event delivery: %q", extra)
			return
		case <-time.After(150 * time.Millisecond):
		}

		// Verify SetPosition and dynamic CreateWindow after Run().
		mainWin, _ := app.WindowByLabel("main")
		if err := mainWin.SetPosition(120, 140); err != nil {
			errCh <- fmt.Errorf("SetPosition failed: %w", err)
			return
		}
		dynHidden := false
		if _, err := app.CreateWindow(core.WindowOptions{
			Label:   "inspector",
			Title:   "Inspector",
			Width:   320,
			Height:  240,
			Visible: &dynHidden,
		}); err != nil {
			errCh <- fmt.Errorf("dynamic CreateWindow failed: %w", err)
			return
		}
		if !app.WindowExists("inspector") || len(app.ListWindows()) != 3 {
			errCh <- fmt.Errorf("inspector missing from ListWindows: %v", app.ListWindows())
			return
		}
		// The label is the NSWindow identifier, so AppKit-side plugins can find the
		// window by label (menu popups positioned in a given window rely on it).
		var inspectorIdentifier string
		if inspector, ok := app.WindowByLabel("inspector"); ok {
			objc.DispatchMainSync(func() {
				if id := inspector.nsWindow.Send(objc.Sel("identifier")); id != 0 {
					inspectorIdentifier = objc.GoString(id)
				}
			})
		}
		if inspectorIdentifier != "inspector" {
			errCh <- fmt.Errorf("inspector NSWindow identifier = %q, want the label", inspectorIdentifier)
			return
		}

		// Closing non-last windows (hub, inspector) while main stays hidden must NOT quit prematurely.
		if err := app.CloseWindow("hub"); err != nil {
			errCh <- fmt.Errorf("CloseWindow(hub) failed: %w", err)
			return
		}
		if app.WindowNSView("hub") != 0 || app.WindowIsVisible("hub") {
			errCh <- fmt.Errorf("expected closed hub WindowNSView==0 and WindowIsVisible==false")
			return
		}
		if err := app.CloseWindow("inspector"); err != nil {
			errCh <- fmt.Errorf("CloseWindow(inspector) failed: %w", err)
			return
		}
		if !app.WindowExists("main") || !app.running.Load() {
			errCh <- fmt.Errorf("expected app and main window to remain alive after closing non-last windows")
			return
		}

		// Show/Focus main, then Hide main, then close last window -> clean exit.
		if err := errors.Join(app.ShowWindow("main"), app.FocusWindow("main")); err != nil {
			errCh <- fmt.Errorf("showing and focusing main failed: %w", err)
			return
		}
		if vis, err := app.IsWindowVisible("main"); err != nil || !vis {
			errCh <- fmt.Errorf("main IsWindowVisible after Focus = (%v, %v), want (true, nil)", vis, err)
			return
		}
		if err := app.HideWindow("main"); err != nil {
			errCh <- fmt.Errorf("HideWindow(main) failed: %w", err)
			return
		}
		if err := app.CloseWindow("main"); err != nil {
			errCh <- fmt.Errorf("CloseWindow(main) failed: %w", err)
			return
		}

		errCh <- nil
	}()

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		return 1
	}
	if err := <-errCh; err != nil {
		logger.Error("multi_window_check_failed", "error", err.Error())
		return 1
	}
	logger.Info("smoke_multi_window_verified")
	return 0
}
