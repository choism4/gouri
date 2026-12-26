// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/wry_navigation_delegate.rs. The functions it calls
// are in navigation.go and download.go.

package wkwebview

import "github.com/choism4/gouri/internal/port/wry"

type wryNavigationDelegateIvars struct {
	pendingScripts                      *pendingScripts
	hasDownloadHandler                  bool
	navigationPolicyFunction            func(string) bool
	downloadDelegate                    ID // retained, or 0
	webview                             ID // retained if there is a page load handler, else 0
	onPageLoadHandler                   func(wry.PageLoadEvent)
	onWebContentProcessTerminateHandler func()
	extension                           wry.Extension
}

// answered runs a callback that WebKit waits for. WebKit raises an exception, which ends the program, if
// the block is not called, so answer is called once in any case: with refused if the object is gone or
// the application panics, where upstream aborts.
func answered[S, R any](m map[ID]*S, self ID, name string, refused R, fn func(*S) R, answer func(R)) {
	result := refused
	enterObject(m, self, name, func(state *S) { result = fn(state) })
	answer(result)
}

// navigationDecidePolicy is webView:decidePolicyForNavigationAction:decisionHandler:.
func navigationDecidePolicy(self, action, handler ID) {
	answered(navigationDelegates, self, "decidePolicyForNavigationAction", wkNavigationActionPolicyCancel,
		func(d *wryNavigationDelegateIvars) int { return navigationPolicy(d, action) },
		func(policy int) { sys.CallBlockInt(handler, policy) })
}

// navigationDecidePolicyResponse is webView:decidePolicyForNavigationResponse:decisionHandler:.
func navigationDecidePolicyResponse(self, response, handler ID) {
	answered(navigationDelegates, self, "decidePolicyForNavigationResponse", wkNavigationResponsePolicyCancel,
		func(d *wryNavigationDelegateIvars) int { return navigationPolicyResponse(d, response) },
		func(policy int) { sys.CallBlockInt(handler, policy) })
}

// navigationDidFinish is webView:didFinishNavigation:.
func navigationDidFinish(self ID) {
	enterObject(navigationDelegates, self, "didFinishNavigation", didFinishNavigation)
}

// navigationDidCommit is webView:didCommitNavigation:.
func navigationDidCommit(self, webview, navigation ID) {
	enterObject(navigationDelegates, self, "didCommitNavigation", func(d *wryNavigationDelegateIvars) {
		didCommitNavigation(d, webview, navigation)
	})
}

// navigationDidFail is webView:didFailProvisionalNavigation:withError: and webView:didFailNavigation:withError:. Not in
// upstream.
func navigationDidFail(self, webview, err ID) {
	enterObject(navigationDelegates, self, "didFailNavigation", func(d *wryNavigationDelegateIvars) {
		didFailNavigation(d, webview, err)
	})
}

// navigationActionDidBecomeDownload is webView:navigationAction:didBecomeDownload:.
func navigationActionDidBecomeDownload(self, download ID) {
	enterObject(navigationDelegates, self, "navigationActionDidBecomeDownload", func(d *wryNavigationDelegateIvars) {
		navigationDownloadAction(d, download)
	})
}

// navigationResponseDidBecomeDownload is webView:navigationResponse:didBecomeDownload:.
func navigationResponseDidBecomeDownload(self, download ID) {
	enterObject(navigationDelegates, self, "navigationResponseDidBecomeDownload", func(d *wryNavigationDelegateIvars) {
		navigationDownloadResponse(d, download)
	})
}

// navigationProcessDidTerminate is webViewWebContentProcessDidTerminate:.
func navigationProcessDidTerminate(self ID) {
	enterObject(navigationDelegates, self, "webContentProcessDidTerminate", webContentProcessDidTerminate)
}

// newWryNavigationDelegate returns an owned object, or 0. The handlers can be nil.
func newWryNavigationDelegate(
	webview ID,
	pending *pendingScripts,
	hasDownloadHandler bool,
	navigationHandler func(string) bool,
	downloadDelegate ID,
	onPageLoadHandler func(wry.PageLoadEvent, string),
	onWebContentProcessTerminateHandler func(),
) ID {
	ivars := &wryNavigationDelegateIvars{
		pendingScripts:     pending,
		hasDownloadHandler: hasDownloadHandler,
		navigationPolicyFunction: func(url string) bool {
			return navigationHandler == nil || navigationHandler(url)
		},
		downloadDelegate:                    sys.Retain(downloadDelegate),
		onWebContentProcessTerminateHandler: onWebContentProcessTerminateHandler,
	}
	if onPageLoadHandler != nil {
		ivars.webview = sys.Retain(webview)
		ivars.onPageLoadHandler = func(event wry.PageLoadEvent) {
			url, err := urlFromWebView(webview)
			if err != nil {
				url = ""
			}
			onPageLoadHandler(event, url)
		}
	}
	return newObject(navigationDelegates, ivars, sys.AllocWryNavigationDelegate, sys.InitObject, ivars.drop)
}

func (d *wryNavigationDelegateIvars) drop() {
	sys.Release(d.downloadDelegate)
	sys.Release(d.webview)
}
