//go:build !darwin && !windows

package global_shortcut

import (
	"fmt"
	"sync"

	"github.com/choism4/gouri/pkg/plugin"
)

// LinuxHook allows wiring an X11 XGrabKey or xdg-desktop-portal GlobalShortcuts
// implementation on Linux without Cgo.
type LinuxHook interface {
	Register(id uint32, accel Accelerator, onTrigger func(ShortcutState)) error
	Unregister(id uint32) error
}

type linuxBackend struct {
	mu      sync.RWMutex
	entries map[uint32]Accelerator
	hook    LinuxHook
}

var (
	sharedLinuxBackendOnce sync.Once
	sharedLinuxBackend     *linuxBackend
)

func defaultBackend() Backend {
	sharedLinuxBackendOnce.Do(func() {
		sharedLinuxBackend = &linuxBackend{
			entries: make(map[uint32]Accelerator),
		}
	})
	return sharedLinuxBackend
}

// SetLinuxHook installs an optional X11/Portal backend hook on Linux.
func SetLinuxHook(hook LinuxHook) {
	b := defaultBackend().(*linuxBackend)
	b.mu.Lock()
	b.hook = hook
	b.mu.Unlock()
}

func (b *linuxBackend) Register(id uint32, accel Accelerator, onTrigger func(state ShortcutState)) error {
	b.mu.Lock()
	hook := b.hook
	if hook == nil {
		b.mu.Unlock()
		return fmt.Errorf("%s: global shortcuts on linux need a key-grab backend (X11 or the GlobalShortcuts portal); install one with global_shortcut.SetLinuxHook", plugin.ErrCodeUnsupported)
	}
	b.entries[id] = accel
	b.mu.Unlock()
	if err := hook.Register(id, accel, onTrigger); err != nil {
		b.mu.Lock()
		delete(b.entries, id)
		b.mu.Unlock()
		return err
	}
	return nil
}

func (b *linuxBackend) Unregister(id uint32) error {
	b.mu.Lock()
	delete(b.entries, id)
	hook := b.hook
	b.mu.Unlock()
	if hook != nil {
		return hook.Unregister(id)
	}
	return nil
}
