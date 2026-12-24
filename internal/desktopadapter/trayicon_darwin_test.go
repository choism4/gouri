// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build darwin && !ios

package desktopadapter

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// tiff is an image of one red pixel in a format that Go cannot read.
func tiff() []byte {
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("II")
	w(uint16(42))
	w(uint32(8))
	entries := [][4]uint32{ // tag, type (3 short, 4 long), count, value
		{256, 4, 1, 1}, {257, 4, 1, 1}, {258, 3, 3, 122}, {259, 3, 1, 1}, {262, 3, 1, 2},
		{273, 4, 1, 128}, {277, 3, 1, 3}, {278, 4, 1, 1}, {279, 4, 1, 3},
	}
	w(uint16(len(entries)))
	for _, e := range entries {
		w(uint16(e[0]))
		w(uint16(e[1]))
		w(e[2])
		w(e[3])
	}
	w(uint32(0))
	w([3]uint16{8, 8, 8}) // at 122
	b.Write([]byte{255, 0, 0})
	return b.Bytes()
}

func TestTrayImageOfAppKit(t *testing.T) {
	img, err := trayImage(tiff())
	if err != nil {
		t.Fatal(err)
	}
	p := img.RGBA()
	if img.Width() != 1 || img.Height() != 1 || p[0] < 200 || p[1] > 80 || p[2] > 80 || p[3] != 255 {
		t.Error(img.Width(), img.Height(), p)
	}
	if _, err := trayImage([]byte("no image")); err == nil {
		t.Error("no error")
	}
}
