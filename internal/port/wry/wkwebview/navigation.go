// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/navigation.rs.

package wkwebview

import (
	"strings"

	"github.com/choism4/gouri/internal/port/wry"
)

func didCommitNavigation(this *wryNavigationDelegateIvars, webview, navigation ID) {
	// Inject scripts. This happens after the handler and also if it panics: upstream ends there, but here the
	// panic is caught, and without this every later script would wait for ever.
	defer func() {
		for _, script := range this.pendingScripts.take() {
			sys.WebViewEvaluateJavaScript(webview, script, nil)
		}
	}()

	if tell := this.extension.NavigationCommitted; tell != nil {
		tell(uint64(navigation))
	}
	// Call on_load_handler
	if this.onPageLoadHandler != nil {
		this.onPageLoadHandler(wry.PageLoadStarted)
	}
}

func didFinishNavigation(this *wryNavigationDelegateIvars) {
	if this.onPageLoadHandler != nil {
		this.onPageLoadHandler(wry.PageLoadFinished)
	}
}

// navigationPolicy is the navigation handler. It returns a WKNavigationActionPolicy.
//
// Upstream quirk: a link that asks for a download does not go to the application's navigation handler.
func navigationPolicy(this *wryNavigationDelegateIvars, action ID) int {
	// Available: macOS 11.3+, iOS 14.5+
	shouldDownload := sys.ActionRespondsToShouldPerformDownload(action) && sys.ActionShouldPerformDownload(action)

	// The request URL is nullable: a navigation with no URL cannot be
	// evaluated against the navigation policy, so cancel it.
	url, ok := requestURLString(sys.ActionRequest(action))
	if !ok {
		return wkNavigationActionPolicyCancel
	}

	if shouldDownload {
		if this.hasDownloadHandler {
			return wkNavigationActionPolicyDownload
		}
		return wkNavigationActionPolicyCancel
	}
	tellNavigation(this.extension.Navigating, action, false)
	if this.navigationPolicyFunction(url) {
		return wkNavigationActionPolicyAllow
	}
	return wkNavigationActionPolicyCancel
}

// requestURLString returns the address of a request, which it releases. It is false without one.
func requestURLString(request ID) (string, bool) {
	return requestAddress(request, false)
}

// Only a popup can start without a URL. A missing request or an unreadable
// absoluteString is still an error, even for a popup.
func requestAddress(request ID, allowBlank bool) (string, bool) {
	if request == 0 {
		return "", false
	}
	defer sys.Release(request)
	url := sys.RequestURL(request)
	if url == 0 {
		return "", allowBlank
	}
	defer sys.Release(url)
	return sys.URLAbsoluteString(url)
}

// navigationPolicyResponse returns a WKNavigationResponsePolicy.
func navigationPolicyResponse(this *wryNavigationDelegateIvars, response ID) int {
	canShowMIMEType := sys.NavigationResponseCanShowMIMEType(response)

	// WebKit leaves Content-Disposition: attachment to the client and commits a
	// displayable attachment (PDF, image, text...) as a page otherwise, which shows
	// up blank. Download it instead, as browsers and the other backends do.
	if (!canShowMIMEType || isAttachment(response)) && this.hasDownloadHandler {
		return wkNavigationResponsePolicyDownload
	}
	return wkNavigationResponsePolicyAllow
}

// isAttachment says whether the response is an HTTP response with Content-Disposition: attachment.
func isAttachment(response ID) bool {
	disposition, ok := sys.NavigationResponseHeader(response, "Content-Disposition")
	if !ok {
		return false
	}
	kind, _, _ := strings.Cut(disposition, ";")
	return equalFoldASCII(strings.TrimSpace(kind), "attachment")
}

// equalFoldASCII is str::eq_ignore_ascii_case. strings.EqualFold also folds other letters.
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	lower := func(c byte) byte {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		return c
	}
	for i := range len(a) {
		if lower(a[i]) != lower(b[i]) {
			return false
		}
	}
	return true
}

func webContentProcessDidTerminate(this *wryNavigationDelegateIvars) {
	if this.onWebContentProcessTerminateHandler != nil {
		this.onWebContentProcessTerminateHandler()
	}
}
