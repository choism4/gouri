//go:build !android

package scenes

import (
	"errors"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/internal/port/sys/gobject"
	"github.com/choism4/gouri/pkg/ipc"
)

// clickFirst clicks the first item of the first menu.
func clickFirst(w *desktopapp.Window) error {
	gtk, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
	if err != nil {
		return err
	}
	var children func(uintptr) *struct{ data unsafe.Pointer } // the start of a GList
	var submenu func(uintptr) uintptr
	var name func(uintptr) string
	var activate func(uintptr)
	purego.RegisterLibFunc(&children, gtk, "gtk_container_get_children") // this process may leak it
	purego.RegisterLibFunc(&name, gtk, "gtk_widget_get_name")            // the type, if nobody named it
	purego.RegisterLibFunc(&activate, gtk, "gtk_menu_item_activate")
	purego.RegisterLibFunc(&submenu, gtk, "gtk_menu_item_get_submenu")
	first := func(container uintptr) uintptr {
		if list := children(container); list != nil {
			return uintptr(list.data)
		}
		return 0
	}
	box := first(w.ToplevelHandle())
	if box == 0 {
		return errors.New("the window is empty")
	}
	bar := first(box)
	if bar == 0 || name(bar) != "GtkMenuBar" {
		return errors.New("the window has no menu bar")
	}
	item := first(bar)
	if item == 0 {
		return errors.New("the menu bar is empty")
	}
	sub := submenu(item)
	if sub == 0 {
		return errors.New("the first menu is empty")
	}
	activate(first(sub))
	return nil
}

// ownApplication has no meaning here.
func ownApplication(*desktopapp.App) error { return nil }

// cancelDialog answers the dialog that is open, if there is one. Its loop runs what g_idle_add gets, while the
// tasks of the application wait.
func cancelDialog() {
	g, err := gobject.Load()
	if err != nil {
		return
	}
	gtk, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
	if err != nil {
		return
	}
	type list struct {
		data unsafe.Pointer
		next *list
	}
	var toplevels func() *list
	var name func(uintptr) string
	var respond func(uintptr, int32)
	purego.RegisterLibFunc(&toplevels, gtk, "gtk_window_list_toplevels") // this process may leak it
	purego.RegisterLibFunc(&name, gtk, "gtk_widget_get_name")
	purego.RegisterLibFunc(&respond, gtk, "gtk_dialog_response")
	g.Idle(func() bool {
		for l := toplevels(); l != nil; l = l.next {
			if n := name(uintptr(l.data)); n == "GtkMessageDialog" || n == "GtkFileChooserDialog" {
				respond(uintptr(l.data), -6) // GTK_RESPONSE_CANCEL
				break
			}
		}
		return false
	})
}

// The page fetches a part of what WithBinaryRegistry serves.
const (
	smokeBinary = `
    out.binary = new TextDecoder().decode(new Uint8Array(await window.__GOURI__.fetchBinary("probe")));
    var r = await fetch("gouri://localhost/binary/probe", { headers: { Range: "bytes=6-8" } });
    out.range = [r.status, r.headers.get("Content-Range"), await r.text()].join(" ");`
	smokeWant = `,"binary":"GOURI-BIN","range":"206 bytes 6-8/9 BIN"`
)

func withBinaries(r *ipc.BinaryRegistry) []desktopapp.Option {
	return []desktopapp.Option{desktopapp.WithBinaryRegistry(r)}
}

// resizeByHand has no meaning here: nothing in GTK tells when the user begins and ends to resize a window.
func resizeByHand(*desktopapp.App, *desktopapp.Window) error { return errors.ErrUnsupported }
