package desktopadapter

import (
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/wry/webview2"
)

type nativeController struct {
	webview2.Controller
	releases int
}

func (c *nativeController) Pointer() unsafe.Pointer { return unsafe.Pointer(c) }
func (c *nativeController) Release()                { c.releases++ }

type nativeEnvironment struct {
	webview2.Environment
	releases int
}

func (e *nativeEnvironment) Pointer() unsafe.Pointer { return unsafe.Pointer(e) }
func (e *nativeEnvironment) Release()                { e.releases++ }

func TestWebview2Borrow(t *testing.T) {
	c, e := new(nativeController), new(nativeEnvironment)
	controller, environment := webview2.Own[webview2.Controller](c), webview2.Own[webview2.Environment](e)
	view := tauri.PlatformWebview{Inner: tauriruntimewry.WebviewWindows{Controller: controller, Environment: environment}}
	want := PlatformWebview{Controller: uintptr(c.Pointer()), Environment: uintptr(e.Pointer())}
	if got := platformWebview(view); got != want || c.releases != 0 || e.releases != 0 {
		t.Fatalf("got %+v, releases %d/%d", got, c.releases, e.releases)
	}
	environment.Release()
	controller.Release()
	if got := platformWebview(view); got != (PlatformWebview{}) || c.releases != 1 || e.releases != 1 {
		t.Fatalf("got %+v, releases %d/%d", got, c.releases, e.releases)
	}
}
