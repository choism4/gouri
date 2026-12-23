//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT
package gtk_test

import (
	"fmt"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/muda"
	mgtk "github.com/choism4/gouri/internal/port/muda/platform_impl/gtk"
	"github.com/choism4/gouri/internal/port/sys/gobject"
	"github.com/choism4/gouri/internal/port/trayicon"
	tgtk "github.com/choism4/gouri/internal/port/trayicon/platform_impl/gtk"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNativeRecording(t *testing.T) {
	guitest.Require(t)
	path := os.Getenv("GTK_RECORDING")
	if path == "" {
		t.Skip("requires GTK_RECORDING and Xvfb")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	var init func(uintptr, uintptr) int32
	var window func(int32) uintptr
	var destroy func(uintptr)
	type list struct{ data uintptr }
	var children func(uintptr) *list
	var free func(*list)
	var active func(uintptr) int32
	var set func(uintptr, int32)
	check(gobject.Bind("libgtk-3.so.0", map[string]any{"gtk_init_check": &init, "gtk_window_new": &window, "gtk_widget_destroy": &destroy, "gtk_container_get_children": &children, "g_list_free": &free, "gtk_check_menu_item_get_active": &active, "gtk_check_menu_item_set_active": &set}))
	if init(0, 0) == 0 {
		t.Fatal("GTK init")
	}
	b, e := mgtk.Load()
	check(e)
	w := window(0)
	defer destroy(w)
	m, e := muda.NewMenu(b)
	check(e)
	defer m.Close()
	c := muda.NewCheckMenuItem(b, "initial", true, false, nil)
	defer c.Close()
	check(m.Append(c))
	check(mgtk.InitForWindow(m, w, 0))
	p, e := mgtk.Context(m)
	check(e)
	check(c.SetText("&Open_A"))
	check(c.SetChecked(true))
	check(c.SetEnabled(false))
	l := children(p)
	if l == nil {
		t.Fatal("empty popup")
	}
	item := l.data
	free(l)
	_, sent := muda.MenuEventReceiver().TryRecv()
	trace := fmt.Sprintf("%s %t %t %t %t\n", c.Text(), active(item) != 0, c.IsEnabled(), mgtk.Visible(m, w), sent)
	check(c.SetEnabled(true))
	set(item, 0)
	_, sent = muda.MenuEventReceiver().TryRecv()
	trace += fmt.Sprintf("%t %t\n", c.IsChecked(), sent)
	check(mgtk.RemoveForWindow(m, w))
	tray, e := tgtk.Load()
	check(e)
	icon, bad := trayicon.IconFromRGBA(tray, []byte{1, 2, 3, 255}, 1, 1)
	if bad != nil {
		t.Fatal(bad)
	}
	defer icon.Close()
	d := t.TempDir()
	exists := func(n int) bool {
		_, e := os.Stat(filepath.Join(d, fmt.Sprintf("tray-icon-record-%d.png", n)))
		return e == nil
	}
	i, e := tray.NewTrayIcon(trayicon.NewTrayIconId("record"), trayicon.TrayIconAttributes{Menu: m, TempDirPath: &d, Icon: &icon})
	check(e)
	_, ok := i.Rect()
	trace += fmt.Sprintf("%t %t\n", exists(0), ok)
	check(i.SetIcon(&icon))
	trace += fmt.Sprintf("%t %t\n", exists(0), exists(1))
	i.Close()
	trace += fmt.Sprintf("%t\n", exists(1))
	expected, e := os.ReadFile(path)
	check(e)
	if string(expected) != trace {
		t.Fatalf("Rust %q Go %q", expected, trace)
	}
}
