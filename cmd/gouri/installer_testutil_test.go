package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
)

// writeTestBMP writes a w x h 24-bit BMP, the format of the NSIS and WixUI installer images.
func writeTestBMP(t *testing.T, p string, w, h int) {
	t.Helper()
	row := (w*3 + 3) &^ 3
	var b bytes.Buffer
	b.WriteString("BM")
	for _, v := range []any{uint32(54 + row*h), uint32(0), uint32(54), uint32(40), int32(w), int32(h), uint16(1), uint16(24), uint32(0), uint32(row * h), int32(2835), int32(2835), uint32(0), uint32(0)} {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	b.Write(bytes.Repeat([]byte{0x80}, row*h))
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
