// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Shared Darwin calls from tauri-runtime-wry 2.12.5, src/lib.rs.

//go:build darwin

package tauriruntimewry

import (
	"os"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/internal/port/wry/wkwebview"
)

type systemDarwin struct{ UnsupportedSystem }

// CurrentThread tells the main thread from the others, which is all that the runtime asks.
func (systemDarwin) CurrentThread() uint64 {
	if objc.IsMainThread() {
		return 1
	}
	return 0
}

func (systemDarwin) Exit(code int32) { os.Exit(int(code)) }

func (systemDarwin) Icons() tao.IconBackend             { return noIcons{} }
func (systemDarwin) Webviews() wry.WebViewBackend       { return wkwebview.Backend{} }
func (systemDarwin) WebContexts() wry.WebContextFactory { return nil }

func (systemDarwin) RawWindow(*tao.Window) tauriruntime.RawWindow { return tauriruntime.RawWindow{} }

func (systemDarwin) NewWindowWebview(w *wry.WebView) (any, error) {
	view := w.Inner().(wry.WebViewExtIOS).RawWebView().(wkwebview.Owned)
	if view.Get() == 0 {
		view.Release()
		return nil, tauriruntime.FailedToSendMessageError{}
	}
	return view, nil
}

// noIcons makes the icons of tao for systems that have none (platform_impl::NoIcon). tao checks the
// dimensions there too.
type noIcons struct{}

func (noIcons) IconFromRGBA(rgba []byte, width, height uint32) (tao.PlatformIcon, tao.BadIcon) {
	if _, err := tao.NewNoIconFromRGBA(rgba, width, height); err != nil {
		return nil, err
	}
	return noIcon{}, nil
}

type noIcon struct{}

func (noIcon) String() string { return "NoIcon" }
func (noIcon) Close()         {}
