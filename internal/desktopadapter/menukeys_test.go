// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
)

func TestPageMenuKeys(t *testing.T) {
	first, queued, reopened := new(tauri.Webview), new(tauri.Webview), new(tauri.Webview)
	calls := make(map[*tauri.Webview]int)
	keys := pageMenuKeys{attach: func(v *tauri.Webview) { calls[v]++ }}
	keys.created(first)
	if len(calls) != 0 {
		t.Fatal("registered an accelerator callback before any menu bar")
	}
	snapshots := 0
	views := func() map[string]*tauri.Webview {
		snapshots++
		return map[string]*tauri.Webview{"main": first, "editor": queued}
	}
	keys.installed(views)
	keys.created(queued)
	keys.installed(views)
	keys.created(reopened)
	if snapshots != 1 || calls[first] != 1 || calls[queued] != 1 || calls[reopened] != 1 {
		t.Fatalf("snapshots %d, calls %v", snapshots, calls)
	}
}

func TestPageMenuKeysBeforeWindowCreation(t *testing.T) {
	calls := 0
	keys := pageMenuKeys{attach: func(*tauri.Webview) { calls++ }}
	keys.installed(func() map[string]*tauri.Webview { return nil })
	keys.created(new(tauri.Webview))
	if calls != 1 {
		t.Fatalf("got %d callbacks", calls)
	}
	// Tauri-only adapters have no public shortcut handler.
	var off pageMenuKeys
	off.installed(nil)
	off.created(new(tauri.Webview))
}
