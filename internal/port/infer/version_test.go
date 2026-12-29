package infer

import (
	"strings"
	"testing"
)

func TestVersionedMatchers(t *testing.T) {
	// MIME values from infer::get in 0.16.0, 0.19.0 and 0.22.0.
	for _, tc := range []struct{ data, v16, v19, v22 string }{
		{" %PDF", "", "", "application/pdf"},
		{"<html>%PDF", "text/html", "text/html", "application/pdf"},
		{"<?xml %PDF", "text/xml", "text/xml", "application/pdf"},
		{"BZ3v1", "", "application/vnd.bzip3", "application/vnd.bzip3"},
		{"PAR2\x00PKT1", "", "application/x-par2", "application/x-par2"},
		{"\x04\x22\x4d\x18", "", "application/x-lz4", "application/x-lz4"},
		{"QFI\xfb1", "", "", "application/x-qemu-disk"},
		{"AC1032", "", "", "image/vnd.dwg"},
		{"\x1a\x45\xdf\xa3", "video/webm", "video/webm", ""},
		{"\x1a\x45\xdf\xa3\x93\x42\x82\x88matroska", "video/x-matroska", "video/x-matroska", ""},
		{strings.Repeat("\x00", 31) + "matroska", "video/x-matroska", "video/x-matroska", ""},
		{"\xff\xf3\x10", "", "", "audio/mpeg"},
		{"\x00\x00\x00\x14ftypheix\x00\x00\x00\x00heic", "", "image/heif", "image/heif"},
		{"\x00\x00\x00\x14ftypheic\x00\x00\x00\x00heic", "image/heif", "image/heif", "image/heif"},
	} {
		for _, pair := range []struct {
			version Version
			want    string
		}{{V016, tc.v16}, {V019, tc.v19}, {V022, tc.v22}} {
			got, ok := pair.version.Get([]byte(tc.data))
			if ok != (pair.want != "") || got.MimeType != pair.want {
				t.Errorf("version %d, %q: got %q, %v, want %q", pair.version, tc.data, got.MimeType, ok, pair.want)
			}
		}
	}
}
