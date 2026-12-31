// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package webview2

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/wry"
)

// Values of COREWEBVIEW2_WEB_ERROR_STATUS for a navigation that somebody has ended: by a refusal or the next
// navigation, and by a download.
const (
	webErrorConnectionAborted = 9
	webErrorOperationCanceled = 14
)

// Values of COREWEBVIEW2_PROCESS_FAILED_KIND after which there is no page.
const (
	processBrowserExited = 0
	processRenderExited  = 1
)

// tellFailure comes before the end of the page load, which wry reports in any case. tell can be nil. The event goes
// on if WebView2 does not give an answer.
func tellFailure(tell func(wry.PageLoadFailure), webview WebView2, args NavigationCompletedEventArgs) {
	if tell == nil || webview == nil || args == nil {
		return
	}
	defer Retain(args).Release()
	if success, err := args.IsSuccess(); success || err != nil {
		return
	}
	status, err := args.WebErrorStatus()
	if err != nil || status == webErrorConnectionAborted || status == webErrorOperationCanceled {
		return
	}
	defer Retain(webview).Release()
	url, _ := webview.Source()
	tell(wry.PageLoadFailure{URL: url, Message: fmt.Sprintf("webview2 error status %d", status), Code: int(status)})
}

// failedLoad remembers an error page committed in ContentLoading until the next
// NavigationCompleted reports it. WebView2 can cancel that navigation with its
// own reload (status 9 or 14) before NavigationCompleted arrives; without this
// note the failure would be dropped and reported as finished.
type failedLoad struct {
	pending bool
	url     string
}

// contentLoading updates pending from IsErrorPage. Unreadable args leave the
// note unchanged so behavior matches wry.
func (f *failedLoad) contentLoading(webview WebView2, args ContentLoadingEventArgs, gone func() bool) {
	if gone() {
		*f = failedLoad{}
		return
	}
	if args == nil {
		return
	}
	defer Retain(args).Release()
	isErr, err := args.IsErrorPage()
	if err != nil {
		return
	}
	if !isErr {
		*f = failedLoad{}
		return
	}
	var url string
	if webview != nil {
		defer Retain(webview).Release()
		url, _ = webview.Source()
	}
	*f = failedLoad{pending: true, url: url}
}

// completed reports a failure for either a pending error page (returning true
// so NavigationCompleted does not also emit finished) or a normal failed load.
// tell can be nil. Nothing is told after the web view is gone.
func (f *failedLoad) completed(tell func(wry.PageLoadFailure), webview WebView2, args NavigationCompletedEventArgs, gone func() bool) bool {
	if gone() {
		*f = failedLoad{}
		return true
	}
	if !f.pending {
		tellFailure(tell, webview, args)
		return false
	}
	if args == nil {
		// Cannot read args; behave as now.
		return false
	}
	page := *f
	*f = failedLoad{}
	if tell == nil || webview == nil {
		return true
	}
	defer Retain(args).Release()
	url := page.url
	if url == "" {
		defer Retain(webview).Release()
		url, _ = webview.Source()
	}
	status, err := args.WebErrorStatus()
	if err != nil {
		tell(wry.PageLoadFailure{URL: url, Message: "webview2 error page"})
		return true
	}
	tell(wry.PageLoadFailure{URL: url, Message: fmt.Sprintf("webview2 error status %d", status), Code: int(status)})
	return true
}

func processFailed(args ProcessFailedEventArgs, tell func()) error {
	if args == nil {
		return nil
	}
	defer Retain(args).Release()
	kind, err := args.ProcessFailedKind()
	if err == nil && (kind == processBrowserExited || kind == processRenderExited) {
		tell()
	}
	return err
}

type downloadCompleted func(operation DownloadOperation, url string, path *string, success bool)

// withReason is nil without completed. tell can be nil.
func withReason(completed func(string, *string, bool), tell func(url, message string)) downloadCompleted {
	if completed == nil {
		return nil
	}
	return func(operation DownloadOperation, url string, path *string, success bool) {
		if !success && tell != nil {
			if reason, err := operation.InterruptReason(); err == nil {
				tell(url, fmt.Sprintf("download interrupted (reason=%d)", reason))
			}
		}
		completed(url, path, success)
	}
}
