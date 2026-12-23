// Tests written for the Go translation of ime.rs.

package windows

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func encodeUTF16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:2*i+2], c)
	}
	return b
}

func TestImeContextLifetimeAndDecoding(t *testing.T) {
	stub := installStubKbd(t, &stubKbdSys{
		imeHimc: 0xBEEF,
		imeData: encodeUTF16LE("한글"),
	})

	ctx := CurrentImeContext(0x100)
	copyCtx := ctx // plain copy shares released flag

	got, ok := ctx.GetComposedText()
	if !ok || got != "한글" {
		t.Fatalf("GetComposedText = (%q, %v), want ('한글', true)", got, ok)
	}
	ctx.Close()
	copyCtx.Close()
	if stub.imeReleases != 1 {
		t.Fatalf("expected exactly 1 ImmReleaseContext call, got %d", stub.imeReleases)
	}
	if _, ok := ctx.GetComposedText(); ok {
		t.Fatal("closed ImeContext must return ok=false")
	}

	// Empty composition string.
	stub.imeData = nil
	ctx2 := CurrentImeContext(0x100)
	defer ctx2.Close()
	if got, ok := ctx2.GetComposedText(); !ok || got != "" {
		t.Fatalf("empty = (%q, %v)", got, ok)
	}

	// Size error and read error.
	stub.imeSizeErr = true
	if _, ok := ctx2.GetComposedText(); ok {
		t.Fatal("expected ok=false on size error")
	}
	stub.imeSizeErr = false
	stub.imeData = encodeUTF16LE("a")
	stub.imeReadErr = true
	if _, ok := ctx2.GetComposedText(); ok {
		t.Fatal("expected ok=false on read error")
	}
	stub.imeReadErr = false

	// Odd byte length and lone surrogates are rejected.
	stub.imeData = []byte{0x41}
	if _, ok := ctx2.GetComposedText(); ok {
		t.Fatal("odd byte length must return ok=false")
	}
	stub.imeData = []byte{0x00, 0xD8} // lone high surrogate
	if _, ok := ctx2.GetComposedText(); ok {
		t.Fatal("lone high surrogate must return ok=false")
	}
	stub.imeData = []byte{0x00, 0xDC} // lone low surrogate
	if _, ok := ctx2.GetComposedText(); ok {
		t.Fatal("lone low surrogate must return ok=false")
	}
}
