//go:build darwin && !ios

package darwin

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	wkNavigationActionPolicyCancel   = uintptr(0)
	wkNavigationActionPolicyAllow    = uintptr(1)
	wkNavigationActionPolicyDownload = uintptr(2)
	wkNavigationResponsePolicyCancel = uintptr(0)
	wkNavigationResponsePolicyAllow  = uintptr(1)
	wkNavigationResponsePolicyDL     = uintptr(2)

	nsURLErrorCancelled = -999
)

type objcBlockLiteral struct {
	isa        uintptr
	flags      int32
	reserved   int32
	invoke     uintptr
	descriptor uintptr
}

func ptrFromUintptr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

// invokeObjCBlock invokes an Objective-C block taking one pointer/NSInteger argument
// by reading the Clang Block_literal invoke function pointer at offset 16.
func invokeObjCBlock(block pureobjc.ID, arg uintptr) {
	if block == 0 {
		return
	}
	blk := (*objcBlockLiteral)(ptrFromUintptr(uintptr(block)))
	if blk == nil || blk.invoke == 0 {
		return
	}
	_, _, _ = purego.SyscallN(blk.invoke, uintptr(block), arg)
}

var (
	navDelegateOnce sync.Once
	navDelegateCls  pureobjc.Class
	navDelegateErr  error

	uiDelegateOnce sync.Once
	uiDelegateCls  pureobjc.Class
	uiDelegateErr  error

	dlDelegateOnce sync.Once
	dlDelegateCls  pureobjc.Class
	dlDelegateErr  error

	navDelegateMu      sync.RWMutex
	navDelegateWindows = make(map[pureobjc.ID]*Window)

	uiDelegateMu      sync.RWMutex
	uiDelegateWindows = make(map[pureobjc.ID]*Window)

	dlStateMu sync.RWMutex
	dlStates  = make(map[pureobjc.ID]*darwinDownloadState)
)

type darwinDownloadState struct {
	win       *Window
	delegate  pureobjc.ID
	url       string
	suggested string
	destPath  string
	cancelled bool
}

func mapWKNavigationType(raw int) core.NavigationType {
	switch raw {
	case 0:
		return core.NavigationLinkClicked
	case 1:
		return core.NavigationFormSubmitted
	case 2:
		return core.NavigationBackForward
	case 3:
		return core.NavigationReload
	case 4:
		return core.NavigationFormResubmit
	default:
		return core.NavigationOther
	}
}

func extractNavigationActionInfo(navAction pureobjc.ID) (rawURL string, isMainFrame bool, isNewWindow bool, navType core.NavigationType) {
	navType = core.NavigationOther
	if navAction == 0 {
		return "", true, false, navType
	}
	rawType := int(objc.SendUintptr(navAction, objc.Sel("navigationType")))
	navType = mapWKNavigationType(rawType)

	req := navAction.Send(objc.Sel("request"))
	if req != 0 {
		nsURL := req.Send(objc.Sel("URL"))
		if nsURL != 0 {
			rawURL = objc.GoString(nsURL.Send(objc.Sel("absoluteString")))
		}
	}

	targetFrame := navAction.Send(objc.Sel("targetFrame"))
	if targetFrame == 0 {
		isNewWindow = true
		isMainFrame = true
	} else {
		isMainFrame = objc.SendBool(targetFrame, objc.Sel("isMainFrame"))
	}
	return rawURL, isMainFrame, isNewWindow, navType
}

func extractWebViewURL(wv pureobjc.ID) string {
	if wv == 0 {
		return ""
	}
	nsURL := wv.Send(objc.Sel("URL"))
	if nsURL == 0 {
		return ""
	}
	return objc.GoString(nsURL.Send(objc.Sel("absoluteString")))
}

func extractNSErrorURL(errID pureobjc.ID, fallbackWV pureobjc.ID) string {
	if errID != 0 {
		userInfo := errID.Send(objc.Sel("userInfo"))
		if userInfo != 0 {
			failingStr := userInfo.Send(objc.Sel("objectForKey:"), objc.NSString("NSErrorFailingURLStringKey"))
			if failingStr != 0 {
				if s := objc.GoString(failingStr); s != "" {
					return s
				}
			}
			failingURL := userInfo.Send(objc.Sel("objectForKey:"), objc.NSString("NSErrorFailingURLErrorKey"))
			if failingURL != 0 {
				if s := objc.GoString(failingURL.Send(objc.Sel("absoluteString"))); s != "" {
					return s
				}
			}
		}
	}
	return extractWebViewURL(fallbackWV)
}

func isAttachmentNavigationResponse(navResp pureobjc.ID) bool {
	if navResp == 0 {
		return false
	}
	if objc.RespondsToSelector(navResp, objc.Sel("canShowMIMEType")) && !objc.SendBool(navResp, objc.Sel("canShowMIMEType")) {
		return true
	}
	resp := navResp.Send(objc.Sel("response"))
	if resp == 0 {
		return false
	}
	httpCls := objc.Class("NSHTTPURLResponse")
	if httpCls != 0 && objc.IsKindOfClass(resp, httpCls) {
		valSel := objc.Sel("valueForHTTPHeaderField:")
		if objc.RespondsToSelector(resp, valSel) {
			cd := objc.GoString(resp.Send(valSel, objc.NSString("Content-Disposition")))
			if strings.Contains(strings.ToLower(cd), "attachment") {
				return true
			}
		}
	}
	return false
}

func ensureNavDelegateClass() (pureobjc.Class, error) {
	navDelegateOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			navDelegateErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("WKNavigationDelegate"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriWKNavigationDelegate",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("webView:decidePolicyForNavigationAction:decisionHandler:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _wv pureobjc.ID, navAction pureobjc.ID, decisionHandler pureobjc.ID) {
						policy := wkNavigationActionPolicyAllow
						objc.AutoreleasePool(func() {
							navDelegateMu.RLock()
							win := navDelegateWindows[self]
							navDelegateMu.RUnlock()
							if win == nil {
								return
							}
							rawURL, isMainFrame, isNewWindow, navType := extractNavigationActionInfo(navAction)
							if isNewWindow && win.hasUIDelegate() {
								// Let WKUIDelegate createWebViewWithConfiguration: handle new-window
								// requests once with IsNewWindow=true (covers both <a target="_blank"> and window.open).
								return
							}
							if isMainFrame && rawURL != "" {
								win.setLastNavURL(rawURL)
							}
							if win.app != nil {
								if cb := win.app.getOnNavigation(); cb != nil {
									allow := callBoolCallbackSafe(win.app.Logger(), "on_navigation_panic", true, func() bool {
										return cb(core.NavigationRequest{
											WindowLabel:    win.id,
											URL:            rawURL,
											IsMainFrame:    isMainFrame,
											IsNewWindow:    isNewWindow,
											NavigationType: navType,
										})
									})
									if !allow {
										policy = wkNavigationActionPolicyCancel
									} else if win.app.getOnDownload() != nil && objc.Class("WKDownload") != 0 &&
										objc.RespondsToSelector(navAction, objc.Sel("shouldPerformDownload")) &&
										objc.SendBool(navAction, objc.Sel("shouldPerformDownload")) {
										policy = wkNavigationActionPolicyDownload
									}
								} else if win.app.getOnDownload() != nil && objc.Class("WKDownload") != 0 &&
									objc.RespondsToSelector(navAction, objc.Sel("shouldPerformDownload")) &&
									objc.SendBool(navAction, objc.Sel("shouldPerformDownload")) {
									policy = wkNavigationActionPolicyDownload
								}
							}
						})
						invokeObjCBlock(decisionHandler, policy)
					},
				},
				{
					Cmd: objc.Sel("webView:decidePolicyForNavigationResponse:decisionHandler:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _wv pureobjc.ID, navResp pureobjc.ID, decisionHandler pureobjc.ID) {
						policy := wkNavigationResponsePolicyAllow
						objc.AutoreleasePool(func() {
							navDelegateMu.RLock()
							win := navDelegateWindows[self]
							navDelegateMu.RUnlock()
							if win == nil || win.app == nil {
								return
							}
							if win.app.getOnDownload() != nil && objc.Class("WKDownload") != 0 && isAttachmentNavigationResponse(navResp) {
								policy = wkNavigationResponsePolicyDL
							}
						})
						invokeObjCBlock(decisionHandler, policy)
					},
				},
				{
					Cmd: objc.Sel("webView:didStartProvisionalNavigation:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, wv pureobjc.ID, _nav pureobjc.ID) {
						objc.AutoreleasePool(func() {
							navDelegateMu.RLock()
							win := navDelegateWindows[self]
							navDelegateMu.RUnlock()
							if win == nil || win.app == nil {
								return
							}
							win.loadRequested = false
							cb := win.app.getOnPageLoad()
							if cb == nil {
								return
							}
							u := extractWebViewURL(wv)
							if u == "" {
								u = win.getLastNavURL()
							}
							callPageLoadSafe(win.app, cb, core.PageLoadEvent{
								WindowLabel: win.id,
								URL:         u,
								Event:       core.PageLoadStarted,
							})
						})
					},
				},
				{
					Cmd: objc.Sel("webView:didCommitNavigation:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, wv pureobjc.ID, nav pureobjc.ID) {
						navDelegateMu.RLock()
						win := navDelegateWindows[self]
						navDelegateMu.RUnlock()
						if win != nil {
							win.htmlDoc.Committed(uint64(nav))
							objc.AutoreleasePool(func() { win.pageCommitted(extractWebViewURL(wv)) })
							if nav != 0 && nav == win.htmlNav {
								win.htmlNav = 0
								objc.Release(nav)
							}
						}
					},
				},
				{
					Cmd: objc.Sel("webView:didFinishNavigation:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, wv pureobjc.ID, _nav pureobjc.ID) {
						objc.AutoreleasePool(func() {
							navDelegateMu.RLock()
							win := navDelegateWindows[self]
							navDelegateMu.RUnlock()
							if win == nil || win.app == nil {
								return
							}
							cb := win.app.getOnPageLoad()
							if cb == nil {
								return
							}
							u := extractWebViewURL(wv)
							if u == "" {
								u = win.getLastNavURL()
							}
							callPageLoadSafe(win.app, cb, core.PageLoadEvent{
								WindowLabel: win.id,
								URL:         u,
								Event:       core.PageLoadFinished,
							})
						})
					},
				},
				{
					Cmd: objc.Sel("webView:didFailProvisionalNavigation:withError:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, wv pureobjc.ID, _nav pureobjc.ID, errID pureobjc.ID) {
						handleWKNavigationFailure(self, wv, errID)
					},
				},
				{
					Cmd: objc.Sel("webView:didFailNavigation:withError:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, wv pureobjc.ID, _nav pureobjc.ID, errID pureobjc.ID) {
						handleWKNavigationFailure(self, wv, errID)
					},
				},
				{
					Cmd: objc.Sel("webView:navigationResponse:didBecomeDownload:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _wv pureobjc.ID, _resp pureobjc.ID, download pureobjc.ID) {
						attachDownloadDelegate(self, download)
					},
				},
				{
					Cmd: objc.Sel("webView:navigationAction:didBecomeDownload:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _wv pureobjc.ID, _action pureobjc.ID, download pureobjc.ID) {
						attachDownloadDelegate(self, download)
					},
				},
				{
					Cmd: objc.Sel("webViewWebContentProcessDidTerminate:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _wv pureobjc.ID) {
						objc.AutoreleasePool(func() {
							navDelegateMu.RLock()
							win := navDelegateWindows[self]
							navDelegateMu.RUnlock()
							if win == nil || win.app == nil {
								return
							}
							if cb := win.app.getOnWebContentProcessTerminate(); cb != nil {
								callVoidCallbackSafe(win.app.Logger(), "on_web_content_process_terminate_panic", func() {
									cb(win.id)
								})
							}
						})
					},
				},
			},
		)
		if err != nil {
			navDelegateErr = fmt.Errorf("register GouriWKNavigationDelegate: %w", err)
			return
		}
		navDelegateCls = cls
	})
	return navDelegateCls, navDelegateErr
}

func handleWKNavigationFailure(self, wv, errID pureobjc.ID) {
	objc.AutoreleasePool(func() {
		navDelegateMu.RLock()
		win := navDelegateWindows[self]
		navDelegateMu.RUnlock()
		if win == nil || win.app == nil {
			return
		}
		cb := win.app.getOnPageLoad()
		if cb == nil {
			return
		}
		errCode := 0
		errMsg := ""
		if errID != 0 {
			errCode = int(objc.SendUintptr(errID, objc.Sel("code")))
			domain := objc.GoString(errID.Send(objc.Sel("domain")))
			if errCode == nsURLErrorCancelled && (domain == "" || domain == "NSURLErrorDomain") {
				return
			}
			errMsg = objc.NSErrorString(errID)
		}
		u := extractNSErrorURL(errID, wv)
		if u == "" {
			u = win.getLastNavURL()
		}
		callPageLoadSafe(win.app, cb, core.PageLoadEvent{
			WindowLabel: win.id,
			URL:         u,
			Event:       core.PageLoadFailed,
			Error:       errMsg,
			ErrorCode:   errCode,
		})
	})
}

// openPanelRequest describes a file chooser request from <input type="file">.
type openPanelRequest struct {
	AllowsMultipleSelection bool
	AllowsDirectories       bool
	ParentWindow            pureobjc.ID
}

const nsModalResponseOK = 1

// runOpenPanelOnMain presents a modal NSOpenPanel and returns the chosen NSURLs as
// an NSArray, or 0 when the user cancels. It is a variable so tests can replace
// the modal UI while still exercising WebKit's real file input path.
var runOpenPanelOnMain = func(req openPanelRequest) pureobjc.ID {
	// +[NSOpenPanel openPanel] returns nil when AppKit cannot reach the panel
	// service (e.g. the app bundle was replaced while running); cancel then.
	panel := pureobjc.ID(objc.Class("NSOpenPanel")).Send(objc.Sel("openPanel"))
	if panel == 0 {
		return 0
	}
	panel.Send(objc.Sel("setCanChooseFiles:"), true)
	panel.Send(objc.Sel("setAllowsMultipleSelection:"), req.AllowsMultipleSelection)
	panel.Send(objc.Sel("setCanChooseDirectories:"), req.AllowsDirectories)
	if pureobjc.Send[int](panel, objc.Sel("runModal")) != nsModalResponseOK {
		return 0
	}
	return panel.Send(objc.Sel("URLs"))
}

func callPageLoadSafe(app *App, cb core.PageLoadHandler, ev core.PageLoadEvent) {
	defer func() {
		if r := recover(); r != nil && app != nil {
			app.Logger().Error("on_page_load_panic", "window", ev.WindowLabel, "panic", fmt.Sprintf("%v", r))
		}
	}()
	cb(ev)
}

func callDownloadSafe(app *App, cb core.DownloadHandler, ev core.DownloadEvent) (dec core.DownloadDecision) {
	defer func() {
		if r := recover(); r != nil && app != nil {
			app.Logger().Error("on_download_panic", "window", ev.WindowLabel, "panic", fmt.Sprintf("%v", r))
			dec = core.DownloadDecision{}
		}
	}()
	return cb(ev)
}

func ensureUIDelegateClass() (pureobjc.Class, error) {
	uiDelegateOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			uiDelegateErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("WKUIDelegate"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriWKUIDelegate",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					// <input type="file"> does nothing in WKWebView on macOS unless the UI
					// delegate presents a panel (wry wry_web_view_ui_delegate.rs
					// run_file_upload_panel).
					Cmd: objc.Sel("webView:runOpenPanelWithParameters:initiatedByFrame:completionHandler:"),
					Fn: func(_self pureobjc.ID, _cmd pureobjc.SEL, wv pureobjc.ID, params pureobjc.ID, _frame pureobjc.ID, completionHandler pureobjc.ID) {
						objc.AutoreleasePool(func() {
							var urls pureobjc.ID
							defer func() { invokeObjCBlock(completionHandler, uintptr(urls)) }()
							req := openPanelRequest{
								AllowsMultipleSelection: objc.RespondsToSelector(params, objc.Sel("allowsMultipleSelection")) && objc.SendBool(params, objc.Sel("allowsMultipleSelection")),
								AllowsDirectories:       objc.RespondsToSelector(params, objc.Sel("allowsDirectories")) && objc.SendBool(params, objc.Sel("allowsDirectories")),
							}
							if wv != 0 {
								req.ParentWindow = wv.Send(objc.Sel("window"))
							}
							urls = runOpenPanelOnMain(req)
						})
					},
				},
				{
					Cmd: objc.Sel("webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _wv pureobjc.ID, _cfg pureobjc.ID, navAction pureobjc.ID, _features pureobjc.ID) pureobjc.ID {
						objc.AutoreleasePool(func() {
							uiDelegateMu.RLock()
							win := uiDelegateWindows[self]
							uiDelegateMu.RUnlock()
							if win == nil || win.app == nil {
								return
							}
							if cb := win.app.getOnNavigation(); cb != nil {
								rawURL, _, _, navType := extractNavigationActionInfo(navAction)
								callBoolCallbackSafe(win.app.Logger(), "on_navigation_new_window_panic", false, func() bool {
									return cb(core.NavigationRequest{
										WindowLabel:    win.id,
										URL:            rawURL,
										IsMainFrame:    true,
										IsNewWindow:    true,
										NavigationType: navType,
									})
								})
							}
						})
						return 0
					},
				},
			},
		)
		if err != nil {
			uiDelegateErr = fmt.Errorf("register GouriWKUIDelegate: %w", err)
			return
		}
		uiDelegateCls = cls
	})
	return uiDelegateCls, uiDelegateErr
}

func ensureDownloadDelegateClass() (pureobjc.Class, error) {
	dlDelegateOnce.Do(func() {
		if err := objc.LoadFrameworks(); err != nil {
			dlDelegateErr = err
			return
		}
		var protocols []*pureobjc.Protocol
		if proto := pureobjc.GetProtocol("WKDownloadDelegate"); proto != nil {
			protocols = append(protocols, proto)
		}
		cls, err := pureobjc.RegisterClass(
			"GouriWKDownloadDelegate",
			pureobjc.GetClass("NSObject"),
			protocols,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("download:decideDestinationUsingResponse:suggestedFilename:completionHandler:"),
					Fn: func(_self pureobjc.ID, _cmd pureobjc.SEL, download pureobjc.ID, response pureobjc.ID, suggestedID pureobjc.ID, completionHandler pureobjc.ID) {
						objc.AutoreleasePool(func() {
							var destNSURL pureobjc.ID
							defer func() {
								invokeObjCBlock(completionHandler, uintptr(destNSURL))
								if destNSURL == 0 {
									cleanupDownloadState(download)
								}
							}()

							dlStateMu.RLock()
							st := dlStates[download]
							dlStateMu.RUnlock()
							if st == nil || st.win == nil || st.win.app == nil {
								return
							}

							suggested := objc.GoString(suggestedID)
							rawURL := ""
							if origReq := download.Send(objc.Sel("originalRequest")); origReq != 0 {
								if u := origReq.Send(objc.Sel("URL")); u != 0 {
									rawURL = objc.GoString(u.Send(objc.Sel("absoluteString")))
								}
							}
							if rawURL == "" && response != 0 {
								if u := response.Send(objc.Sel("URL")); u != 0 {
									rawURL = objc.GoString(u.Send(objc.Sel("absoluteString")))
								}
							}

							var dec core.DownloadDecision
							if cb := st.win.app.getOnDownload(); cb != nil {
								dec = callDownloadSafe(st.win.app, cb, core.DownloadEvent{
									Kind:              core.DownloadRequested,
									WindowLabel:       st.win.id,
									URL:               rawURL,
									SuggestedFilename: suggested,
								})
							}

							dlStateMu.Lock()
							st.url = rawURL
							st.suggested = suggested
							if dec.Cancel {
								st.cancelled = true
								dlStateMu.Unlock()
								return
							}
							destPath := strings.TrimSpace(dec.DestinationPath)
							if destPath == "" {
								destPath = defaultDownloadDestination(suggested)
							}
							st.destPath = destPath
							dlStateMu.Unlock()

							if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
								st.win.app.Logger().Error("download_mkdir_failed", "path", destPath, "error", err.Error())
								return
							}
							destNSURL = pureobjc.ID(objc.Class("NSURL")).Send(objc.Sel("fileURLWithPath:"), objc.NSString(destPath))
						})
					},
				},
				{
					Cmd: objc.Sel("downloadDidFinish:"),
					Fn: func(_self pureobjc.ID, _cmd pureobjc.SEL, download pureobjc.ID) {
						objc.AutoreleasePool(func() {
							st := cleanupDownloadState(download)
							if st == nil || st.win == nil || st.win.app == nil || st.cancelled {
								return
							}
							if cb := st.win.app.getOnDownload(); cb != nil {
								callDownloadSafe(st.win.app, cb, core.DownloadEvent{
									Kind:              core.DownloadFinished,
									WindowLabel:       st.win.id,
									URL:               st.url,
									SuggestedFilename: st.suggested,
									DestinationPath:   st.destPath,
									Success:           true,
								})
							}
						})
					},
				},
				{
					Cmd: objc.Sel("download:didFailWithError:resumeData:"),
					Fn: func(_self pureobjc.ID, _cmd pureobjc.SEL, download pureobjc.ID, errID pureobjc.ID, _resumeData pureobjc.ID) {
						objc.AutoreleasePool(func() {
							st := cleanupDownloadState(download)
							if st == nil || st.win == nil || st.win.app == nil || st.cancelled {
								return
							}
							if cb := st.win.app.getOnDownload(); cb != nil {
								callDownloadSafe(st.win.app, cb, core.DownloadEvent{
									Kind:              core.DownloadFinished,
									WindowLabel:       st.win.id,
									URL:               st.url,
									SuggestedFilename: st.suggested,
									DestinationPath:   st.destPath,
									Success:           false,
									Error:             objc.NSErrorString(errID),
								})
							}
						})
					},
				},
			},
		)
		if err != nil {
			dlDelegateErr = fmt.Errorf("register GouriWKDownloadDelegate: %w", err)
			return
		}
		dlDelegateCls = cls
	})
	return dlDelegateCls, dlDelegateErr
}

func attachDownloadDelegate(navDel pureobjc.ID, download pureobjc.ID) {
	if navDel == 0 || download == 0 {
		return
	}
	objc.AutoreleasePool(func() {
		navDelegateMu.RLock()
		win := navDelegateWindows[navDel]
		navDelegateMu.RUnlock()
		if win == nil {
			return
		}
		cls, err := ensureDownloadDelegateClass()
		if err != nil {
			if win.app != nil {
				win.app.Logger().Error("download_delegate_class_failed", "error", err.Error())
			}
			return
		}
		del := pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		if del == 0 {
			return
		}
		dlStateMu.Lock()
		dlStates[download] = &darwinDownloadState{
			win:      win,
			delegate: del,
		}
		dlStateMu.Unlock()
		download.Send(objc.Sel("setDelegate:"), del)
	})
}

func cleanupDownloadState(download pureobjc.ID) *darwinDownloadState {
	if download == 0 {
		return nil
	}
	dlStateMu.Lock()
	st := dlStates[download]
	delete(dlStates, download)
	dlStateMu.Unlock()
	if st != nil && st.delegate != 0 {
		objc.Release(st.delegate)
	}
	return st
}

func defaultDownloadDestination(suggested string) string {
	base := filepath.Base(strings.TrimSpace(suggested))
	if base == "" || base == "." || base == "/" || base == ".." {
		base = "download"
	}
	dir := os.TempDir()
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		dir = filepath.Join(home, "Downloads")
	}
	return uniqueDownloadPath(dir, base)
}

// uniqueDownloadPath returns dir/base, or "name (n).ext" if that file exists.
// WKDownload fails instead of overwriting an existing destination, so a second
// download of the same file would otherwise always fail. Mirrors wry
// download.rs (which follows WebView2's numbering).
func uniqueDownloadPath(dir, base string) string {
	candidate := filepath.Join(dir, base)
	if _, err := os.Lstat(candidate); err != nil {
		return candidate
	}
	stem, ext := base, ""
	if i := strings.Index(base, "."); i > 0 {
		stem, ext = base[:i], base[i:]
	}
	for n := 1; ; n++ {
		candidate = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, n, ext))
		if _, err := os.Lstat(candidate); err != nil {
			return candidate
		}
	}
}

func extractScriptMessageCallerInfo(message pureobjc.ID) (origin string, pageURL string) {
	if message == 0 {
		return "", ""
	}
	frameSel := objc.Sel("frameInfo")
	if !objc.RespondsToSelector(message, frameSel) {
		return "", ""
	}
	frameInfo := message.Send(frameSel)
	if frameInfo == 0 {
		return "", ""
	}
	reqSel := objc.Sel("request")
	if objc.RespondsToSelector(frameInfo, reqSel) {
		req := frameInfo.Send(reqSel)
		if req != 0 {
			if u := req.Send(objc.Sel("URL")); u != 0 {
				pageURL = objc.GoString(u.Send(objc.Sel("absoluteString")))
			}
		}
	}
	secSel := objc.Sel("securityOrigin")
	if objc.RespondsToSelector(frameInfo, secSel) {
		sec := frameInfo.Send(secSel)
		if sec != 0 {
			proto := strings.ToLower(objc.GoString(sec.Send(objc.Sel("protocol"))))
			host := strings.ToLower(objc.GoString(sec.Send(objc.Sel("host"))))
			port := int(objc.SendUintptr(sec, objc.Sel("port")))
			switch {
			case proto == "file":
				origin = "file://"
			case proto != "" && host != "":
				if (proto == "http" && port == 80) || (proto == "https" && port == 443) || port <= 0 {
					origin = fmt.Sprintf("%s://%s", proto, host)
				} else {
					origin = fmt.Sprintf("%s://%s:%d", proto, host, port)
				}
			}
		}
	}
	if origin == "" && pageURL != "" {
		origin = ipc.OriginFromURL(pageURL)
	}
	return origin, pageURL
}

func isMainFrameMessage(message pureobjc.ID) bool {
	frameSel := objc.Sel("frameInfo")
	if message == 0 || !objc.RespondsToSelector(message, frameSel) {
		return false
	}
	frame := message.Send(frameSel)
	return frame != 0 && objc.SendBool(frame, objc.Sel("isMainFrame"))
}
