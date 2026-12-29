// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"weak"

	"github.com/choism4/gouri/internal/port/tauri"
)

// WebView2 passes accelerator keys to the page in Tauri. Only a menu
// installed through the public Go menu API needs a controller callback.
// Wait for the first such bar. Popups and tray menus do not count.
//
// The menu installation and webview-created callbacks run on the owner
// thread. A view can already be in the manager while its callback is
// queued. Remember just that first snapshot, without keeping views alive.
type pageMenuKeys struct {
	attach  func(*tauri.Webview)
	initial map[weak.Pointer[tauri.Webview]]struct{}
}

func (k *pageMenuKeys) installed(views func() map[string]*tauri.Webview) {
	if k.attach == nil || k.initial != nil {
		return
	}
	existing := views()
	k.initial = make(map[weak.Pointer[tauri.Webview]]struct{}, len(existing))
	for _, v := range existing {
		k.initial[weak.Make(v)] = struct{}{}
	}
	for _, v := range existing {
		k.attach(v)
	}
}

func (k *pageMenuKeys) created(v *tauri.Webview) {
	if k.initial == nil {
		return
	}
	ref := weak.Make(v)
	if _, seen := k.initial[ref]; seen {
		delete(k.initial, ref)
		return
	}
	k.attach(v)
}
