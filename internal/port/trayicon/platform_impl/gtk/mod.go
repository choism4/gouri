// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// From tray-icon 0.25.1 src/platform_impl/gtk/mod.rs.
package gtk

import (
	"errors"
	"fmt"
	"github.com/choism4/gouri/internal/port/muda"
	gtk "github.com/choism4/gouri/internal/port/muda/platform_impl/gtk"
	"github.com/choism4/gouri/internal/port/trayicon"
	"os"
	"path/filepath"
	"strings"
)

// libappindicator 0.9 enables libappindicator-sys/backcompat by default.
func findLibrary(open func(string) error) error {
	var failures []error
	for _, name := range []string{"libayatana-appindicator3.so.1", "libappindicator3.so.1", "libayatana-appindicator3.so", "libappindicator3.so"} {
		if err := open(name); err == nil {
			return nil
		} else {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
		}
	}
	return fmt.Errorf("AppIndicator unavailable: %w", errors.Join(failures...))
}

type Backend struct {
	newIndicator func(string, string, uint32) uintptr
	status       func(uintptr, uint32)
	theme        func(uintptr, string)
	icon, label  func(uintptr, string, string)
	menu         func(uintptr, uintptr)
	unref        func(uintptr)
	context      func(muda.ContextMenu) (uintptr, error)
}
type indicator struct{ *state }
type state struct {
	b       *Backend
	id      string
	ptr     uintptr
	dir     *string
	file    ownedFile
	counter uint32
	menu    muda.ContextMenu
}

func (b *Backend) NewTrayIcon(id trayicon.TrayIconId, a trayicon.TrayIconAttributes) (trayicon.PlatformTrayIcon, error) {
	p := b.newIndicator("tray-icon tray app "+id.Value, "", 0)
	if p == 0 {
		return nil, errors.New("app_indicator_new failed")
	}
	i := &indicator{&state{b: b, id: id.Value, ptr: p}}
	i.SetTempDirPath(a.TempDirPath)
	b.status(p, 1)
	if err := i.replace(a.Icon, 0, "icon"); err != nil {
		i.Close()
		return nil, err
	}
	if err := i.SetMenu(a.Menu); err != nil {
		i.Close()
		return nil, err
	}
	if a.Title != nil {
		i.SetTitle(a.Title)
	}
	return i, nil
}
func (i *indicator) SetIcon(v *trayicon.Icon) error { return i.replace(v, i.counter+1, "tray icon") }

// Prepare first. On I/O failure the shared setter contract requires that the
// previously displayed file still exists, unlike remove-before-write upstream.
func (i *indicator) replace(v *trayicon.Icon, n uint32, description string) error {
	parent, path, err := tempIconPath(i.dir, i.id, n)
	if err != nil {
		return err
	}
	f := ownedFile{path: path}
	if v != nil {
		// Do not truncate a symlink, another tray's icon, or a file planted
		// in the shared temporary directory.
		out, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		f.info, e = out.Stat()
		if e == nil {
			e = writePNG(out, v)
		}
		if err := out.Close(); e == nil {
			e = err
		}
		if e != nil {
			f.remove()
			return e
		}
	}
	i.file.remove()
	i.file = f
	i.counter = n
	i.b.theme(i.ptr, parent)
	i.b.icon(i.ptr, path, description)
	return nil
}
func (i *indicator) SetMenu(m muda.ContextMenu) error {
	// None makes no set_menu call upstream. The old menu is still displayed,
	// so keep its owner until a real replacement or native disposal.
	if m == nil {
		return nil
	}
	keep := m.CloneContextMenu()
	if keep == nil {
		return muda.ErrClosed
	}
	context := i.b.context
	if context == nil {
		context = gtk.Context
	}
	ptr, err := context(keep)
	if err != nil {
		keep.Close()
		return err
	}
	i.b.menu(i.ptr, ptr)
	old := i.menu
	i.menu = keep
	if old != nil {
		old.Close()
	}
	return nil
}
func (*indicator) SetTooltip(*string) error { return nil }
func (i *indicator) SetTitle(s *string) {
	v := ""
	if s != nil {
		v = *s
	}
	i.b.label(i.ptr, v, "")
}
func (i *indicator) SetVisible(on bool) error {
	var status uint32
	if on {
		status = 1
	}
	i.b.status(i.ptr, status)
	return nil
}
func (i *indicator) SetTempDirPath(s *string) {
	i.dir = nil
	if s != nil {
		v := *s
		i.dir = &v
	}
}
func (*indicator) Rect() (trayicon.Rect, bool)                      { return trayicon.Rect{}, false }
func (i *indicator) AppIndicator() uintptr                          { return i.ptr }
func (*indicator) SetIconAsTemplate(bool)                           {}
func (*indicator) SetIconWithAsTemplate(*trayicon.Icon, bool) error { return nil }
func (*indicator) SetShowMenuOnLeftClick(bool)                      {}
func (*indicator) SetShowMenuOnRightClick(bool)                     {}
func (*indicator) ShowMenu()                                        {}
func (i *indicator) Close() {
	if i == nil || i.state == nil || i.ptr == 0 {
		return
	}
	p := i.ptr
	i.ptr = 0
	i.b.status(p, 0)
	i.file.remove()
	i.b.unref(p)
	if i.menu != nil {
		i.menu.Close()
		i.menu = nil
	}
}

type ownedFile struct {
	path string
	info os.FileInfo
}

func (f ownedFile) remove() {
	if f.info != nil {
		if info, e := os.Lstat(f.path); e == nil && os.SameFile(info, f.info) {
			_ = os.Remove(f.path)
		}
	}
}
func tempIconPath(dir *string, id string, counter uint32) (string, string, error) {
	if strings.ContainsAny(id, "/\\\x00") {
		return "", "", errors.New("invalid tray filename")
	}
	base := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(base) {
		base = os.TempDir()
	}
	base = filepath.Join(base, "tray-icon")
	if dir != nil {
		base = *dir
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", "", err
	}
	st, err := os.Lstat(base)
	if err != nil {
		return "", "", err
	}
	if !st.IsDir() || !safeDirectory(st) {
		return "", "", errors.New("unsafe tray icon directory")
	}
	return base, filepath.Join(base, fmt.Sprintf("tray-icon-%s-%d.png", id, counter)), nil
}
