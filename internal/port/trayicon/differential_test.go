// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package trayicon

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
)

// TestDifferentialAgainstRealTrayIcon compares JSON serialization of all 5
// TrayIconEvent variants and BadIcon error strings against a binary compiled
// directly from unmodified tray-icon 0.25.1 (serde_json with float_roundtrip).
func TestDifferentialAgainstRealTrayIcon(t *testing.T) {
	bin := os.Getenv("GOURI_REAL_TRAY_ICON_ORACLE")
	if bin == "" {
		t.Skip("set GOURI_REAL_TRAY_ICON_ORACLE to compare against real tray-icon 0.25.1")
	}

	// 1. Compare all 5 TrayIconEvent JSON encodings (parsed JSON equality handles 0 vs 0.0).
	out, err := exec.Command(bin, "json").Output()
	if err != nil {
		t.Fatalf("oracle json failed: %v", err)
	}
	var rustEvents any
	if err := json.Unmarshal(bytes.TrimSpace(out), &rustEvents); err != nil {
		t.Fatalf("parse rust json: %v (%s)", err, out)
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
		t.Fatalf("event JSON mismatch:\nrust=%s\ngo  =%s", bytes.TrimSpace(out), goRaw)
	}

	// Verify Rust output also unmarshals back cleanly into Go TrayIconEvent slice.
	var roundTrip []TrayIconEvent
	if err := json.Unmarshal(bytes.TrimSpace(out), &roundTrip); err != nil {
		t.Fatalf("failed to unmarshal real Rust JSON: %v", err)
	}
	if !reflect.DeepEqual(roundTrip, goEvents) {
		t.Fatalf("round-trip mismatch: got %+v want %+v", roundTrip, goEvents)
	}

	// 2. Compare BadIcon Display strings verbatim (ByteCountNotDivisibleBy4 and DimensionsVsPixelCount).
	badOut, err := exec.Command(bin, "badicon").Output()
	if err != nil {
		t.Fatalf("oracle badicon failed: %v", err)
	}
	var rustBad []string
	if err := json.Unmarshal(bytes.TrimSpace(badOut), &rustBad); err != nil {
		t.Fatalf("parse rust badicon: %v", err)
	}
	_, goBad4 := NewRgbaIconFromRGBA([]byte{1, 2, 3}, 1, 1)
	_, goBadDim := NewRgbaIconFromRGBA([]byte{1, 2, 3, 4}, 2, 2)
	if goBad4.Error() != rustBad[0] {
		t.Fatalf("ByteCountNotDivisibleBy4 mismatch:\nrust=%q\ngo  =%q", rustBad[0], goBad4.Error())
	}
	if goBadDim.Error() != rustBad[1] {
		t.Fatalf("DimensionsVsPixelCount mismatch:\nrust=%q\ngo  =%q", rustBad[1], goBadDim.Error())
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
	fb := &fakeBackend{}
	pt, err := fb.NewTrayIcon(NewTrayIconId("chk"), DefaultTrayIconAttributes())
	if err != nil {
		t.Fatal(err)
	}
	_ = pt.SetIcon(nil)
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
}
