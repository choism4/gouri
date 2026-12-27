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
