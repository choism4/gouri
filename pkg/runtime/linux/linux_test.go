//go:build linux

package linux_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	linuxrt "github.com/choism4/gouri/pkg/runtime/linux"
)

func TestCompileTimeInterfaces(t *testing.T) {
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
	var _ plugin.FullWindowController = (*linuxrt.App)(nil)
}

func TestMain(m *testing.M) {
	switch os.Getenv("GOURI_LINUX_SMOKE_CHILD") {
	case "ipc_binary":
		os.Exit(runLinuxSmokeIPCBinaryChild())
	case "timeout":
		os.Exit(runLinuxSmokeTimeoutChild())
	case "queued_after_destroy":
		os.Exit(linuxrt.RunQueuedAfterDestroyChild())
	case "drop_targets":
		os.Exit(linuxrt.RunDropTargetsChild())
	case "geometry":
		os.Exit(linuxrt.RunGeometryChild())
	case "menu_accel":
		os.Exit(linuxrt.RunMenuAcceleratorChild())
	case "close_requested":
		os.Exit(linuxrt.RunCloseRequestedChild())
	case "page_trust":
		os.Exit(linuxrt.RunPageTrustChild())
	case "close_destroys":
		os.Exit(linuxrt.RunCloseDestroysChild())
	case "scheme_body":
		os.Exit(linuxrt.RunSchemeBodyStreamChild())
	case "media_loopback":
		os.Exit(linuxrt.RunMediaLoopbackChild())
	case "main_thread":
		os.Exit(linuxrt.RunMainThreadChild())
	case "init_scripts_ipc_disabled":
		os.Exit(linuxrt.RunInitScriptsIPCDisabledChild())
	default:
		os.Exit(m.Run())
	}
}

func hasLinuxDisplayAndWebKit(t *testing.T) {
	t.Helper()
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" && strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
		t.Skip("skipping live GTK/WebKitGTK test: neither DISPLAY nor WAYLAND_DISPLAY is set (run under xvfb-run)")
	}
	libs, err := linuxrt.LoadLibraries()
	if err != nil {
		t.Skipf("skipping live GTK/WebKitGTK test: %v", err)
	}
	t.Logf("loaded %s, %s (ABI %s), %s, and %s via purego", libs.GTKName, libs.WebKitName, libs.WebKitABI, libs.JSCName, libs.SoupName)
}

func TestLinuxWebViewIPCBinaryAndSmokePass(t *testing.T) {
	guitest.Require(t)
	hasLinuxDisplayAndWebKit(t)

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_LINUX_SMOKE_CHILD=ipc_binary")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Linux smoke IPC child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), `"smoke.pass"`) {
		t.Fatalf("expected smoke.pass JSON in output, got:\n%s", string(out))
	}
}

// runLinuxChild re-executes the test binary in child mode and returns its
// combined output; GTK must own the process main thread, so live GTK
// scenarios run in their own process.
func runLinuxChild(t *testing.T, mode string, extraEnv ...string) (string, error) {
	t.Helper()
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(append(os.Environ(), "GOURI_LINUX_SMOKE_CHILD="+mode), extraEnv...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestLinuxInitScriptsRunWithIPCDisabled checks that document-start init scripts
// run in a window created with DisableIPC, as in a window with IPC.
func TestLinuxInitScriptsRunWithIPCDisabled(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "init_scripts_ipc_disabled")
	if err != nil || !strings.Contains(out, "INIT_SCRIPTS_OK") {
		t.Fatalf("init scripts child failed: %v\n%s", err, out)
	}
}

// TestLinuxQueuedWindowOpsAfterNativeDestroy covers window operations queued
// from a goroutine (IPC responses, events, setters, Close) that run on the GTK
// main thread after the window manager already destroyed the GtkWindow. They
// must not touch the freed GtkWindow / WebKitWebView.
func TestLinuxQueuedWindowOpsAfterNativeDestroy(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "queued_after_destroy")
	if err != nil || !strings.Contains(out, "STALE_NATIVE_CALLS=0") {
		t.Fatalf("queued window ops touched destroyed native handles (err=%v):\n%s", err, out)
	}
}

// TestLinuxWebViewKeepsWebKitDropTargets covers file drag-and-drop wiring:
// the web view must keep WebKit's own drop targets (in-page HTML5 drag-and-drop
// needs HTML/text targets) and observe drags through its signals only when
// DragDropEnabled is not false.
func TestLinuxWebViewKeepsWebKitDropTargets(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "drop_targets")
	if err != nil || !strings.Contains(out, "DROP_TARGETS_OK") {
		t.Fatalf("web view drop target wiring is wrong (err=%v):\n%s", err, out)
	}
}

// TestLinuxWindowGeometryIsPhysicalPixels runs at GDK_SCALE=2 and checks the
// geometry contract: getters return physical pixels, setters take physical
// pixels, and get -> set round trips are stable.
func TestLinuxWindowGeometryIsPhysicalPixels(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "geometry", "GDK_SCALE=2")
	if err != nil || !strings.Contains(out, "GEOMETRY_OK") {
		t.Fatalf("window geometry does not follow the physical pixel contract (err=%v):\n%s", err, out)
	}
}

// TestLinuxWindowGeometryUnderWindowManager repeats the geometry contract on
// a display with a decorating window manager, where the frame origin (the
// outer position) and the client origin differ: tauri://move must carry the
// frame origin, like tao.
func TestLinuxWindowGeometryUnderWindowManager(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	display := startDecoratedDisplay(t)
	out, err := runLinuxChild(t, "geometry", "GDK_SCALE=2", "DISPLAY="+display, "GOURI_EXPECT_WM_FRAME=1")
	if err != nil || !strings.Contains(out, "GEOMETRY_OK") {
		t.Fatalf("window geometry under a window manager is wrong (err=%v):\n%s", err, out)
	}
}

// startDecoratedDisplay starts a private Xvfb display running openbox and
// returns its DISPLAY value.
func startDecoratedDisplay(t *testing.T) string {
	t.Helper()
	guitest.Require(t)
	xvfb, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("Xvfb not installed")
	}
	openbox, err := exec.LookPath("openbox")
	if err != nil {
		t.Skip("openbox not installed")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	x := exec.Command(xvfb, "-displayfd", "3", "-screen", "0", "1280x800x24", "-nolisten", "tcp")
	x.ExtraFiles = []*os.File{w}
	if err := x.Start(); err != nil {
		w.Close()
		t.Fatalf("start Xvfb: %v", err)
	}
	w.Close()
	t.Cleanup(func() { _ = x.Process.Kill(); _, _ = x.Process.Wait() })
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		t.Fatalf("read Xvfb display number: %v", err)
	}
	display := ":" + strings.TrimSpace(line)
	wm := exec.Command(openbox)
	wm.Env = append(os.Environ(), "DISPLAY="+display)
	if err := wm.Start(); err != nil {
		t.Fatalf("start openbox: %v", err)
	}
	t.Cleanup(func() { _ = wm.Process.Kill(); _, _ = wm.Process.Wait() })
	// openbox needs a moment to take the display before windows map.
	time.Sleep(time.Second)
	return display
}

// TestLinuxMenuAcceleratorsAndEditRoles covers menu accelerators (custom
// items fire through the window's GtkAccelGroup) and edit roles (Undo runs
// WebKit's editing command; Copy leaves Ctrl+C to the web view).
func TestLinuxMenuAcceleratorsAndEditRoles(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "menu_accel")
	if err != nil || !strings.Contains(out, "MENU_ACCEL_OK") {
		t.Fatalf("menu accelerators / edit roles are broken (err=%v):\n%s", err, out)
	}
}

// TestLinuxGTKRunsOnProcessMainThread checks that gtk_init (first window) and
// gtk_main both run on the process main thread even when the scheduler moves
// the main goroutine around before Run.
func TestLinuxGTKRunsOnProcessMainThread(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "main_thread")
	if err != nil || !strings.Contains(out, "MAIN_THREAD_OK") {
		t.Fatalf("GTK ran off the process main thread (err=%v):\n%s", err, out)
	}
}

// TestLinuxCloseEmitsCloseRequested checks Tauri close semantics: close()
// emits close-requested and can be prevented, destroy() skips the event.
func TestLinuxCloseEmitsCloseRequested(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "close_requested")
	if err != nil || !strings.Contains(out, "CLOSE_REQUESTED_OK") {
		t.Fatalf("close/destroy do not follow Tauri close-requested semantics (err=%v):\n%s", err, out)
	}
}

// TestLinuxOwnPagesInAWebView checks which pages may call the application.
func TestLinuxOwnPagesInAWebView(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "page_trust")
	if err != nil || !strings.Contains(out, "PAGE_TRUST_OK") {
		t.Fatalf("page trust child failed: %v\n%s", err, out)
	}
}

// TestLinuxCloseDestroysHiddenAndShownWindows checks that Close() frees both
// unrealized (hidden) and realized (shown) GtkWindows while gtk_main runs.
func TestLinuxCloseDestroysHiddenAndShownWindows(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "close_destroys")
	if err != nil || !strings.Contains(out, "CLOSE_DESTROYS_OK") {
		t.Fatalf("Close() did not destroy hidden/shown GtkWindows while loop ran (err=%v):\n%s", err, out)
	}
}

// TestLinuxSchemeRequestBodyStreamIsReleased checks that custom-scheme POST
// bodies reach the handler and the owned GInputStream is released.
func TestLinuxSchemeRequestBodyStreamIsReleased(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "scheme_body")
	if err != nil || !(strings.Contains(out, "SCHEME_BODY_OK") || strings.Contains(out, "SKIP_NO_HTTP_BODY_API")) {
		t.Fatalf("custom-scheme request body handling is wrong (err=%v):\n%s", err, out)
	}
	if strings.Contains(out, "SKIP_NO_HTTP_BODY_API") {
		t.Skip("WebKitGTK older than 2.40 has no request body API")
	}
}

// TestLinuxMediaLoopbackPlaysConvertFileSrcAudio checks that convertFileSrc
// media under a local root loads in WebKitGTK through the loopback server.
func TestLinuxMediaLoopbackPlaysConvertFileSrcAudio(t *testing.T) {
	hasLinuxDisplayAndWebKit(t)
	out, err := runLinuxChild(t, "media_loopback")
	if err != nil || !strings.Contains(out, "MEDIA_LOOPBACK_OK") {
		t.Fatalf("convertFileSrc audio did not load (err=%v):\n%s", err, out)
	}
	t.Log(out)
}

func TestLinuxSmokeTestTimeout(t *testing.T) {
	guitest.Require(t)
	hasLinuxDisplayAndWebKit(t)

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "GOURI_LINUX_SMOKE_CHILD=timeout")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Linux smoke timeout child failed: %v\noutput:\n%s", err, string(out))
	}
	if !strings.Contains(string(out), `"smoke_test_timeout"`) || !strings.Contains(string(out), "TIMEOUT_ERR:") {
		t.Fatalf("expected smoke_test_timeout and TIMEOUT_ERR, got:\n%s", string(out))
	}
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

func runLinuxSmokeIPCBinaryChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	binaries := ipc.NewBinaryRegistry()
	binaries.RegisterStatic("probe", []byte("GOURI-LINUX-BIN"), "application/octet-stream")

	assets := staticMapAssets{
		"index.html": {
			mime: "text/html; charset=utf-8",
			body: []byte(`<!doctype html>
<html><head><meta charset="utf-8"><title>LinuxSmoke</title></head>
<body>
<script>
(async function() {
  try {
    const pong = await window.__TAURI_INTERNALS__.invoke("ping", { msg: "hello" });
    const buf = await window.__GOURI__.fetchBinary("probe");
    const text = new TextDecoder().decode(new Uint8Array(buf));
    const res = await fetch("gouri://localhost/binary/probe", { headers: { Range: "bytes=6-10" } });
    const contentRange = res.headers.get("Content-Range");
    const partial = new TextDecoder().decode(await res.arrayBuffer());
    const ok = pong === "pong: hello" && text === "GOURI-LINUX-BIN";
    await window.__GOURI__.invoke("reportSmoke", {
      ok: ok, pong: pong, bin: text, status: res.status, contentRange: contentRange, partial: partial
    });
  } catch (e) {
    await window.__GOURI__.invoke("reportSmoke", { ok: false, error: String(e) });
  }
})();
</script>
</body></html>`),
		},
	}

	app, err := linuxrt.NewApp(
		linuxrt.WithLogger(logger),
		linuxrt.WithInitScript(ipc.BridgeScript()),
		linuxrt.WithAssetProvider("gouri", assets),
		linuxrt.WithBinaryRegistry(binaries),
		linuxrt.WithSmokeTest(8*time.Second),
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
	app.Bind("reportSmoke", func(_ context.Context, payload json.RawMessage) (any, error) {
		var args struct {
			OK           bool   `json:"ok"`
			Pong         string `json:"pong"`
			Bin          string `json:"bin"`
			Status       int    `json:"status"`
			ContentRange string `json:"contentRange"`
			Partial      string `json:"partial"`
			Error        string `json:"error"`
		}
		_ = json.Unmarshal(payload, &args)
		if args.OK && args.Pong == "pong: hello" && args.Bin == "GOURI-LINUX-BIN" &&
			args.Status == 206 && args.ContentRange == "bytes 6-10/15" && args.Partial == "LINUX" {
			verified = true
			line, _ := json.Marshal(map[string]any{
				"event": "smoke.pass",
				"pong":  args.Pong,
				"bin":   args.Bin,
			})
			fmt.Fprintln(os.Stderr, string(line))
		} else {
			logger.Error("smoke_failed", "args", args)
		}
		app.Quit()
		return map[string]any{"recorded": true}, nil
	})

	if _, err := app.CreateWindow(core.WindowOptions{
		Label:     "main",
		Title:     "Linux Smoke",
		Width:     480,
		Height:    320,
		Resizable: true,
		URL:       "gouri://localhost/index.html",
	}); err != nil {
		logger.Error("create_window_failed", "error", err.Error())
		return 1
	}

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		return 1
	}
	if !verified {
		logger.Error("smoke_not_verified")
		return 1
	}
	return 0
}

func runLinuxSmokeTimeoutChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	app, err := linuxrt.NewApp(
		linuxrt.WithLogger(logger),
		linuxrt.WithSmokeTest(250*time.Millisecond),
	)
	if err != nil {
		return 1
	}
	if _, err := app.CreateWindow(core.WindowOptions{
		Label:  "timeout",
		Title:  "Linux Smoke Timeout",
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
