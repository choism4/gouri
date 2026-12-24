//go:build windows

package windows

import (
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"unsafe"

	syswv2 "github.com/choism4/gouri/internal/port/sys/webview2"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// moveFocusToWebView forwards keyboard focus from the parent HWND into WebView2.
// MoveFocus fails while the window is minimized; that is expected and not logged.
func (w *Window) moveFocusToWebView() {
	w.withController(func(ctrl *ICoreWebView2Controller) {
		_ = ctrl.MoveFocus(COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
	})
}

func (w *Window) notifyControllerMoved() {
	w.withController(func(ctrl *ICoreWebView2Controller) { ctrl.NotifyParentWindowPositionChanged() })
}

type windowCOMResources struct {
	hwnd             uintptr
	customIcon       uintptr
	ctrl             *ICoreWebView2Controller
	compCtrl         *ICoreWebView2CompositionController
	dcompDevice      *IDCompositionDevice
	dcompTarget      *IDCompositionTarget
	dcompRootVisual  *IDCompositionVisual
	dcompWebVisual   *IDCompositionVisual
	wv               *ICoreWebView2
	msgTok           EventRegistrationToken
	resTok           EventRegistrationToken
	navTok           EventRegistrationToken
	navStartTok      EventRegistrationToken
	contentTok       EventRegistrationToken
	newWinTok        EventRegistrationToken
	dlStartTok       EventRegistrationToken
	procFailedTok    EventRegistrationToken
	closeReqTok      EventRegistrationToken
	fullScreenTok    EventRegistrationToken
	cursorTok        EventRegistrationToken
	msgH             uintptr
	resH             uintptr
	navH             uintptr
	navStartH        uintptr
	contentH         uintptr
	newWinH          uintptr
	dlStartH         uintptr
	procFailedH      uintptr
	closeReqH        uintptr
	fullScreenH      uintptr
	cursorH          uintptr
}

func (w *Window) detachResources() (res windowCOMResources, shouldCleanup bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return res, false
	}
	w.closed = true
	res = windowCOMResources{
		hwnd:            w.hwnd,
		customIcon:      w.customIcon,
		ctrl:            w.controller,
		compCtrl:        w.compController,
		dcompDevice:     w.dcompDevice,
		dcompTarget:     w.dcompTarget,
		dcompRootVisual: w.dcompRootVisual,
		dcompWebVisual:  w.dcompWebVisual,
		wv:              w.webView,
		msgTok:      w.msgToken,
		resTok:      w.resToken,
		navTok:      w.navToken,
		navStartTok: w.navStartToken,
		contentTok:  w.contentToken,
		newWinTok:   w.newWinToken,
		dlStartTok:    w.dlStartToken,
		procFailedTok: w.procFailedToken,
		closeReqTok:   w.closeReqToken,
		fullScreenTok: w.fullScreenToken,
		cursorTok:     w.cursorToken,
		msgH:          w.msgHandlerPtr,
		resH:          w.resHandlerPtr,
		navH:          w.navHandlerPtr,
		navStartH:     w.navStartHandlerPtr,
		contentH:      w.contentHandlerPtr,
		newWinH:       w.newWinHandlerPtr,
		dlStartH:      w.dlStartHandlerPtr,
		procFailedH:   w.procFailedHandlerPtr,
		closeReqH:     w.closeReqHandlerPtr,
		fullScreenH:   w.fullScreenHandlerPtr,
		cursorH:       w.cursorHandlerPtr,
	}
	if s := w.starting; s != nil {
		// Still registering start scripts: keep what it owns so Close releases it.
		res.ctrl, res.wv = s.ctrl, s.wv
		res.msgTok, res.resTok, res.navTok, res.navStartTok, res.contentTok = s.msgTok, s.resTok, s.navTok, s.navStartTok, s.contentTok
		res.newWinTok, res.dlStartTok, res.procFailedTok, res.closeReqTok, res.fullScreenTok = s.newWinTok, s.dlStartTok, s.procFailedTok, s.closeReqTok, s.fullScreenTok
		res.msgH, res.resH, res.navH, res.navStartH, res.contentH = s.msgH, s.resH, s.navH, s.navStartH, s.contentH
		res.newWinH, res.dlStartH, res.procFailedH, res.closeReqH, res.fullScreenH = s.newWinH, s.dlStartH, s.procFailedH, s.closeReqH, s.fullScreenH
		w.starting = nil
	}
	w.hwnd = 0
	w.customIcon = 0
	w.controller = nil
	w.compController = nil
	w.dcompDevice = nil
	w.dcompTarget = nil
	w.dcompRootVisual = nil
	w.dcompWebVisual = nil
	w.webView = nil
	w.cursorToken = EventRegistrationToken{}
	w.msgHandlerPtr = 0
	w.resHandlerPtr = 0
	w.navHandlerPtr = 0
	w.navStartHandlerPtr = 0
	w.contentHandlerPtr = 0
	w.newWinHandlerPtr = 0
	w.dlStartHandlerPtr = 0
	w.procFailedHandlerPtr = 0
	w.closeReqHandlerPtr = 0
	w.fullScreenHandlerPtr = 0
	w.cursorHandlerPtr = 0
	w.trackingMouse = false
	w.pendingURL = ""
	w.pendingHTML = ""
	w.hasPendingHTML = false
	w.pendingEvals = nil
	return res, true
}

func cleanupWin32AndCOM(res windowCOMResources, destroyHWND bool) {
	if res.hwnd != 0 {
		// Unsubscribe AcceleratorKeyPressed while the controller is still alive.
		releaseWindowAccelerators(res.hwnd)
		releaseDropTargets(res.hwnd)
	}
	if res.wv != nil {
		if res.msgTok.Value != 0 {
			res.wv.RemoveWebMessageReceived(res.msgTok)
		}
		if res.resTok.Value != 0 {
			res.wv.RemoveWebResourceRequested(res.resTok)
		}
		if res.navTok.Value != 0 {
			res.wv.RemoveNavigationCompleted(res.navTok)
		}
		if res.navStartTok.Value != 0 {
			res.wv.RemoveNavigationStarting(res.navStartTok)
		}
		if res.contentTok.Value != 0 {
			res.wv.RemoveContentLoading(res.contentTok)
		}
		if res.newWinTok.Value != 0 {
			res.wv.RemoveNewWindowRequested(res.newWinTok)
		}
		if res.dlStartTok.Value != 0 {
			if wv4, err := res.wv.QueryInterface4(); err == nil && wv4 != nil {
				wv4.RemoveDownloadStarting(res.dlStartTok)
				wv4.Release()
			}
		}
		if res.procFailedTok.Value != 0 {
			res.wv.RemoveProcessFailed(res.procFailedTok)
		}
		if res.closeReqTok.Value != 0 {
			res.wv.RemoveWindowCloseRequested(res.closeReqTok)
		}
		if res.fullScreenTok.Value != 0 {
			res.wv.RemoveContainsFullScreenElementChanged(res.fullScreenTok)
		}
		res.wv.Release()
	}
	if res.msgH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.msgH))
	}
	if res.resH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.resH))
	}
	if res.navH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.navH))
	}
	if res.navStartH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.navStartH))
	}
	if res.contentH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.contentH))
	}
	if res.newWinH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.newWinH))
	}
	if res.dlStartH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.dlStartH))
	}
	if res.procFailedH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.procFailedH))
	}
	if res.closeReqH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.closeReqH))
	}
	if res.fullScreenH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.fullScreenH))
	}
	if res.compCtrl != nil {
		if res.cursorTok.Value != 0 {
			res.compCtrl.RemoveCursorChanged(res.cursorTok)
		}
		_ = res.compCtrl.PutRootVisualTarget(0)
		res.compCtrl.Release()
	}
	if res.cursorH != 0 {
		syswin32.ComRelease(syswin32.PtrFromUintptr(res.cursorH))
	}
	if res.ctrl != nil {
		_ = res.ctrl.Close()
		res.ctrl.Release()
	}
	if res.dcompWebVisual != nil {
		res.dcompWebVisual.Release()
	}
	if res.dcompRootVisual != nil {
		res.dcompRootVisual.Release()
	}
	if res.dcompTarget != nil {
		res.dcompTarget.Release()
	}
	if res.dcompDevice != nil {
		res.dcompDevice.Release()
	}
	if res.hwnd != 0 {
		hwndRegistryMu.Lock()
		delete(hwndWindows, res.hwnd)
		hwndRegistryMu.Unlock()
		if destroyHWND {
			_, _, _ = syswin32.ProcDestroyWindow.Call(res.hwnd)
		}
	}
	if res.customIcon != 0 {
		syswin32.DestroyHICON(res.customIcon)
	}
}

func (w *Window) initWebView2ControllerOnMain(env *ICoreWebView2Environment) {
	if !w.app.isMainThread() {
		_ = w.app.dispatchMainAsync(func() {
			w.initWebView2ControllerOnMain(env)
		})
		return
	}

	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return
	}
	hwnd := w.hwnd
	wantVis := w.wantVis
	w.mu.Unlock()

	if !syswin32.IsValidWindow(hwnd) {
		err := fmt.Errorf("windows: parent HWND 0x%x is not a valid window before CreateCoreWebView2Controller", hwnd)
		w.app.logger.Error("webview2_invalid_hwnd", "window", w.id, "hwnd", fmt.Sprintf("0x%x", hwnd))
		if w.app.smokeTest {
			w.app.setRunErr(err)
			w.app.Quit()
		}
		return
	}

	if (wantVis || w.app.smokeTest) && !syswin32.IsWindowVisible(hwnd) {
		_, _, _ = syswin32.ProcSetWindowPos.Call(
			hwnd,
			0,
			0, 0, 0, 0,
			SWP_NOSIZE|SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_SHOWWINDOW,
		)
	}

	if w.useDirectComposition {
		if w.tryInitDirectCompositionControllerOnMain(env, hwnd) {
			return
		}
	}

	handler := syswv2.NewControllerCompletedHandler(func(hr uintptr, ctrl *ICoreWebView2Controller) {
		if !SucceededHRESULT(hr) || ctrl == nil {
			w.mu.Lock()
			closed := w.closed
			w.mu.Unlock()
			if IsHarmlessControllerAbort(hr, closed) {
				return
			}
			sessID, hasSess := syswin32.GetCurrentSessionID()
			err := fmt.Errorf("windows: CreateCoreWebView2Controller callback failed: HRESULT 0x%08x (hwnd=0x%x isWindow=%v isVisible=%v hwndTid=%d curTid=%d session=%d)",
				uint32(hr), hwnd, syswin32.IsValidWindow(hwnd), syswin32.IsWindowVisible(hwnd), syswin32.GetWindowThreadID(hwnd), syswin32.GetCurrentThreadID(), sessID)
			w.app.logger.Error("webview2_controller_failed",
				"window", w.id,
				"error", err.Error(),
				"hwnd", fmt.Sprintf("0x%x", hwnd),
				"isWindow", syswin32.IsValidWindow(hwnd),
				"isVisible", syswin32.IsWindowVisible(hwnd),
				"hwndThreadId", syswin32.GetWindowThreadID(hwnd),
				"curThreadId", syswin32.GetCurrentThreadID(),
				"sessionId", sessID,
				"hasSessionId", hasSess,
			)
			if w.app.smokeTest {
				w.app.setRunErr(err)
				w.app.Quit()
			}
			return
		}
		ctrl.AddRef()
		w.attachControllerOnMain(env, ctrl)
	})
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(handler))

	if err := env.CreateCoreWebView2Controller(hwnd, handler); err != nil {
		w.app.logger.Error("webview2_create_controller_failed",
			"window", w.id,
			"hwnd", fmt.Sprintf("0x%x", hwnd),
			"isWindow", syswin32.IsValidWindow(hwnd),
			"error", err.Error(),
		)
		if w.app.smokeTest {
			w.app.setRunErr(err)
			w.app.Quit()
		}
	}
}

func (w *Window) tryInitDirectCompositionControllerOnMain(env *ICoreWebView2Environment, hwnd uintptr) bool {
	env3, err := env.QueryInterface3()
	if err != nil || env3 == nil {
		return false
	}
	defer env3.Release()

	dev, err := syswv2.CreateDCompositionDevice()
	if err != nil {
		w.app.logger.Warn("windows_dcomp_unavailable", "window", w.id, "error", err.Error())
		return false
	}
	target, err := dev.CreateTargetForHwnd(hwnd, true)
	if err != nil {
		dev.Release()
		w.app.logger.Warn("windows_dcomp_target_failed", "window", w.id, "error", err.Error())
		return false
	}
	rootVis, err := dev.CreateVisual()
	if err != nil {
		target.Release()
		dev.Release()
		return false
	}
	wvVis, err := dev.CreateVisual()
	if err != nil {
		rootVis.Release()
		target.Release()
		dev.Release()
		return false
	}
	if err := rootVis.AddVisual(uintptr(unsafe.Pointer(wvVis)), true, 0); err != nil {
		wvVis.Release()
		rootVis.Release()
		target.Release()
		dev.Release()
		return false
	}
	if err := target.SetRoot(rootVis); err != nil {
		wvVis.Release()
		rootVis.Release()
		target.Release()
		dev.Release()
		return false
	}

	handler := syswv2.NewCompositionControllerCompletedHandler(func(hr uintptr, compCtrl *ICoreWebView2CompositionController) {
		if !SucceededHRESULT(hr) || compCtrl == nil {
			wvVis.Release()
			rootVis.Release()
			target.Release()
			dev.Release()
			w.mu.Lock()
			closed := w.closed
			w.mu.Unlock()
			if IsHarmlessControllerAbort(hr, closed) {
				return
			}
			w.app.logger.Warn("webview2_composition_controller_failed", "window", w.id, "hresult", fmt.Sprintf("0x%08x", uint32(hr)))
			// Fall back to standard HWND-hosted controller.
			w.mu.Lock()
			w.useDirectComposition = false
			w.mu.Unlock()
			w.initWebView2ControllerOnMain(env)
			return
		}
		ctrl, qErr := compCtrl.QueryController()
		if qErr != nil || ctrl == nil {
			wvVis.Release()
			rootVis.Release()
			target.Release()
			dev.Release()
			return
		}
		w.mu.Lock()
		if w.closed {
			w.mu.Unlock()
			_ = ctrl.Close()
			ctrl.Release()
			wvVis.Release()
			rootVis.Release()
			target.Release()
			dev.Release()
			return
		}
		w.mu.Unlock()

		compCtrl.AddRef()
		if pErr := compCtrl.PutRootVisualTarget(uintptr(unsafe.Pointer(wvVis))); pErr != nil {
			w.app.logger.Error("webview2_put_root_visual_failed", "window", w.id, "error", pErr.Error())
		}
		_ = dev.Commit()

		cursorHandlerPtr := syswv2.NewCOMHandler(IIDCoreWebView2CursorChangedEventHandler, func(_, _ uintptr) uintptr {
			w.syncCompositionCursorOnMain()
			return HRESULT_S_OK
		})
		cursorTok, curErr := compCtrl.AddCursorChanged(cursorHandlerPtr)
		if curErr != nil {
			syswin32.ComRelease(syswin32.PtrFromUintptr(cursorHandlerPtr))
			cursorHandlerPtr = 0
			cursorTok = EventRegistrationToken{}
		}

		w.mu.Lock()
		if w.closed {
			w.mu.Unlock()
			if cursorTok.Value != 0 {
				compCtrl.RemoveCursorChanged(cursorTok)
			}
			if cursorHandlerPtr != 0 {
				syswin32.ComRelease(syswin32.PtrFromUintptr(cursorHandlerPtr))
			}
			_ = compCtrl.PutRootVisualTarget(0)
			compCtrl.Release()
			_ = ctrl.Close()
			ctrl.Release()
			wvVis.Release()
			rootVis.Release()
			target.Release()
			dev.Release()
			return
		}
		w.compController = compCtrl
		w.cursorToken = cursorTok
		w.cursorHandlerPtr = cursorHandlerPtr
		w.dcompDevice = dev
		w.dcompTarget = target
		w.dcompRootVisual = rootVis
		w.dcompWebVisual = wvVis
		w.mu.Unlock()
		w.attachControllerOnMain(env, ctrl)
	})
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(handler))

	if err := env3.CreateCoreWebView2CompositionController(hwnd, handler); err != nil {
		wvVis.Release()
		rootVis.Release()
		target.Release()
		dev.Release()
		w.mu.Lock()
		closed := w.closed
		w.mu.Unlock()
		if closed || strings.Contains(strings.ToLower(err.Error()), "0x80004004") {
			return true
		}
		w.app.logger.Warn("webview2_create_composition_controller_failed", "window", w.id, "error", err.Error())
		return false
	}
	return true
}

func (w *Window) handleCompositionMouseMessage(hwnd, msg, wParam, lParam uintptr) (uintptr, bool) {
	compCtrl := hold(w, &w.compController)
	if compCtrl == nil {
		return 0, false
	}
	defer compCtrl.Release()
	ev, ok := TranslateWin32MouseMessage(msg, wParam, lParam)
	if !ok {
		return 0, false
	}
	if ev.IsMouseMove {
		w.mu.Lock()
		tracking := w.trackingMouse
		if !tracking {
			w.trackingMouse = true
		}
		w.mu.Unlock()
		if !tracking {
			tme := TRACKMOUSEEVENT{
				CbSize:    uint32(unsafe.Sizeof(TRACKMOUSEEVENT{})),
				DwFlags:   TME_LEAVE,
				HwndTrack: hwnd,
			}
			_, _, _ = syswin32.ProcTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
		}
	} else if ev.IsMouseLeave {
		w.mu.Lock()
		w.trackingMouse = false
		w.mu.Unlock()
	}
	if ev.IsScreenCoords {
		_, _, _ = procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&ev.Point)))
	}
	if ev.IsButtonDown {
		_, _, _ = syswin32.ProcSetCapture.Call(hwnd)
	}
	_ = compCtrl.SendMouseInput(ev.Kind, ev.VirtualKeys, ev.MouseData, ev.Point)
	if ev.IsButtonUp && ev.VirtualKeys&syswv2.CoreWebView2MouseButtonsMask == 0 {
		if captured, _, _ := syswin32.ProcGetCapture.Call(); captured == hwnd {
			_, _, _ = syswin32.ProcReleaseCapture.Call()
		}
	}
	return ev.RetVal, true
}

func (w *Window) handleCompositionSetCursor(hwnd, lParam uintptr) bool {
	if uint16(lParam&0xFFFF) != HTCLIENT {
		return false
	}
	compCtrl := hold(w, &w.compController)
	if compCtrl == nil {
		return false
	}
	defer compCtrl.Release()
	hCursor, err := compCtrl.GetCursor()
	if err != nil || hCursor == 0 {
		return false
	}
	_, _, _ = syswin32.ProcSetCursor.Call(hCursor)
	return true
}

func (w *Window) syncCompositionCursorOnMain() {
	hwnd, err := w.open()
	if err != nil {
		return
	}
	compCtrl := hold(w, &w.compController)
	if compCtrl == nil {
		return
	}
	defer compCtrl.Release()

	hCursor, err := compCtrl.GetCursor()
	if err != nil || hCursor == 0 {
		return
	}
	var pt POINT
	if ok, _, _ := syswin32.ProcGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	if ok, _, _ := procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	var rc RECT
	if ok, _, _ := syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok == 0 {
		return
	}
	if pt.X >= rc.Left && pt.X < rc.Right && pt.Y >= rc.Top && pt.Y < rc.Bottom {
		_, _, _ = syswin32.ProcSetCursor.Call(hCursor)
	}
}

func (w *Window) applyController2BackgroundColorOnMain(ctrl *ICoreWebView2Controller) {
	if ctrl == nil {
		return
	}
	w.mu.Lock()
	hasCustomBG := w.hasCustomBG
	customBG := w.bgColor
	w.mu.Unlock()

	var bg COREWEBVIEW2_COLOR
	apply := false
	if w.transparent {
		bg = COREWEBVIEW2_COLOR{A: 0, R: 0, G: 0, B: 0}
		apply = true
	} else if hasCustomBG {
		bg = customBG
		apply = true
	} else if w.backgroundColor != "" {
		if parsed, ok := WebView2ColorFromHex(w.backgroundColor); ok {
			bg = parsed
			apply = true
		}
	}
	if !apply {
		return
	}
	ctrl2, err := ctrl.QueryInterface2()
	if err != nil || ctrl2 == nil {
		return
	}
	defer ctrl2.Release()
	if err := ctrl2.PutDefaultBackgroundColor(bg); err != nil {
		w.app.logger.Warn("webview2_put_default_background_color_failed", "window", w.id, "error", err.Error())
	}
}

func (w *Window) attachControllerOnMain(env *ICoreWebView2Environment, ctrl *ICoreWebView2Controller) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		_ = ctrl.Close()
		ctrl.Release()
		return
	}
	w.mu.Unlock()

	wv, err := ctrl.GetCoreWebView2()
	if err != nil {
		w.app.logger.Error("webview2_get_core_failed", "window", w.id, "error", err.Error())
		_ = ctrl.Close()
		ctrl.Release()
		if w.app.smokeTest {
			w.app.setRunErr(err)
			w.app.Quit()
		}
		return
	}

	policy := w.app.getIPCPolicy()
	ipcDisabled := w.disableIPC || (policy != nil && !policy.ShouldInjectBridge(w.id))

	settings, sErr := wv.GetSettings()
	if sErr != nil || settings == nil {
		w.app.logger.Error("webview2_get_settings_failed", "window", w.id, "error", fmt.Sprint(sErr))
	} else {
		settings.PutIsScriptEnabled(true)
		settings.PutIsWebMessageEnabled(!ipcDisabled)
		settings.PutAreDefaultScriptDialogsEnabled(true)
		settings.PutAreDevToolsEnabled(true)
		// wry: the status bar (hovered link URL in the bottom-left corner) is browser
		// chrome, not app UI.
		settings.PutIsStatusBarEnabled(false)
		if w.userAgent != "" {
			if s2, s2Err := settings.QuerySettings2(); s2Err == nil && s2 != nil {
				if uaErr := s2.PutUserAgent(w.userAgent); uaErr != nil {
					w.app.logger.Error("webview2_put_user_agent_failed", "window", w.id, "error", uaErr.Error())
				}
				s2.Release()
			}
		}
		settings.Release()
	}

	// Register custom scheme filters (gouri://* and any user-registered schemes).
	w.app.mu.RLock()
	extraScripts := ipc.PrependGlobalTauri(w.app.cfg.App.WithGlobalTauri, w.app.initScripts)
	schemes := make([]string, 0, len(w.app.schemeHandlers)+1)
	seenScheme := make(map[string]struct{})
	for s := range w.app.schemeHandlers {
		schemes = append(schemes, s)
		seenScheme[s] = struct{}{}
	}
	if _, ok := seenScheme["gouri"]; !ok {
		schemes = append(schemes, "gouri")
	}
	w.app.mu.RUnlock()

	for _, s := range schemes {
		if fErr := wv.AddWebResourceRequestedFilter(s+"://*", COREWEBVIEW2_RESOURCE_ALL); fErr != nil {
			w.app.logger.Error("webview2_add_filter_failed", "window", w.id, "scheme", s, "error", fErr.Error())
		}
	}
	if fErr := wv.AddWebResourceRequestedFilter("*", COREWEBVIEW2_RESOURCE_ALL); fErr != nil {
		w.app.logger.Error("webview2_add_filter_failed", "window", w.id, "scheme", "*", "error", fErr.Error())
	}

	resHandlerPtr := syswv2.NewWebResourceRequestedHandler(func(_ *ICoreWebView2, args *ICoreWebView2WebResourceRequestedEventArgs) {
		w.onWebResourceRequested(env, args)
	})
	resTok, rErr := wv.AddWebResourceRequested(resHandlerPtr)
	if rErr != nil {
		w.app.logger.Error("webview2_add_resource_handler_failed", "window", w.id, "error", rErr.Error())
	}

	var (
		msgHandlerPtr uintptr
		msgTok        EventRegistrationToken
	)
	if !ipcDisabled {
		msgHandlerPtr = syswv2.NewWebMessageReceivedHandler(func(_ *ICoreWebView2, args *ICoreWebView2WebMessageReceivedEventArgs) {
			w.onWebMessageReceived(args)
		})
		var mErr error
		msgTok, mErr = wv.AddWebMessageReceived(msgHandlerPtr)
		if mErr != nil {
			w.app.logger.Error("webview2_add_message_handler_failed", "window", w.id, "error", mErr.Error())
		}
	}

	navStartHandlerPtr := syswv2.NewCOMHandler(IIDCoreWebView2NavigationStartingEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
		if argsPtr != 0 {
			args := (*ICoreWebView2NavigationStartingEventArgs)(syswin32.PtrFromUintptr(argsPtr))
			w.onNavigationStarting(args)
		}
		return HRESULT_S_OK
	})
	// ContentLoading fires when a new document is put in the window, before
	// any script of the new document runs.
	contentHandlerPtr := syswv2.NewCOMHandler(IIDCoreWebView2ContentLoadingEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
		if argsPtr != 0 {
			w.htmlDoc.Committed((*ICoreWebView2ContentLoadingEventArgs)(syswin32.PtrFromUintptr(argsPtr)).GetNavigationId())
			w.pageCommitted(wv.GetSource())
		}
		return HRESULT_S_OK
	})
	contentTok, clErr := wv.AddContentLoading(contentHandlerPtr)
	if clErr != nil {
		w.app.logger.Error("webview2_add_content_loading_handler_failed", "window", w.id, "error", clErr.Error())
	}
	navStartTok, nsErr := wv.AddNavigationStarting(navStartHandlerPtr)
	if nsErr != nil {
		w.app.logger.Error("webview2_add_nav_starting_handler_failed", "window", w.id, "error", nsErr.Error())
	}

	newWinHandlerPtr := syswv2.NewCOMHandler(IIDCoreWebView2NewWindowRequestedEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
		if argsPtr != 0 {
			args := (*ICoreWebView2NewWindowRequestedEventArgs)(syswin32.PtrFromUintptr(argsPtr))
			w.onNewWindowRequested(args)
		}
		return HRESULT_S_OK
	})
	newWinTok, nwErr := wv.AddNewWindowRequested(newWinHandlerPtr)
	if nwErr != nil {
		w.app.logger.Error("webview2_add_new_window_handler_failed", "window", w.id, "error", nwErr.Error())
	}

	var (
		dlStartHandlerPtr uintptr
		dlStartTok        EventRegistrationToken
	)
	if wv4, qErr := wv.QueryInterface4(); qErr == nil && wv4 != nil {
		dlStartHandlerPtr = syswv2.NewCOMHandler(IIDCoreWebView2DownloadStartingEventHandler, func(_ uintptr, argsPtr uintptr) uintptr {
			if argsPtr != 0 {
				args := (*ICoreWebView2DownloadStartingEventArgs)(syswin32.PtrFromUintptr(argsPtr))
				w.onDownloadStarting(args)
			}
			return HRESULT_S_OK
		})
		var dsErr error
		dlStartTok, dsErr = wv4.AddDownloadStarting(dlStartHandlerPtr)
		if dsErr != nil {
			w.app.logger.Error("webview2_add_download_handler_failed", "window", w.id, "error", dsErr.Error())
		}
		wv4.Release()
	}

	navHandlerPtr := syswv2.NewNavigationCompletedHandler(func(_ *ICoreWebView2, args *ICoreWebView2NavigationCompletedEventArgs) {
		// Navigations can recreate WebView2's child windows (and their drop targets).
		if dErr := w.installDropTargets(); dErr != nil {
			w.app.logger.Error("windows_drop_target_install_failed", "window", w.id, "error", dErr.Error())
		}
		isSuccess := args.GetIsSuccess()
		errStatus := args.GetWebErrorStatus()
		navID := args.GetNavigationId()
		if !isSuccess {
			w.app.logger.Error("webview2_navigation_completed",
				"window", w.id,
				"isSuccess", isSuccess,
				"webErrorStatus", errStatus,
				"navigationId", navID,
			)
		} else if w.app.traceLifecycle() {
			w.app.logger.Info("webview2_navigation_completed",
				"window", w.id,
				"isSuccess", isSuccess,
				"webErrorStatus", errStatus,
				"navigationId", navID,
			)
		}
		if onLoad := w.app.getOnPageLoad(); onLoad != nil {
			// Skip OPERATION_CANCELED (14, refused by OnNavigation) and
			// CONNECTION_ABORTED (9, aborted/diverted to a download) so we do
			// not report the previous committed page as failed.
			const (
				webErrConnectionAborted = 9
				webErrOperationCanceled = 14
			)
			if !isSuccess && (errStatus == webErrConnectionAborted || errStatus == webErrOperationCanceled) {
				return
			}
			curURL := wv.GetSource()
			if curURL == "" {
				w.mu.Lock()
				curURL = w.lastNavURL
				w.mu.Unlock()
			}
			ev := core.PageLoadEvent{
				WindowLabel: w.id,
				URL:         curURL,
			}
			if isSuccess {
				ev.Event = core.PageLoadFinished
			} else {
				ev.Event = core.PageLoadFailed
				ev.Error = fmt.Sprintf("webview2 error status %d", errStatus)
			}
			callVoidCallbackSafe(w.app.Logger(), "on_page_load_panic", func() {
				onLoad(ev)
			})
		}
	})
	navTok, nErr := wv.AddNavigationCompleted(navHandlerPtr)
	if nErr != nil {
		w.app.logger.Error("webview2_add_nav_handler_failed", "window", w.id, "error", nErr.Error())
	}
	procFailedHandlerPtr := syswv2.NewProcessFailedHandler(func(_ *ICoreWebView2) {
		if w.app != nil {
			if cb := w.app.getOnWebContentProcessTerminate(); cb != nil {
				callVoidCallbackSafe(w.app.Logger(), "on_web_content_process_terminate_panic", func() {
					cb(w.id)
				})
			}
		}
	})
	// DOM window.close() raises WindowCloseRequested; route it through WM_CLOSE so
	// it runs the close-requested flow like the close button (wry does the same).
	closeReqHandlerPtr := syswv2.NewWindowCloseRequestedHandler(func() {
		if hwnd := w.HWND(); hwnd != 0 {
			_, _, _ = syswin32.ProcPostMessageW.Call(hwnd, WM_CLOSE, 0, 0)
		}
	})
	closeReqTok, crErr := wv.AddWindowCloseRequested(closeReqHandlerPtr)
	if crErr != nil {
		w.app.logger.Error("webview2_add_window_close_requested_failed", "window", w.id, "error", crErr.Error())
	}
	fullScreenHandlerPtr := syswv2.NewContainsFullScreenElementChangedHandler(func(sender *ICoreWebView2) {
		if w == nil || w.app == nil || sender == nil {
			return
		}
		w.mu.Lock()
		closed := w.closed || w.hwnd == 0
		w.mu.Unlock()
		if closed {
			return
		}
		contains, err := sender.GetContainsFullScreenElement()
		if err != nil {
			return
		}
		_ = w.SetFullscreen(contains)
	})
	fullScreenTok, fsErr := wv.AddContainsFullScreenElementChanged(fullScreenHandlerPtr)
	if fsErr != nil {
		w.app.logger.Error("webview2_add_contains_fullscreen_element_changed_failed", "window", w.id, "error", fsErr.Error())
	}
	procFailedTok, pfErr := wv.AddProcessFailed(procFailedHandlerPtr)
	if pfErr != nil {
		w.app.logger.Error("webview2_add_process_failed_handler_failed", "window", w.id, "error", pfErr.Error())
	}

	// Inject window label, window.ipc.postMessage, __GOURI_INTERNALS__, __TAURI_INTERNALS__,
	// and any caller-configured init scripts (such as ipc.BridgeScript()) at document creation.
	// User init scripts are installed even without IPC; only the bridge depends on it.
	initScripts := ipc.DocumentStartScripts(w.app.ipcGuard().BootstrapPolicy(), w.id, ipcDisabled, BuildInitScripts(w.id, extraScripts), extraScripts)
	res := windowCOMResources{
		ctrl:          ctrl,
		wv:            wv,
		msgTok:        msgTok,
		resTok:        resTok,
		navTok:        navTok,
		navStartTok:   navStartTok,
		contentTok:    contentTok,
		newWinTok:     newWinTok,
		dlStartTok:    dlStartTok,
		procFailedTok: procFailedTok,
		closeReqTok:   closeReqTok,
		fullScreenTok: fullScreenTok,
		msgH:          msgHandlerPtr,
		resH:          resHandlerPtr,
		navH:          navHandlerPtr,
		navStartH:     navStartHandlerPtr,
		contentH:      contentHandlerPtr,
		newWinH:       newWinHandlerPtr,
		dlStartH:      dlStartHandlerPtr,
		procFailedH:   procFailedHandlerPtr,
		closeReqH:     closeReqHandlerPtr,
		fullScreenH:   fullScreenHandlerPtr,
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		cleanupWin32AndCOM(res, false)
		return
	}
	w.starting = &res
	w.mu.Unlock()

	// The window shows its first page when all scripts are registered: a page that
	// starts to load earlier may run without them, and so without the bridge.
	// Until then the calls of the application wait in the pending fields.
	left := len(initScripts)
	if left == 0 {
		w.showFirstPageOnMain(schemes, 0)
		return
	}
	closed := func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.closed
	}
	registered := func(err error) {
		if err != nil && !closed() {
			w.app.logger.Error("webview2_add_init_script_failed", "window", w.id, "error", err.Error())
		}
		if left--; left == 0 {
			w.showFirstPageOnMain(schemes, len(initScripts))
		}
	}
	wv.AddRef() // closing the window releases the webview, also during the loop
	defer wv.Release()
	for _, script := range initScripts {
		if closed() {
			return
		}
		if err := wv.AddScriptToExecuteOnDocumentCreated(script, registered); err != nil {
			registered(err)
		}
	}
}

// showFirstPageOnMain gives the finished webview to the window and loads what the
// application asked for in the meantime. It does nothing for a closed window.
func (w *Window) showFirstPageOnMain(schemes []string, scripts int) {
	w.mu.Lock()
	if w.closed || w.starting == nil {
		w.mu.Unlock()
		return
	}
	res := *w.starting
	w.starting = nil
	ctrl, wv := res.ctrl, res.wv
	w.controller = ctrl
	w.webView = wv
	w.msgToken = res.msgTok
	w.resToken = res.resTok
	w.navToken = res.navTok
	w.navStartToken = res.navStartTok
	w.contentToken = res.contentTok
	w.newWinToken = res.newWinTok
	w.dlStartToken = res.dlStartTok
	w.procFailedToken = res.procFailedTok
	w.closeReqToken = res.closeReqTok
	w.fullScreenToken = res.fullScreenTok
	w.msgHandlerPtr = res.msgH
	w.resHandlerPtr = res.resH
	w.navHandlerPtr = res.navH
	w.navStartHandlerPtr = res.navStartH
	w.contentHandlerPtr = res.contentH
	w.newWinHandlerPtr = res.newWinH
	w.dlStartHandlerPtr = res.dlStartH
	w.procFailedHandlerPtr = res.procFailedH
	w.closeReqHandlerPtr = res.closeReqH
	w.fullScreenHandlerPtr = res.fullScreenH
	pendingURL := w.pendingURL
	pendingHTML := w.pendingHTML
	hasPendingHTML := w.hasPendingHTML
	pendingEvals := w.pendingEvals
	w.pendingURL = ""
	w.pendingHTML = ""
	w.hasPendingHTML = false
	w.pendingEvals = nil
	hwnd := w.hwnd
	w.mu.Unlock()

	// From here on Close releases the window's references, also from a hook that
	// runs inside one of the calls below. Ours keep both objects valid; calls on a
	// closed controller only fail.
	ctrl.AddRef()
	defer ctrl.Release()
	wv.AddRef()
	defer wv.Release()

	if aErr := attachAcceleratorForwarding(hwnd, ctrl); aErr != nil {
		w.app.logger.Error("webview2_add_accelerator_handler_failed", "window", w.id, "error", aErr.Error())
	}
	// dragDropEnabled false (Tauri dragDropEnabled) leaves drops to WebView2, so
	// HTML5 drag and drop of files inside the page keeps working.
	if w.dragDropEnabled {
		if dErr := disableExternalDrop(ctrl); dErr != nil {
			w.app.logger.Error("webview2_disable_external_drop_failed", "window", w.id, "error", dErr.Error())
		}
	}
	if dErr := w.installDropTargets(); dErr != nil {
		w.app.logger.Error("windows_drop_target_install_failed", "window", w.id, "error", dErr.Error())
	}
	w.applyController2BackgroundColorOnMain(ctrl)
	w.resizeWebViewToClient()
	if _, err := w.open(); err != nil {
		// Closed by a hook meanwhile: drop what was registered after Close cleaned up.
		releaseWindowAccelerators(hwnd)
		releaseDropTargets(hwnd)
		return
	}
	// wry: the web view is visible also while its window is hidden.
	if visErr := ctrl.PutIsVisible(true); visErr != nil {
		w.app.logger.Error("webview2_put_visible_failed", "window", w.id, "error", visErr.Error())
	}
	// wry moves the focus into every new web view it creates as focused, which is
	// Tauri's default. That activates the window, even a hidden one.
	if !w.app.smokeTest {
		w.moveFocusToWebView()
	}
	if _, err := w.open(); err != nil {
		return
	}

	if w.app.traceLifecycle() {
		w.app.logger.Info("webview2_controller_ready",
			"window", w.id,
			"pendingURL", pendingURL,
			"hasPendingHTML", hasPendingHTML,
			"initScripts", scripts,
			"schemes", schemes,
		)
	}

	if hasPendingHTML {
		if w.app.traceLifecycle() {
			w.app.logger.Info("webview2_navigating", "window", w.id, "mode", "html", "bytes", len(pendingHTML))
		}
		w.htmlDoc.Expect()
		if err := wv.NavigateToString(pendingHTML); err != nil {
			w.htmlDoc.Failed()
			w.app.logger.Error("webview2_navigate_html_failed", "window", w.id, "error", err.Error())
		}
	} else if pendingURL != "" {
		if w.app.traceLifecycle() {
			w.app.logger.Info("webview2_navigating", "window", w.id, "url", pendingURL)
		}
		if err := wv.Navigate(pendingURL); err != nil {
			w.app.logger.Error("webview2_navigate_url_failed", "window", w.id, "url", pendingURL, "error", err.Error())
		}
	}
	for _, js := range pendingEvals {
		if err := wv.ExecuteScript(js); err != nil {
			w.app.logger.Error("webview2_pending_eval_failed", "window", w.id, "error", err.Error())
		}
	}
}

func (w *Window) resizeWebViewToClient() {
	hwnd, err := w.open()
	if err != nil {
		return
	}
	ctrl := hold(w, &w.controller)
	if ctrl == nil {
		return
	}
	defer ctrl.Release()
	var rc RECT
	_, _, _ = syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	if rc.Right <= rc.Left {
		rc.Right = rc.Left + 1
	}
	if rc.Bottom <= rc.Top {
		rc.Bottom = rc.Top + 1
	}
	if err := ctrl.PutBounds(rc); err != nil {
		w.app.logger.Error("webview2_put_bounds_failed", "window", w.id, "error", err.Error())
	}
}


// WebViewHWND returns the WebView2 child host HWND (Chrome_WidgetWin_0) when
// present under the top-level window, falling back to the top-level HWND.
func (w *Window) WebViewHWND() uintptr {
	hwnd := w.HWND()
	if hwnd == 0 {
		return 0
	}
	var child uintptr
	_ = w.app.dispatchMainSync(func() {
		cls := syswin32.UTF16Ptr("Chrome_WidgetWin_0")
		child, _, _ = syswin32.ProcFindWindowExW.Call(hwnd, 0, uintptr(unsafe.Pointer(cls)), 0)
		runtime.KeepAlive(cls)
	})
	if child != 0 {
		return child
	}
	return hwnd
}

// AttachChildView reparents childHWND into this window and sets its Z-order
// above or below sibling child windows (with WS_CLIPSIBLINGS enabled).
func (w *Window) AttachChildView(childHWND uintptr, zOrder core.NativeZOrder) error {
	if childHWND == 0 {
		return errors.New("windows: child HWND must not be zero")
	}
	hwnd := w.HWND()
	if hwnd == 0 {
		return ErrWindowClosed
	}
	return w.app.dispatchMainSync(func() {
		style := syswin32.GetWindowLongStyle(childHWND)
		if style&WS_CLIPSIBLINGS == 0 {
			syswin32.SetWindowLongStyle(childHWND, style|WS_CLIPSIBLINGS)
		}
		_, _, _ = syswin32.ProcSetParent.Call(childHWND, hwnd)
		insertAfter := HWND_TOP
		if zOrder == core.NativeZOrderBelow {
			insertAfter = HWND_BOTTOM
		}
		_, _, _ = syswin32.ProcSetWindowPos.Call(childHWND, insertAfter, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE|SWP_FRAMECHANGED)
	})
}

// DetachChildView detaches childHWND from this window on the UI main thread.
func (w *Window) DetachChildView(childHWND uintptr) error {
	if childHWND == 0 {
		return errors.New("windows: child HWND must not be zero")
	}
	if w.HWND() == 0 {
		return ErrWindowClosed
	}
	return w.app.dispatchMainSync(func() {
		_, _, _ = syswin32.ProcSetParent.Call(childHWND, 0)
	})
}

// CompositionDevice returns the IDCompositionDevice* (as uintptr) if DirectComposition is active.
func (w *Window) CompositionDevice() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.dcompDevice == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(w.dcompDevice))
}

// CompositionRootVisual returns the root IDCompositionVisual* (as uintptr) if DirectComposition is active.
func (w *Window) CompositionRootVisual() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.dcompRootVisual == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(w.dcompRootVisual))
}

// CompositionWebViewVisual returns the WebView2 IDCompositionVisual* (as uintptr) if DirectComposition is active.
func (w *Window) CompositionWebViewVisual() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.dcompWebVisual == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(w.dcompWebVisual))
}

// AttachCompositionVisual inserts a caller-owned IDCompositionVisual* below or above
// the WebView2 visual in this window's DirectComposition tree and commits the device.
func (w *Window) AttachCompositionVisual(visual uintptr, zOrder core.NativeZOrder) error {
	if visual == 0 {
		return errors.New("windows: composition visual must not be zero")
	}
	return w.app.onMain(func() error {
		if _, err := w.open(); err != nil {
			return err
		}
		root := hold(w, &w.dcompRootVisual)
		if root == nil {
			return errCompositionInactive
		}
		defer root.Release()
		dev := hold(w, &w.dcompDevice)
		if dev == nil {
			return errCompositionInactive
		}
		defer dev.Release()
		wvVis := hold(w, &w.dcompWebVisual)
		insertAbove := zOrder != core.NativeZOrderBelow
		var ref uintptr
		if wvVis != nil {
			defer wvVis.Release()
			ref = uintptr(unsafe.Pointer(wvVis))
		}
		if err := root.AddVisual(visual, insertAbove, ref); err != nil {
			return err
		}
		return dev.Commit()
	})
}

var errCompositionInactive = errors.New("windows: DirectComposition is not active on this window")

// CommitComposition commits pending DirectComposition visual tree changes.
func (w *Window) CommitComposition() error {
	return w.app.onMain(func() error {
		if _, err := w.open(); err != nil {
			return err
		}
		dev := hold(w, &w.dcompDevice)
		if dev == nil {
			return errCompositionInactive
		}
		defer dev.Release()
		return dev.Commit()
	})
}

// Reload reloads the active document inside WebView2.
func (w *Window) Reload() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()
	return w.app.dispatchMainAsync(func() {
		w.withWebView(func(wv *ICoreWebView2) {
			if err := wv.Reload(); err != nil {
				w.app.logger.Error("webview2_reload_failed", "window", w.id, "error", err.Error())
			}
		})
	})
}


// Eval evaluates JavaScript inside the window's WebView2 instance on the main thread.
// If WebView2 initialization is still in flight, Eval is queued and executed as soon as ready.
func (w *Window) Eval(js string) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	if w.webView == nil {
		w.pendingEvals = append(w.pendingEvals, js)
		w.mu.Unlock()
		return nil
	}
	w.mu.Unlock()

	return w.app.dispatchMainAsync(func() {
		w.withWebView(func(wv *ICoreWebView2) {
			if err := wv.ExecuteScript(js); err != nil {
				w.app.logger.Error("eval_script_failed", "window", w.id, "error", err.Error())
			}
		})
	})
}

// evalEvent sends an event to the page. A page of another site gets it only if
// a capability allows it to listen. The page is looked at when the script is
// passed on, on the UI thread, because the window can have gone elsewhere since.
func (w *Window) evalEvent(js string) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	wv := w.webView
	w.mu.Unlock()
	if wv == nil {
		return nil // no page yet, nobody listens
	}

	return w.app.dispatchMainAsync(func() {
		w.mu.Lock()
		live := !w.closed && w.webView == wv
		w.mu.Unlock()
		if !live || !w.mayReceiveEvents() {
			return
		}
		if err := wv.ExecuteScript(js); err != nil {
			w.app.logger.Error("eval_script_failed", "window", w.id, "error", err.Error())
		}
	})
}

// mayReceiveEvents says in the log once per page that it gets no events.
func (w *Window) mayReceiveEvents() bool {
	page := w.shown.Load()
	if w.app.ipcGuard().MayReceiveEvents(page) {
		return true
	}
	if page != nil && w.warnedPage.Swap(page) != page {
		w.app.Logger().Warn("events_not_sent", "window", w.id, "origin", page.Origin,
			"error", "the page is not the application's own; a capability with \"remote\" and core:event:allow-listen lets it receive events")
	}
	return false
}

// pageCommitted records the page a navigation has just put into the window.
func (w *Window) pageCommitted(url string) {
	w.shown.Store(&ipc.PageCall{Window: w.id, Origin: ipc.OriginFromURL(url), PageURL: url, AppDocument: w.htmlDoc.Current()})
}

// LoadURL navigates the WebView2 instance to rawURL (supports gouri://, http://, https://, file://, about:).
func (w *Window) LoadURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("loadURL: empty URL")
	}
	if _, err := url.Parse(rawURL); err != nil {
		return fmt.Errorf("loadURL: parse %q: %w", rawURL, err)
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	if w.webView == nil {
		w.pendingURL = rawURL
		w.hasPendingHTML = false
		w.pendingHTML = ""
		w.mu.Unlock()
		return nil
	}
	w.mu.Unlock()

	return w.app.dispatchMainAsync(func() {
		if onNav := w.app.getOnNavigation(); onNav != nil {
			req := core.NavigationRequest{
				WindowLabel:    w.id,
				URL:            rawURL,
				IsMainFrame:    true,
				IsNewWindow:    false,
				NavigationType: core.NavigationOther,
			}
			allow := callBoolCallbackSafe(w.app.Logger(), "on_navigation_panic", true, func() bool {
				return onNav(req)
			})
			if !allow {
				w.mu.Lock()
				w.preApprovedNavURL = ""
				w.mu.Unlock()
				return
			}
			w.mu.Lock()
			w.preApprovedNavURL = rawURL
			w.mu.Unlock()
		}
		w.withWebView(func(wv *ICoreWebView2) {
			w.htmlDoc.Cancel()
			if err := wv.Navigate(rawURL); err != nil {
				w.app.logger.Error("load_url_failed", "window", w.id, "url", rawURL, "error", err.Error())
			}
		})
	})
}

// LoadHTML loads an inline HTML string into the WebView2 instance via NavigateToString.
func (w *Window) LoadHTML(html, _ string) error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	if w.webView == nil {
		w.pendingHTML = html
		w.hasPendingHTML = true
		w.pendingURL = ""
		w.mu.Unlock()
		return nil
	}
	w.mu.Unlock()

	return w.app.dispatchMainAsync(func() {
		w.withWebView(func(wv *ICoreWebView2) {
			w.htmlDoc.Expect()
			if err := wv.NavigateToString(html); err != nil {
				w.htmlDoc.Failed()
				w.app.logger.Error("load_html_failed", "window", w.id, "error", err.Error())
			}
		})
	})
}

