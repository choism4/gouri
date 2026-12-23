// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package image

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/resources"
)

func TestImageRawSizeCheckJsImageAndPlugin(t *testing.T) {
	raw := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	borrowed := New(raw, 2, 1)
	if !strings.Contains(borrowed.String(), "Cow::Borrowed([u8; 8])") {
		t.Fatalf("unexpected String(): %s", borrowed.String())
	}
	owned := borrowed.ToOwned()
	raw[0] = 99
	if owned.RGBA()[0] != 1 {
		t.Fatal("ToOwned did not clone borrowed slice")
	}
	if err := CheckRGBASize(owned); err != nil {
		t.Fatalf("CheckRGBASize valid failed: %v", err)
	}
	// CheckRGBASize rejects both too-short and too-long buffers.
	if err := CheckRGBASize(New([]byte{1, 2, 3}, 2, 2)); err == nil || err.Error() != "invalid icon: RGBA buffer has 3 bytes but a 2x2 image needs 16" {
		t.Fatalf("CheckRGBASize short err = %v", err)
	}
	if err := CheckRGBASize(New(make([]byte, 20), 2, 2)); err == nil || err.Error() != "invalid icon: RGBA buffer has 20 bytes but a 2x2 image needs 16" {
		t.Fatalf("CheckRGBASize long err = %v", err)
	}

	tbl := resources.NewTable()
	rid, err := NewCmd(tbl, []byte{10, 20, 30, 255}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	sz, err := SizeCmd(tbl, rid)
	if err != nil || sz.Width != 1 || sz.Height != 1 {
		t.Fatalf("SizeCmd = (%+v, %v)", sz, err)
	}
	px, err := RGBACmd(tbl, rid)
	if err != nil || !bytes.Equal(px, []byte{10, 20, 30, 255}) {
		t.Fatalf("RGBACmd = (%v, %v)", px, err)
	}
	// FromBytesCmd, FromPathCmd, FromPath, ResourceName, Close.
	pngBytes := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41, 0x54,
		0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0xf0, 0x1f, 0x00, 0x05, 0x00, 0x01, 0xff, 0x89, 0x99, 0x3d, 0x1d,
		0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}
	ridB, err := FromBytesCmd(tbl, pngBytes)
	if err != nil {
		t.Fatalf("FromBytesCmd: %v", err)
	}
	if imgB, err := resources.Get[*Image](tbl, ridB); err != nil || imgB.ResourceName() != "tauri::image::Image" || imgB.Height() != 1 {
		t.Fatalf("FromBytesCmd img = (%v, %v)", imgB, err)
	}
	iconPath := filepath.Join(t.TempDir(), "one.png")
	if err := os.WriteFile(iconPath, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	ridP, err := FromPathCmd(tbl, iconPath)
	if err != nil {
		t.Fatalf("FromPathCmd: %v", err)
	}
	if imgP, err := FromPath(iconPath); err != nil || imgP.Width() != 1 || imgP.Height() != 1 {
		t.Fatalf("FromPath = (%v, %v)", imgP, err)
	}
	_ = tbl.Close(ridP)

	// 16-bit rounding: 0x01ff -> (511+128)/257 == 2 (not 1 from >> 8).
	if got := scale16To8(0x01, 0xff); got != 2 {
		t.Fatalf("scale16To8(0x01, 0xff) = %d, want 2", got)
	}

	// JsImage untagged variants: resource id, bytes array, path, rgba object.
	var jRes JsImage
	if err := json.Unmarshal([]byte(`42`), &jRes); err != nil || jRes.Kind != JsImageResource || jRes.Resource != 42 {
		t.Fatalf("JsImage resource = (%+v, %v)", jRes, err)
	}
	var jPath JsImage
	if err := json.Unmarshal([]byte(`"/tmp/icon.png"`), &jPath); err != nil || jPath.Kind != JsImagePath || jPath.Path != "/tmp/icon.png" {
		t.Fatalf("JsImage path = (%+v, %v)", jPath, err)
	}
	var jBytes JsImage
	if err := json.Unmarshal([]byte(`[137,80,78,71]`), &jBytes); err != nil || jBytes.Kind != JsImageBytes || len(jBytes.Bytes) != 4 {
		t.Fatalf("JsImage bytes = (%+v, %v)", jBytes, err)
	}
	var jRGBA JsImage
	if err := json.Unmarshal([]byte(`{"rgba":[1,2,3,4],"width":1,"height":1}`), &jRGBA); err != nil || jRGBA.Kind != JsImageRGBA || len(jRGBA.RGBA) != 4 {
		t.Fatalf("JsImage rgba = (%+v, %v)", jRGBA, err)
	}
	// JsImage refusals (review items + byte > 255).
	for _, bad := range []string{
		`null`,
		`[1,null]`,
		`[256]`,
		`[-1]`,
		`{"rgba":[1,2,3,4],"Width":1,"height":1}`,
		`{"rgba":[1,null,3,4],"width":1,"height":1}`,
		`{"rgba":[256],"width":1,"height":1}`,
	} {
		var jBad JsImage
		if err := json.Unmarshal([]byte(bad), &jBad); err == nil {
			t.Errorf("JsImage must reject %s, got %+v", bad, jBad)
		}
	}
	if _, err := jRes.IntoImg(tbl); err == nil {
		t.Fatal("expected BadResourceIdError for missing rid 42")
	}
	jRes.Resource = rid
	if img, err := jRes.IntoImg(tbl); err != nil || img.Width() != 1 {
		t.Fatalf("IntoImg(resource) = (%v, %v)", img, err)
	}
}

func TestImagesMatchRustOracle(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "recordings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Images []struct {
			Name    string `json:"name"`
			DataHex string `json:"data_hex"`
			OK      bool   `json:"ok"`
			Width   uint32 `json:"width"`
			Height  uint32 `json:"height"`
			RGBAHex string `json:"rgba_hex"`
			Err     string `json:"err"`
		} `json:"images"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	if len(rec.Images) == 0 {
		t.Fatal("no images recorded")
	}
	for _, tc := range rec.Images {
		data, err := hex.DecodeString(tc.DataHex)
		if err != nil {
			t.Fatalf("%s bad data_hex: %v", tc.Name, err)
		}
		got, err := FromBytes(data)
		if !tc.OK {
			if err == nil {
				t.Errorf("%s: Go accepted format that image 0.25.10 rejected (%s)", tc.Name, tc.Err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: Go failed (%v), Rust succeeded (%dx%d)", tc.Name, err, tc.Width, tc.Height)
			continue
		}
		if got.Width() != tc.Width || got.Height() != tc.Height {
			t.Errorf("%s: dims (%dx%d), want (%dx%d)", tc.Name, got.Width(), got.Height(), tc.Width, tc.Height)
			continue
		}
		wantRGBA, err := hex.DecodeString(tc.RGBAHex)
		if err != nil {
			t.Fatalf("%s bad rgba_hex: %v", tc.Name, err)
		}
		if !bytes.Equal(got.RGBA(), wantRGBA) {
			t.Errorf("%s: pixel mismatch:\n  got =%x\n  want=%x", tc.Name, got.RGBA(), wantRGBA)
		}
	}

	// Verify 32bpp ICO DIB applies AND mask (sets alpha=0 when mask bit is 1,
	// matching image 0.25.10 src/codecs/ico/decoder.rs).
	dib32 := make([]byte, 6+16+40+4+4)
	dib32[2] = 1
	dib32[4] = 1
	dib32[6], dib32[7], dib32[10], dib32[12] = 1, 1, 1, 32
	dib32[14], dib32[18] = 48, 22
	dib32[22] = 40
	dib32[26], dib32[30], dib32[34], dib32[36] = 1, 2, 1, 32
	dib32[62], dib32[63], dib32[64], dib32[65] = 0x10, 0x20, 0x30, 0xff
	dib32[66] = 0x80 // AND mask bit=1 sets alpha to 0
	img32, err := FromBytes(dib32)
	if err != nil {
		t.Fatalf("32bpp masked ICO failed: %v", err)
	}
	if !bytes.Equal(img32.RGBA(), []byte{0x30, 0x20, 0x10, 0x00}) {
		t.Fatalf("32bpp masked ICO alpha mismatch: got %x, want 30201000", img32.RGBA())
	}
}
