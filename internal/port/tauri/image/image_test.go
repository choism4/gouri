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
	if err := CheckRGBASize(New([]byte{1, 2, 3}, 2, 2)); err == nil || err.Error() != "invalid icon: RGBA buffer has 3 bytes but a 2x2 image needs 16" {
		t.Fatalf("CheckRGBASize mismatch err = %v", err)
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

	// Ensure 32bpp ICO DIB preserves nonzero alpha even when AND mask bit is set.
	dib32 := make([]byte, 6+16+40+4+4)
	dib32[2] = 1
	dib32[4] = 1
	dib32[6], dib32[7], dib32[10], dib32[12] = 1, 1, 1, 32
	dib32[14], dib32[18] = 48, 22
	dib32[22] = 40
	dib32[26], dib32[30], dib32[34], dib32[36] = 1, 2, 1, 32
	dib32[62], dib32[63], dib32[64], dib32[65] = 0x10, 0x20, 0x30, 0xff
	dib32[66] = 0x80 // AND mask bit=1 must be ignored for 32bpp
	img32, err := FromBytes(dib32)
	if err != nil {
		t.Fatalf("32bpp masked ICO failed: %v", err)
	}
	if !bytes.Equal(img32.RGBA(), []byte{0x30, 0x20, 0x10, 0xff}) {
		t.Fatalf("32bpp masked ICO alpha altered: got %x, want 302010ff", img32.RGBA())
	}
}
