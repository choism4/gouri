//go:build !android

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from global-hotkey 0.8.0, src/platform_impl/x11/mod.rs.

package globalhotkey

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/x11rb"
)

// Manager is GlobalHotKeyManager. Without an X server it does nothing and reports no error, as upstream does.
type Manager struct {
	jobs chan func(*x11)
	end  chan struct{} // the goroutine has ended
}

type state struct {
	id      uint32
	mods    uint16
	pressed bool
}

type x11 struct {
	version Version
	conn    *x11rb.Conn
	keys    map[byte][]*state
}

// The numbers that the X protocol has for what this uses.
const (
	shiftMask, lockMask, controlMask, mod1Mask, mod2Mask, mod4Mask = 1, 2, 4, 8, 16, 64

	keyPress, keyRelease = 2, 3
)

// NewManager is GlobalHotKeyManager::new. Events come one after the other, on a goroutine that is not the one of the
// connection: onEvent may register a hotkey, which waits for that one.
func NewManager(onEvent func(Event)) (*Manager, error) {
	return NewManagerForVersion(onEvent, V08)
}

// NewManagerForVersion selects the source release before registering any keys.
func NewManagerForVersion(onEvent func(Event), version Version) (*Manager, error) {
	m := &Manager{make(chan func(*x11)), make(chan struct{})}
	events := make(chan Event, 256)
	go func() {
		for e := range events {
			onEvent(e)
		}
	}()
	go func() {
		defer close(m.end)
		defer close(events)
		if err := m.run(events, version); err != nil {
			slog.Debug("global-hotkey", "error", err)
		}
	}()
	return m, nil
}

// Close ends the goroutine and gives the keys back.
func (m *Manager) Close() { _ = m.do(func(x *x11) error { return x.conn.Close() }) }

func (m *Manager) do(f func(*x11) error) error {
	answer := make(chan error, 1)
	select {
	case m.jobs <- func(x *x11) { answer <- f(x) }:
		return <-answer
	case <-m.end:
		return nil
	}
}

// Connected says whether there is an X server.
func (m *Manager) Connected() bool {
	connected := false
	_ = m.do(func(*x11) error { connected = true; return nil })
	return connected
}

func (m *Manager) Register(h HotKey) error {
	return m.do(func(x *x11) error { return x.register(h) })
}

func (m *Manager) Unregister(h HotKey) error {
	return m.do(func(x *x11) error { return x.unregister(h) })
}

// UnregisterAll goes on after an error, and returns the first one.
func (m *Manager) UnregisterAll(hotkeys []HotKey) error {
	return m.do(func(x *x11) (first error) {
		for _, h := range hotkeys {
			if err := x.unregister(h); err != nil && first == nil {
				first = err
			}
		}
		return first
	})
}

func (m *Manager) run(events chan<- Event, version Version) error {
	conn, err := x11rb.Dial()
	if err != nil {
		return fmt.Errorf("Unable to open x11 connection, maybe you are not running under X11? Other window systems on Linux are not supported by `global-hotkey` crate: %w", err) //nolint:staticcheck // the text of global-hotkey
	}
	defer func() { _ = conn.Close() }()
	xkb, err := conn.Extension("XKEYBOARD")
	if err != nil {
		return err
	}
	const useExtension, perClientFlags, useCoreKeyboard, detectableAutoRepeat = 0, 21, uint16(0x100), uint32(1)
	if _, err := conn.Call(xkb, useExtension, uint16(1), uint16(0)); err != nil {
		return err
	}
	if _, err := conn.Call(xkb, perClientFlags, useCoreKeyboard, uint16(0), detectableAutoRepeat, detectableAutoRepeat, uint32(0), uint32(0), uint32(0)); err != nil {
		return err
	}
	x := &x11{version: version, conn: conn, keys: map[byte][]*state{}}
	for {
		for {
			e, err := conn.Poll()
			if err != nil {
				return err
			}
			if e == nil {
				break
			}
			x.event(e, events)
		}
		select {
		case <-conn.More():
		case job := <-m.jobs:
			job(x)
		}
	}
}

func (x *x11) event(e *x11rb.Event, events chan<- Event) {
	mods := binary.LittleEndian.Uint16(e[28:]) & (controlMask | shiftMask | mod4Mask | mod1Mask)
	for _, s := range slices.Clone(x.keys[e[1]]) {
		switch {
		case e.Kind() == keyPress && !s.pressed && s.mods == mods, e.Kind() == keyRelease && s.pressed:
			s.pressed = !s.pressed
			events <- Event{s.id, s.pressed}
		}
	}
}

// ignoredMods are the locks. XGrabKey is about an exact state, so a key is taken with each of them.
var ignoredMods = [4]uint16{0, mod2Mask, lockMask, mod2Mask | lockMask}

// F13 through F24 first acquired X11 mappings in global-hotkey 0.8.
func (x *x11) keysym(h HotKey) (uint32, bool) {
	if x.version != V08 && h.Key >= kt.CodeF13 && h.Key <= kt.CodeF24 {
		return 0, false
	}
	keysym, ok := keysyms[h.Key]
	return keysym, ok
}

func (x *x11) register(h HotKey) error {
	mods := x11Mods(h.Mods)
	keysym, ok := x.keysym(h)
	if !ok {
		if x.version == V06 {
			return fmt.Errorf("Unable to register accelerator (unknown scancode for this key: %v).", h.Key) //nolint:staticcheck // upstream text
		}
		return failedToRegister("Unknown scancode for key: %v", h.Key)
	}
	code, err := x.keycode(keysym)
	if err != nil {
		return failedToRegister("%w", err)
	}
	if code == 0 {
		return failedToRegister("Unable to find keycode for key: %v", h.Key)
	}
	const async = byte(1)
	for _, m := range ignoredMods {
		if err := x.conn.Check(x11rb.GrabKey, 0, x.conn.Root, mods|m, code, async, async, byte(0), uint16(0)); err != nil {
			var refused x11rb.Error
			if !errors.As(err, &refused) || refused.Code != x11rb.Access {
				return failedToRegister("%w", err)
			}
			x.ungrab(code, mods)
			return x.version.alreadyRegistered(h)
		}
	}
	if slices.ContainsFunc(x.keys[code], func(s *state) bool { return s.mods == mods }) {
		return x.version.alreadyRegistered(h)
	}
	x.keys[code] = append(x.keys[code], &state{id: h.ID, mods: mods})
	return nil
}

func (x *x11) unregister(h HotKey) error {
	keysym, ok := x.keysym(h)
	if !ok {
		return failedToUnregister(h)
	}
	code, err := x.keycode(keysym)
	if err != nil || code == 0 {
		return failedToUnregister(h)
	}
	mods := x11Mods(h.Mods)
	x.ungrab(code, mods)
	x.keys[code] = slices.DeleteFunc(x.keys[code], func(s *state) bool { return s.mods == mods })
	return nil
}

func (x *x11) ungrab(code byte, mods uint16) {
	for _, m := range ignoredMods {
		_ = x.conn.Send(x11rb.UngrabKey, code, x.conn.Root, mods|m, uint16(0))
	}
}

func x11Mods(m kt.Modifiers) (out uint16) {
	if m.Contains(kt.ModifiersShift) {
		out |= shiftMask
	}
	if m.Intersects(kt.ModifiersSuper | kt.ModifiersMeta) {
		out |= mod4Mask
	}
	if m.Contains(kt.ModifiersAlt) {
		out |= mod1Mask
	}
	if m.Contains(kt.ModifiersControl) {
		out |= controlMask
	}
	return out
}

// keycode is keysym_to_keycode. It gives zero, which no key has, when the keyboard does not have the key.
func (x *x11) keycode(keysym uint32) (byte, error) {
	first := x.conn.MinKeycode
	r, err := x.conn.Call(x11rb.GetKeyboardMapping, 0, first, x.conn.MaxKeycode-first+1, uint16(0))
	if err != nil {
		return 0, err
	}
	perKey := int(r[1])
	for i := 32; perKey > 0 && i+4 <= len(r); i += 4 {
		if binary.LittleEndian.Uint32(r[i:]) == keysym {
			return first + byte((i-32)/4/perKey), nil //nolint:gosec // is at most MaxKeycode
		}
	}
	return 0, nil
}
