//go:build !ios

package desktopadapter

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
)

func TestWKWebviewBorrow(t *testing.T) {
	view := tauriruntimewry.WebviewMacOS{Webview: 1, Manager: 2, NSWindow: 3}
	want := PlatformWebview{Inner: 1, Controller: 2, NSWindow: 3}
	if got := platformWebview(tauri.PlatformWebview{Inner: view}); got != want {
		t.Fatal(got)
	}
}
