//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT
package gobject

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
)

// Exercise native destroy notifiers, including the different GClosureNotify
// and GDestroyNotify signatures. A forgotten notifier leaves a live token.
func TestNativeNotify(t *testing.T) {
	guitest.Require(t)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	var initGTK func(uintptr, uintptr) int32
	var button func() uintptr
	var click, destroyWidget func(uintptr)
	var label func(uintptr, string)
	var iterate func(uintptr, int32) int32
	if err := Bind("libgtk-3.so.0", map[string]any{"gtk_init_check": &initGTK, "gtk_button_new": &button, "gtk_button_clicked": &click, "gtk_button_set_label": &label, "gtk_widget_destroy": &destroyWidget, "g_main_context_iteration": &iterate}); err != nil {
		t.Fatal(err)
	}
	if initGTK(0, 0) == 0 {
		t.Fatal("GTK init")
	}
	b := a.RefSink(button())
	clicks, notifications, runs := 0, 0, 0
	id := a.Connect(b, "clicked", func(p uintptr) {
		if p == b {
			clicks++
		}
	})
	a.ConnectPointer(b, "notify::label", func(p uintptr, v unsafe.Pointer) {
		if p == b && v != nil {
			notifications++
		}
	})
	click(b)
	a.Disconnect(b, id)
	click(b)
	label(b, "probe")
	destroyWidget(b)
	a.Unref(b)
	if clicks != 1 || notifications != 1 || len(slots.entries) != 0 {
		t.Fatal(clicks, notifications, len(slots.entries))
	}
	removed := false
	if !a.RemoveSource(a.Idle(func() bool { removed = true; return false })) {
		t.Fatal("remove")
	}
	a.IdleFull(0, func() bool { runs++; return runs < 2 })
	for n := 0; n < 100 && runs < 2; n++ {
		iterate(0, 0)
	}
	if removed || runs != 2 || len(slots.entries) != 0 {
		t.Fatal(removed, runs, len(slots.entries))
	}
}
