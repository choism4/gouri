// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package muda

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
	"unicode"
	"unicode/utf8"
)

// reference is testdata/upstream_macos.json: what the published, unmodified muda 0.20.0 answered on
// macOS. testdata/upstream is the program that asked it.
type reference struct {
	FirstIDs []string `json:"first_ids"`
	BadIcons []struct {
		Len           int
		Width, Height uint32
		Error         *string
	} `json:"bad_icons"`
	OsErrors []struct {
		Code                         int32
		Kind, Message, Display, Text string
	} `json:"os_errors"`
	Changes struct {
		Steps []struct {
			Step    string
			Changed bool
		}
		CheckedAfterDrop     bool   `json:"checked_after_drop"`
		CheckedAfterActivate bool   `json:"checked_after_activate"`
		IconAfterDrop        bool   `json:"icon_after_drop"`
		TextAfterDrop        string `json:"text_after_drop"`
	}
	Events struct {
		Sent, Received int
		Ordered        bool
	}
	Predefined []struct {
		Name, Text         string
		Enabled, Separator bool
	}
	Accelerators []struct {
		Input             string
		Physical, Logical recordedAccelerator
	}
	Uppercase [][2]rune
}

type recordedAccelerator struct {
	Mods  uint32
	Kind  string
	Key   string
	ID    uint32
	Error *struct{ Kind, Arg, Text string }
}

func loadReference(t *testing.T) (ref reference) {
	t.Helper()
	raw, err := os.ReadFile("testdata/upstream_macos.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &ref); err != nil {
		t.Fatal(err)
	}
	return ref
}

func recordedError(err error) recordedAccelerator {
	parse, ok := err.(AcceleratorParseError)
	if !ok {
		return recordedAccelerator{Key: "not an AcceleratorParseError"}
	}
	kinds := map[AcceleratorParseErrorKind]string{
		AcceleratorParseErrorUnsupportedKey: "UnsupportedKey",
		AcceleratorParseErrorEmptyToken:     "EmptyToken",
		AcceleratorParseErrorInvalidFormat:  "InvalidFormat",
	}
	return recordedAccelerator{Error: &struct{ Kind, Arg, Text string }{kinds[parse.Kind], parse.Value, parse.Error()}}
}

func parseBoth(input string, os TargetOS) (physical, logical recordedAccelerator) {
	if a, err := ParseAcceleratorFor(input, os); err != nil {
		physical = recordedError(err)
	} else {
		physical = recordedAccelerator{Mods: uint32(a.Modifiers()), Key: a.Key().String(), ID: a.ID()}
	}
	if a, err := ParseKeyAcceleratorFor(input, os); err != nil {
		logical = recordedError(err)
	} else {
		logical = recordedAccelerator{Mods: uint32(a.Modifiers()), Key: a.Key().String(), ID: a.ID(), Kind: "Named"}
		if _, ok := a.Key().(ktCharacter); ok {
			logical.Kind = "Character"
		}
	}
	return physical, logical
}

func compareAccelerator(t *testing.T, what string, got, want recordedAccelerator) {
	t.Helper()
	if (got.Error == nil) != (want.Error == nil) || got.Error != nil && *got.Error != *want.Error {
		t.Errorf("%s: error %+v, want %+v", what, got.Error, want.Error)
	}
	got.Error, want.Error = nil, nil
	if got != want {
		t.Errorf("%s = %+v, want %+v", what, got, want)
	}
}

func TestAcceleratorsMatchUpstream(t *testing.T) {
	ref := loadReference(t)
	if len(ref.Accelerators) < 700 {
		t.Fatalf("only %d inputs recorded", len(ref.Accelerators))
	}
	for _, r := range ref.Accelerators {
		physical, logical := parseBoth(r.Input, TargetOSMacOS)
		compareAccelerator(t, "physical "+r.Input, physical, r.Physical)
		compareAccelerator(t, "logical "+r.Input, logical, r.Logical)
	}
}

// There is no recording from Windows or Linux. In src/accelerator the only difference between the
// systems is CMD_OR_CTRL: Super on macOS, Control elsewhere. So elsewhere CmdOrCtrl has to give what
// was recorded for Ctrl, an error excepted, which quotes the input.
func TestAcceleratorsOutsideMacOS(t *testing.T) {
	ref := loadReference(t)
	alias := regexp.MustCompile("(?i)(command|cmd)or(control|ctrl)")
	recorded := map[string]int{}
	for i, r := range ref.Accelerators {
		recorded[r.Input] = i
	}
	for _, os := range []TargetOS{TargetOSWindows, TargetOSLinux} {
		for _, r := range ref.Accelerators {
			want := r
			if r.Physical.Error == nil || r.Logical.Error == nil {
				i, ok := recorded[alias.ReplaceAllString(r.Input, "Ctrl")]
				if !ok {
					t.Fatalf("%q has no recording with Ctrl", r.Input)
				}
				want = ref.Accelerators[i]
				if r.Physical.Error != nil {
					want.Physical = r.Physical
				}
				if r.Logical.Error != nil {
					want.Logical = r.Logical
				}
			}
			physical, logical := parseBoth(r.Input, os)
			compareAccelerator(t, "physical "+r.Input, physical, want.Physical)
			compareAccelerator(t, "logical "+r.Input, logical, want.Logical)
		}
	}
}

func TestUppercaseMatchesUpstream(t *testing.T) {
	want := map[rune]string{}
	for _, pair := range loadReference(t).Uppercase {
		want[pair[0]] = string(pair[1])
	}
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		upper, ok := want[r]
		if !ok {
			upper = string(r)
		}
		if multi, ok := rustUpperMulti[r]; ok {
			upper = multi
		}
		if got := rustToUppercase(string(r)); got != upper {
			t.Errorf("uppercase of %U = %q, want %q", r, got, upper)
		}
	}
	equal(t, "several characters", rustToUppercase("ß\ufb01\u0390"), "SSFI\u0399\u0308\u0301")
}

func TestIconErrorsMatchUpstream(t *testing.T) {
	ref := loadReference(t)
	for _, r := range ref.BadIcons {
		for name, check := range map[string]func() BadIcon{
			"RgbaIcon": func() BadIcon { _, err := NewRgbaIconFromRGBA(make([]byte, r.Len), r.Width, r.Height); return err },
			"NoIcon":   func() BadIcon { _, err := NewNoIconFromRGBA(make([]byte, r.Len), r.Width, r.Height); return err },
		} {
			err := check()
			switch {
			case (err == nil) != (r.Error == nil):
				t.Errorf("%s of %d bytes %dx%d: %v", name, r.Len, r.Width, r.Height, err)
			case err != nil:
				equal(t, name, err.Error(), *r.Error)
			}
		}
	}
	for _, r := range ref.OsErrors {
		err := BadIconOsError{Err: OsError{Code: r.Code, Message: r.Message, Kind: r.Kind}}
		equal(t, "BadIcon::OsError", err.Error(), r.Text)
		equal(t, "io::Error", err.Unwrap().Error(), r.Display)
	}
	equal(t, "kind of a Windows code", NewWindowsOsError(5, "").Kind, "PermissionDenied")
	equal(t, "kind of an unknown code", NewWindowsOsError(1407, "").Kind, "Uncategorized")
}

func TestFirstIDsMatchUpstream(t *testing.T) {
	previous := idCounter
	idCounter = newIDCounter()
	defer func() { idCounter = previous }()
	b := newFakeBackend(t)
	var got []string
	for range 3 {
		got = append(got, NewMenuItem(b, "", true, nil).IntoID().Value)
	}
	equalSlices(t, "first ids", got, loadReference(t).FirstIDs)
}

func TestEventsMatchUpstream(t *testing.T) {
	resetEvents(t)
	ref := loadReference(t).Events
	b := newFakeBackend(t)
	var sent []string
	for range ref.Sent {
		item := NewMenuItem(b, "", true, nil)
		snapshot := item.Kind()
		view := snapshot.Snapshot().(MenuItemSnapshot)
		view.Activate.Invoke()
		view.Close()
		snapshot.Close()
		sent = append(sent, item.IntoID().Value)
	}
	equal(t, "waiting", MenuEventReceiver().Len(), ref.Received)
	if ref.Ordered {
		equalSlices(t, "events", receivedIDs(), sent)
	}
}

func TestChangeEventsMatchUpstream(t *testing.T) {
	resetEvents(t)
	ref := loadReference(t).Changes
	b := newFakeBackend(t)
	icon := b.icon()
	defer icon.Close()
	item := newNormal(b, "n")
	check := NewCheckMenuItemWithID(b, NewMenuId("c"), "a", true, false, nil)
	withIcon := NewIconMenuItemWithID(b, NewMenuId("i"), "a", true, &icon, nil)
	predefined := NewCopy(b, TargetOSMacOS, 0, ptr("Copy"))
	checkView := snapshotFromCheck(check).(CheckMenuItemSnapshot)
	defer checkView.Close()
	iconView := snapshotFromIcon(withIcon).(IconMenuItemSnapshot)
	defer iconView.Close()

	steps := map[string]func(){
		"normal new":                func() { newNormal(b, "x").Close() },
		"normal clone":              func() { item.Clone().Close() },
		"normal set_text":           func() { item.SetText("b") },
		"normal set_styled_text":    func() { item.SetStyledText([]StyledTextPart{{Text: "c"}}) },
		"normal set_enabled":        func() { item.SetEnabled(false) },
		"normal set_accelerator":    func() { _ = item.SetAccelerator(nil) },
		"normal read":               func() { item.Text(); item.IsEnabled() },
		"normal drop":               item.Close,
		"check set_checked":         func() { check.SetChecked(true) },
		"check activate":            checkView.Activate.Invoke,
		"check drop":                check.Close,
		"check activate after drop": func() { equal(t, "checked", checkView.IsChecked(), ref.CheckedAfterDrop); checkView.Activate.Invoke() },
		"icon set_icon":             func() { withIcon.SetIcon(&icon) },
		"icon set_native_icon":      func() { withIcon.SetNativeIcon(ptr(NativeIconFromKind(NativeIconAdd))) },
		"icon set_icon again":       func() { withIcon.SetIcon(&icon) },
		"icon drop":                 withIcon.Close,
		"predefined set_text":       func() { predefined.SetText("x") },
		"predefined drop":           predefined.Close,
	}
	equal(t, "steps", len(ref.Steps), len(steps))
	for _, r := range ref.Steps {
		changed()
		steps[r.Step]()
		equal(t, "change event of "+r.Step, changed(), r.Changed)
	}
	equal(t, "checked after activate", checkView.IsChecked(), ref.CheckedAfterActivate)
	equal(t, "icon kept", iconView.Icon() != nil, ref.IconAfterDrop)
	equal(t, "text kept", iconView.Text(), ref.TextAfterDrop)
}

func TestPredefinedMatchesUpstream(t *testing.T) {
	for i, r := range loadReference(t).Predefined {
		equal(t, "name", predefinedRows[i].name, r.Name)
		b := newFakeBackend(t)
		var text *string
		if r.Name == "section_header" {
			text = &r.Text
		}
		item := NewPredefinedMenuItem(b, TargetOSMacOS, 0, PredefinedMenuItemType{Kind: PredefinedKind(i)}, text)
		view := snapshotFromPredefined(item).(PredefinedMenuItemSnapshot)
		equal(t, "label of "+r.Name, view.Text(), r.Text)
		equal(t, "enabled of "+r.Name, view.IsEnabled(), r.Enabled)
		equal(t, "separator of "+r.Name, view.IsSeparator(), r.Separator)
		view.Close()
		item.Close()
	}
}
