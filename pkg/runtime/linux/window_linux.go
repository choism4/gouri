//go:build linux

package linux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/ebitengine/purego"
)

// ErrWindowClosed is returned when operating on a closed Window.
var ErrWindowClosed = errors.New("linux: window is closed")

var (
	_ core.Window               = (*Window)(nil)
	_ core.NativeWindowProvider = (*Window)(nil)
	_ core.WindowReloader       = (*Window)(nil)
)

var (
	scriptMsgTrampolineOnce sync.Once
	scriptMsgTrampoline     uintptr

	destroyTrampolineOnce sync.Once
	destroyTrampoline     uintptr

	deleteEventTrampolineOnce sync.Once
	deleteEventTrampoline     uintptr

	focusInTrampolineOnce sync.Once
	focusInTrampoline     uintptr

	focusOutTrampolineOnce sync.Once
	focusOutTrampoline     uintptr

	configureTrampolineOnce sync.Once
	configureTrampoline     uintptr

	windowStateTrampolineOnce sync.Once
	windowStateTrampoline     uintptr

	scaleFactorTrampolineOnce sync.Once
	scaleFactorTrampoline     uintptr

	dragDataTrampolineOnce sync.Once
	dragDataTrampoline     uintptr

	dragMotionTrampolineOnce sync.Once
	dragMotionTrampoline     uintptr

	dragLeaveTrampolineOnce sync.Once
	dragLeaveTrampoline     uintptr

	dragDropTrampolineOnce sync.Once
	dragDropTrampoline     uintptr

	menuActivateTrampolineOnce sync.Once
	menuActivateTrampoline     uintptr

	decidePolicyTrampolineOnce sync.Once
	decidePolicyTrampoline     uintptr

	loadChangedTrampolineOnce sync.Once
	loadChangedTrampoline     uintptr

	loadFailedTrampolineOnce sync.Once
	loadFailedTrampoline     uintptr

	webProcessTermTrampolineOnce sync.Once
	webProcessTermTrampoline     uintptr

	webContextDLOnce       sync.Once
	dlStartedTrampoline    uintptr
	dlDecideDestTrampoline uintptr
	dlFailedTrampoline     uintptr
	dlFinishedTrampoline   uintptr

	windowRegistryMu sync.RWMutex
	windowNextID     atomic.Uintptr
	windowByID       = make(map[uintptr]*Window)
	windowByWebView  = make(map[uintptr]*Window)

	dlRegistryMu sync.Mutex
	dlStates     = make(map[uintptr]*linuxDownloadState)

	menuActionMu     sync.RWMutex
	menuActionNextID atomic.Uintptr
	menuActions      = make(map[uintptr]menuActionBinding)
)

type linuxDownloadState struct {
	win       *Window
	libs      *nativeLibs
	url       string
	suggested string
	destPath  string
	errMsg    string
	finished  bool
}

type menuActionBinding struct {
	app  *App
	win  *Window
	id   string
	role string
}

func ensureScriptMsgTrampoline() uintptr {
	scriptMsgTrampolineOnce.Do(func() {
		scriptMsgTrampoline = purego.NewCallback(func(_manager uintptr, jsResult uintptr, userData uintptr) {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win == nil || jsResult == 0 {
				return
			}
			raw := extractWebKitScriptMessage(win.libs, jsResult)
			if len(raw) == 0 {
				return
			}
			pageURL := ""
			win.mu.Lock()
			wv := win.webView
			win.mu.Unlock()
			if wv != 0 && win.libs != nil && win.libs.webkitWebViewGetURI != nil {
				pageURL = win.libs.webkitWebViewGetURI(wv)
			}
			origin := ipc.OriginFromURL(pageURL)
			if win.tryHandleMainThreadWindowIPC(raw, origin, pageURL) {
				return
			}
			go win.handleNativeIPCMessage(raw, origin, pageURL)
		})
	})
	return scriptMsgTrampoline
}

func mapWebKitNavigationType(t int32) core.NavigationType {
	switch t {
	case webkitNavigationTypeLinkClicked:
		return core.NavigationLinkClicked
	case webkitNavigationTypeFormSubmitted:
		return core.NavigationFormSubmitted
	case webkitNavigationTypeBackForward:
		return core.NavigationBackForward
	case webkitNavigationTypeReload:
		return core.NavigationReload
	case webkitNavigationTypeFormResubmitted:
		return core.NavigationFormResubmit
	default:
		return core.NavigationOther
	}
}

func ensureDecidePolicyTrampoline() uintptr {
	decidePolicyTrampolineOnce.Do(func() {
		decidePolicyTrampoline = purego.NewCallback(func(_wv, decision, decTypePtr, userData uintptr) uintptr {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win == nil || win.libs == nil || win.app == nil || decision == 0 {
				return 0
			}
			l := win.libs
			decType := int32(uint32(decTypePtr))
			switch decType {
			case webkitPolicyDecisionTypeNavigationAction, webkitPolicyDecisionTypeNewWindowAction:
				onNav := win.app.getOnNavigation()
				if onNav == nil || l.webkitNavigationPolicyDecisionGetNavigationAction == nil ||
					l.webkitNavigationActionGetRequest == nil || l.webkitURIRequestGetURI == nil {
					return 0
				}
				action := l.webkitNavigationPolicyDecisionGetNavigationAction(decision)
				if action == 0 {
					return 0
				}
				req := l.webkitNavigationActionGetRequest(action)
				reqURL := ""
				if req != 0 {
					reqURL = l.webkitURIRequestGetURI(req)
				}
				navType := core.NavigationOther
				if l.webkitNavigationActionGetNavigationType != nil {
					navType = mapWebKitNavigationType(l.webkitNavigationActionGetNavigationType(action))
				}
				navReq := core.NavigationRequest{
					WindowLabel:    win.id,
					URL:            reqURL,
					IsMainFrame:    true,
					IsNewWindow:    decType == webkitPolicyDecisionTypeNewWindowAction,
					NavigationType: navType,
				}
				allow := callBoolCallbackSafe(win.app.Logger(), "on_navigation_panic", true, func() bool {
					return onNav(navReq)
				})
				if !allow && l.webkitPolicyDecisionIgnore != nil {
					l.webkitPolicyDecisionIgnore(decision)
					return 1
				}
				return 0
			case webkitPolicyDecisionTypeResponse:
				if win.app.getOnDownload() != nil && l.webkitResponsePolicyDecisionIsMimeTypeSupported != nil && l.webkitPolicyDecisionDownload != nil {
					if l.webkitResponsePolicyDecisionIsMimeTypeSupported(decision) == 0 {
						l.webkitPolicyDecisionDownload(decision)
						return 1
					}
				}
				return 0
			default:
				return 0
			}
		})
	})
	return decidePolicyTrampoline
}

func ensureLoadChangedTrampoline() uintptr {
	loadChangedTrampolineOnce.Do(func() {
		loadChangedTrampoline = purego.NewCallback(func(wv, loadEventPtr, userData uintptr) {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win == nil || win.app == nil {
				return
			}
			onLoad := win.app.getOnPageLoad()
			if onLoad == nil {
				return
			}
			var evType core.PageLoadEventType
			switch int32(uint32(loadEventPtr)) {
			case webkitLoadStarted:
				evType = core.PageLoadStarted
			case webkitLoadFinished:
				evType = core.PageLoadFinished
			default:
				return
			}
			curURL := ""
			if wv != 0 && win.libs != nil && win.libs.webkitWebViewGetURI != nil {
				curURL = win.libs.webkitWebViewGetURI(wv)
			}
			callVoidCallbackSafe(win.app.Logger(), "on_page_load_panic", func() {
				onLoad(core.PageLoadEvent{
					WindowLabel: win.id,
					URL:         curURL,
					Event:       evType,
				})
			})
		})
	})
	return loadChangedTrampoline
}

func ensureLoadFailedTrampoline() uintptr {
	loadFailedTrampolineOnce.Do(func() {
		loadFailedTrampoline = purego.NewCallback(func(_wv, _loadEventPtr, failingURI, gerrPtr, userData uintptr) uintptr {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win == nil || win.app == nil {
				return 0
			}
			onLoad := win.app.getOnPageLoad()
			if onLoad == nil {
				return 0
			}
			uriStr := ""
			if failingURI != 0 {
				uriStr = cStringToGo((*byte)(ptrFromUintptr(failingURI)))
			}
			errMsg := ""
			errCode := 0
			if gerrPtr != 0 {
				ge := (*gErrorStruct)(ptrFromUintptr(gerrPtr))
				errCode = int(ge.Code)
				if ge.Message != nil {
					errMsg = cStringToGo(ge.Message)
				}
			}
			if errMsg == "" {
				errMsg = "load failed"
			}
			callVoidCallbackSafe(win.app.Logger(), "on_page_load_panic", func() {
				onLoad(core.PageLoadEvent{
					WindowLabel: win.id,
					URL:         uriStr,
					Event:       core.PageLoadFailed,
					Error:       errMsg,
					ErrorCode:   errCode,
				})
			})
			return 0
		})
	})
	return loadFailedTrampoline
}

func ensureWebContextDownloads(l *nativeLibs) {
	if l == nil || l.webkitWebContextGetDefault == nil || l.gSignalConnectData == nil {
		return
	}
	webContextDLOnce.Do(func() {
		dlStartedTrampoline = purego.NewCallback(func(_ctx, dl, _ud uintptr) {
			if dl == 0 || l.webkitDownloadGetWebView == nil {
				return
			}
			wv := l.webkitDownloadGetWebView(dl)
			windowRegistryMu.RLock()
			win := windowByWebView[wv]
			windowRegistryMu.RUnlock()
			if win == nil || win.app == nil || win.app.getOnDownload() == nil {
				return
			}
			dlURL := ""
			if l.webkitDownloadGetRequest != nil && l.webkitURIRequestGetURI != nil {
				if req := l.webkitDownloadGetRequest(dl); req != 0 {
					dlURL = l.webkitURIRequestGetURI(req)
				}
			}
			suggested := ""
			if l.webkitDownloadGetResponse != nil && l.webkitURIResponseGetSuggestedFilename != nil {
				if resp := l.webkitDownloadGetResponse(dl); resp != 0 {
					suggested = l.webkitURIResponseGetSuggestedFilename(resp)
				}
			}
			l.gObjectRef(dl)
			dlRegistryMu.Lock()
			dlStates[dl] = &linuxDownloadState{
				win:       win,
				libs:      l,
				url:       dlURL,
				suggested: suggested,
			}
			dlRegistryMu.Unlock()
			l.gSignalConnectData(dl, "decide-destination", dlDecideDestTrampoline, dl, 0, 0)
			l.gSignalConnectData(dl, "failed", dlFailedTrampoline, dl, 0, 0)
			l.gSignalConnectData(dl, "finished", dlFinishedTrampoline, dl, 0, 0)
		})

		dlDecideDestTrampoline = purego.NewCallback(func(dl, suggestedPtr, _ud uintptr) uintptr {
			dlRegistryMu.Lock()
			st := dlStates[dl]
			dlRegistryMu.Unlock()
			if st == nil || st.win == nil || st.win.app == nil {
				return 0
			}
			onDL := st.win.app.getOnDownload()
			if onDL == nil {
				return 0
			}
			suggested := st.suggested
			if suggestedPtr != 0 {
				if s := cStringToGo((*byte)(ptrFromUintptr(suggestedPtr))); s != "" {
					suggested = s
					st.suggested = s
				}
			}
			decision := callDownloadCallbackSafe(st.win.app.Logger(), "on_download_panic", func() core.DownloadDecision {
				return onDL(core.DownloadEvent{
					Kind:              core.DownloadRequested,
					WindowLabel:       st.win.id,
					URL:               st.url,
					SuggestedFilename: suggested,
				})
			})
			if decision.Cancel {
				if st.libs.webkitDownloadCancel != nil {
					st.libs.webkitDownloadCancel(dl)
				}
				return 1
			}
			if dest := strings.TrimSpace(decision.DestinationPath); dest != "" && st.libs.webkitDownloadSetDestination != nil {
				fileURI := pathToFileURI(dest)
				if st.libs.webkitDownloadSetAllowOverwrite != nil {
					st.libs.webkitDownloadSetAllowOverwrite(dl, 1)
				}
				st.libs.webkitDownloadSetDestination(dl, fileURI)
				st.destPath = dest
				return 1
			}
			return 0
		})

		dlFailedTrampoline = purego.NewCallback(func(dl, gerrPtr, _ud uintptr) {
			dlRegistryMu.Lock()
			st := dlStates[dl]
			dlRegistryMu.Unlock()
			if st == nil {
				return
			}
			if gerrPtr != 0 {
				ge := (*gErrorStruct)(ptrFromUintptr(gerrPtr))
				if ge.Message != nil {
					st.errMsg = cStringToGo(ge.Message)
				}
			}
			if st.errMsg == "" {
				st.errMsg = "download failed"
			}
		})

		dlFinishedTrampoline = purego.NewCallback(func(dl, _ud uintptr) {
			dlRegistryMu.Lock()
			st := dlStates[dl]
			delete(dlStates, dl)
			dlRegistryMu.Unlock()
			if st == nil {
				return
			}
			defer st.libs.gObjectUnref(dl)
			if st.finished || st.win == nil || st.win.app == nil {
				return
			}
			st.finished = true
			destPath := st.destPath
			if destPath == "" && st.libs.webkitDownloadGetDestination != nil {
				destPath = fileURIToPath(st.libs.webkitDownloadGetDestination(dl))
			}
			onDL := st.win.app.getOnDownload()
			if onDL == nil {
				return
			}
			callVoidCallbackSafe(st.win.app.Logger(), "on_download_panic", func() {
				onDL(core.DownloadEvent{
					Kind:              core.DownloadFinished,
					WindowLabel:       st.win.id,
					URL:               st.url,
					SuggestedFilename: st.suggested,
					DestinationPath:   destPath,
					Success:           st.errMsg == "",
					Error:             st.errMsg,
				})
			})
		})

		if webCtx := l.webkitWebContextGetDefault(); webCtx != 0 {
			l.gSignalConnectData(webCtx, "download-started", dlStartedTrampoline, 0, 0, 0)
		}
	})
}

func pathToFileURI(p string) string {
	if strings.HasPrefix(p, "file://") {
		return p
	}
	abs, err := filepath.Abs(p)
	if err == nil {
		p = abs
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(p)}).String()
}

func fileURIToPath(raw string) string {
	if !strings.HasPrefix(raw, "file://") {
		return raw
	}
	if u, err := url.Parse(raw); err == nil && u.Path != "" {
		return u.Path
	}
	return raw
}

func callVoidCallbackSafe(logger interface{ Error(string, ...any) }, event string, fn func()) {
	if fn == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil && logger != nil {
			logger.Error(event, "panic", fmt.Sprintf("%v", r))
		}
	}()
	fn()
}

func callDownloadCallbackSafe(logger interface{ Error(string, ...any) }, event string, fn func() core.DownloadDecision) (res core.DownloadDecision) {
	if fn == nil {
		return res
	}
	defer func() {
		if r := recover(); r != nil {
			if logger != nil {
				logger.Error(event, "panic", fmt.Sprintf("%v", r))
			}
			res = core.DownloadDecision{Cancel: true}
		}
	}()
	return fn()
}

func ensureDestroyTrampoline() uintptr {
	destroyTrampolineOnce.Do(func() {
		destroyTrampoline = purego.NewCallback(func(_widget uintptr, userData uintptr) {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win != nil {
				win.nativeDestroyed.Store(true)
				win.cleanupFromDestroySignal()
			}
		})
	})
	return destroyTrampoline
}

func ensureDeleteEventTrampoline() uintptr {
	deleteEventTrampolineOnce.Do(func() {
		deleteEventTrampoline = purego.NewCallback(func(_widget uintptr, _event uintptr, userData uintptr) uintptr {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win == nil {
				return 0
			}
			allow := true
			if win.app != nil {
				if cb := win.app.getOnWindowCloseRequested(); cb != nil {
					allow = callBoolCallbackSafe(win.app.Logger(), "on_window_close_requested_panic", true, func() bool {
						return cb(win.id)
					})
				}
			}
			if !allow {
				win.emitEvent("tauri://close-requested", map[string]any{"blocked": true})
				return 1 // GDK_EVENT_STOP / TRUE prevents window destruction
			}
			intercepted := win.interceptsClose()
			win.emitEvent("tauri://close-requested", nil)
			if intercepted {
				return 1 // The page decides, with plugin:window|destroy
			}
			return 0 // GDK_EVENT_PROPAGATE / FALSE allows normal close
		})
	})
	return deleteEventTrampoline
}

// interceptsClose reports whether a page takes over the closing of the window: one
// listens for tauri://close-requested of this window (Window::has_js_listener), or
// asked for it with set_close_listener, as pages that use the DOM event do.
func (w *Window) interceptsClose() bool {
	return w.jsCloseListener.Load() ||
		w.app != nil && ipc.HasListenerForNative(&w.app.events, "tauri://close-requested", w.id)
}

func ensureFocusInTrampoline() uintptr {
	focusInTrampolineOnce.Do(func() {
		focusInTrampoline = purego.NewCallback(func(_widget uintptr, _event uintptr, userData uintptr) uintptr {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win != nil {
				win.handleFocusChanged(true)
			}
			return 0
		})
	})
	return focusInTrampoline
}

func ensureFocusOutTrampoline() uintptr {
	focusOutTrampolineOnce.Do(func() {
		focusOutTrampoline = purego.NewCallback(func(_widget uintptr, _event uintptr, userData uintptr) uintptr {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win != nil {
				win.handleFocusChanged(false)
			}
			return 0
		})
	})
	return focusOutTrampoline
}

func ensureConfigureTrampoline() uintptr {
	configureTrampolineOnce.Do(func() {
		configureTrampoline = purego.NewCallback(func(_widget uintptr, eventPtr uintptr, userData uintptr) uintptr {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win != nil && win.maximizeOnFirstConfigure.CompareAndSwap(true, false) {
				// tao does both here, not at creation, to prevent Wayland protocol
				// errors about mismatched xdg_surface buffer sizes.
				if gtkWin, _, ok := win.liveHandles(); ok {
					win.libs.gtkWindowMaximize(gtkWin)
					win.libs.gtkWindowSetResizable(gtkWin, gbool(win.resizableAfterMaximize))
				}
			}
			if win != nil && eventPtr != 0 {
				ev := (*gdkEventConfigure)(ptrFromUintptr(eventPtr))
				x, y, width, height := int(ev.X), int(ev.Y), int(ev.Width), int(ev.Height)
				if gtkWin, _, ok := win.liveHandles(); ok {
					// Report the same inner size InnerSize returns and SetSize
					// takes (the configure size includes client-side shadows).
					if win.libs.gtkWindowGetSize != nil {
						var gw, gh int32
						win.libs.gtkWindowGetSize(gtkWin, &gw, &gh)
						width, height = int(gw), int(gh)
					}
					// tao reports Moved with the frame's root origin (the
					// outer position SetPosition takes), not the client origin.
					if win.libs.gtkWidgetGetWindow != nil && win.libs.gdkWindowGetRootOrigin != nil {
						if gdkWin := win.libs.gtkWidgetGetWindow(gtkWin); gdkWin != 0 {
							var rx, ry int32
							win.libs.gdkWindowGetRootOrigin(gdkWin, &rx, &ry)
							x, y = int(rx), int(ry)
						}
					}
					scale := win.scaleOnMain(gtkWin)
					x, y = logicalToPhysical(x, scale), logicalToPhysical(y, scale)
					width, height = logicalToPhysical(width, scale), logicalToPhysical(height, scale)
				}
				win.handleConfigure(x, y, width, height)
			}
			return 0
		})
	})
	return configureTrampoline
}

func ensureWindowStateTrampoline() uintptr {
	windowStateTrampolineOnce.Do(func() {
		windowStateTrampoline = purego.NewCallback(func(_widget uintptr, eventPtr uintptr, userData uintptr) uintptr {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win != nil && eventPtr != 0 {
				ev := (*gdkEventWindowState)(ptrFromUintptr(eventPtr))
				win.handleWindowState(ev.NewWindowState)
			}
			return 0
		})
	})
	return windowStateTrampoline
}

func ensureScaleFactorTrampoline() uintptr {
	scaleFactorTrampolineOnce.Do(func() {
		scaleFactorTrampoline = purego.NewCallback(func(widget uintptr, _pspec uintptr, userData uintptr) {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win == nil {
				return
			}
			scale := win.scaleOnMain(widget)
			win.handleScaleChanged(scale)
		})
	})
	return scaleFactorTrampoline
}

func lookupWindowByRegID(id uintptr) *Window {
	windowRegistryMu.RLock()
	win := windowByID[id]
	windowRegistryMu.RUnlock()
	return win
}

// dragPosition converts GTK widget coordinates (logical) into the physical
// pixel position carried by tauri://drag-* payloads.
func (w *Window) dragPosition(x, y uintptr) DragDropPosition {
	scale := 1.0
	if _, wv, ok := w.liveHandles(); ok && w.libs.gtkWidgetGetScaleFactor != nil {
		if sf := w.libs.gtkWidgetGetScaleFactor(wv); sf > 0 {
			scale = float64(sf)
		}
	}
	return DragDropPosition{X: float64(int32(uint32(x))) * scale, Y: float64(int32(uint32(y))) * scale}
}

func (w *Window) emitDragEvents(events []dragDropEvent) {
	for _, ev := range events {
		w.emitEvent(ev.Name, ev.Payload)
	}
}

// selectionDataPaths returns the local file paths carried by a GtkSelectionData
// uri-list, or nil when the drag carries something else (text, HTML, images).
func selectionDataPaths(l *nativeLibs, selData uintptr) []string {
	if selData == 0 || l.gtkSelectionDataGetURIs == nil {
		return nil
	}
	strv := l.gtkSelectionDataGetURIs(selData)
	if strv == 0 {
		return nil
	}
	defer l.gStrfreev(strv)
	var raw strings.Builder
	for i := uintptr(0); ; i++ {
		p := *(**byte)(unsafe.Add(ptrFromUintptr(strv), i*unsafe.Sizeof(uintptr(0))))
		if p == nil {
			break
		}
		raw.WriteString(cStringToGo(p))
		raw.WriteString("\n")
	}
	return ParseTextURIList([]byte(raw.String()))
}

// The drag handlers below hook WebKitWebView's own drop target instead of
// replacing it with gtk_drag_dest_set: WebKit registers its full target list
// (HTML, text, images, URIs) and drives HTML5 drag-and-drop inside the page.
// Replacing it limited drops to file URIs and broke in-page drag-and-drop.
func ensureDragDataTrampoline() uintptr {
	dragDataTrampolineOnce.Do(func() {
		dragDataTrampoline = purego.NewCallback(func(_widget, _dragCtx, _x, _y, selData, _info, _ts, userData uintptr) {
			win := lookupWindowByRegID(userData)
			if win == nil || win.libs == nil {
				return
			}
			paths := selectionDataPaths(win.libs, selData)
			win.mu.Lock()
			events := win.drag.dataReceived(paths)
			win.mu.Unlock()
			win.emitDragEvents(events)
		})
	})
	return dragDataTrampoline
}

func ensureDragMotionTrampoline() uintptr {
	dragMotionTrampolineOnce.Do(func() {
		dragMotionTrampoline = purego.NewCallback(func(_widget, _dragCtx, x, y, _ts, userData uintptr) uintptr {
			win := lookupWindowByRegID(userData)
			if win == nil {
				return 0
			}
			pos := win.dragPosition(x, y)
			win.mu.Lock()
			events := win.drag.motion(pos)
			win.mu.Unlock()
			win.emitDragEvents(events)
			return 0 // let WebKit's drop target answer the motion
		})
	})
	return dragMotionTrampoline
}

func ensureDragLeaveTrampoline() uintptr {
	dragLeaveTrampolineOnce.Do(func() {
		dragLeaveTrampoline = purego.NewCallback(func(_widget, _dragCtx, _ts, userData uintptr) {
			win := lookupWindowByRegID(userData)
			if win == nil {
				return
			}
			win.mu.Lock()
			schedule := win.drag.leave()
			win.mu.Unlock()
			if !schedule {
				return
			}
			// GTK emits drag-leave before drag-drop; only a leave that is not
			// followed by a drop in the same main-loop turn is a real leave.
			DispatchMainAsync(func() {
				win.mu.Lock()
				events := win.drag.leaveIdle()
				win.mu.Unlock()
				win.emitDragEvents(events)
			})
		})
	})
	return dragLeaveTrampoline
}

func ensureDragDropTrampoline() uintptr {
	dragDropTrampolineOnce.Do(func() {
		dragDropTrampoline = purego.NewCallback(func(_widget, dragCtx, x, y, ts, userData uintptr) uintptr {
			win := lookupWindowByRegID(userData)
			if win == nil {
				return 0
			}
			pos := win.dragPosition(x, y)
			win.mu.Lock()
			handled, events := win.drag.drop(pos)
			win.mu.Unlock()
			if !handled {
				return 0
			}
			if dragCtx != 0 && win.libs.gdkDropFinish != nil {
				win.libs.gdkDropFinish(dragCtx, 1, uint32(ts))
			}
			win.emitDragEvents(events)
			return 1 // stop WebKit from loading the dropped file as a page
		})
	})
	return dragDropTrampoline
}

func ptrFromUintptr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func ensureMenuActivateTrampoline() uintptr {
	menuActivateTrampolineOnce.Do(func() {
		menuActivateTrampoline = purego.NewCallback(func(_item uintptr, userData uintptr) {
			menuActionMu.RLock()
			binding, ok := menuActions[userData]
			menuActionMu.RUnlock()
			if !ok || binding.app == nil {
				return
			}
			binding.app.dispatchMenuAction(binding)
		})
	})
	return menuActivateTrampoline
}

func extractWebKitScriptMessage(l *nativeLibs, jsResult uintptr) []byte {
	if l == nil || jsResult == 0 {
		return nil
	}
	jscVal := l.webkitJavascriptResultGetJSValue(jsResult)
	if jscVal == 0 {
		return nil
	}
	if l.jscValueIsString(jscVal) != 0 {
		cStr := l.jscValueToString(jscVal)
		if cStr == nil {
			return nil
		}
		s := cStringToGo(cStr)
		l.gFree(unsafe.Pointer(cStr))
		if s == "" {
			return nil
		}
		return []byte(s)
	}
	if l.jscValueToJSON != nil {
		isObj := l.jscValueIsObject != nil && l.jscValueIsObject(jscVal) != 0
		isArr := l.jscValueIsArray != nil && l.jscValueIsArray(jscVal) != 0
		if isObj || isArr {
			cJSON := l.jscValueToJSON(jscVal, 0)
			if cJSON == nil {
				return nil
			}
			raw := []byte(cStringToGo(cJSON))
			l.gFree(unsafe.Pointer(cJSON))
			return validateScriptMessageJSON(raw)
		}
	}
	return nil
}

// Window implements core.Window backed by GTK3 GtkWindow + WebKitGTK WebKitWebView.
type Window struct {
	id         string
	app        *App
	libs       *nativeLibs
	userAgent  string
	disableIPC bool

	mu               sync.Mutex
	closed           bool
	maximized        bool
	minimized        bool
	fullscreen       bool
	focused          bool
	hasFocusState    bool
	hasLastBounds    bool
	lastX, lastY     int
	lastW, lastH     int
	lastScale        float64
	regID            uintptr
	gtkWin           uintptr
	webView          uintptr
	ucc              uintptr
	msgSignalID      uintptr
	destroySigID     uintptr
	winSigIDs        []uintptr
	firstDrawSigID   uintptr // also in winSigIDs

	maximizeOnFirstConfigure atomic.Bool
	resizableAfterMaximize   bool
	webViewSigIDs    []uintptr
	menuActionIDs    []uintptr
	resources        ipc.ResourceTable
	jsCloseListener  atomic.Bool
	destroyedEmitted atomic.Bool
	// alwaysOnTop, notMaximizable and notMinimizable track flags GTK cannot
	// read back (tao keeps the same state). Guarded by mu.
	alwaysOnTop    bool
	notMaximizable bool
	notMinimizable bool
	// nativeDestroyed is set on the GTK main thread by the GtkWindow "destroy"
	// signal. After that the GtkWindow and WebKitWebView pointers are freed
	// and must never be passed to GTK/WebKit again.
	nativeDestroyed atomic.Bool
	// drag is the file drag-and-drop session state, guarded by mu.
	drag dragDropController
}

// liveHandles returns the native GtkWindow and WebKitWebView handles when the
// window is still open. Closures dispatched to the GTK main thread must call it
// when they run instead of using handles captured at dispatch time: the window
// manager (or Close) can destroy the window between dispatch and execution,
// and the captured pointers then refer to freed GObjects.
func (w *Window) liveHandles() (gtkWin, webView uintptr, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.nativeDestroyed.Load() || w.gtkWin == 0 {
		return 0, 0, false
	}
	return w.gtkWin, w.webView, true
}

// ID returns the window label/identifier.
func (w *Window) ID() string {
	return w.id
}

// NativeHandle returns the underlying GtkWindow pointer as uintptr (or 0 if closed).
func (w *Window) NativeHandle() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return w.gtkWin
}

// WebViewHandle returns the underlying WebKitWebView pointer (GtkWidget*) as uintptr (0 if closed).
func (w *Window) WebViewHandle() uintptr {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	return w.webView
}

// XID realizes the GtkWindow if needed and returns its X11 Window XID on X11
// sessions, or 0 on Wayland / headless / closed windows.
func (w *Window) XID() uintptr {
	if w == nil || w.libs == nil {
		return 0
	}
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return 0
	}
	w.mu.Unlock()

	var xid uintptr
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok || w.libs.gtkWidgetGetWindow == nil || w.libs.gdkX11WindowGetXid == nil {
			return
		}
		gdkWin := w.libs.gtkWidgetGetWindow(gtkWin)
		if gdkWin == 0 && w.libs.gtkWidgetRealize != nil {
			w.libs.gtkWidgetRealize(gtkWin)
			gdkWin = w.libs.gtkWidgetGetWindow(gtkWin)
		}
		if gdkWin == 0 {
			return
		}
		// Guard against calling gdk_x11_window_get_xid on a Wayland GdkWindow.
		if w.libs.gdkX11WindowGetType != nil && w.libs.gTypeCheckInstanceIsA != nil {
			x11Type := w.libs.gdkX11WindowGetType()
			if x11Type != 0 && w.libs.gTypeCheckInstanceIsA(gdkWin, x11Type) == 0 {
				return
			}
		}
		xid = w.libs.gdkX11WindowGetXid(gdkWin)
	})
	return xid
}

// WebViewOffset returns the WebKitWebView origin relative to the toplevel GtkWindow
// (e.g., y-offset below a GTK menu bar) and the window's backing scale factor.
func (w *Window) WebViewOffset() (x, y int, scale float64) {
	if w == nil || w.libs == nil {
		return 0, 0, 1.0
	}
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 || w.webView == 0 {
		w.mu.Unlock()
		return 0, 0, 1.0
	}
	w.mu.Unlock()

	scale = 1.0
	DispatchMainSync(func() {
		gtkWin, wv, ok := w.liveHandles()
		if !ok {
			return
		}
		scale = w.scaleOnMain(gtkWin)
		if wv != 0 && w.libs.gtkWidgetTranslateCoordinates != nil {
			var dx, dy int32
			if w.libs.gtkWidgetTranslateCoordinates(wv, gtkWin, 0, 0, &dx, &dy) != 0 {
				x = int(dx)
				y = int(dy)
			}
		}
	})
	return x, y, scale
}

// Reload reloads the active document inside WebKitWebView.
func (w *Window) Reload() error {
	w.mu.Lock()
	if w.closed || w.webView == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	w.runOnMain(func() {
		_, wv, ok := w.liveHandles()
		if !ok || w.libs.webkitWebViewReload == nil {
			return
		}
		w.libs.webkitWebViewReload(wv)
	})
	return nil
}

// SetTitle updates the native GtkWindow title on the main thread.
func (w *Window) SetTitle(title string) {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()

	w.runOnMain(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.gtkWindowSetTitle(gtkWin, title)
	})
}

// SetSize resizes the native GtkWindow's inner (client) area to width x height
// physical pixels on the main thread.
func (w *Window) SetSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()

	w.runOnMain(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		scale := w.scaleOnMain(gtkWin)
		w.libs.gtkWindowResize(gtkWin, physicalToLogical(width, scale), physicalToLogical(height, scale))
	})
}

// Show makes the native GtkWindow visible and brings it to front on the main thread.
func (w *Window) Show() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.gtkWidgetShowAll(gtkWin)
		if w.app == nil || !w.app.smokeTest {
			w.libs.gtkWindowPresent(gtkWin)
		}
	})
	return nil
}

// Focus presents and focuses the native GtkWindow on the main thread.
func (w *Window) Focus() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, wv, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.gtkWidgetShowAll(gtkWin)
		w.libs.gtkWindowPresent(gtkWin)
		if wv != 0 && w.libs.gtkWidgetGrabFocus != nil {
			w.libs.gtkWidgetGrabFocus(wv)
		}
	})
	return nil
}

// Hide hides the native GtkWindow on the main thread.
func (w *Window) Hide() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.gtkWidgetHide(gtkWin)
	})
	return nil
}

// IsVisible reports whether the native GtkWindow is currently visible.
func (w *Window) IsVisible() bool {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return false
	}
	w.mu.Unlock()

	var visible bool
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		visible = w.libs.gtkWidgetGetVisible(gtkWin) != 0
	})
	return visible
}

// SetPosition moves the native GtkWindow's outer frame top-left corner to
// (x, y) physical pixels on the main thread (gtk_window_move positions the
// frame with the default north-west gravity, like tao's set_outer_position).
func (w *Window) SetPosition(x, y int) error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		scale := w.scaleOnMain(gtkWin)
		w.libs.gtkWindowMove(gtkWin, physicalToLogical(x, scale), physicalToLogical(y, scale))
	})
	return nil
}

// StartDragging initiates a native GTK3 window move drag using the current
// pointer coordinates and event timestamp.
func (w *Window) StartDragging() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		if w.libs.gtkWindowBeginMoveDrag == nil {
			return
		}
		var rootX, rootY int32
		if w.libs.gdkDisplayGetDefault != nil &&
			w.libs.gdkDisplayGetDefaultSeat != nil &&
			w.libs.gdkSeatGetPointer != nil &&
			w.libs.gdkDeviceGetPosition != nil {
			if disp := w.libs.gdkDisplayGetDefault(); disp != 0 {
				if seat := w.libs.gdkDisplayGetDefaultSeat(disp); seat != 0 {
					if ptr := w.libs.gdkSeatGetPointer(seat); ptr != 0 {
						var screen uintptr
						w.libs.gdkDeviceGetPosition(ptr, &screen, &rootX, &rootY)
					}
				}
			}
		}
		var ts uint32
		if w.libs.gtkGetCurrentEventTime != nil {
			ts = w.libs.gtkGetCurrentEventTime()
		}
		w.libs.gtkWindowBeginMoveDrag(gtkWin, 1, rootX, rootY, ts)
	})
	return nil
}

// ToggleMaximize toggles the maximized state of the native GtkWindow on the main thread.
func (w *Window) ToggleMaximize() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		isMax := false
		if w.libs.gtkWindowIsMaximized != nil {
			isMax = w.libs.gtkWindowIsMaximized(gtkWin) != 0
		} else {
			w.mu.Lock()
			isMax = w.maximized
			w.mu.Unlock()
		}
		if isMax {
			w.libs.gtkWindowUnmaximize(gtkWin)
			w.mu.Lock()
			w.maximized = false
			w.mu.Unlock()
		} else {
			w.libs.gtkWindowMaximize(gtkWin)
			w.mu.Lock()
			w.maximized = true
			w.mu.Unlock()
		}
	})
	return nil
}

// Minimize iconifies the native GtkWindow on the main thread.
func (w *Window) Minimize() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.minimized = true
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		if w.libs.gtkWindowIconify != nil {
			w.libs.gtkWindowIconify(gtkWin)
		}
	})
	return nil
}

// Unminimize deiconifies the native GtkWindow on the main thread.
func (w *Window) Unminimize() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.minimized = false
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		if w.libs.gtkWindowDeiconify != nil {
			w.libs.gtkWindowDeiconify(gtkWin)
		} else {
			w.libs.gtkWindowPresent(gtkWin)
		}
	})
	return nil
}

// Maximize maximizes the native GtkWindow on the main thread.
func (w *Window) Maximize() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.maximized = true
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.gtkWindowMaximize(gtkWin)
	})
	return nil
}

// Unmaximize restores a maximized GtkWindow on the main thread.
func (w *Window) Unmaximize() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.maximized = false
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.gtkWindowUnmaximize(gtkWin)
	})
	return nil
}

// IsMaximized reports whether the native GtkWindow is currently maximized.
func (w *Window) IsMaximized() bool {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return false
	}
	fallback := w.maximized
	w.mu.Unlock()

	isMax := fallback
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		if w.libs.gtkWindowIsMaximized != nil {
			isMax = w.libs.gtkWindowIsMaximized(gtkWin) != 0
		}
	})
	return isMax
}

// IsMinimized reports whether the native GtkWindow is currently iconified/minimized.
func (w *Window) IsMinimized() bool {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return false
	}
	fallback := w.minimized
	w.mu.Unlock()

	isMin := fallback
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		if w.libs.gtkWidgetGetWindow != nil && w.libs.gdkWindowGetState != nil {
			if gdkWin := w.libs.gtkWidgetGetWindow(gtkWin); gdkWin != 0 {
				min, _, _ := DecodeGDKWindowState(w.libs.gdkWindowGetState(gdkWin))
				isMin = min
			}
		}
	})
	return isMin
}

// IsFullscreen reports whether the native GtkWindow is currently fullscreen.
func (w *Window) IsFullscreen() bool {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return false
	}
	fallback := w.fullscreen
	w.mu.Unlock()

	isFS := fallback
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		if w.libs.gtkWidgetGetWindow != nil && w.libs.gdkWindowGetState != nil {
			if gdkWin := w.libs.gtkWidgetGetWindow(gtkWin); gdkWin != 0 {
				_, _, fs := DecodeGDKWindowState(w.libs.gdkWindowGetState(gdkWin))
				isFS = fs
			}
		}
	})
	return isFS
}

// SetFullscreen enters or exits native GTK3 fullscreen mode.
func (w *Window) SetFullscreen(fullscreen bool) error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.fullscreen = fullscreen
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		if fullscreen {
			if w.libs.gtkWindowFullscreen != nil {
				w.libs.gtkWindowFullscreen(gtkWin)
			}
		} else {
			if w.libs.gtkWindowUnfullscreen != nil {
				w.libs.gtkWindowUnfullscreen(gtkWin)
			}
		}
	})
	return nil
}

// IsFocused reports whether the native GtkWindow is currently active/focused.
func (w *Window) IsFocused() bool {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return false
	}
	fallback := w.focused
	w.mu.Unlock()

	focused := fallback
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		if w.libs.gtkWindowIsActive != nil {
			focused = w.libs.gtkWindowIsActive(gtkWin) != 0
		}
	})
	return focused
}

// InnerSize returns the client area size in physical pixels. It reads
// gtk_window_get_size, the same logical size gtk_window_resize takes, so a
// get -> SetSize round trip is stable (the web view allocation would shrink
// the window by the menu bar height on every round trip).
func (w *Window) InnerSize() (int, int) {
	var width, height int
	w.readGeometry(func(gtkWin uintptr, scale float64) {
		if w.libs.gtkWindowGetSize != nil {
			var gw, gh int32
			w.libs.gtkWindowGetSize(gtkWin, &gw, &gh)
			width, height = logicalToPhysical(int(gw), scale), logicalToPhysical(int(gh), scale)
		}
	})
	return width, height
}

// OuterSize returns the window frame size (including window-manager
// decorations) in physical pixels, from gdk_window_get_frame_extents like tao.
func (w *Window) OuterSize() (int, int) {
	var width, height int
	w.readGeometry(func(gtkWin uintptr, scale float64) {
		if rect, ok := w.frameExtentsOnMain(gtkWin); ok && rect.Width > 0 && rect.Height > 0 {
			width, height = logicalToPhysical(int(rect.Width), scale), logicalToPhysical(int(rect.Height), scale)
			return
		}
		if w.libs.gtkWindowGetSize != nil {
			var gw, gh int32
			w.libs.gtkWindowGetSize(gtkWin, &gw, &gh)
			width, height = logicalToPhysical(int(gw), scale), logicalToPhysical(int(gh), scale)
		}
	})
	return width, height
}

// InnerPosition returns the client area's top-left corner in physical pixels
// relative to the top-left of the primary screen.
func (w *Window) InnerPosition() (int, int) {
	var x, y int
	w.readGeometry(func(gtkWin uintptr, scale float64) {
		if w.libs.gtkWidgetGetWindow != nil && w.libs.gdkWindowGetOrigin != nil {
			if gdkWin := w.libs.gtkWidgetGetWindow(gtkWin); gdkWin != 0 {
				var gx, gy int32
				w.libs.gdkWindowGetOrigin(gdkWin, &gx, &gy)
				x, y = logicalToPhysical(int(gx), scale), logicalToPhysical(int(gy), scale)
				return
			}
		}
		if w.libs.gtkWindowGetPosition != nil {
			var gx, gy int32
			w.libs.gtkWindowGetPosition(gtkWin, &gx, &gy)
			x, y = logicalToPhysical(int(gx), scale), logicalToPhysical(int(gy), scale)
		}
	})
	return x, y
}

// OuterPosition returns the window frame's top-left corner in physical pixels;
// SetPosition takes the same coordinates.
func (w *Window) OuterPosition() (int, int) {
	var x, y int
	w.readGeometry(func(gtkWin uintptr, scale float64) {
		if rect, ok := w.frameExtentsOnMain(gtkWin); ok {
			x, y = logicalToPhysical(int(rect.X), scale), logicalToPhysical(int(rect.Y), scale)
			return
		}
		if w.libs.gtkWindowGetPosition != nil {
			var gx, gy int32
			w.libs.gtkWindowGetPosition(gtkWin, &gx, &gy)
			x, y = logicalToPhysical(int(gx), scale), logicalToPhysical(int(gy), scale)
		}
	})
	return x, y
}

// readGeometry runs fn on the GTK main thread with the live GtkWindow and its
// current scale factor; it does nothing for closed windows.
func (w *Window) readGeometry(fn func(gtkWin uintptr, scale float64)) {
	w.mu.Lock()
	closed := w.closed || w.gtkWin == 0
	w.mu.Unlock()
	if closed {
		return
	}
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		fn(gtkWin, w.scaleOnMain(gtkWin))
	})
}

func (w *Window) frameExtentsOnMain(gtkWin uintptr) (gdkRectangle, bool) {
	var rect gdkRectangle
	if w.libs.gtkWidgetGetWindow == nil || w.libs.gdkWindowGetFrameExtents == nil {
		return rect, false
	}
	gdkWin := w.libs.gtkWidgetGetWindow(gtkWin)
	if gdkWin == 0 {
		return rect, false
	}
	w.libs.gdkWindowGetFrameExtents(gdkWin, &rect)
	return rect, true
}

// scaleOnMain returns the GtkWindow's integer GDK scale factor (1 when unknown).
// Must run on the GTK main thread.
func (w *Window) scaleOnMain(gtkWin uintptr) float64 {
	if gtkWin != 0 && w.libs.gtkWidgetGetScaleFactor != nil {
		if sf := w.libs.gtkWidgetGetScaleFactor(gtkWin); sf > 0 {
			return float64(sf)
		}
	}
	return 1.0
}

// ScaleFactor returns the display scale factor of the native GtkWindow.
func (w *Window) ScaleFactor() float64 {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return 1.0
	}
	w.mu.Unlock()

	scale := 1.0
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		if w.libs.gtkWidgetGetScaleFactor != nil {
			if sf := w.libs.gtkWidgetGetScaleFactor(gtkWin); sf > 0 {
				scale = float64(sf)
			}
		}
	})
	return scale
}

// Center centers the native GtkWindow on screen.
func (w *Window) Center() error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.gtkWindowSetPosition(gtkWin, gtkWinPosCenter)
	})
	return nil
}

// SetResizable enables or disables user resizing of the native GtkWindow.
func (w *Window) SetResizable(resizable bool) error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.gtkWindowSetResizable(gtkWin, gbool(resizable))
	})
	return nil
}

// SetMinSize sets the minimum inner size in physical pixels (0 clears an axis).
func (w *Window) SetMinSize(width, height int) error {
	if width < 0 || height < 0 {
		return fmt.Errorf("linux: min size must be non-negative (%d, %d)", width, height)
	}
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		scale := w.scaleOnMain(gtkWin)
		minW, minH := int32(-1), int32(-1)
		if width > 0 {
			minW = physicalToLogical(width, scale)
		}
		if height > 0 {
			minH = physicalToLogical(height, scale)
		}
		w.libs.gtkWidgetSetSizeRequest(gtkWin, minW, minH)
	})
	return nil
}

// SetTheme sets the GTK3 dark/light theme preference ("dark", "light", or "" for system default).
func (w *Window) SetTheme(theme string) error {
	preferDark, isDefault, err := NormalizeWindowTheme(theme)
	if err != nil {
		return err
	}
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		if w.libs.gtkSettingsGetDefault == nil {
			return
		}
		settings := w.libs.gtkSettingsGetDefault()
		if settings == 0 {
			return
		}
		if isDefault {
			if w.libs.gtkSettingsResetProperty != nil {
				w.libs.gtkSettingsResetProperty(settings, "gtk-application-prefer-dark-theme")
			}
			return
		}
		if w.libs.gObjectSetProperty != nil && w.libs.gValueInit != nil && w.libs.gValueSetBoolean != nil {
			var gv gValue
			w.libs.gValueInit(&gv, gTypeBoolean)
			w.libs.gValueSetBoolean(&gv, gbool(preferDark))
			w.libs.gObjectSetProperty(settings, "gtk-application-prefer-dark-theme", &gv)
			if w.libs.gValueUnset != nil {
				w.libs.gValueUnset(&gv)
			}
		}
	})
	return nil
}

// SetAlwaysOnTop sets whether the native GtkWindow stays above normal windows.
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		if w.libs.gtkWindowSetKeepAbove != nil {
			w.libs.gtkWindowSetKeepAbove(gtkWin, gbool(alwaysOnTop))
			w.mu.Lock()
			w.alwaysOnTop = alwaysOnTop
			w.mu.Unlock()
		}
	})
	return nil
}

// SetDecorations enables or disables native GTK3 window title bar/decorations.
func (w *Window) SetDecorations(decorations bool) error {
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.gtkWindowSetDecorated(gtkWin, gbool(decorations))
	})
	return nil
}

// SetIcon sets the native GTK3 window icon from tightly-packed 32-bit top-down
// RGBA pixel data via gdk_pixbuf_loader and gtk_window_set_icon. Passing
// (nil, 0, 0) clears the window icon.
func (w *Window) SetIcon(rgba []byte, width, height int) error {
	if w == nil {
		return ErrWindowClosed
	}
	if len(rgba) == 0 && width == 0 && height == 0 {
		return w.SetIconBytes(nil)
	}
	pngBytes, err := EncodeIconRGBAToPNG(rgba, width, height)
	if err != nil {
		return err
	}
	return w.SetIconBytes(pngBytes)
}

// SetIconBytes decodes encoded image bytes (such as PNG) with gdk_pixbuf_loader
// and applies the resulting GdkPixbuf to the GtkWindow via gtk_window_set_icon.
// Passing an empty slice clears the window icon.
func (w *Window) SetIconBytes(data []byte) error {
	if w == nil {
		return ErrWindowClosed
	}
	w.mu.Lock()
	if w.closed || w.gtkWin == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	copied := append([]byte(nil), data...)
	var opErr error
	DispatchMainSync(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			opErr = ErrWindowClosed
			return
		}
		opErr = applyGTKWindowIconOnMain(w.libs, gtkWin, copied)
	})
	return opErr
}

func applyGTKWindowIconOnMain(l *nativeLibs, gtkWin uintptr, data []byte) error {
	if l == nil || l.gtkWindowSetIcon == nil {
		return errors.New("linux: gtk_window_set_icon unavailable")
	}
	if len(data) == 0 {
		l.gtkWindowSetIcon(gtkWin, 0)
		return nil
	}
	pixbuf, err := l.pixbufFromBytes(data)
	if err != nil {
		return err
	}
	l.gtkWindowSetIcon(gtkWin, pixbuf)
	l.gObjectUnref(pixbuf)
	return nil
}

// callerWebview is the window as pkg/ipc needs it.
func (w *Window) callerWebview() ipc.CallerWebview {
	c := ipc.CallerWebview{Label: w.id, Resources: &w.resources, Eval: func(js string) error {
		if err := w.Eval(js); err != nil && !errors.Is(err, ErrWindowClosed) {
			return err
		}
		return nil
	}}
	if w.app != nil {
		c.Events = &w.app.events
	}
	return c
}

// emitEvent sends an event about this window: to the listeners for it, in any
// window, and as a DOM event to its own page.
func (w *Window) emitEvent(event string, payload any) {
	w.emitNativeEvent(event, payload, payload)
}

// emitNativeEvent is emitEvent for events whose Tauri payload is not what Gouri
// has always put into the DOM event.
func (w *Window) emitNativeEvent(event string, payload, domPayload any) {
	if w == nil {
		return
	}
	if w.app == nil {
		if js, err := buildEmitJS(event, domPayload); err == nil {
			_ = w.Eval(js)
		}
		return
	}
	_ = w.app.emit(event, payload, domPayload, []*Window{w}, ipc.EventFilterForNative(event, w.id))
}

func (w *Window) handleFocusChanged(focused bool) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	if w.hasFocusState && w.focused == focused {
		w.mu.Unlock()
		return
	}
	w.hasFocusState = true
	w.focused = focused
	w.mu.Unlock()

	if focused {
		w.emitNativeEvent("tauri://focus", nil, true)
	} else {
		w.emitNativeEvent("tauri://blur", nil, false)
	}
	if w.app != nil {
		if cb := w.app.getOnWindowFocusChanged(); cb != nil {
			callVoidCallbackSafe(w.app.Logger(), "on_window_focus_changed_panic", func() {
				cb(w.id, focused)
			})
		}
	}
}

// handleConfigure emits tauri://move and tauri://resize; all values are physical pixels.
func (w *Window) handleConfigure(x, y, width, height int) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	moved := !w.hasLastBounds || w.lastX != x || w.lastY != y
	resized := !w.hasLastBounds || w.lastW != width || w.lastH != height
	w.hasLastBounds = true
	w.lastX, w.lastY = x, y
	w.lastW, w.lastH = width, height
	w.mu.Unlock()

	if moved {
		w.emitEvent("tauri://move", map[string]int{
			"x": x,
			"y": y,
		})
	}
	if resized && width > 0 && height > 0 {
		w.emitEvent("tauri://resize", map[string]int{
			"width":  width,
			"height": height,
		})
		if w.app != nil {
			if cb := w.app.getOnWindowResized(); cb != nil {
				callVoidCallbackSafe(w.app.Logger(), "on_window_resized_panic", func() {
					cb(w.id, width, height)
				})
			}
		}
	}
}

func (w *Window) handleScaleChanged(scale float64) {
	if scale <= 0 {
		return
	}
	w.mu.Lock()
	if w.closed || w.lastScale == scale {
		w.mu.Unlock()
		return
	}
	w.lastScale = scale
	w.mu.Unlock()

	w.emitEvent("tauri://scale-change", map[string]any{
		"scaleFactor": scale,
	})
	if w.app != nil {
		if cb := w.app.getOnWindowDPIChanged(); cb != nil {
			callVoidCallbackSafe(w.app.Logger(), "on_window_dpi_changed_panic", func() {
				cb(w.id, scale)
			})
		}
	}
}

func (w *Window) handleWindowState(state uint32) {
	min, max, fs := DecodeGDKWindowState(state)
	w.mu.Lock()
	if !w.closed {
		w.minimized = min
		w.maximized = max
		w.fullscreen = fs
	}
	w.mu.Unlock()
}

// Eval evaluates JavaScript inside the window's WebKitWebView on the main thread.
func (w *Window) Eval(js string) error {
	w.mu.Lock()
	if w.closed || w.webView == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	w.runOnMain(func() {
		_, wv, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.evalJS(wv, js)
	})
	return nil
}

// LoadURL navigates the WebKitWebView to rawURL (supports http://, https://, gouri://, about:, file://).
func (w *Window) LoadURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("loadURL: empty URL")
	}
	if _, err := url.Parse(rawURL); err != nil {
		return fmt.Errorf("loadURL: parse %q: %w", rawURL, err)
	}

	w.mu.Lock()
	if w.closed || w.webView == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	w.runOnMain(func() {
		_, wv, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.webkitWebViewLoadURI(wv, rawURL)
	})
	return nil
}

// LoadHTML loads an inline HTML string into the WebKitWebView with an optional baseURL.
func (w *Window) LoadHTML(html, baseURL string) error {
	w.mu.Lock()
	if w.closed || w.webView == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.mu.Unlock()

	w.runOnMain(func() {
		_, wv, ok := w.liveHandles()
		if !ok {
			return
		}
		basePtr, keep := goStringToCBytes(baseURL)
		w.libs.webkitWebViewLoadHTML(wv, html, basePtr)
		runtime.KeepAlive(keep)
	})
	return nil
}

func (w *Window) emitDestroyed() {
	if w == nil || !w.destroyedEmitted.CompareAndSwap(false, true) {
		return
	}
	if w.app != nil {
		if cb := w.app.getOnWindowDestroyed(); cb != nil {
			callVoidCallbackSafe(w.app.Logger(), "on_window_destroyed_panic", func() {
				cb(w.id)
			})
		}
		// The DOM event goes to every page with the label; listeners get null and
		// tell windows apart by the target they registered with.
		_ = w.app.emit("tauri://destroyed", nil, map[string]any{"label": w.id}, w.app.windowList(), ipc.EventFilterForNative("tauri://destroyed", w.id))
		w.app.events.RemoveWebview(w.id)
	}
}

// Close closes the native GtkWindow and cleans up WebKitGTK/GObject resources.
func (w *Window) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.mu.Unlock()

	w.emitDestroyed()
	if w.app != nil && w.app.directInflight != nil {
		w.app.directInflight.CancelWindow(w.id)
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	regID := w.regID
	gtkWin := w.gtkWin
	webView := w.webView
	ucc := w.ucc
	msgSig := w.msgSignalID
	destroySig := w.destroySigID
	winSigs := w.winSigIDs
	wvSigs := w.webViewSigIDs
	menuIDs := w.menuActionIDs
	w.gtkWin = 0
	w.webView = 0
	w.ucc = 0
	w.msgSignalID = 0
	w.destroySigID = 0
	w.winSigIDs = nil
	w.webViewSigIDs = nil
	w.menuActionIDs = nil
	w.mu.Unlock()

	remaining := w.app.removeWindow(w)

	w.runOnMain(func() {
		// The registry entry stays until this runs on the main thread so a
		// window-manager destroy that wins the race still reaches the destroy
		// trampoline and marks the native handles as gone.
		if w.nativeDestroyed.Load() {
			cleanupWindowRegistry(regID, webView, menuIDs)
			cleanupGTKWindow(w.libs, 0, 0, ucc, 0, 0, nil, nil, false)
			return
		}
		cleanupGTKWindow(w.libs, gtkWin, webView, ucc, msgSig, destroySig, winSigs, wvSigs, true)
		cleanupWindowRegistry(regID, webView, menuIDs)
	})
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
	return nil
}

// RequestClose asks the window to close through gtk_window_close, which sends
// the same delete-event as the window manager's close button: close-requested
// is emitted and can be prevented. Use Close to destroy without asking.
func (w *Window) RequestClose() error {
	w.mu.Lock()
	closed := w.closed || w.gtkWin == 0
	w.mu.Unlock()
	if closed {
		return ErrWindowClosed
	}
	w.runOnMain(func() {
		gtkWin, _, ok := w.liveHandles()
		if !ok {
			return
		}
		w.libs.gtkWindowClose(gtkWin)
	})
	return nil
}

func (w *Window) cleanupFromDestroySignal() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()

	w.emitDestroyed()
	if w.app != nil && w.app.directInflight != nil {
		w.app.directInflight.CancelWindow(w.id)
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	regID := w.regID
	webView := w.webView
	ucc := w.ucc
	msgSig := w.msgSignalID
	menuIDs := w.menuActionIDs
	w.gtkWin = 0
	w.webView = 0
	w.ucc = 0
	w.msgSignalID = 0
	w.destroySigID = 0
	w.winSigIDs = nil
	w.webViewSigIDs = nil
	w.menuActionIDs = nil
	w.mu.Unlock()

	cleanupWindowRegistry(regID, webView, menuIDs)
	remaining := w.app.removeWindow(w)
	cleanupGTKWindow(w.libs, 0, 0, ucc, msgSig, 0, nil, nil, false)
	if remaining == 0 && w.app.running.Load() {
		w.app.Quit()
	}
}

func cleanupWindowRegistry(regID, webView uintptr, menuIDs []uintptr) {
	if regID != 0 || webView != 0 {
		windowRegistryMu.Lock()
		if regID != 0 {
			delete(windowByID, regID)
		}
		if webView != 0 {
			delete(windowByWebView, webView)
		}
		windowRegistryMu.Unlock()
	}
	if len(menuIDs) > 0 {
		menuActionMu.Lock()
		for _, id := range menuIDs {
			delete(menuActions, id)
		}
		menuActionMu.Unlock()
	}
}

func cleanupGTKWindow(l *nativeLibs, gtkWin, webView, ucc, msgSig, destroySig uintptr, winSigs, wvSigs []uintptr, closeWin bool) {
	if l == nil {
		return
	}
	if ucc != 0 {
		if msgSig != 0 {
			l.gSignalHandlerDisconnect(ucc, msgSig)
			l.webkitUserContentManagerUnregisterScriptMessage(ucc, gouriMessageHandlerName)
		}
		l.gObjectUnref(ucc)
	}
	if webView != 0 {
		for _, sig := range wvSigs {
			if sig != 0 {
				l.gSignalHandlerDisconnect(webView, sig)
			}
		}
	}
	if gtkWin != 0 {
		for _, sig := range winSigs {
			if sig != 0 {
				l.gSignalHandlerDisconnect(gtkWin, sig)
			}
		}
		if destroySig != 0 {
			l.gSignalHandlerDisconnect(gtkWin, destroySig)
		}
		if closeWin {
			if gtkLoopRunning.Load() {
				l.gtkWindowClose(gtkWin)
			} else {
				l.gtkWidgetDestroy(gtkWin)
			}
		}
	}
}

func (w *Window) runOnMain(fn func()) {
	if IsMainThread() || !gtkLoopRunning.Load() {
		fn()
		return
	}
	DispatchMainAsync(fn)
}

func (w *Window) authorizeNativeIPC(raw []byte, origin, pageURL string) (core.InvokeRequest, error) {
	var req core.InvokeRequest
	_ = json.Unmarshal(raw, &req)
	if w.disableIPC {
		return req, fmt.Errorf("%s: ipc permission denied: ipc disabled for window %q", ipc.ErrCodePermissionDenied, w.id)
	}
	var pol *ipc.IPCPolicy
	if w.app != nil {
		pol = w.app.getIPCPolicy()
	}
	// AuthorizeNative rejects remote (non-app) origins unless a capability
	// trusts them explicitly, then applies the capability policy.
	if err := pol.AuthorizeNative(w.id, origin, pageURL, req.Cmd); err != nil {
		return req, fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return req, nil
}

func (w *Window) handleIPCMessage(raw []byte) {
	ctx := ipc.WithWindowLabel(context.Background(), extractWindowLabelFromIPC(raw, w.id))
	if w.disableIPC || (w.app != nil && w.app.getIPCPolicy().IsActive()) {
		if req, authErr := w.authorizeNativeIPC(raw, "", ""); authErr != nil {
			if req.ID != "" {
				w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
			}
			return
		}
		ctx = ipc.WithNativeWindowLabel(ctx, w.id)
	}
	w.dispatchIPCMessage(ctx, raw)
}

func (w *Window) handleNativeIPCMessage(raw []byte, origin, pageURL string) {
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	if req, authErr := w.authorizeNativeIPC(raw, origin, pageURL); authErr != nil {
		w.app.logger.Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", req.Cmd, "error", authErr.Error())
		if req.ID != "" {
			w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
		}
		return
	}

	ctx := ipc.WithNativeWindowLabel(context.Background(), w.id)
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	w.dispatchIPCMessage(ctx, raw)
}

func (w *Window) dispatchIPCMessage(ctx context.Context, raw []byte) {
	ctx = ipc.WithCallerWebview(ctx, w.callerWebview())
	defer func() {
		if r := recover(); r != nil {
			w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
		}
	}()

	var respStore *ipc.ResponseStore
	if w.app != nil && w.app.ipcResponses != nil &&
		ipc.CanUseIPCResponseScheme(ipc.OriginFromContext(ctx), ipc.PageURLFromContext(ctx)) {
		respStore = w.app.ipcResponses
		ctx = ipc.WithResponseStore(ctx, respStore)
	}

	if w.app != nil && w.app.directInflight != nil && w.app.directInflight.HasActive() {
		var meta struct {
			ID  string `json:"id"`
			Cmd string `json:"cmd"`
		}
		if json.Unmarshal(raw, &meta) == nil && meta.ID != "" && meta.Cmd != "" {
			if inflight, claimed := w.app.directInflight.Claim(w.id, meta.ID, meta.Cmd); claimed {
				if entry, ok := inflight.Wait(ctx); ok {
					evalJS := ipc.FormatResolveEntryJSWithStore(meta.ID, entry, respStore)
					if evalErr := w.Eval(evalJS); evalErr != nil && !errors.Is(evalErr, ErrWindowClosed) {
						w.app.logger.Error("ipc_eval_error", "window", w.id, "cmd", meta.Cmd, "error", evalErr.Error())
					}
				}
				return
			}
		}
	}

	if directIPC := w.app.getDirectIPC(); directIPC != nil {
		var envelope struct {
			ID      string            `json:"id"`
			Cmd     string            `json:"cmd"`
			Args    json.RawMessage   `json:"args,omitempty"`
			Headers map[string]string `json:"headers"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			w.app.logger.Error("ipc_decode_error", "window", w.id, "error", err.Error())
			return
		}
		if len(envelope.Headers) > 0 {
			ctx = ipc.WithHeaders(ctx, envelope.Headers)
		}
		resp := directIPC(ctx, core.InvokeRequest{
			ID:   envelope.ID,
			Cmd:  envelope.Cmd,
			Args: envelope.Args,
		})
		w.resolveIPCWithStore(resp, respStore)
		return
	}

	if router := w.app.getRouter(); router != nil {
		evalJS, err := router(ctx, raw)
		if err != nil {
			w.app.logger.Error("ipc_router_error", "window", w.id, "error", err.Error())
			if evalJS == "" {
				var req core.InvokeRequest
				if json.Unmarshal(raw, &req) == nil && req.ID != "" {
					if js, mErr := buildResolveJS(core.NewInvokeErrorResponse(req.ID, err)); mErr == nil {
						evalJS = js
					}
				}
			}
		}
		if evalJS != "" {
			evalJS = ipc.MaybeOffloadResolveJS(evalJS, respStore)
			if evalErr := w.Eval(evalJS); evalErr != nil && !errors.Is(evalErr, ErrWindowClosed) {
				w.app.logger.Error("ipc_eval_error", "window", w.id, "error", evalErr.Error())
			}
		}
		return
	}

	var req core.InvokeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		w.app.logger.Error("ipc_decode_error", "window", w.id, "error", err.Error())
		return
	}

	var resp core.InvokeResponse
	handler := w.app.lookupHandler(req.Cmd)
	if handler != nil {
		data, err := invokeWithRecover(ctx, handler, req.Args)
		if err != nil {
			resp = core.NewInvokeErrorResponse(req.ID, err)
		} else {
			resp = core.NewInvokeResponse(req.ID, ipc.NormalizeNilSlices(data))
		}
	} else if handledResp, handled := w.app.handleBuiltinWindowCommand(w, req); handled {
		resp = handledResp
	} else if handledResp, handled := w.app.handleBuiltinDialogCommand(ctx, w, req); handled {
		resp = handledResp
	} else {
		resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
	}

	w.resolveIPCWithStore(resp, respStore)
}

func encodeLinuxDirectEntry(resp core.InvokeResponse) (ipc.ResponseEntry, error) {
	entry, err := ipc.EncodeDirectResponseEntry(resp)
	if err == nil {
		return entry, nil
	}
	var unsupported *json.UnsupportedValueError
	if resp.OK && resp.Data != nil && errors.As(err, &unsupported) {
		resp.Data = sanitizeNonFiniteJSON(ipc.NormalizeNilSlices(resp.Data))
		return ipc.EncodeDirectResponseEntry(resp)
	}
	return ipc.ResponseEntry{}, err
}

func (w *Window) authorizeDirectIPC(cmd, origin, pageURL string) error {
	if w.disableIPC {
		return fmt.Errorf("%s: ipc permission denied: ipc disabled for window %q", ipc.ErrCodePermissionDenied, w.id)
	}
	var pol *ipc.IPCPolicy
	if w.app != nil {
		pol = w.app.getIPCPolicy()
	}
	if err := pol.AuthorizeNative(w.id, origin, pageURL, cmd); err != nil {
		return fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	return nil
}

func directErrorEntry(errMsg string) ipc.ResponseEntry {
	if errMsg == "" {
		errMsg = "ERR_UNKNOWN: IPC call failed"
	}
	return ipc.ResponseEntry{
		Data:        []byte(errMsg),
		ContentType: "text/plain; charset=utf-8",
		OK:          false,
	}
}

func (w *Window) handleDirectIPCEntry(ctx context.Context, method, rawURL string, reqHeaders map[string]string, reqBody []byte, origin, pageURL string) (entry ipc.ResponseEntry) {
	defer func() {
		if r := recover(); r != nil {
			if w.app != nil {
				w.app.logger.Error("ipc_panic", "window", w.id, "panic", fmt.Sprintf("%v", r))
			}
			entry = directErrorEntry(fmt.Sprintf("%s: handler panic: %v", ipc.ErrCodeHandlerPanic, r))
		}
	}()

	if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodPost) && !strings.EqualFold(method, http.MethodHead) {
		return directErrorEntry(fmt.Sprintf("%s: method %s not allowed", ipc.ErrCodeInvalidArgs, method))
	}

	parsed, _, parseErr := ipc.ParseDirectIPCRequest(method, rawURL, reqHeaders, reqBody)
	if parseErr != nil {
		return directErrorEntry(parseErr.Error())
	}

	if authErr := w.authorizeDirectIPC(parsed.Cmd, origin, pageURL); authErr != nil {
		if w.app != nil {
			w.app.Logger().Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", parsed.Cmd, "error", authErr.Error())
		}
		return directErrorEntry(authErr.Error())
	}

	if ctx == nil {
		ctx = context.Background()
	}
	ctx = ipc.WithNativeWindowLabel(ctx, w.id)
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	return w.app.dispatchDirectIPCEntry(ctx, w, parsed)
}

func (a *App) handleDirectIPCEntry(ctx context.Context, winLabel, method, rawURL string, reqHeaders map[string]string, reqBody []byte, origin, pageURL string) (entry ipc.ResponseEntry) {
	defer func() {
		if r := recover(); r != nil {
			if a != nil && a.logger != nil {
				a.logger.Error("ipc_panic", "window", winLabel, "panic", fmt.Sprintf("%v", r))
			}
			entry = directErrorEntry(fmt.Sprintf("%s: handler panic: %v", ipc.ErrCodeHandlerPanic, r))
		}
	}()

	if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodPost) && !strings.EqualFold(method, http.MethodHead) {
		return directErrorEntry(fmt.Sprintf("%s: method %s not allowed", ipc.ErrCodeInvalidArgs, method))
	}

	parsed, _, parseErr := ipc.ParseDirectIPCRequest(method, rawURL, reqHeaders, reqBody)
	if parseErr != nil {
		return directErrorEntry(parseErr.Error())
	}

	label := strings.TrimSpace(winLabel)
	if label == "" {
		label = parsed.WindowLabel
	}
	if label == "" {
		label = core.DefaultWindowLabel
	}
	if pol := a.getIPCPolicy(); pol != nil {
		if err := pol.AuthorizeNative(label, origin, pageURL, parsed.Cmd); err != nil {
			return directErrorEntry(fmt.Sprintf("%s: %v", ipc.ErrCodePermissionDenied, err))
		}
	} else {
		var nilPol *ipc.IPCPolicy
		if err := nilPol.AuthorizeNative(label, origin, pageURL, parsed.Cmd); err != nil {
			return directErrorEntry(fmt.Sprintf("%s: %v", ipc.ErrCodePermissionDenied, err))
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if winLabel != "" {
		ctx = ipc.WithNativeWindowLabel(ctx, winLabel)
	} else {
		ctx = ipc.WithWindowLabel(ctx, label)
	}
	if origin != "" {
		ctx = ipc.WithOrigin(ctx, origin)
	}
	if pageURL != "" {
		ctx = ipc.WithPageURL(ctx, pageURL)
	}
	return a.dispatchDirectIPCEntry(ctx, nil, parsed)
}

func (a *App) dispatchDirectIPCEntry(ctx context.Context, w *Window, parsed ipc.DirectIPCRequest) ipc.ResponseEntry {
	caller := w
	if caller == nil {
		caller, _ = a.WindowByLabel(ipc.NativeWindowLabelFromContext(ctx))
	}
	if caller != nil {
		ctx = ipc.WithCallerWebview(ctx, caller.callerWebview())
	}
	req := core.InvokeRequest{
		ID:   parsed.ID,
		Cmd:  parsed.Cmd,
		Args: parsed.Args,
	}

	if directIPC := a.getDirectIPC(); directIPC != nil {
		resp := directIPC(ctx, req)
		entry, encErr := encodeLinuxDirectEntry(resp)
		if encErr != nil {
			return directErrorEntry(encErr.Error())
		}
		return entry
	}

	if router := a.getRouter(); router != nil {
		var capture func() (ipc.ResponseEntry, bool)
		ctx, capture = ipc.WithDirectResponseCapture(ctx)
		if a.ipcResponses != nil {
			ctx = ipc.WithResponseStore(ctx, a.ipcResponses)
		}
		winLabel := ipc.WindowLabelFromContext(ctx)
		raw := ipc.BuildRawRequestEnvelope(req.ID, req.Cmd, req.Args, winLabel)
		evalJS, err := router(ctx, raw)
		if entry, captured := capture(); captured {
			return entry
		}
		if err != nil {
			a.logger.Error("ipc_router_error", "window", winLabel, "error", err.Error())
			return directErrorEntry(err.Error())
		}
		if evalJS != "" {
			if entry, ok := ipc.DecodeEvalJSResponse(evalJS, a.ipcResponses); ok {
				return entry
			}
			return directErrorEntry(ipc.ErrCodeInternal + ": unsupported router response on direct IPC")
		}
		return ipc.ResponseEntry{
			Data:        []byte("null"),
			ContentType: "application/json; charset=utf-8",
			OK:          true,
		}
	}

	var resp core.InvokeResponse
	if handler := a.lookupHandler(req.Cmd); handler != nil {
		data, err := invokeWithRecover(ctx, handler, req.Args)
		if err != nil {
			resp = core.NewInvokeErrorResponse(req.ID, err)
		} else {
			resp = core.NewInvokeResponse(req.ID, ipc.NormalizeNilSlices(data))
		}
	} else if w != nil {
		if handledResp, handled := a.handleBuiltinWindowCommand(w, req); handled {
			resp = handledResp
		} else if handledResp, handled := a.handleBuiltinDialogCommand(ctx, w, req); handled {
			resp = handledResp
		} else {
			resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
		}
	} else {
		resp = core.NewInvokeErrorResponse(req.ID, fmt.Errorf("unknown command %q", req.Cmd))
	}

	entry, encErr := encodeLinuxDirectEntry(resp)
	if encErr != nil {
		return directErrorEntry(encErr.Error())
	}
	return entry
}

func (w *Window) resolveIPC(resp core.InvokeResponse) {
	w.resolveIPCWithStore(resp, nil)
}

func (w *Window) resolveIPCWithStore(resp core.InvokeResponse, store *ipc.ResponseStore) {
	if resp.ID == "" {
		return
	}
	evalJS, err := buildResolveJSWithStore(resp, store)
	if err != nil {
		w.app.logger.Error("ipc_encode_error", "window", w.id, "error", err.Error())
		fallback, fErr := buildResolveJS(core.NewInvokeErrorResponse(resp.ID, err))
		if fErr != nil {
			return
		}
		evalJS = fallback
	}
	if err := w.Eval(evalJS); err != nil && !errors.Is(err, ErrWindowClosed) {
		w.app.logger.Error("ipc_eval_error", "window", w.id, "error", err.Error())
	}
}

func (w *Window) tryHandleMainThreadWindowIPC(raw []byte, origin, pageURL string) bool {
	var req core.InvokeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return false
	}
	switch req.Cmd {
	case "plugin:window|start_dragging", "__gouri_internal_start_dragging",
		"plugin:window|toggle_maximize", "plugin:window|internal_toggle_maximize", "__gouri_internal_toggle_maximize":
	default:
		return false
	}
	if _, authErr := w.authorizeNativeIPC(raw, origin, pageURL); authErr != nil {
		w.app.logger.Warn("ipc_permission_denied", "window", w.id, "origin", origin, "cmd", req.Cmd, "error", authErr.Error())
		w.resolveIPC(core.NewInvokeErrorResponse(req.ID, authErr))
		return true
	}
	resp, _ := w.app.handleBuiltinWindowCommand(w, req)
	w.resolveIPC(resp)
	return true
}

func (a *App) createWindowOnMain(opts core.WindowOptions) (*Window, error) {
	var parent *Window
	if opts.Parent != "" {
		var ok bool
		if parent, ok = a.WindowByLabel(opts.Parent); !ok {
			return nil, fmt.Errorf("linux: parent of window %q: window not found", opts.Label)
		}
	}
	a.applyAppIdentity()
	l := a.libs
	if err := ensureGTKInitialized(l); err != nil {
		return nil, err
	}
	// Before anything exists: a window must not open without an option it was asked for.
	for _, flag := range createBehaviourFlags(opts) {
		if err := l.checkBehaviourFlag(flag.name, flag.value); err != nil {
			return nil, fmt.Errorf("window %q: %s: %w", opts.Label, flag.name, err)
		}
	}

	a.mu.RLock()
	schemes := make(map[string]SchemeHandler, len(a.schemeHandlers))
	for k, v := range a.schemeHandlers {
		schemes[k] = v
	}
	initScripts := ipc.PrependGlobalTauri(a.cfg.App.WithGlobalTauri, a.initScripts)
	menuItems := cloneMenuItems(a.menuItems)
	smokeTest := a.smokeTest
	devMode := a.devMode
	defaultUA := a.userAgent
	policy := a.ipcPolicy
	defaultIcon := append([]byte(nil), a.defaultIcon...)
	a.mu.RUnlock()

	for scheme, handler := range schemes {
		if scheme == "gouri" && a.ipcResponses != nil {
			handler = newAppIPCSchemeHandler(a, handler)
		}
		registerSchemeOnWebContext(l, scheme, handler)
	}
	if _, hasGouri := schemes["gouri"]; !hasGouri && a.ipcResponses != nil {
		registerSchemeOnWebContext(l, "gouri", newAppIPCSchemeHandler(a, nil))
	}

	if script := a.mediaBaseInitScript(schemes); script != "" {
		initScripts = append([]string{script}, initScripts...)
	}

	ipcDisabled := opts.DisableIPC || (policy != nil && !policy.ShouldInjectBridge(opts.Label))

	ucc := l.webkitUserContentManagerNew()
	if ucc == 0 {
		return nil, errors.New("linux: webkit_user_content_manager_new returned nil")
	}

	if !ipcDisabled {
		if l.webkitUserContentManagerRegisterScriptMessage(ucc, gouriMessageHandlerName) == 0 {
			l.gObjectUnref(ucc)
			return nil, errors.New("linux: webkit_user_content_manager_register_script_message_handler failed")
		}
	}

	// User init scripts are installed even without IPC; only the bridge depends on it.
	docStart := ipc.DocumentStartScripts(policy, opts.Label, ipcDisabled, buildWindowInitScripts(opts.Label, initScripts), initScripts)
	for _, src := range docStart {
		script := l.webkitUserScriptNew(
			src,
			webkitUserContentInjectTopFrame,
			webkitUserScriptInjectAtDocumentStart,
			0,
			0,
		)
		if script != 0 {
			l.webkitUserContentManagerAddScript(ucc, script)
			l.webkitUserScriptUnref(script)
		}
	}

	webView := l.webkitWebViewNewWithUserContentManager(ucc)
	if webView == 0 {
		if !ipcDisabled {
			l.webkitUserContentManagerUnregisterScriptMessage(ucc, gouriMessageHandlerName)
		}
		l.gObjectUnref(ucc)
		return nil, errors.New("linux: webkit_web_view_new_with_user_content_manager returned nil")
	}

	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = strings.TrimSpace(defaultUA)
	}
	if l.webkitWebViewGetSettings != nil {
		if settings := l.webkitWebViewGetSettings(webView); settings != 0 {
			if l.webkitSettingsSetEnableJavaScript != nil {
				l.webkitSettingsSetEnableJavaScript(settings, 1)
			}
			if l.webkitSettingsSetMediaPlaybackRequiresUserGesture != nil {
				l.webkitSettingsSetMediaPlaybackRequiresUserGesture(settings, 0)
			}
			if ua != "" && l.webkitSettingsSetUserAgent != nil {
				l.webkitSettingsSetUserAgent(settings, ua)
			}
			if devMode && l.webkitSettingsSetEnableDeveloperExtras != nil {
				l.webkitSettingsSetEnableDeveloperExtras(settings, 1)
			}
			if smokeTest && l.webkitSettingsSetHardwareAccelerationPolicy != nil {
				l.webkitSettingsSetHardwareAccelerationPolicy(settings, webkitHardwareAccelerationPolicyNever)
			}
		}
	}

	gtkWin := l.gtkWindowNew(gtkWindowToplevel)
	if gtkWin == 0 {
		if !ipcDisabled {
			l.webkitUserContentManagerUnregisterScriptMessage(ucc, gouriMessageHandlerName)
		}
		l.gObjectUnref(ucc)
		return nil, errors.New("linux: gtk_window_new returned nil")
	}

	l.gtkWindowSetTitle(gtkWin, opts.Title)
	if len(defaultIcon) > 0 {
		if err := applyGTKWindowIconOnMain(l, gtkWin, defaultIcon); err != nil {
			a.logger.Warn("window_icon_apply_failed", "window", opts.Label, "error", err.Error())
		}
	}
	l.gtkWindowSetDefaultSize(gtkWin, int32(opts.Width), int32(opts.Height))
	// A window that opens maximized becomes unresizable only once it is maximized; see
	// maximizeOnFirstConfigure.
	l.gtkWindowSetResizable(gtkWin, gbool(opts.Resizable || opts.Maximized))
	if !opts.IsClosable() {
		if set := l.windowFlags().gtkWindowSetDeletable; set != nil {
			set(gtkWin, 0)
		}
	}
	if pos, ok := opts.Position(); ok {
		l.gtkWindowMove(gtkWin, int32(math.Round(pos.X)), int32(math.Round(pos.Y)))
	} else {
		l.gtkWindowSetPosition(gtkWin, gtkWinPosCenter)
	}

	if opts.MinWidth > 0 || opts.MinHeight > 0 {
		minW := int32(opts.MinWidth)
		minH := int32(opts.MinHeight)
		if minW <= 0 {
			minW = -1
		}
		if minH <= 0 {
			minH = -1
		}
		l.gtkWidgetSetSizeRequest(gtkWin, minW, minH)
	}
	if opts.MaxWidth != nil || opts.MaxHeight != nil {
		// GTK takes the minimum from the size request.
		limit := func(v *float64) int32 {
			if v == nil {
				return 1 << 30
			}
			return int32(math.Round(min(*v, 1<<30)))
		}
		hints := gdkGeometry{maxWidth: limit(opts.MaxWidth), maxHeight: limit(opts.MaxHeight)}
		l.behaviour().gtkWindowSetGeometryHints(gtkWin, 0, &hints, gdkHintMaxSize)
	}
	if parent != nil {
		l.behaviour().gtkWindowSetTransientFor(gtkWin, parent.gtkWin)
	}

	titleBarStyle := strings.ToLower(strings.TrimSpace(opts.TitleBarStyle))
	if !opts.HasDecorations() || titleBarStyle == "overlay" || titleBarStyle == "transparent" || opts.HiddenTitle {
		l.gtkWindowSetDecorated(gtkWin, 0)
	}
	if opts.AlwaysOnBottom {
		l.behaviour().gtkWindowSetKeepBelow(gtkWin, 1)
	}
	if opts.AlwaysOnTop && l.gtkWindowSetKeepAbove != nil {
		l.gtkWindowSetKeepAbove(gtkWin, 1)
	}
	if opts.SkipTaskbar {
		if l.gtkWindowSetSkipTaskbarHint != nil {
			l.gtkWindowSetSkipTaskbarHint(gtkWin, 1)
		}
		if l.gtkWindowSetSkipPagerHint != nil {
			l.gtkWindowSetSkipPagerHint(gtkWin, 1)
		}
	}

	if opts.VisibleOnAllWorkspaces {
		l.behaviour().gtkWindowStick(gtkWin)
	}
	if !opts.IsFocusable() || !opts.IsFocused() {
		l.behaviour().gtkWindowSetAcceptFocus(gtkWin, 0)
	}

	if opts.Transparent {
		if l.gtkWidgetGetScreen != nil && l.gdkScreenGetRGBAVisual != nil && l.gtkWidgetSetVisual != nil {
			if screen := l.gtkWidgetGetScreen(gtkWin); screen != 0 {
				if visual := l.gdkScreenGetRGBAVisual(screen); visual != 0 {
					l.gtkWidgetSetVisual(gtkWin, visual)
				}
			}
		}
		if l.gtkWidgetSetAppPaintable != nil {
			l.gtkWidgetSetAppPaintable(gtkWin, 1)
		}
		if l.webkitWebViewSetBackgroundColor != nil {
			clear := gdkRGBA{Red: 0, Green: 0, Blue: 0, Alpha: 0}
			l.webkitWebViewSetBackgroundColor(webView, &clear)
		}
	} else if bc := strings.TrimSpace(opts.BackgroundColor); bc != "" && l.webkitWebViewSetBackgroundColor != nil {
		if r, g, b, a, ok := core.ParseHexColor(bc); ok {
			rgba := gdkRGBA{
				Red:   float64(r) / 255.0,
				Green: float64(g) / 255.0,
				Blue:  float64(b) / 255.0,
				Alpha: float64(a) / 255.0,
			}
			l.webkitWebViewSetBackgroundColor(webView, &rgba)
		}
	}

	regID := windowNextID.Add(1)
	if regID == 0 {
		regID = windowNextID.Add(1)
	}

	w := &Window{
		id:         opts.Label,
		app:        a,
		libs:       l,
		userAgent:  ua,
		disableIPC: opts.DisableIPC,
		regID:      regID,
		gtkWin:     gtkWin,
		webView:    webView,
		ucc:        ucc,

		alwaysOnTop:    opts.AlwaysOnTop,
		notMaximizable: !opts.IsMaximizable(),
		notMinimizable: !opts.IsMinimizable(),
	}
	if opts.Maximized {
		w.maximizeOnFirstConfigure.Store(true)
		w.resizableAfterMaximize = opts.Resizable
	}
	if !opts.IsMaximizable() || !opts.IsMinimizable() {
		if err := w.applyWMFunctionsOnMain(gtkWin, opts.IsMaximizable(), opts.IsMinimizable()); err != nil {
			a.Logger().Warn("window_wm_functions_unsupported", "label", opts.Label, "error", err)
		}
	}

	if len(menuItems) > 0 && l.gtkMenuBarNew != nil {
		vbox := l.gtkBoxNew(gtkOrientationVertical, 0)
		if vbox != 0 {
			var accelGroup uintptr
			if l.gtkAccelGroupNew != nil && l.gtkWindowAddAccelGroup != nil {
				if accelGroup = l.gtkAccelGroupNew(); accelGroup != 0 {
					l.gtkWindowAddAccelGroup(gtkWin, accelGroup)
					l.gObjectUnref(accelGroup) // the window holds its own reference
				}
			}
			menuBar, actionIDs := a.buildGTKMenuBarOnMain(w, menuItems, accelGroup)
			w.menuActionIDs = actionIDs
			if menuBar != 0 {
				l.gtkBoxPackStart(vbox, menuBar, 0, 0, 0)
			}
			l.gtkBoxPackStart(vbox, webView, 1, 1, 0)
			l.gtkContainerAdd(gtkWin, vbox)
		} else {
			l.gtkContainerAdd(gtkWin, webView)
		}
	} else {
		l.gtkContainerAdd(gtkWin, webView)
	}

	windowRegistryMu.Lock()
	windowByID[regID] = w
	windowByWebView[webView] = w
	windowRegistryMu.Unlock()

	if !ipcDisabled {
		w.msgSignalID = l.gSignalConnectData(
			ucc,
			"script-message-received::"+gouriMessageHandlerName,
			ensureScriptMsgTrampoline(),
			regID,
			0,
			0,
		)
	}
	w.destroySigID = l.gSignalConnectData(
		gtkWin,
		"destroy",
		ensureDestroyTrampoline(),
		regID,
		0,
		0,
	)

	// Connect WebKitGTK navigation, lifecycle, and download signals.
	w.webViewSigIDs = append(w.webViewSigIDs,
		l.gSignalConnectData(webView, "decide-policy", ensureDecidePolicyTrampoline(), regID, 0, 0),
		l.gSignalConnectData(webView, "load-changed", ensureLoadChangedTrampoline(), regID, 0, 0),
		l.gSignalConnectData(webView, "load-failed", ensureLoadFailedTrampoline(), regID, 0, 0),
		l.gSignalConnectData(webView, "web-process-terminated", ensureWebProcessTermTrampoline(), regID, 0, 0),
	)
	ensureWebContextDownloads(l)

	// Connect window lifecycle, focus, geometry, state, and drag-and-drop signals.
	w.winSigIDs = append(w.winSigIDs,
		l.gSignalConnectData(gtkWin, "delete-event", ensureDeleteEventTrampoline(), regID, 0, 0),
		l.gSignalConnectData(gtkWin, "focus-in-event", ensureFocusInTrampoline(), regID, 0, 0),
		l.gSignalConnectData(gtkWin, "focus-out-event", ensureFocusOutTrampoline(), regID, 0, 0),
		l.gSignalConnectData(gtkWin, "configure-event", ensureConfigureTrampoline(), regID, 0, 0),
		l.gSignalConnectData(gtkWin, "window-state-event", ensureWindowStateTrampoline(), regID, 0, 0),
		l.gSignalConnectData(gtkWin, "notify::scale-factor", ensureScaleFactorTrampoline(), regID, 0, 0),
	)
	// File drag-and-drop: observe WebKit's own drop target (see
	// ensureDragDataTrampoline). With dragDropEnabled false the runtime does
	// not observe drags and emits no tauri://drag-* events, like wry without a
	// drag-drop handler; WebKit keeps its drop target, so in-page HTML5
	// drag-and-drop and DOM file drops still work.
	if opts.IsDragDropEnabled() {
		w.webViewSigIDs = append(w.webViewSigIDs,
			l.gSignalConnectData(webView, "drag-data-received", ensureDragDataTrampoline(), regID, 0, 0),
			l.gSignalConnectData(webView, "drag-motion", ensureDragMotionTrampoline(), regID, 0, 0),
			l.gSignalConnectData(webView, "drag-leave", ensureDragLeaveTrampoline(), regID, 0, 0),
			l.gSignalConnectData(webView, "drag-drop", ensureDragDropTrampoline(), regID, 0, 0),
		)
	}

	if opts.IsFocusable() && !opts.IsFocused() {
		// Restore accept-focus after the window has been drawn.
		w.firstDrawSigID = l.gSignalConnectData(gtkWin, "draw", ensureFirstDrawTrampoline(), regID, 0, 0)
		w.winSigIDs = append(w.winSigIDs, w.firstDrawSigID)
	}

	if opts.Theme != "" {
		_ = w.SetTheme(opts.Theme)
	}
	if opts.IsVisible() {
		l.gtkWidgetShowAll(gtkWin)
		if opts.Fullscreen && l.gtkWindowFullscreen != nil {
			l.gtkWindowFullscreen(gtkWin)
		}
	}

	return w, nil
}

func ensureWebProcessTermTrampoline() uintptr {
	webProcessTermTrampolineOnce.Do(func() {
		webProcessTermTrampoline = purego.NewCallback(func(_wv uintptr, _reason uintptr, userData uintptr) {
			windowRegistryMu.RLock()
			win := windowByID[userData]
			windowRegistryMu.RUnlock()
			if win == nil || win.app == nil {
				return
			}
			if cb := win.app.getOnWebContentProcessTerminate(); cb != nil {
				callVoidCallbackSafe(win.app.Logger(), "on_web_content_process_terminate_panic", func() {
					cb(win.id)
				})
			}
		})
	})
	return webProcessTermTrampoline
}

// mediaBaseInitScript starts the media loopback once a window can load
// gouri:// pages (a gouri:// handler is registered) and returns the script
// that hands its base URL to the page. The port and token must be known when
// the page starts, so the server starts with the first such window rather
// than with the first media request; apps without a gouri:// handler never
// open it. When the server cannot start, media keeps its gouri:// URL and the
// failure is logged.
func (a *App) mediaBaseInitScript(schemes map[string]SchemeHandler) string {
	if schemes["gouri"] == nil || a.media == nil {
		return ""
	}
	base, err := a.media.ensureStarted()
	if err != nil {
		a.Logger().Error("media_loopback_unavailable", "error", err)
		return ""
	}
	script, err := mediaBaseScript(base)
	if err != nil {
		a.Logger().Error("media_loopback_unavailable", "error", err)
		return ""
	}
	return script
}
