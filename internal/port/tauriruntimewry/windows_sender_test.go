// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

func TestWindowsMessageSender(t *testing.T) {
	for _, tc := range []struct {
		name   string
		attach func(*http.Extensions)
		wantOK bool
		want   tauriruntime.CommittedSender
	}{
		{
			name:   "missing",
			attach: func(*http.Extensions) {},
		},
		{
			name: "foreign webview",
			attach: func(ext *http.Extensions) {
				ext.Insert(wry.RequestSender{URL: "http://app.localhost/", ThisWebView: false, MainFrame: true})
			},
		},
		{
			name: "subframe",
			attach: func(ext *http.Extensions) {
				ext.Insert(wry.RequestSender{URL: "http://app.localhost/frame", ThisWebView: true, MainFrame: false})
			},
		},
		{
			name: "empty source",
			attach: func(ext *http.Extensions) {
				ext.Insert(wry.RequestSender{URL: "", ThisWebView: true, MainFrame: true})
			},
		},
		{
			name: "main frame",
			attach: func(ext *http.Extensions) {
				ext.Insert(wry.RequestSender{URL: "http://app.localhost/", ThisWebView: true, MainFrame: true})
			},
			wantOK: true,
			want:   tauriruntime.CommittedSender{Label: "main", URL: "http://app.localhost/", MainFrame: true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ext := http.NewExtensions()
			tc.attach(ext)
			if got := windowsMessageSender("main", ext); got != tc.wantOK {
				t.Fatalf("windowsMessageSender = %v, want %v", got, tc.wantOK)
			}
			got, ok := http.GetExtension[tauriruntime.CommittedSender](ext)
			if ok != tc.wantOK || (ok && (got.Label != tc.want.Label || got.URL != tc.want.URL || got.MainFrame != tc.want.MainFrame || got.FrameUnknown != tc.want.FrameUnknown || got.TopFrameOnly != tc.want.TopFrameOnly || got.IsCurrent != nil)) {
				t.Fatalf("CommittedSender = (%+v, %v), want (%+v, %v)", got, ok, tc.want, tc.wantOK)
			}
		})
	}

	// Label comes from the handler's own window, never from another window's sender.
	extOther := http.NewExtensions()
	extOther.Insert(wry.RequestSender{URL: "http://app.localhost/", ThisWebView: true, MainFrame: true})
	if !windowsMessageSender("second", extOther) {
		t.Fatal("expected second window sender accepted")
	}
	if got, _ := http.GetExtension[tauriruntime.CommittedSender](extOther); got.Label != "second" {
		t.Fatalf("second window label = %q, want second", got.Label)
	}
}
