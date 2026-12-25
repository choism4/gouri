// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/wry"
)

// trackNavigations comes before the NavigationHandler and the OnPageLoadHandler.
//
// The signal of the start comes some time after the question about the navigation. If the application loads the next
// document in between, the start of the first one looks like that of the second. So about:blank, where the address does
// not tell them apart, has started with the question. That can be about a frame too, which the engine does not say.
func trackNavigations(webview ID, attributes *wry.WebViewAttributes) {
	started, committed := attributes.Extension.NavigationStarted, attributes.Extension.NavigationCommitted
	if started == nil || committed == nil {
		return
	}
	blank := func(url string) bool { return url == "" || url == "about:blank" }
	sys.OnDecidePolicy(webview, func(decision ID, kind int) bool {
		defer recoverCallback("decide-policy")
		if kind == native.PolicyNavigationAction {
			if url, _ := sys.NavigationDecisionURI(decision); blank(url) {
				started(0, url)
			}
		}
		return false
	})
	sys.OnLoadChanged(webview, func(event int) {
		defer recoverCallback("load-changed")
		switch event {
		case native.LoadStarted:
			if url, _ := sys.ViewURI(webview); !blank(url) {
				started(0, url)
			}
		case native.LoadCommitted:
			committed(0)
		}
	})
}

// attachExtension is for the parts of wry.Extension that have a signal of their own.
func attachExtension(webview ID, attributes *wry.WebViewAttributes) {
	if tell := attributes.Extension.PageLoadFailed; tell != nil {
		sys.OnLoadFailed(webview, func(uri string, e *native.Error) {
			defer recoverCallback("load-failed")
			if e.Code != native.LoadCancelled && e.Code != native.LoadInterrupted {
				tell(wry.PageLoadFailure{URL: uri, Message: e.Message, Code: int(e.Code)})
			}
		})
	}
	if tell := attributes.Extension.ProcessTerminated; tell != nil {
		sys.OnWebProcessTerminated(webview, func(int) {
			defer recoverCallback("web-process-terminated")
			tell()
		})
	}
	if attributes.Extension.OwnDownloads && attributes.DownloadStartedHandler != nil {
		sys.OnDecidePolicy(webview, func(decision ID, kind int) bool {
			if kind != native.PolicyResponse || sys.ResponseDecisionSupported(decision) {
				return false
			}
			sys.DecisionDownload(decision)
			return true
		})
	}
}

// ownDownloads is nil if the application wants the downloads of the whole context. The handlers stay with the
// context, so a web view that is gone must not get those of one that was made at its address.
func ownDownloads(webview ID, attributes *wry.WebViewAttributes) func(download ID) bool {
	if !attributes.Extension.OwnDownloads {
		return nil
	}
	page := pages[webview]
	return func(download ID) bool { return pages[webview] == page && sys.DownloadWebView(download) == webview }
}

// tellNavigation comes before the question of the handler. The engine does not say whether it is about a frame.
func tellNavigation(attributes *wry.WebViewAttributes, n wry.Navigation) {
	if tell := attributes.Extension.Navigating; tell != nil {
		defer recoverCallback("navigation")
		tell(n)
	}
}

func navigationType(kind int) wry.NavigationType {
	switch kind {
	case native.NavigationLinkClicked:
		return wry.NavigationLinkClicked
	case native.NavigationFormSubmitted:
		return wry.NavigationFormSubmitted
	case native.NavigationBackForward:
		return wry.NavigationBackForward
	case native.NavigationReload:
		return wry.NavigationReload
	case native.NavigationFormResubmitted:
		return wry.NavigationFormResubmitted
	}
	return wry.NavigationOther
}
