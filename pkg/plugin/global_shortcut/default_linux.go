//go:build !android

package global_shortcut

import (
	"fmt"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/globalhotkey"
)

// hookOrX11 gives a shortcut to the hook of SetLinuxHook if there is one, and else to the X server. A shortcut stays
// where it was registered.
type hookOrX11 struct {
	mu      sync.Mutex
	manager *globalhotkey.Manager
	keys    map[uint32]globalhotkey.HotKey // by the id of the plugin
	pressed map[uint32]func(ShortcutState) // by the id of the hotkey
}

var sharedHookOrX11 = &hookOrX11{keys: map[uint32]globalhotkey.HotKey{}, pressed: map[uint32]func(ShortcutState){}}

func defaultBackend() Backend { return sharedHookOrX11 }

func (b *hookOrX11) Register(id uint32, accel Accelerator, onTrigger func(ShortcutState)) error {
	hooks := hookBackend()
	hooks.mu.RLock()
	hooked := hooks.hook != nil
	hooks.mu.RUnlock()
	if hooked {
		return hooks.Register(id, accel, onTrigger)
	}
	key, err := globalhotkey.Parse(accel.Raw)
	if err != nil {
		if key, err = globalhotkey.Parse(accel.Canonical); err != nil {
			return err
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.manager == nil || !b.manager.Connected() {
		m, err := globalhotkey.NewManager(b.trigger)
		if err != nil {
			return err
		}
		if !m.Connected() {
			return hooks.Register(id, accel, onTrigger) // says what is missing
		}
		b.manager = m
	}
	if err := b.manager.Register(key); err != nil {
		if strings.HasPrefix(err.Error(), "HotKey already registered") {
			return fmt.Errorf("%w: %s", ErrShortcutAlreadyRegistered, accel.Canonical)
		}
		return err
	}
	b.keys[id], b.pressed[key.ID] = key, onTrigger
	return nil
}

func (b *hookOrX11) trigger(e globalhotkey.Event) {
	b.mu.Lock()
	onTrigger := b.pressed[e.ID]
	b.mu.Unlock()
	if onTrigger == nil {
		return
	}
	if e.Pressed {
		onTrigger(StatePressed)
	} else {
		onTrigger(StateReleased)
	}
}

func (b *hookOrX11) Unregister(id uint32) error {
	b.mu.Lock()
	key, ok := b.keys[id]
	if ok {
		defer b.mu.Unlock()
		delete(b.keys, id)
		delete(b.pressed, key.ID)
		return b.manager.Unregister(key)
	}
	b.mu.Unlock()
	return hookBackend().Unregister(id)
}
