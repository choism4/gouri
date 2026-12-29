// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package image

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestDecoderFeatures(t *testing.T) {
	for _, tt := range []struct {
		png, ico bool
		want     Decoder
	}{
		{false, false, NoFormats}, {true, false, PNGOnly}, {false, true, AllFormats}, {true, true, AllFormats},
	} {
		if got := DecoderFor(tt.png, tt.ico); got != tt.want {
			t.Errorf("png=%t ico=%t, got %v", tt.png, tt.ico, got)
		}
	}
	for _, tc := range []struct{ data, format string }{
		{"\xff\xd8\xff", "Jpeg"}, {"GIF89a", "Gif"}, {"GIF87a", "Gif"}, {"RIFF1234WEBP", "WebP"},
		{"MM\x00*", "Tiff"}, {"II*\x00", "Tiff"}, {"dds", ""}, {"DDS ", "Dds"}, {"BM", "Bmp"},
		{"\x00\x00\x01\x00", "Ico"}, {"#?RADIANCE", "Hdr"}, {"\x00\x00\x00\x20ftypavif", "Avif"},
		{"\x76\x2f\x31\x01", "OpenExr"}, {"qoif", "Qoi"}, {"P1", "Pnm"}, {"P7", "Pnm"}, {"farbfeld", "Farbfeld"},
	} {
		_, err := PNGOnly.FromBytes([]byte(tc.data))
		want := "failed to process image: The image format " + tc.format + " is not supported"
		if tc.format == "" {
			want = "failed to process image: The image format could not be determined"
		}
		if err == nil || err.Error() != want {
			t.Errorf("signature %q: %v, want %q", tc.data, err, want)
		}
	}
	for _, signature := range []string{"BM", "\x00\x00\x01\x00"} {
		if _, err := FromBytes([]byte(signature)); err != errIncompleteImage {
			t.Errorf("truncated %q: %v", signature, err)
		}
	}
	if _, err := FromBytes(pngMagic); err == nil || err.Error() != "failed to process image: unexpected end of file" {
		t.Fatalf("truncated png: %v", err)
	}
}

// The ICO feature enables the BMP and PNG codecs of image 0.25.10.
// RGB32 stores BGRX, not an alpha channel. A file offset can include padding.
func TestDecoderBitmap(t *testing.T) {
	for _, tc := range []struct {
		bpp          uint16
		pixels, want []byte
	}{
		{24, []byte{1, 2, 3, 4, 5, 6, 0, 0}, []byte{3, 2, 1, 255, 6, 5, 4, 255}},
		{32, []byte{1, 2, 3, 4, 5, 6, 7, 8}, []byte{3, 2, 1, 255, 7, 6, 5, 255}},
	} {
		const offset = 58
		data := make([]byte, offset+len(tc.pixels))
		copy(data, "BM")
		le := binary.LittleEndian
		le.PutUint32(data[2:], uint32(len(data)))
		le.PutUint32(data[10:], offset)
		le.PutUint32(data[14:], 40)
		le.PutUint32(data[18:], 2)
		le.PutUint32(data[22:], 1)
		le.PutUint16(data[26:], 1)
		le.PutUint16(data[28:], tc.bpp)
		copy(data[offset:], tc.pixels)
		p := filepath.Join(t.TempDir(), "pixels.bmp")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		img, err := FromPath(p)
		if err != nil || img.Width() != 2 || img.Height() != 1 || !bytes.Equal(img.RGBA(), tc.want) {
			t.Fatalf("%d bits: %v %v", tc.bpp, img, err)
		}
		if _, err := PNGOnly.FromPath(p); err == nil || err.Error() != "failed to process image: The image format Bmp is not supported" {
			t.Fatalf("disabled bmp: %v", err)
		}
		if _, err := NoFormats.FromPath(p); err == nil {
			t.Fatal("read a path without image features")
		}
		for _, n := range []int{10, 18, offset - 1, offset + 1, len(data) - 1} {
			if _, err := FromBytes(data[:n]); err == nil {
				t.Fatalf("accepted %d-byte partial file", n)
			}
		}
	}
}

// A 5x2 indexed image using a run in the bottom row and a padded literal
// in the top row. The same bitmap can be a BMP, a clipboard DIB or an ICO.
func compressedBitmap(bits uint16, data []byte) []byte {
	h := make([]byte, 40)
	le := binary.LittleEndian
	le.PutUint32(h, 40)
	le.PutUint32(h[4:], 5)
	le.PutUint32(h[8:], 2)
	le.PutUint16(h[12:], 1)
	le.PutUint16(h[14:], bits)
	le.PutUint32(h[16:], 8/uint32(bits))
	le.PutUint32(h[20:], uint32(len(data)))
	le.PutUint32(h[32:], 4)
	h = append(h, 10, 20, 30, 0, 0, 0, 255, 0, 0, 255, 0, 0, 255, 0, 0, 0)
	return append(h, data...)
}

func TestBitmapRLE(t *testing.T) {
	le := binary.LittleEndian
	for _, tc := range []struct {
		bits   uint16
		data   []byte
		bottom []byte
	}{
		{4, []byte{5, 0x12, 0, 0, 0, 5, 0x12, 0x30, 0x10, 0, 0, 1}, []byte{1, 2, 1, 2, 1}},
		{8, []byte{5, 1, 0, 0, 0, 5, 1, 2, 3, 0, 1, 0, 0, 1}, []byte{1, 1, 1, 1, 1}},
	} {
		dib := compressedBitmap(tc.bits, tc.data)
		bmp := make([]byte, 14)
		copy(bmp, "BM")
		le.PutUint32(bmp[2:], uint32(len(dib)+14))
		le.PutUint32(bmp[10:], 14+40+16)
		bmp = append(bmp, dib...)
		var want []byte
		colors := [][4]byte{{30, 20, 10, 255}, {255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}}
		for _, i := range append([]byte{1, 2, 3, 0, 1}, tc.bottom...) {
			want = append(want, colors[i][:]...)
		}
		check := func(img Image, err error) {
			t.Helper()
			if err != nil || img.Width() != 5 || img.Height() != 2 || !bytes.Equal(img.RGBA(), want) {
				t.Fatalf("%d-bit: %v %v, want %v", tc.bits, err, img.RGBA(), want)
			}
		}
		check(FromBytes(bmp))
		check(FromDIB(dib))
		if _, err := PNGOnly.FromBytes(bmp); err == nil {
			t.Fatal("BMP available without image-ico")
		}
		le.PutUint32(dib[8:], 4) // ICO includes the height of the AND mask.
		ico := []byte{0, 0, 1, 0, 1, 0, 5, 2, 4, 0, 1, 0, byte(tc.bits), 0, 0, 0, 0, 0, 22, 0, 0, 0}
		le.PutUint32(ico[14:], uint32(len(dib)+8))
		ico = append(ico, dib...)
		ico = append(ico, 0x80, 0, 0, 0, 0, 0, 0, 0)
		for i := 3; i < len(want); i += 4 {
			want[i] = 0
		}
		check(FromBytes(ico))
	}
}

func TestBitmapRLEDeltaAndEnd(t *testing.T) {
	img, err := FromDIB(compressedBitmap(8, []byte{1, 1, 0, 2, 2, 1, 1, 3, 0, 1}))
	if err != nil {
		t.Fatal(err)
	}
	want := bytes.Repeat([]byte{0, 0, 0, 255}, 10)
	want[3*4+2] = 255
	want[5*4] = 255
	if !bytes.Equal(img.RGBA(), want) {
		t.Fatalf("delta %v", img.RGBA())
	}
	for _, tc := range []struct {
		data []byte
		want error
	}{
		{[]byte{0, 5, 0x12, 0x30, 0x10}, errIncompleteImage},
		{[]byte{0, 2, 2}, errIncompleteImage},
		{[]byte{0, 2, 0, 2}, errCorruptRLE},
		{[]byte{0, 2, 6, 0}, errCorruptRLE},
		{[]byte{6, 0x12}, errCorruptRLE},
	} {
		if _, err := FromDIB(compressedBitmap(4, tc.data)); err != tc.want {
			t.Errorf("%v: %v, want %v", tc.data, err, tc.want)
		}
	}
}
