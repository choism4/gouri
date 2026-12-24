// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package webview2

import (
	"testing"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
)

func TestAttachIPCHandlerRequestSender(t *testing.T) {
	s := realScene(true)
	var got []wry.Request[string]
	s.attributes.IPCHandler = func(r wry.Request[string]) { got = append(got, r) }
	w := s.mustOpen(t)
	_ = w
	webview := s.webview()

	// Valid top-level message attaches RequestSender with exact Source.
	equal(t, "valid error", fire(t, webview, webview.message, &fakeArgs{uri: "http://app.localhost/", message: "hello"}), nil)
	equal(t, "requests", len(got), 1)
	sender, ok := porthttp.GetExtension[wry.RequestSender](got[0].Extensions)
	if !ok || !sender.ThisWebView || !sender.MainFrame || sender.URL != "http://app.localhost/" {
		t.Fatalf("RequestSender = (%+v, %v), want main frame http://app.localhost/", sender, ok)
	}

	// Empty Source is dropped without calling handler.
	equal(t, "empty error", fire(t, webview, webview.message, &fakeArgs{uri: "", message: "hello"}), nil)
	equal(t, "requests after empty", len(got), 1)

	// Unreadable Source returns error without calling handler.
	s.sys.fail["Args.Source"] = WindowsError{Code: -2147024809}
	if err := fire(t, webview, webview.message, &fakeArgs{uri: "http://app.localhost/", message: "hello"}); err == nil {
		t.Fatal("expected error when Source fails")
	}
	delete(s.sys.fail, "Args.Source")
	equal(t, "requests after source failure", len(got), 1)
}
