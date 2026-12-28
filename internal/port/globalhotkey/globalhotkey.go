// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from global-hotkey 0.8.0, src/lib.rs, src/error.rs and src/hotkey.rs.

// Package globalhotkey translates global-hotkey 0.8.0: keys that reach the program while another one has the keyboard.
package globalhotkey

import (
	"errors"
	"fmt"
	"runtime"
	"strings"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
)

// HotKey is HotKey. Make it with NewHotKey or Parse.
type HotKey struct {
	Mods kt.Modifiers
	Key  kt.Code
	ID   uint32
}

// NewHotKey is HotKey::new.
func NewHotKey(mods kt.Modifiers, key kt.Code) HotKey {
	if mods.Contains(kt.ModifiersMeta) {
		mods = mods&^kt.ModifiersMeta | kt.ModifiersSuper
	}
	return HotKey{mods, key, uint32(mods)<<16 | uint32(key)}
}

// String is HotKey::into_string.
func (h HotKey) String() string {
	out := ""
	for _, m := range []struct {
		bit  kt.Modifiers
		name string
	}{{kt.ModifiersShift, "shift+"}, {kt.ModifiersControl, "control+"}, {kt.ModifiersAlt, "alt+"}, {kt.ModifiersSuper, "super+"}} {
		if h.Mods.Contains(m.bit) {
			out += m.name
		}
	}
	return out + h.Key.String()
}

// debug is the Debug that the errors have.
func (h HotKey) debug() string {
	mods := ""
	for _, m := range []struct {
		bit  kt.Modifiers
		name string
	}{{kt.ModifiersAlt, "ALT"}, {kt.ModifiersControl, "CONTROL"}, {kt.ModifiersShift, "SHIFT"}, {kt.ModifiersSuper, "SUPER"}} {
		if h.Mods.Contains(m.bit) {
			mods += " | " + m.name
		}
	}
	if mods == "" {
		mods = " | 0x0"
	}
	return fmt.Sprintf("HotKey { mods: Modifiers(%s), key: %v, id: %d }", mods[3:], h.Key, h.ID)
}

// Parse is HotKey::from_str.
func Parse(s string) (HotKey, error) {
	tokens := strings.Split(s, "+")
	if len(tokens) == 1 {
		key, err := parseKey(s)
		return NewHotKey(0, key), err
	}
	invalid := fmt.Errorf(`Invalid hotkey format: "%s", an hotkey should have the modifiers first and only one main key, for example: "Shift + Alt + K"`, s) //nolint:staticcheck // the text of global-hotkey
	var mods kt.Modifiers
	var key *kt.Code
	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "" {
			return HotKey{}, fmt.Errorf("Found empty token while parsing hotkey: %s", s) //nolint:staticcheck // the text of global-hotkey
		}
		if key != nil {
			return HotKey{}, invalid
		}
		switch strings.ToUpper(token) {
		case "OPTION", "ALT":
			mods |= kt.ModifiersAlt
		case "CONTROL", "CTRL":
			mods |= kt.ModifiersControl
		case "COMMAND", "CMD", "SUPER":
			mods |= kt.ModifiersSuper
		case "SHIFT":
			mods |= kt.ModifiersShift
		case "COMMANDORCONTROL", "COMMANDORCTRL", "CMDORCTRL", "CMDORCONTROL":
			if runtime.GOOS == "darwin" {
				mods |= kt.ModifiersSuper
			} else {
				mods |= kt.ModifiersControl
			}
		default:
			k, err := parseKey(token)
			if err != nil {
				return HotKey{}, err
			}
			key = &k
		}
	}
	if key == nil {
		return HotKey{}, invalid
	}
	return NewHotKey(mods, *key), nil
}

func parseKey(key string) (kt.Code, error) {
	if code, ok := keys[strings.ToUpper(key)]; ok {
		return code, nil
	}
	return 0, fmt.Errorf(`Couldn't recognize "%s" as a valid key for hotkey, if you feel like it should be, please report this to https://github.com/tauri-apps/muda`, key) //nolint:staticcheck // the text of global-hotkey
}

// Event is GlobalHotKeyEvent.
type Event struct {
	ID      uint32
	Pressed bool // or else released
}

func failedToRegister(format string, args ...any) error {
	return fmt.Errorf("Unable to register hotkey: "+format, args...) //nolint:staticcheck // the text of global-hotkey
}

func failedToUnregister(h HotKey) error {
	return errors.New("Failed to unregister hotkey: " + h.debug()) //nolint:staticcheck // the text of global-hotkey
}

// Version selects global-hotkey behavior for a migrated shortcut plugin.
// The zero value is the version translated by this package.
type Version uint8

const (
	V08 Version = iota
	V06
	V07
)

func (v Version) alreadyRegistered(h HotKey) error {
	if v == V06 {
		// Original spelling in global-hotkey 0.6, exposed as a JS rejection.
		return errors.New("HotKey already registerd: " + h.debug()) //nolint:staticcheck // upstream text
	}
	return errors.New("HotKey already registered: " + h.debug()) //nolint:staticcheck // the text of global-hotkey
}
