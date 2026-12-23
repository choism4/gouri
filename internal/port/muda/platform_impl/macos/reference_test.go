// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package macos

import (
	"encoding/json"
	"flag"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
	"github.com/choism4/gouri/internal/port/muda"
)

var update = flag.Bool("update", false, "write the inputs for testdata/upstream; see its main.rs")

func writeJSON[T any](t *testing.T, path string, rows []T) {
	t.Helper()
	var out strings.Builder
	for i, row := range rows {
		line, err := json.Marshal(row)
		must(t, err)
		out.WriteString(map[bool]string{true: "[", false: ",\n"}[i == 0])
		out.Write(line)
	}
	must(t, os.WriteFile(path, []byte(out.String()+"]\n"), 0o644))
}

// keyInputs is every key, with and without modifiers.
func keyInputs() (out []step) {
	for code := kt.Code(0); ; code++ {
		if parsed, err := kt.ParseCode(code.String()); err != nil || parsed != code {
			break
		}
		out = append(out, step{0, "code", code.String()})
	}
	for key := kt.NamedKey(0); ; key++ {
		if parsed, err := kt.ParseNamedKey(key.String()); err != nil || parsed != key {
			break
		}
		out = append(out, step{8, "named", key.String()})
	}
	for _, s := range []string{"a", "A", "+", "é", "е", "한", "🎉", "", "ab", "e\u0301", " ", "\n", "&", "ß"} {
		out = append(out, step{8, "character", s})
	}
	// Alt, Control, Meta, Shift and Super, and Caps Lock, which is no modifier of a menu.
	for i := range 64 {
		mods := 0
		for bit, mod := range []int{0x01, 0x08, 0x40, 0x200, 0x2000, 0x04} {
			if i>>bit&1 == 1 {
				mods |= mod
			}
		}
		out = append(out, step{mods, "code", "KeyK"}, step{mods, "code", "NumpadAdd"}, step{mods, "character", "k"})
	}
	return out
}

// scriptInputs is two scripts for what random ones rarely do, and some of those.
func scriptInputs() (out [][]step) {
	kinds := []step{{"submenu", "s", "All", true}}
	for i, kind := range []string{"Separator", "SectionHeader", "Copy", "Cut", "Paste", "PasteAndMatchStyle", "Delete",
		"SelectAll", "Undo", "Redo", "Minimize", "Maximize", "ActualSize", "ZoomIn", "ZoomOut", "Fullscreen", "Hide",
		"HideOthers", "ShowAll", "CloseWindow", "Quit", "About", "BringAllToFront", "StartSpeaking", "StopSpeaking",
		"StartDictation", "EmojiAndSymbols"} {
		name := "p" + string(rune('A'+i))
		// Hide, Hide Others and Quit without a text have the name of the application in it.
		var text any
		if strings.HasPrefix(kind, "Hide") || kind == "Quit" || kind == "About" {
			text = "&" + kind
		}
		kinds = append(kinds, step{"predefined", name, kind, text}, step{"insert", "s", name})
	}
	kinds = append(kinds, step{"text", "pC", "Kopie&ren"})

	clicks := []step{
		{"submenu", "top", "Top", true}, {"submenu", "sub", "Sub", true},
		{"item", "a", "&A", true, nil}, {"check", "c", "C", true, nil, false}, {"icon", "i", "I", true, nil, step{2, 2}},
		{"insert", "sub", "a"}, {"insert", "sub", "c"}, {"insert", "top", "sub"}, {"insert", "top", "sub"},
		{"insert", "sub", "i", 0}, {"insert", "top", "c"},
		{"click", "top", []int{2}}, {"click", "sub", []int{0}}, {"click", "top", []int{1, 2}}, {"click", "top", []int{0, 1}},
		{"click", "top", []int{0}},
		// AppKit may keep an item that is gone for muda. A click on it still sends the event.
		{"hold", "held a", "top", []int{0, 1}}, {"hold", "held c", "top", []int{1, 2}},
		{"remove", "sub", "a"}, {"click_held", "held a"}, {"close", "a"}, {"click_held", "held a"},
		{"release", "held a"}, {"remove_at", "top", 2}, {"remove_at", "top", 0}, {"close", "c"}, {"close", "sub"},
		{"click_held", "held c"}, {"close", "top"}, {"click_held", "held c"}, {"release", "held c"},
	}
	// A child that cannot be created. The instances before it stay behind, upstream too.
	broken := []step{
		{"submenu", "s", "S", true}, {"submenu", "t", "T", true}, {"submenu", "u", "U", true},
		{"item", "a", "a", true, nil}, {"item", "b", "b", true, nil}, {"insert", "s", "a"}, {"insert", "s", "b"},
		{"accelerator", "b", step{0, "code", "AltLeft"}}, {"insert", "t", "s"}, {"insert", "u", "t"}, {"insert", "t", "b"},
		{"text", "a", "still works"}, {"remove", "s", "b"}, {"insert", "t", "s"}, {"close", "s"}, {"close", "a"},
	}
	icons := []step{{"submenu", "s", "S", true}, {"icon", "i", "I", true, nil, nil}, {"insert", "s", "i"}}
	for _, name := range nativeIcons {
		icons = append(icons, step{"set_icon", "i", name})
	}
	out = append(out, kinds, clicks, broken, icons)
	for seed := range uint64(12) {
		out = append(out, randomScript(rand.New(rand.NewPCG(seed, 20)), 45, false))
	}
	return out
}

// liveInputs is for the menu bar and the menus that the application knows. It needs a window server.
func liveInputs() [][]step {
	bar := []step{
		{"menu", "bar"}, {"menu", "other"}, {"submenu", "w", "Window", true}, {"submenu", "h", "Help", true},
		{"item", "a", "A", true, nil}, {"insert", "w", "a"},
		// Not in the menu bar yet, so nothing happens.
		{"windows_menu", "w"}, {"insert", "bar", "w"}, {"insert", "bar", "h"}, {"windows_menu", "w"},
		{"init_for_nsapp", "bar"}, {"windows_menu", "w"}, {"help_menu", "h"},
		{"insert", "bar", "w"}, {"windows_menu", "w"}, {"remove_at", "bar", 0}, {"windows_menu", "w"},
		{"insert", "other", "h"}, {"help_menu", "h"}, {"remove_for_nsapp", "other"}, {"help_menu", "h"},
		{"init_for_nsapp", "other"}, {"help_menu", "h"}, {"close", "h"}, {"close", "w"}, {"close", "bar"}, {"close", "other"},
	}
	services := []step{
		{"menu", "bar"}, {"submenu", "s", "App", true}, {"predefined", "p", "Services", nil}, {"insert", "s", "p"},
		{"insert", "bar", "s"}, {"insert", "bar", "s"}, {"init_for_nsapp", "bar"}, {"remove_at", "bar", 0},
		{"remove", "s", "p"}, {"insert", "s", "p"}, {"close", "p"}, {"close", "s"}, {"remove_at", "bar", 0}, {"close", "bar"},
	}
	popups := []step{
		{"submenu", "s", "S", true}, {"item", "a", "A", true, nil}, {"insert", "s", "a"}, {"menu", "m"}, {"insert", "m", "s"},
		{"popup", "s", nil}, {"popup", "s", step{"logical", 10.5, 20}}, {"popup", "m", step{"physical", 30, 5000}}, {"popup", "m", nil},
	}
	about := []step{
		{"submenu", "s", "S", true}, {"predefined", "p", "About", "About", map[string]any{"about": true}},
		{"insert", "s", "p"}, {"click", "s", []int{0}}, {"about_panel", "Name", "1.2", "3", "(c)", "Thanks"},
		{"predefined", "q", "About", "About"}, {"insert", "s", "q"},
		{"click", "s", []int{1}}, {"about_panel", "(process)"},
	}
	return [][]step{bar, services, popups, about}
}

func TestInputsAreUpToDate(t *testing.T) {
	if *update {
		writeJSON(t, "testdata/keys.json", keyInputs())
		writeJSON(t, "testdata/scripts.json", scriptInputs())
	}
	var keys []step
	readJSON(t, "testdata/keys.json", &keys)
	var scripts [][]step
	readJSON(t, "testdata/scripts.json", &scripts)
	same := func(name string, got, want any) {
		a, err := json.Marshal(got)
		must(t, err)
		b, err := json.Marshal(want)
		must(t, err)
		if string(a) != string(b) {
			t.Errorf("testdata/%s.json is not what this file makes; run the tests with -update and record again", name)
		}
	}
	same("keys", keys, keyInputs())
	same("scripts", scripts, scriptInputs())
}

type keyOutcome struct {
	Error string
	Key   string
	Mask  uint64
}

// TestKeysMatchUpstream compares the key equivalent, mask and error of every key with what the crate gave
// to AppKit.
func TestKeysMatchUpstream(t *testing.T) {
	var inputs []step
	var want []keyOutcome
	readJSON(t, "testdata/keys.json", &inputs)
	readJSON(t, "testdata/upstream_keys.json", &want)
	equal(t, "keys", len(inputs), len(want))
	for i, input := range inputs {
		physical, logical := accelerator([]any(input))
		a := &muda.MenuAccelerator{Physical: physical, Logical: logical}
		key, err := keyEquivalent(a)
		if want[i].Error != "" {
			if err == nil || err.Error() != want[i].Error {
				t.Errorf("%v: error %v, want %s", input, err, want[i].Error)
			}
			continue
		}
		if err != nil || key != want[i].Key || uint64(modifierMask(a)) != want[i].Mask {
			t.Errorf("%v = %q, %d, %v, want %q, %d", input, key, modifierMask(a), err, want[i].Key, want[i].Mask)
		}
	}
	if _, err := keyKeyEquivalent(nil); err == nil {
		t.Error("nil is a key")
	}
}
