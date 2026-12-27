// SPDX-License-Identifier: Apache-2.0 OR MIT
package gtk

import (
	"errors"
	"github.com/choism4/gouri/internal/port/muda"
	menu "github.com/choism4/gouri/internal/port/muda/platform_impl/gtk"
	"github.com/choism4/gouri/internal/port/trayicon"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestLibraryOrder(t *testing.T) {
	var seen []string
	err := findLibrary(func(s string) error { seen = append(seen, s); return errors.New("missing") })
	if err == nil || !strings.Contains(err.Error(), "libappindicator3.so.1") || !slices.Equal(seen, []string{"libayatana-appindicator3.so.1", "libappindicator3.so.1", "libayatana-appindicator3.so", "libappindicator3.so"}) {
		t.Fatal(seen, err)
	}
}
func TestIndicator(t *testing.T) {
	dir := t.TempDir()
	next := t.TempDir()
	var status []uint32
	var title, theme, path, desc string
	refs, menus := 0, 0
	var held muda.ContextMenu
	b := &Backend{newIndicator: func(n, icon string, c uint32) uintptr {
		if n != "tray-icon tray app demo" || icon != "" || c != 0 {
			t.Fatal(n)
		}
		refs++
		return 42
	},
		status: func(_ uintptr, v uint32) { status = append(status, v) }, label: func(_ uintptr, v, _ string) { title = v }, theme: func(_ uintptr, v string) { theme = v },
		icon: func(_ uintptr, v, d string) { path = v; desc = d }, menu: func(_, p uintptr) {
			if p != 10 {
				t.Fatal(p)
			}
			menus++
		},
		context: func(m muda.ContextMenu) (uintptr, error) { held = m; return 10, nil }, unref: func(p uintptr) {
			if p != 42 {
				t.Fatal(p)
			}
			refs--
		}}
	img, e := trayicon.IconFromRGBA(b, []byte{2, 3, 4, 128}, 1, 1)
	if e != nil {
		t.Fatal(e)
	}
	defer img.Close()
	m, err := muda.NewMenu(&menu.Backend{})
	if err != nil {
		t.Fatal(err)
	}
	id := trayicon.NewTrayIconId("demo")
	name := "initial"
	v, err := b.NewTrayIcon(id, trayicon.TrayIconAttributes{Icon: &img, Menu: m, Title: &name, TempDirPath: &dir})
	if err != nil {
		t.Fatal(err)
	}
	m.Close()
	i := v.(*indicator)
	alias := *i
	if _, ok := i.Rect(); ok {
		t.Fatal("GTK has no tray rectangle")
	}
	if refs != 1 || title != name || i.AppIndicator() != 42 || path != filepath.Join(dir, "tray-icon-demo-0.png") || theme != dir || desc != "icon" {
		t.Fatal(path, desc, title)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
		t.Fatal(st.Mode())
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := decoded.At(0, 0).RGBA(); a != 128*257 {
		t.Fatal(a)
	}
	old := path
	i.SetTempDirPath(&next)
	blocked := filepath.Join(next, "tray-icon-demo-1.png")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := i.SetIcon(&img); err == nil {
		t.Fatal("rename over directory")
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(next)
	if err != nil || len(entries) != 1 {
		t.Fatal("failed publish leaked", entries, err)
	}
	// A failed destination can stay blocked. Retry advances to a stale icon.
	stale := filepath.Join(next, "tray-icon-demo-2.png")
	if err := os.WriteFile(stale, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := i.SetIcon(&img); err != nil {
		t.Fatal(err)
	}
	if _, e := os.Stat(old); !os.IsNotExist(e) || theme != next || path != stale || desc != "tray icon" {
		t.Fatal(path, e)
	}
	if runtime.GOOS != "windows" {
		target := filepath.Join(next, "target")
		if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(next, "tray-icon-demo-3.png")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if err := i.SetIcon(&img); err != nil {
			t.Fatal(err)
		}
		st, e := os.Lstat(link)
		if e != nil || path != link || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
			t.Fatal(st, e)
		}
		if data, e := os.ReadFile(target); e != nil || string(data) != "original" {
			t.Fatal("followed link", e)
		}
	}
	i.SetTitle(nil)
	i.SetVisible(false)
	i.SetVisible(true)
	if err := i.SetMenu(nil); err != nil {
		t.Fatal(err)
	}
	if err := held.WithPlatform(func(muda.PlatformContainer) {}); !errors.Is(err, muda.ErrClosed) || menus != 1 {
		t.Fatal("nil retained the old menu or called the setter", err)
	}
	prev := held
	replacement, err := muda.NewMenu(&menu.Backend{})
	if err != nil {
		t.Fatal(err)
	}
	if err := i.SetMenu(replacement); err != nil {
		t.Fatal(err)
	}
	replacement.Close()
	if !errors.Is(prev.WithPlatform(func(muda.PlatformContainer) {}), muda.ErrClosed) {
		t.Fatal("old menu retained")
	}
	alias.Close()
	i.Close()
	if refs != 0 || title != "" || menus != 2 || !slices.Equal(status, []uint32{1, 0, 1, 0}) {
		t.Fatal(refs, status, menus)
	}
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("leaked file")
	}
	if !errors.Is(held.WithPlatform(func(muda.PlatformContainer) {}), muda.ErrClosed) {
		t.Fatal("menu retained")
	}
}
func TestTempPreference(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", d)
	parent, p, e := tempIconPath(nil, "09", 13)
	if e != nil || parent != filepath.Join(d, "tray-icon") || filepath.Base(p) != "tray-icon-09-13.png" {
		t.Fatal(p, e)
	}
	if _, _, err := tempIconPath(&d, "../../other", 1); err == nil {
		t.Fatal("unsafe name")
	}
}

func TestDirectoryPolicy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions")
	}
	d := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", d)
	base := filepath.Join(d, "tray-icon")
	if err := os.Mkdir(base, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0775); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tempIconPath(nil, "a", 0); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(d, "linked")
	if err := os.Symlink(base, link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tempIconPath(&link, "a", 0); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("TMPDIR", d)
	if _, _, err := tempIconPath(nil, "a", 0); err == nil {
		t.Fatal("shared writable fallback")
	}
	if err := os.Remove(base); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(d, base); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tempIconPath(nil, "a", 0); err == nil {
		t.Fatal("symlink fallback")
	}
}

// The name is intentionally shared across restarts and even across processes.
// Dropping the first tray must leave the second tray's replacement in place.
func TestRestartAndConcurrentTray(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tray-icon-same-0.png")
	if err := os.WriteFile(path, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	b := &Backend{
		newIndicator: func(string, string, uint32) uintptr { return 42 },
		status:       func(uintptr, uint32) {}, theme: func(uintptr, string) {},
		icon: func(_ uintptr, p, _ string) {
			if p != path {
				t.Fatal(p)
			}
		}, unref: func(uintptr) {},
	}
	img, bad := trayicon.IconFromRGBA(b, []byte{1, 2, 3, 255}, 1, 1)
	if bad != nil {
		t.Fatal(bad)
	}
	defer img.Close()
	create := func() trayicon.PlatformTrayIcon {
		i, err := b.NewTrayIcon(trayicon.NewTrayIconId("same"), trayicon.TrayIconAttributes{TempDirPath: &dir, Icon: &img})
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	first := create()
	second := create()
	first.Close()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	second.Close()
	if files, e := os.ReadDir(dir); e != nil || len(files) != 0 {
		t.Fatal(files, e)
	}
}

func TestTrayIconThemeUpdates(t *testing.T) {
	dir := t.TempDir()
	var theme, name string
	b := &Backend{
		newIndicator: func(string, string, uint32) uintptr { return 42 },
		status:       func(uintptr, uint32) {}, unref: func(uintptr) {},
		theme: func(_ uintptr, path string) { theme = path },
		icon:  func(_ uintptr, n, _ string) { name = n },
	}
	attrs := trayicon.DefaultTrayIconAttributes()
	attrs.Version = trayicon.Version027
	attrs.TempDirPath = &dir
	folder := muda.NativeIconFromKind(muda.NativeIconFolder)
	attrs.NativeIcon = &folder
	tray, err := trayicon.NewTrayIconWithID(b, trayicon.NewTrayIconId("test"), attrs)
	if err != nil {
		t.Fatal(err)
	}
	defer tray.Close()
	first := theme
	if name != folder.FreedesktopName(false) {
		t.Errorf("native name: %s", name)
	}
	icon, err := trayicon.IconFromRGBA(b, []byte{1, 2, 3, 255}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer icon.Close()
	if err := tray.SetIcon(&icon); err != nil {
		t.Fatal(err)
	}
	second := theme
	if first == second || name != "tray-icon-test-1" {
		t.Fatalf("theme %s -> %s, name %s", first, second, name)
	}
	if _, err := os.Stat(filepath.Join(second, name+".png")); err != nil {
		t.Fatal(err)
	}
	if err := tray.SetNativeIcon(&folder); err != nil || name != folder.FreedesktopName(false) {
		t.Fatalf("native %s: %v", name, err)
	}
	third := theme
	if err := tray.SetNativeIcon(nil); err != nil || name != "" {
		t.Fatalf("clear %s: %v", name, err)
	}
	tray.Close()
	for _, d := range []string{first, second, third, theme} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Errorf("stale directory %s: %v", d, err)
		}
	}
}
