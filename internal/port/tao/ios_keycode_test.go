package tao_test

import (
	"math"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/ios"
)

func TestIOSKeycodeMatchesUpstreamStub(t *testing.T) {
	var backend ios.ScancodeBackend
	wantUnid := tao.NewKeyCodeUnidentified(tao.NativeKeyCodeUnidentified{})

	// Every named KeyCodeKind returns (0, false) in both direct and backend calls.
	checkedKinds := 0
	for kind := tao.KeyCodeKind(0); kind < tao.KeyCodeKind(300); kind++ {
		kc := tao.NewKeyCode(kind)
		if kind > 0 && strings.HasPrefix(kc.String(), "KeyCode(") {
			break
		}
		if sc, ok := ios.KeyCodeToScancode(kc); ok || sc != 0 {
			t.Fatalf("KeyCodeToScancode(%v) = (%#x, %v), want (0, false)", kc, sc, ok)
		}
		if sc, ok := kc.ToScancode(backend); ok || sc != 0 {
			t.Fatalf("backend ToScancode(%v) = (%#x, %v), want (0, false)", kc, sc, ok)
		}
		checkedKinds++
	}
	if checkedKinds < 190 {
		t.Fatalf("expected at least 190 KeyCodeKind variants, checked %d", checkedKinds)
	}

	// All NativeKeyCode variants return (0, false).
	for _, nat := range []tao.NativeKeyCode{
		tao.NativeKeyCodeUnidentified{},
		tao.NativeKeyCodeWindows{Code: 0x1E},
		tao.NativeKeyCodeMacOS{Code: 0x00},
		tao.NativeKeyCodeGtk{Code: 0x26},
		tao.NativeKeyCodeAndroid{Code: 29},
	} {
		kc := tao.NewKeyCodeUnidentified(nat)
		if sc, ok := ios.KeyCodeToScancode(kc); ok || sc != 0 {
			t.Fatalf("KeyCodeToScancode(%v) = (%#x, %v), want (0, false)", kc, sc, ok)
		}
	}

	// Every 16-bit scancode plus out-of-range uint32 values maps to Unidentified(Unidentified).
	for sc := uint32(0); sc <= 0xFFFF; sc++ {
		got := ios.KeyCodeFromScancode(sc)
		if !got.Equal(wantUnid) {
			t.Fatalf("KeyCodeFromScancode(%#x) = %v, want %v", sc, got, wantUnid)
		}
		if gotB := tao.KeyCodeFromScancode(backend, sc); !gotB.Equal(wantUnid) {
			t.Fatalf("backend KeyCodeFromScancode(%#x) = %v, want %v", sc, gotB, wantUnid)
		}
	}
	for _, sc := range []uint32{0x10000, 0xE01E, 0xFFFFFFFE, math.MaxUint32} {
		if got := ios.KeyCodeFromScancode(sc); !got.Equal(wantUnid) {
			t.Fatalf("KeyCodeFromScancode(%#x) = %v, want %v", sc, got, wantUnid)
		}
	}
}
