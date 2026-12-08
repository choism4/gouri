//go:build !darwin && !windows

package menu

import (
	"sync"
	"sync/atomic"
)

type linuxBackend struct {
	mu          sync.RWMutex
	nextHandle  atomic.Uintptr
	handles     map[*Menu]uintptr
	appMenu     *Menu
	windowMenus map[string]*Menu
}

var (
	sharedLinuxBackendOnce sync.Once
	sharedLinuxBackend     *linuxBackend
)

func defaultBackend() Backend {
	sharedLinuxBackendOnce.Do(func() {
		sharedLinuxBackend = &linuxBackend{
			handles:     make(map[*Menu]uintptr),
			windowMenus: make(map[string]*Menu),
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

func (b *linuxBackend) SetAsAppMenu(m *Menu) error {
	b.mu.Lock()
	b.appMenu = m
	b.mu.Unlock()
	return nil
}

func (b *linuxBackend) SetAsWindowMenu(m *Menu, windowLabel string) error {
	b.mu.Lock()
	b.windowMenus[windowLabel] = m
	b.mu.Unlock()
	return nil
}

func (b *linuxBackend) Popup(_ *Menu, _ string, _ *PopupPosition) error {
	return nil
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
