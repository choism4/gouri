// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package icon

import (
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func solidRect(w, h int, c color.NRGBA) *image.NRGBA {
	return fillNRGBA(w, h, c)
}

func savePNG(t *testing.T, path string, img *image.NRGBA) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCoverAndContainSquareFitting(t *testing.T) {
	src := RasterSource{Img: solidRect(40, 20, color.NRGBA{255, 0, 0, 255})}
	cov := fitToSquare(src, FitCover).(RasterSource)
	if w, h := cov.dimensions(); w != 20 || h != 20 {
		t.Fatalf("cover dims = %dx%d, want 20x20", w, h)
	}
	if cov.Img.NRGBAAt(10, 10).A != 255 {
		t.Fatal("cover center pixel should be opaque")
	}
	con := fitToSquare(src, FitContain).(RasterSource)
	if w, h := con.dimensions(); w != 40 || h != 40 {
		t.Fatalf("contain dims = %dx%d, want 40x40", w, h)
	}
	if con.Img.NRGBAAt(20, 0).A != 0 || con.Img.NRGBAAt(20, 20).A != 255 {
		t.Fatal("contain should pad top with transparency and keep center opaque")
	}
}

func TestSVGInputReturnsUnsupportedError(t *testing.T) {
	svgPath := filepath.Join(t.TempDir(), "icon.svg")
	if err := os.WriteFile(svgPath, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(t.TempDir(), "icons")
	err := Run(Options{Input: svgPath, Output: outDir}, outDir, nil)
	if !errors.Is(err, ErrSVGUnsupported) {
		t.Fatalf("expected ErrSVGUnsupported, got %v", err)
	}
	if !strings.Contains(err.Error(), "SVG input is not supported yet") || !strings.Contains(err.Error(), "square PNG") {
		t.Fatalf("unexpected SVG error message: %v", err)
	}
}

func TestAndroidColorAndBGColorParsing(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"white", "#FFFFFF"},
		{"rgb(0 0 0)", "#000000"},
		{"#11223380", "#80112233"},
		{"#fff", "#FFFFFF"},
		{"rebeccapurple", "#663399"},
		{"rgba(255, 0, 128, 0.5)", "#80FF0080"},
		{"hsl(120deg 100% 50%)", "#00FF00"},
		{"hwb(240 0% 0% / 50%)", "#800000FF"},
		{"transparent", "#00000000"},
	}
	for _, tc := range cases {
		c, err := parseBGColor(tc.in)
		if err != nil {
			t.Fatalf("parseBGColor(%q): %v", tc.in, err)
		}
		if got := androidColor(c); got != tc.want {
			t.Errorf("androidColor(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if _, err := parseBGColor("not-a-color"); err == nil || !strings.Contains(err.Error(), "invalid RGBA color") {
		t.Fatalf("expected invalid RGBA color error, got %v", err)
	}
}

func TestICOStoresEntriesSmallestFirst(t *testing.T) {
	outDir := t.TempDir()
	if err := ico(RasterSource{Img: solidRect(64, 64, color.NRGBA{255, 0, 0, 255})}, outDir, func(string, string) {}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(outDir, "icon.ico"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(data[:4], []byte{0, 0, 1, 0}) {
		t.Fatalf("bad ICO header: %v", data[:4])
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	var got []int
	for i := 0; i < count; i++ {
		off := 6 + i*16
		dim := int(data[off])
		if dim == 0 {
			dim = 256
		}
		got = append(got, dim)
	}
	want := []int{16, 24, 32, 48, 64, 256}
	if !slices.Equal(got, want) {
		t.Fatalf("ICO sizes = %v, want %v", got, want)
	}
}

func TestFullGenerationAndManifestAndCustomPNG(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "app-icon.png")
	fg := filepath.Join(root, "fg.png")
	bg := filepath.Join(root, "bg.png")
	mc := filepath.Join(root, "mc.png")
	savePNG(t, src, solidRect(128, 128, color.NRGBA{20, 120, 220, 200}))
	savePNG(t, fg, solidRect(128, 128, color.NRGBA{255, 255, 255, 255}))
	savePNG(t, bg, solidRect(128, 128, color.NRGBA{10, 40, 80, 255}))
	savePNG(t, mc, solidRect(128, 128, color.NRGBA{0, 0, 0, 255}))

	// 1. Default PNG input -> all platform outputs.
	outDir := filepath.Join(root, "icons")
	if err := Run(Options{Input: src, Output: outDir, IOSColor: "#112233"}, outDir, nil); err != nil {
		t.Fatalf("Run default: %v", err)
	}
	mustExist := []string{
		"StoreLogo.png", "Square30x30Logo.png", "Square310x310Logo.png",
		"icon.icns", "icon.ico",
		"32x32.png", "64x64.png", "128x128.png", "128x128@2x.png", "icon.png",
		"ios/AppIcon-20x20@1x.png", "ios/AppIcon-20x20@2x-1.png", "ios/AppIcon-83.5x83.5@2x.png", "ios/AppIcon-512@2x.png",
		"android/mipmap-mdpi/ic_launcher.png", "android/mipmap-xxxhdpi/ic_launcher_foreground.png",
		"android/values/ic_launcher_background.xml", "android/mipmap-anydpi-v26/ic_launcher.xml",
	}
	for _, rel := range mustExist {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing output %s: %v", rel, err)
		}
	}
	icnsBytes, err := os.ReadFile(filepath.Join(outDir, "icon.icns"))
	if err != nil || string(icnsBytes[:4]) != "icns" || int(binary.BigEndian.Uint32(icnsBytes[4:8])) != len(icnsBytes) {
		t.Fatalf("invalid ICNS header: err=%v len=%d", err, len(icnsBytes))
	}
	bgXML, err := os.ReadFile(filepath.Join(outDir, "android", "values", "ic_launcher_background.xml"))
	if err != nil || !strings.Contains(string(bgXML), "#112233") {
		t.Fatalf("unexpected ic_launcher_background.xml: %q %v", bgXML, err)
	}

	// 2. Manifest with android_bg/android_fg/android_monochrome/android_fg_scale.
	manifestPath := filepath.Join(root, "manifest.json")
	if err := os.WriteFile(manifestPath, []byte(`{
		"default": "app-icon.png",
		"bg_color": "#445566",
		"android_bg": "bg.png",
		"android_fg": "fg.png",
		"android_monochrome": "mc.png",
		"android_fg_scale": 70
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mOut := filepath.Join(root, "manifest-icons")
	if err := Run(Options{Input: manifestPath, Output: mOut}, mOut, nil); err != nil {
		t.Fatalf("Run manifest: %v", err)
	}
	xmlBytes, err := os.ReadFile(filepath.Join(mOut, "android", "mipmap-anydpi-v26", "ic_launcher.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(xmlBytes), "@mipmap/ic_launcher_background") || !strings.Contains(string(xmlBytes), "@mipmap/ic_launcher_monochrome") {
		t.Fatalf("unexpected manifest launcher XML:\n%s", xmlBytes)
	}

	// 3. Non-square rejected without --fit; accepted with --fit cover.
	rectPath := filepath.Join(root, "rect.png")
	savePNG(t, rectPath, solidRect(64, 32, color.NRGBA{255, 0, 0, 255}))
	if err := Run(Options{Input: rectPath, Output: filepath.Join(root, "bad")}, "", nil); err == nil || !strings.Contains(err.Error(), "must be square") {
		t.Fatalf("expected non-square error, got %v", err)
	}
	customOut := filepath.Join(root, "custom-icons")
	if err := Run(Options{Input: rectPath, Output: customOut, Fit: FitCover, PNG: []uint32{16, 64}}, customOut, nil); err != nil {
		t.Fatalf("Run custom png: %v", err)
	}
	entries, err := os.ReadDir(customOut)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected exactly 2 custom png files, got %v %v", entries, err)
	}

	// 4. Rejects size 0.
	if err := Run(Options{Input: src, Output: customOut, PNG: []uint32{0}}, customOut, nil); err == nil {
		t.Fatal("expected size 0 error")
	}
}
