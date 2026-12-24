//go:build !darwin && !windows && (!gouri_port || !linux || android)

package menu

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/pkg/plugin"
)

type linuxBackend struct {
	mu         sync.RWMutex
	nextHandle atomic.Uintptr
	handles    map[*Menu]uintptr
}

var (
	sharedLinuxBackendOnce sync.Once
	sharedLinuxBackend     *linuxBackend
)

func defaultBackend() Backend {
	sharedLinuxBackendOnce.Do(func() {
		sharedLinuxBackend = &linuxBackend{
			handles: make(map[*Menu]uintptr),
		}
	})
	return sharedLinuxBackend
}

func (b *linuxBackend) SyncMenu(m *Menu) (uintptr, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if h, ok := b.handles[m]; ok && h != 0 {
		return h, nil
	}
	h := b.nextHandle.Add(1)
	b.handles[m] = h
	return h, nil
}

// errLinuxMenuDisplay is returned for operations that would show a menu: this
// backend keeps the menu model only. On linux the window menu bar is the
// runtime's app menu (core.MenuItem trees, built with GTK there).
func errLinuxMenuDisplay(op string) error {
	return fmt.Errorf("%s: menu %s is not implemented on linux; set the app menu on the runtime (core.MenuItem) instead", plugin.ErrCodeUnsupported, op)
}

func (b *linuxBackend) SetAsAppMenu(*Menu) error {
	return errLinuxMenuDisplay("set_as_app_menu")
}

func (b *linuxBackend) SetAsWindowMenu(*Menu, string) error {
	return errLinuxMenuDisplay("set_as_window_menu")
}

func (b *linuxBackend) Popup(*Menu, string, *PopupPosition) error {
	return errLinuxMenuDisplay("popup")
}

func (b *linuxBackend) UpdateItem(_ Item) error {
	return nil
}

func (b *linuxBackend) DestroyMenu(handle uintptr) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for m, h := range b.handles {
		if h == handle {
			delete(b.handles, m)
			break
		}
	}
	return nil
}
