//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT
package gtk_test

import (
	"fmt"
	"github.com/choism4/gouri/internal/guitest"
	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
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
	type list struct {
		data       uintptr
		next, prev *list
	}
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
	p, e := mgtk.Context(m)
	check(e)
	check(mgtk.InitForWindow(m, w, 0))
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
	var submenu, child func(uintptr) uintptr
	var text func(uintptr) string
	var keys func(uintptr) *list
	check(gobject.Bind("libgtk-3.so.0", map[string]any{"gtk_menu_item_get_submenu": &submenu, "gtk_bin_get_child": &child, "gtk_label_get_text": &text, "gtk_widget_list_accel_closures": &keys}))
	values := func(l *list) []uintptr {
		if l != nil {
			defer free(l)
		}
		var v []uintptr
		for ; l != nil; l = l.next {
			v = append(v, l.data)
		}
		return v
	}
	label := func(w uintptr) string {
		v := values(children(child(w)))
		return text(v[len(v)-1])
	}
	inspect := func(shell uintptr) {
		v := values(children(shell))
		if len(v) != 3 {
			t.Fatal("expected three rows", len(v))
		}
		trace += fmt.Sprintf("%s %d %s %d\n", label(v[1]), len(values(children(submenu(v[1])))), label(v[2]), len(values(keys(v[2]))))
	}
	sub, e := muda.NewSubmenu(b, "Sub", true)
	check(e)
	defer sub.Close()
	check(sub.Append(c))
	key := muda.NewAccelerator(kt.ModifiersControl, kt.CodeKeyA)
	image, badImage := muda.IconFromRGBA(b, []byte{10, 20, 30, 255}, 1, 1)
	if badImage != nil {
		t.Fatal(badImage)
	}
	defer image.Close()
	row := muda.NewIconMenuItem(b, "Image", true, &image, &key)
	defer row.Close()
	check(m.Append(sub))
	check(m.Append(row))
	other := window(0)
	defer destroy(other)
	check(mgtk.InitForWindow(m, other, 0))
	check(sub.SetText("ChangedSub"))
	check(row.SetText("ChangedImage"))
	inspect(p)
	inspect(mgtk.Menubar(m, w))
	inspect(mgtk.Menubar(m, other))
	check(mgtk.RemoveForWindow(m, w))
	inspect(mgtk.Menubar(m, other))
	check(mgtk.RemoveForWindow(m, other))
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
