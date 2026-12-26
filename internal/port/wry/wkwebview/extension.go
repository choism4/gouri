// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package wkwebview

import "github.com/choism4/gouri/internal/port/wry"

// tellNavigation comes before the question of the handler. tell can be nil.
func tellNavigation(tell func(wry.Navigation), action ID, newWindow bool) {
	if tell == nil {
		return
	}
	mainFrame, target := sys.ActionTarget(action)
	n := wry.Navigation{NewWindow: newWindow || !target}
	n.SubFrame = !mainFrame && !n.NewWindow
	switch sys.ActionNavigationType(action) { // WKNavigationType
	case 0:
		n.Type = wry.NavigationLinkClicked
	case 1:
		n.Type = wry.NavigationFormSubmitted
	case 2:
		n.Type = wry.NavigationBackForward
	case 3:
		n.Type = wry.NavigationReload
	case 4:
		n.Type = wry.NavigationFormResubmitted
	}
	tell(n)
}

const (
	nsURLErrorCancelled        = -999
	webKitErrorLoadInterrupted = 102 // by a policy: a refused navigation, or a download
)

func didFailNavigation(this *wryNavigationDelegateIvars, webview, err ID) {
	tell := this.extension.PageLoadFailed
	if tell == nil {
		return
	}
	domain, code, message, url := sys.ErrorDetails(err)
	if domain == "NSURLErrorDomain" && code == nsURLErrorCancelled || domain == "WebKitErrorDomain" && code == webKitErrorLoadInterrupted {
		return
	}
	if url == "" {
		url, _ = urlFromWebView(webview)
	}
	tell(wry.PageLoadFailure{URL: url, Message: message, Code: code})
}
