//go:build darwin && !ios

package e2etest

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
	"github.com/choism4/gouri/pkg/runtime/darwin"
	pureobjc "github.com/ebitengine/purego/objc"
)

func TestE2ERuntimePrimitives(t *testing.T) {
	runE2EChildTest(t, "runtime_primitives", `"e2e_runtime_primitives_verified"`)
}

var (
	testDragInfoOnce sync.Once
	testDragInfoCls  pureobjc.Class
	testDragInfoErr  error

	testDragInfoMu sync.Mutex
	testDragPB     = make(map[pureobjc.ID]pureobjc.ID)
	testDragLoc    = make(map[pureobjc.ID]objc.NSPoint)
)

func ensureTestDraggingInfoClass() (pureobjc.Class, error) {
	testDragInfoOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			testDragInfoErr = err
			return
		}
		cls, err := pureobjc.RegisterClass(
			"GouriTestDraggingInfo",
			pureobjc.GetClass("NSObject"),
			nil,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("draggingPasteboard"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL) pureobjc.ID {
						testDragInfoMu.Lock()
						pb := testDragPB[self]
						testDragInfoMu.Unlock()
						return pb
					},
				},
				{
					Cmd: objc.Sel("draggingLocation"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL) objc.NSPoint {
						testDragInfoMu.Lock()
						loc := testDragLoc[self]
						testDragInfoMu.Unlock()
						return loc
					},
				},
			},
		)
		if err != nil {
			testDragInfoErr = err
			return
		}
		testDragInfoCls = cls
	})
	return testDragInfoCls, testDragInfoErr
}

func runE2ERuntimePrimitivesChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	var closeInterceptCount int
	var exitInterceptCount int
	var reopenCalled bool
	var reopenHasVisible bool
	var openedURLs []string
	var hookMu sync.Mutex

	router := ipc.NewRouter()

	html := `<!doctype html>
<html>
<head><meta charset="utf-8"><title>Gouri Primitives E2E</title></head>
<body>
<script>
(async function() {
  const G = window.__GOURI__;
  const T = window.__TAURI_INTERNALS__;
  const events = {
    closeRequested: 0,
    openUrls: [],
    dragEnter: [],
    dragOver: [],
    dragDrop: [],
    dragLeave: 0,
    resizes: [],
    moves: [],
    focuses: [],
    blurs: []
  };

  await G.listen("tauri://close-requested", () => { events.closeRequested += 1; });
  await G.listen("gouri://open-urls", (ev) => { events.openUrls.push(ev.payload); });
  await G.listen("tauri://drag-enter", (ev) => { events.dragEnter.push(ev.payload); });
  await G.listen("tauri://drag-over", (ev) => { events.dragOver.push(ev.payload); });
  await G.listen("tauri://drag-drop", (ev) => { events.dragDrop.push(ev.payload); });
  await G.listen("tauri://drag-leave", () => { events.dragLeave += 1; });
  await G.listen("tauri://resize", (ev) => { events.resizes.push(ev.payload); });
  await G.listen("tauri://move", (ev) => { events.moves.push(ev.payload); });
  await G.listen("tauri://focus", (ev) => { events.focuses.push(ev.payload); });
  await G.listen("tauri://blur", (ev) => { events.blurs.push(ev.payload); });

  const fail = async (msg) => {
    await G.invoke("reportPrimitives", { ok: false, error: String(msg) });
  };

  try {
    // 1. Exercise extended plugin:window|* commands over real IPC + NSWindow
    const inner = await G.invoke("plugin:window|inner_size", { label: "main" });
    if (!inner || inner.width <= 0 || inner.height <= 0) {
      throw new Error("invalid inner_size: " + JSON.stringify(inner));
    }
    const outer = await G.invoke("plugin:window|outer_size", { label: "main" });
    if (!outer || outer.width < inner.width || outer.height < inner.height) {
      throw new Error("invalid outer_size: " + JSON.stringify(outer));
    }
    const pos = await G.invoke("plugin:window|inner_position", { label: "main" });
    if (!pos || typeof pos.x !== "number" || typeof pos.y !== "number") {
      throw new Error("invalid inner_position: " + JSON.stringify(pos));
    }
    const scale = await G.invoke("plugin:window|scale_factor", { label: "main" });
    if (typeof scale !== "number" || scale <= 0) {
      throw new Error("invalid scale_factor: " + scale);
    }
    const isMax = await G.invoke("plugin:window|is_maximized", { label: "main" });
    const isMin = await G.invoke("plugin:window|is_minimized", { label: "main" });
    const isFs = await G.invoke("plugin:window|is_fullscreen", { label: "main" });
    const isFoc = await G.invoke("plugin:window|is_focused", { label: "main" });
    if (typeof isMax !== "boolean" || typeof isMin !== "boolean" || typeof isFs !== "boolean" || typeof isFoc !== "boolean") {
      throw new Error("non-boolean window state flags");
    }

    await G.invoke("plugin:window|set_min_size", { label: "main", value: { Logical: { width: 320, height: 240 } } });
    await G.invoke("plugin:window|set_resizable", { label: "main", value: true });
    await G.invoke("plugin:window|center", { label: "main" });
    await G.invoke("plugin:window|set_size", { label: "main", value: { Physical: { width: 520, height: 410 } } });
    await G.invoke("plugin:window|set_position", { label: "main", value: { Physical: { x: 140, y: 160 } } });

    const resizedInner = await G.invoke("plugin:window|inner_size", { label: "main" });
    if (resizedInner.width !== 520 || resizedInner.height !== 410) {
      throw new Error("expected resized inner_size 520x410, got " + JSON.stringify(resizedInner));
    }

    // 2. Test ipc.Channel<T> streaming in Tauri's {message, index} format
    const channelChunks = [];
    const cbId = T.transformCallback((raw) => {
      if (raw.index !== channelChunks.length) {
        throw new Error("channel index " + raw.index + " after " + channelChunks.length + " messages");
      }
      channelChunks.push(raw.message);
    }, false);
    await G.invoke("streamTypedChannel", { onEvent: "__CHANNEL__:" + cbId });
    await new Promise((r) => setTimeout(r, 80));
    if (channelChunks.length !== 3 || channelChunks[0].seq !== 1 || channelChunks[2].seq !== 3) {
      throw new Error("unexpected ipc.Channel chunks: " + JSON.stringify(channelChunks));
    }

    // 3. Ask Go to drive native AppKit delegates (close intercept, exit intercept, reopen, openURLs, drag-and-drop, traffic lights)
    await G.invoke("triggerNativePrimitives", {});
    for (let i = 0; i < 60 && (events.openUrls.length < 1 || events.dragLeave < 1); i++) { // the loop delivers them later
      await new Promise((r) => setTimeout(r, 50));
    }
    await new Promise((r) => setTimeout(r, 150));

    if (events.closeRequested < 1) {
      throw new Error("missing tauri://close-requested event");
    }
    if (events.openUrls.length !== 1 || events.openUrls[0].length !== 2 || events.openUrls[0][0] !== "myapp://open/demo") {
      throw new Error("unexpected gouri://open-urls: " + JSON.stringify(events.openUrls));
    }
    if (events.dragEnter.length !== 1 || events.dragEnter[0].paths.length !== 2) {
      throw new Error("unexpected tauri://drag-enter: " + JSON.stringify(events.dragEnter));
    }
    if (events.dragOver.length !== 1 || typeof events.dragOver[0].position.x !== "number") {
      throw new Error("unexpected tauri://drag-over: " + JSON.stringify(events.dragOver));
    }
    if (events.dragDrop.length !== 1 || events.dragDrop[0].paths[0] !== "/tmp/gouri-e2e-a.txt" || events.dragDrop[0].paths[1] !== "/tmp/gouri-e2e-b.txt") {
      throw new Error("unexpected tauri://drag-drop: " + JSON.stringify(events.dragDrop));
    }
    if (events.dragLeave !== 1) {
      throw new Error("unexpected tauri://drag-leave count: " + events.dragLeave);
    }
    if (events.resizes.length < 1) {
      throw new Error("expected at least one tauri://resize event");
    }
    if (events.moves.length < 1) {
      throw new Error("expected at least one tauri://move event");
    }

    await G.invoke("reportPrimitives", { ok: true });
  } catch (err) {
    await fail((err && err.message ? err.message + " | " : "") + (err && err.stack ? err.stack : String(err)));
  }
})();
</script>
</body>
</html>`

	memFS := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte(html)},
	}
	cfg := core.Config{
		ProductName: "GouriPrimitivesE2E",
		Identifier:  "io.github.choism4.gouri.e2e.primitives",
		Version:     "0.2.0",
		Assets:      memFS,
		App: core.AppConfig{
			Windows: []core.WindowOptions{
				{
					Label:         "main",
					Title:         "Primitives E2E",
					Width:         480,
					Height:        360,
					Resizable:     true,
					TitleBarStyle: "overlay",
				},
			},
		},
	}

	protoRouter := protocol.NewRouter(protocol.WithAssetProvider(protocol.NewFSAssetProvider(memFS)))

	var app *darwin.App
	var err error
	app, err = darwin.NewApp(
		darwin.WithLogger(logger),
		darwin.WithIPCPolicy(ipc.AllowAll()),
		darwin.WithInitScript(ipc.BridgeScript()),
		darwin.WithActivationPolicy(darwin.ActivationPolicyAccessory),
		darwin.WithOnWindowCloseRequested(func(label string) bool {
			hookMu.Lock()
			closeInterceptCount++
			hookMu.Unlock()
			return false // Block close to prove interception works!
		}),
		darwin.WithOnExitRequested(func() bool {
			hookMu.Lock()
			exitInterceptCount++
			hookMu.Unlock()
			return false // Defer quit to prove interception works!
		}),
		darwin.WithOnReopen(func(hasVisibleWindows bool) bool {
			hookMu.Lock()
			reopenCalled = true
			reopenHasVisible = hasVisibleWindows
			hookMu.Unlock()
			return true
		}),
		darwin.WithOnOpenURLs(func(urls []string) {
			hookMu.Lock()
			openedURLs = append([]string(nil), urls...)
			hookMu.Unlock()
		}),
		darwin.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			resp := router.HandleRaw(ctx, raw)
			return ipc.FormatResolveJS(resp)
		}),
		darwin.WithSmokeTest(10*time.Second),
	)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		return 1
	}
	if err := protocol.AttachDarwin(app, protoRouter); err != nil {
		logger.Error("attach_darwin_failed", "error", err.Error())
		return 1
	}
	if err := app.Configure(cfg); err != nil {
		logger.Error("configure_failed", "error", err.Error())
		return 1
	}
	if err := plugin.RegisterAllOnRouter(router, plugin.WithAppConfig(cfg), plugin.WithWindowController(app)); err != nil {
		logger.Error("register_plugins_failed", "error", err.Error())
		return 1
	}

	type streamChunk struct {
		Seq int `json:"seq"`
	}
	router.Bind("streamTypedChannel", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			OnEvent ipc.Channel[streamChunk] `json:"onEvent"`
		}
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
		win, ok := app.WindowByLabel(ipc.WindowLabelFromContext(ctx))
		if !ok {
			return nil, fmt.Errorf("window not found")
		}
		args.OnEvent.Bind(win)
		for i := 1; i <= 3; i++ {
			if err := args.OnEvent.Send(streamChunk{Seq: i}); err != nil {
				return nil, err
			}
		}
		return true, nil
	})

	router.Bind("triggerNativePrimitives", func(_ context.Context, _ json.RawMessage) (any, error) {
		win, ok := app.WindowByLabel("main")
		if !ok {
			return nil, fmt.Errorf("main window not found")
		}
		if !app.SetActivationPolicy(darwin.ActivationPolicyAccessory) {
			return nil, fmt.Errorf("SetActivationPolicy returned false")
		}
		if err := win.SetTrafficLightPosition(16, 14); err != nil {
			return nil, fmt.Errorf("SetTrafficLightPosition: %w", err)
		}

		var nativeErr error
		objc.DispatchMainSync(func() {
			nsApp := pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication"))
			appDel := nsApp.Send(objc.Sel("delegate"))
			if appDel == 0 {
				nativeErr = fmt.Errorf("NSApp delegate is nil")
				return
			}

			// 1. Trigger applicationShouldTerminate: (must be deferred by WithOnExitRequested returning false)
			_ = pureobjc.Send[uintptr](appDel, objc.Sel("applicationShouldTerminate:"), nsApp)

			// 2. Trigger applicationShouldHandleReopen:hasVisibleWindows:
			_ = pureobjc.Send[bool](appDel, objc.Sel("applicationShouldHandleReopen:hasVisibleWindows:"), nsApp, false)

			// 3. Trigger application:openURLs:
			u1 := objc.NSURL("myapp://open/demo")
			u2 := pureobjc.ID(objc.Class("NSURL")).Send(objc.Sel("fileURLWithPath:"), objc.NSString("/tmp/demo.txt"))
			appDel.Send(objc.Sel("application:openURLs:"), nsApp, objc.NSArray(u1, u2))

			// 4. Trigger windowShouldClose: via real NSWindow performClose:
			contentView := pureobjc.ID(app.WindowNSView("main"))
			if contentView == 0 {
				nativeErr = fmt.Errorf("WindowNSView returned 0")
				return
			}
			nsWin := contentView.Send(objc.Sel("window"))
			if nsWin == 0 {
				nativeErr = fmt.Errorf("contentView.window is nil")
				return
			}
			nsWin.Send(objc.Sel("performClose:"), pureobjc.ID(0))

			// 5. Trigger real GouriWKWebView NSDraggingDestination methods with real NSPasteboard
			subviews := contentView.Send(objc.Sel("subviews"))
			if subviews == 0 || objc.SendUintptr(subviews, objc.Sel("count")) == 0 {
				nativeErr = fmt.Errorf("no subviews on contentView")
				return
			}
			webView := subviews.Send(objc.Sel("objectAtIndex:"), uintptr(0))

			dragCls, err := ensureTestDraggingInfoClass()
			if err != nil {
				nativeErr = fmt.Errorf("ensureTestDraggingInfoClass: %w", err)
				return
			}
			dragInfo := pureobjc.ID(dragCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
			defer objc.Release(dragInfo)

			pb := pureobjc.ID(objc.Class("NSPasteboard")).Send(objc.Sel("pasteboardWithUniqueName"))
			defer pb.Send(objc.Sel("releaseGlobally"))
			pb.Send(objc.Sel("clearContents"))
			f1 := pureobjc.ID(objc.Class("NSURL")).Send(objc.Sel("fileURLWithPath:"), objc.NSString("/tmp/gouri-e2e-a.txt"))
			f2 := pureobjc.ID(objc.Class("NSURL")).Send(objc.Sel("fileURLWithPath:"), objc.NSString("/tmp/gouri-e2e-b.txt"))
			pb.Send(objc.Sel("writeObjects:"), objc.NSArray(f1, f2))

			testDragInfoMu.Lock()
			testDragPB[dragInfo] = pb
			testDragLoc[dragInfo] = objc.NSMakePoint(42, 64)
			testDragInfoMu.Unlock()
			defer func() {
				testDragInfoMu.Lock()
				delete(testDragPB, dragInfo)
				delete(testDragLoc, dragInfo)
				testDragInfoMu.Unlock()
			}()

			enterOp := pureobjc.Send[uintptr](webView, objc.Sel("draggingEntered:"), dragInfo)
			if enterOp != 1 {
				nativeErr = fmt.Errorf("draggingEntered returned %d, want 1 (NSDragOperationCopy)", enterOp)
				return
			}
			updateOp := pureobjc.Send[uintptr](webView, objc.Sel("draggingUpdated:"), dragInfo)
			if updateOp != 1 {
				nativeErr = fmt.Errorf("draggingUpdated returned %d, want 1", updateOp)
				return
			}
			// Simulate enter -> leave -> enter -> drop so all 4 drag events fire cleanly.
			webView.Send(objc.Sel("draggingExited:"), dragInfo)
			if !pureobjc.Send[bool](webView, objc.Sel("performDragOperation:"), dragInfo) {
				nativeErr = fmt.Errorf("performDragOperation returned false")
				return
			}
		})
		if nativeErr != nil {
			return nil, nativeErr
		}
		if !app.WindowExists("main") {
			return nil, fmt.Errorf("main window closed despite WithOnWindowCloseRequested returning false")
		}
		return true, nil
	})

	var verified bool
	var reportErr string
	router.Bind("reportPrimitives", func(_ context.Context, raw json.RawMessage) (any, error) {
		var res struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &res)
		verified = res.OK
		reportErr = res.Error
		app.Quit()
		return true, nil
	})

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		return 1
	}

	hookMu.Lock()
	cClose := closeInterceptCount
	cExit := exitInterceptCount
	rCalled := reopenCalled
	rHasVis := reopenHasVisible
	gotURLs := append([]string(nil), openedURLs...)
	hookMu.Unlock()

	if !verified {
		logger.Error("e2e_runtime_primitives_failed", "error", reportErr)
		return 1
	}
	if cClose < 1 {
		logger.Error("e2e_runtime_primitives_failed", "error", "WithOnWindowCloseRequested was not called")
		return 1
	}
	if cExit < 1 {
		logger.Error("e2e_runtime_primitives_failed", "error", "WithOnExitRequested was not called")
		return 1
	}
	if !rCalled || rHasVis {
		logger.Error("e2e_runtime_primitives_failed", "error", fmt.Sprintf("WithOnReopen mismatch: called=%v hasVis=%v", rCalled, rHasVis))
		return 1
	}
	wantURLs := []string{"myapp://open/demo", "file:///tmp/demo.txt"}
	if !reflect.DeepEqual(gotURLs, wantURLs) {
		logger.Error("e2e_runtime_primitives_failed", "error", fmt.Sprintf("WithOnOpenURLs = %v, want %v", gotURLs, wantURLs))
		return 1
	}

	logger.Info("e2e_runtime_primitives_verified")
	return 0
}
