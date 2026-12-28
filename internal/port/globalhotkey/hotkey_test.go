// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package globalhotkey

import (
	_ "embed"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	kt "github.com/choism4/gouri/internal/port/keyboardtypes"
)

// parseCases are strings and what global-hotkey 0.8.0 makes of them on Linux: Debug and Display, or the error.
//
//go:embed testdata/parse.json
var parseCases []byte

func TestParse(t *testing.T) {
	var cases [][2]string
	if err := json.Unmarshal(parseCases, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 800 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, c := range cases {
		h, err := Parse(c[0])
		got := h.debug() + " " + h.String()
		if err != nil {
			got = err.Error()
		}
		if runtime.GOOS == "darwin" && strings.Contains(strings.ToUpper(c[0]), "ORC") {
			continue // TestCommandOrControl
		}
		if got != c[1] {
			t.Errorf("Parse(%q)\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}

func TestCommandOrControl(t *testing.T) {
	want := NewHotKey(kt.ModifiersControl, kt.CodeSpace)
	if runtime.GOOS == "darwin" {
		want = NewHotKey(kt.ModifiersSuper, kt.CodeSpace)
	}
	for _, name := range []string{"CommandOrControl", "CommandOrCtrl", "CmdOrCtrl", "CmdOrControl"} {
		if h, err := Parse(name + "+Space"); err != nil || h != want {
			t.Errorf("%s: %v, %v", name, h, err)
		}
	}
}

func TestNewHotKey(t *testing.T) {
	if a, b := NewHotKey(kt.ModifiersMeta|kt.ModifiersAlt, kt.CodeKeyR), NewHotKey(kt.ModifiersSuper|kt.ModifiersAlt, kt.CodeKeyR); a != b {
		t.Errorf("%v is not %v", a, b)
	}
}

func TestDuplicateRegistrationText(t *testing.T) {
	h := NewHotKey(kt.ModifiersControl|kt.ModifiersShift, kt.CodeKeyK)
	for _, v := range []Version{V06, V07, V08} {
		word := "registered"
		if v == V06 {
			word = "registerd"
		}
		want := "HotKey already " + word + ": HotKey { mods: Modifiers(CONTROL | SHIFT), key: KeyK, id: 34078749 }"
		if err := v.alreadyRegistered(h); err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}
