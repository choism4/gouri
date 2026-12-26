//go:build !darwin && !windows

package tray

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/plugin/menu"
)

// LinuxHook allows embedding a StatusNotifierItem (D-Bus) or GTK status icon
// implementation at runtime on Linux without Cgo.
type LinuxHook interface {
	OnCreate(id string, title, tooltip string, icon []byte, visible bool) error
	OnUpdate(id string, title, tooltip string, icon []byte, visible bool, m *menu.Menu) error
	OnRemove(id string) error
}

type linuxTrayEntry struct {
	id       string
	title    string
	tooltip  string
	icon     []byte
	template bool
	menu     *menu.Menu
	visible  bool
}

type linuxBackend struct {
	mu      sync.RWMutex
	next    atomic.Uintptr
	entries map[uintptr]*linuxTrayEntry
	hook    LinuxHook
}

var (
	sharedLinuxBackendOnce sync.Once
	sharedLinuxBackend     *linuxBackend
)

func hookBackend() *linuxBackend {
	sharedLinuxBackendOnce.Do(func() {
		sharedLinuxBackend = &linuxBackend{
			entries: make(map[uintptr]*linuxTrayEntry),
		}
	})
	return sharedLinuxBackend
}

// SetLinuxHook installs an optional StatusNotifierItem/D-Bus hook for Linux tray updates.
func SetLinuxHook(hook LinuxHook) {
	b := hookBackend()
	b.mu.Lock()
	b.hook = hook
	b.mu.Unlock()
}

func (b *linuxBackend) Create(icon *TrayIcon) (uintptr, error) {
	h := b.next.Add(1)
	entry := &linuxTrayEntry{
		id:       icon.ID(),
		title:    icon.Title(),
		tooltip:  icon.Tooltip(),
		icon:     icon.Icon(),
		template: icon.IsIconAsTemplate(),
		menu:     icon.Menu(),
		visible:  icon.IsVisible(),
	}
	b.mu.Lock()
	hook := b.hook
	if hook == nil {
		b.mu.Unlock()
		return 0, fmt.Errorf("%s: tray icons on linux need a StatusNotifierItem backend; install one with tray.SetLinuxHook", plugin.ErrCodeUnsupported)
	}
	b.entries[h] = entry
	b.mu.Unlock()
	if err := hook.OnCreate(entry.id, entry.title, entry.tooltip, entry.icon, entry.visible); err != nil {
		b.mu.Lock()
		delete(b.entries, h)
		b.mu.Unlock()
		return 0, err
	}
	return h, nil
}

func (b *linuxBackend) update(handle uintptr, fn func(*linuxTrayEntry)) error {
	b.mu.Lock()
	entry := b.entries[handle]
	hook := b.hook
	if entry != nil {
		fn(entry)
	}
	var snap linuxTrayEntry
	if entry != nil {
		snap = *entry
	}
	b.mu.Unlock()
	if entry != nil && hook != nil {
		return hook.OnUpdate(snap.id, snap.title, snap.tooltip, snap.icon, snap.visible, snap.menu)
	}
	return nil
}

func (b *linuxBackend) SetTitle(handle uintptr, title string) error {
	return b.update(handle, func(e *linuxTrayEntry) { e.title = title })
}

func (b *linuxBackend) SetTooltip(handle uintptr, tooltip string) error {
	return b.update(handle, func(e *linuxTrayEntry) { e.tooltip = tooltip })
}

func (b *linuxBackend) SetIcon(handle uintptr, pngBytes []byte, template bool) error {
	return b.update(handle, func(e *linuxTrayEntry) {
		e.icon = append([]byte(nil), pngBytes...)
		e.template = template
	})
}

func (b *linuxBackend) SetIconAsTemplate(handle uintptr, template bool) error {
	return b.update(handle, func(e *linuxTrayEntry) { e.template = template })
}

func (b *linuxBackend) SetMenu(handle uintptr, m *menu.Menu) error {
	b.mu.RLock()
	entry, hook := b.entries[handle], b.hook
	if entry == nil {
		b.mu.RUnlock()
		return nil
	}
	snap := *entry
	b.mu.RUnlock()

	if hook != nil {
		if err := hook.OnUpdate(snap.id, snap.title, snap.tooltip, snap.icon, snap.visible, m); err != nil {
			return err
		}
	}
	// TrayIcon serializes menu changes. Other fields may have changed during OnUpdate.
	b.mu.Lock()
	entry.menu = m
	b.mu.Unlock()
	return nil
}

func (b *linuxBackend) SetVisible(handle uintptr, visible bool) error {
	return b.update(handle, func(e *linuxTrayEntry) { e.visible = visible })
}

func (b *linuxBackend) Remove(handle uintptr) error {
	b.mu.Lock()
	entry := b.entries[handle]
	delete(b.entries, handle)
	hook := b.hook
	b.mu.Unlock()
	if entry != nil && hook != nil {
		return hook.OnRemove(entry.id)
	}
	return nil
}
