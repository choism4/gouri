//go:build gouri_port && linux && !android

package tray

import (
	"sync"

	"github.com/choism4/gouri/pkg/plugin/menu"
)

// hookOrPort gives an icon to the hook of SetLinuxHook if there is one, and else to the port. An icon stays
// where it was made.
type hookOrPort struct {
	mu   sync.Mutex
	last uintptr
	made map[uintptr]madeIcon
}

type madeIcon struct {
	backend Backend
	handle  uintptr
}

var sharedHookOrPort = &hookOrPort{made: map[uintptr]madeIcon{}}

func defaultBackend() Backend { return sharedHookOrPort }

func (b *hookOrPort) Create(icon *TrayIcon) (uintptr, error) {
	hooks := hookBackend()
	hooks.mu.RLock()
	hooked := hooks.hook != nil
	hooks.mu.RUnlock()
	var backend Backend = portBackend{}
	if hooked {
		backend = hooks
	}
	handle, err := backend.Create(icon)
	if err != nil {
		return 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.last++
	b.made[b.last] = madeIcon{backend, handle}
	return b.last, nil
}

func (b *hookOrPort) with(handle uintptr, fn func(Backend, uintptr) error) error {
	b.mu.Lock()
	m, ok := b.made[handle]
	b.mu.Unlock()
	if !ok {
		return nil // as the hook alone
	}
	return fn(m.backend, m.handle)
}

func (b *hookOrPort) SetTitle(handle uintptr, title string) error {
	return b.with(handle, func(to Backend, h uintptr) error { return to.SetTitle(h, title) })
}
func (b *hookOrPort) SetTooltip(handle uintptr, tooltip string) error {
	return b.with(handle, func(to Backend, h uintptr) error { return to.SetTooltip(h, tooltip) })
}
func (b *hookOrPort) SetIcon(handle uintptr, data []byte, template bool) error {
	return b.with(handle, func(to Backend, h uintptr) error { return to.SetIcon(h, data, template) })
}
func (b *hookOrPort) SetIconAsTemplate(handle uintptr, template bool) error {
	return b.with(handle, func(to Backend, h uintptr) error { return to.SetIconAsTemplate(h, template) })
}
func (b *hookOrPort) SetMenu(handle uintptr, m *menu.Menu) error {
	return b.with(handle, func(to Backend, h uintptr) error { return to.SetMenu(h, m) })
}
func (b *hookOrPort) SetVisible(handle uintptr, visible bool) error {
	return b.with(handle, func(to Backend, h uintptr) error { return to.SetVisible(h, visible) })
}
func (b *hookOrPort) SetShowMenuOnLeftClick(handle uintptr, enable bool) error {
	return b.with(handle, func(to Backend, h uintptr) error {
		if lc, ok := to.(leftClickBackend); ok {
			return lc.SetShowMenuOnLeftClick(h, enable)
		}
		return nil
	})
}
func (b *hookOrPort) Remove(handle uintptr) error {
	err := b.with(handle, func(to Backend, h uintptr) error { return to.Remove(h) })
	b.mu.Lock()
	delete(b.made, handle)
	b.mu.Unlock()
	return err
}
