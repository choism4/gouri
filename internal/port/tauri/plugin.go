// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/plugin.rs.

package tauri

import (
	"encoding/json"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
)

type PageLoadPayload struct {
	URL   *url.URL
	Event rt.PageLoadEvent
}
type Plugin struct {
	Name                 string
	Initialize           func(*AppHandle, json.RawMessage) error
	InitializationScript *rt.InitializationScript
	WindowCreated        func(*Window)
	WebviewCreated       func(*Webview)
	OnNavigation         func(*Webview, *url.URL) bool
	OnPageLoad           func(*Webview, PageLoadPayload)
	OnEvent              func(*AppHandle, RunEvent)
	ExtendAPI            InvokeHandler
	OnDrop               func(*AppHandle)
}
