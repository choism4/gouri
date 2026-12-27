// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package trayicon

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
)

type recordedTrayIconOracle struct {
	Events        json.RawMessage `json:"events"`
	BadIconErrors []string        `json:"badIconErrors"`
	RejectCases   []struct {
		Input string  `json:"input"`
		Error *string `json:"error"`
	} `json:"rejectCases"`
}

// TestDifferentialAgainstRealTrayIcon compares JSON serialization of all 5
// TrayIconEvent variants, strict JSON rejection cases, and BadIcon error strings
// against the committed output recorded from unmodified tray-icon 0.25.1
// (testdata/oracle -> testdata/tray_icon_0_25_1.json).
func TestDifferentialAgainstRealTrayIcon(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "tray_icon_0_25_1.json"))
	if err != nil {
		t.Fatalf("read recorded oracle output: %v", err)
	}
	var oracle recordedTrayIconOracle
	if err := json.Unmarshal(raw, &oracle); err != nil {
		t.Fatalf("parse recorded oracle output: %v", err)
	}

	// 1. Compare all 5 TrayIconEvent JSON encodings (parsed JSON equality handles 0 vs 0.0).
	var rustEvents any
	if err := json.Unmarshal(oracle.Events, &rustEvents); err != nil {
		t.Fatalf("parse oracle events: %v", err)
	}
	goEvents := []TrayIconEvent{
		{
			Kind:        TrayIconEventClick,
			Id:          NewTrayIconId("id"),
			Position:    dpi.PhysicalPositionF64{},
			Rect:        DefaultRect(),
			Button:      MouseButtonLeft,
			ButtonState: MouseButtonStateDown,
		},
		{
			Kind:     TrayIconEventDoubleClick,
			Id:       NewTrayIconId("dc"),
			Position: dpi.PhysicalPositionF64{X: 12.25, Y: 34.5},
			Rect: Rect{
				Size:     dpi.PhysicalSize{Width: 18, Height: 20},
				Position: dpi.PhysicalPositionF64{X: -5.5, Y: 2.0},
			},
			Button: MouseButtonRight,
		},
		{Kind: TrayIconEventEnter, Id: NewTrayIconId("en"), Position: dpi.PhysicalPositionF64{X: 1.0, Y: 2.0}, Rect: DefaultRect()},
		{Kind: TrayIconEventMove, Id: NewTrayIconId("mv"), Position: dpi.PhysicalPositionF64{X: 3.0, Y: 4.0}, Rect: DefaultRect()},
		{Kind: TrayIconEventLeave, Id: NewTrayIconId("lv"), Position: dpi.PhysicalPositionF64{X: 5.0, Y: 6.0}, Rect: DefaultRect()},
	}
	goRaw, err := json.Marshal(goEvents)
	if err != nil {
		t.Fatal(err)
	}
	var goParsed any
	if err := json.Unmarshal(goRaw, &goParsed); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(goParsed, rustEvents) {
		t.Fatalf("event JSON mismatch:\nrust=%s\ngo  =%s", bytes.TrimSpace(oracle.Events), goRaw)
	}

	// Verify Rust output also unmarshals back cleanly into Go TrayIconEvent slice.
	var roundTrip []TrayIconEvent
	if err := json.Unmarshal(oracle.Events, &roundTrip); err != nil {
		t.Fatalf("failed to unmarshal real Rust JSON: %v", err)
	}
	if !reflect.DeepEqual(roundTrip, goEvents) {
		t.Fatalf("round-trip mismatch: got %+v want %+v", roundTrip, goEvents)
	}

	// 2. Compare BadIcon Display strings verbatim (ByteCountNotDivisibleBy4 and DimensionsVsPixelCount).
	if len(oracle.BadIconErrors) != 2 {
		t.Fatalf("expected 2 bad icon errors, got %d", len(oracle.BadIconErrors))
	}
	_, goBad4 := NewRgbaIconFromRGBA([]byte{1, 2, 3}, 1, 1)
	_, goBadDim := NewRgbaIconFromRGBA([]byte{1, 2, 3, 4}, 2, 2)
	if goBad4.Error() != oracle.BadIconErrors[0] {
		t.Fatalf("ByteCountNotDivisibleBy4 mismatch:\nrust=%q\ngo  =%q", oracle.BadIconErrors[0], goBad4.Error())
	}
	if goBadDim.Error() != oracle.BadIconErrors[1] {
		t.Fatalf("DimensionsVsPixelCount mismatch:\nrust=%q\ngo  =%q", oracle.BadIconErrors[1], goBadDim.Error())
	}

	// 3. Compare strict JSON accept/reject decisions against real tray-icon 0.25.1 (serde).
	if len(oracle.RejectCases) == 0 {
		t.Fatal("missing rejectCases in recorded oracle output")
	}
	for _, rc := range oracle.RejectCases {
		var ev TrayIconEvent
		goErr := json.Unmarshal([]byte(rc.Input), &ev)
		if rc.Error == nil {
			if goErr != nil {
				t.Errorf("input %s: rust accepted, go rejected with %v", rc.Input, goErr)
			}
			continue
		}
		if goErr == nil {
			t.Errorf("input %s: rust rejected (%s), go accepted", rc.Input, *rc.Error)
		}
	}
}

// TestLedgerAndFakeCompleteness fails if any shared tray-icon ledger row is left
// unreviewed or if any PlatformTrayIcon method is missing from the fake recording.
func TestLedgerAndFakeCompleteness(t *testing.T) {
	ledgerRoot := filepath.Join("..", "..", "..", "port", "ledger", "tray-icon", "src")
	for _, name := range []string{"counter.tsv", "icon.tsv", "lib.tsv", "tray_icon_id.tsv"} {
		b, err := os.ReadFile(filepath.Join(ledgerRoot, name))
		if err != nil {
			t.Fatalf("missing ledger file %s: %v", name, err)
		}
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		for i, line := range lines[1:] {
			cols := strings.Split(line, "\t")
			if len(cols) < 10 {
				t.Fatalf("%s:%d malformed row (cols=%d): %q", name, i+2, len(cols), line)
			}
			if cols[5] == "unreviewed" {
				t.Errorf("%s:%d %s is still unreviewed", name, i+2, cols[3])
			}
		}
	}

	// Ensure every method of PlatformTrayIcon is exercised and recorded by fakeTrayIcon.
	fb := &fakeBackend{t: t}
	pt, err := fb.NewTrayIcon(NewTrayIconId("chk"), DefaultTrayIconAttributes())
	if err != nil {
		t.Fatal(err)
	}
	_ = pt.SetIcon(nil)
	_ = pt.SetNativeIcon(nil)
	pt.SetMenu(nil)
	_ = pt.SetTooltip(nil)
	pt.SetTitle(nil)
	_ = pt.SetVisible(true)
	pt.SetTempDirPath(nil)
	pt.SetIconAsTemplate(false)
	_ = pt.SetIconWithAsTemplate(nil, false)
	pt.SetShowMenuOnLeftClick(true)
	pt.SetShowMenuOnRightClick(true)
	pt.ShowMenu()
	_, _ = pt.Rect()
	pt.Close()
	ptType := reflect.TypeOf((*PlatformTrayIcon)(nil)).Elem()
	if len(fb.log) != ptType.NumMethod()+1 { // +1 for NewTrayIcon
		t.Fatalf("fakeBackend recorded %d calls, want %d (PlatformTrayIcon has %d methods + NewTrayIcon): %v",
			len(fb.log), ptType.NumMethod()+1, ptType.NumMethod(), fb.log)
	}
	if fb.liveTrays != 0 || fb.liveIcons != 0 || len(fb.doubleClose) != 0 {
		t.Fatalf("fakeBackend leak/double-close: trays=%d icons=%d double=%v", fb.liveTrays, fb.liveIcons, fb.doubleClose)
	}
}
