// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package icon

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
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
	err := Run(Options{Input: svgPath, Output: outDir, IOSColor: "#fff"}, outDir, nil)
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
		"android_fg_scale": 50
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mOut := filepath.Join(root, "manifest-icons")
	// Pass a conflicting non-default IOSColor to verify manifest.bg_color takes precedence (M09).
	if err := Run(Options{Input: manifestPath, Output: mOut, IOSColor: "#ff0000"}, mOut, nil); err != nil {
		t.Fatalf("Run manifest: %v", err)
	}
	xmlBytes, err := os.ReadFile(filepath.Join(mOut, "android", "mipmap-anydpi-v26", "ic_launcher.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(xmlBytes), "@mipmap/ic_launcher_background") || !strings.Contains(string(xmlBytes), "@mipmap/ic_launcher_monochrome") {
		t.Fatalf("unexpected manifest launcher XML:\n%s", xmlBytes)
	}
	// Verify manifest.bg_color (#445566) overrode --ios-color (#ff0000) (M09) and alpha was composited out (M12).
	// image 0.25.10 Rgba::blend uses float32 and truncates `255.0 * out`, so
	// {20, 120, 220, 200} over #445566 yields exact {29, 111, 193, 254} (over #ff0000 would be R=70).
	iosIcon := decodeNRGBA(t, "manifest-ios-20", mustReadFile(t, filepath.Join(mOut, "ios", "AppIcon-20x20@1x.png")))
	gotCorner := iosIcon.NRGBAAt(0, 0)
	if gotCorner != (color.NRGBA{29, 111, 193, 254}) {
		t.Fatalf("expected iOS icon composited over manifest #445566 -> {29,111,193,254} (not #ff0000), got %+v", gotCorner)
	}
	// Verify android_fg_scale: 50 leaves android_bg blue visible at (6, 24) on mdpi (M20).
	mdpiLauncher := decodeNRGBA(t, "manifest-mdpi", mustReadFile(t, filepath.Join(mOut, "android", "mipmap-mdpi", "ic_launcher.png")))
	scaledEdge := mdpiLauncher.NRGBAAt(6, 24)
	if scaledEdge.B < 60 || scaledEdge.R > 40 {
		t.Fatalf("expected android_bg blue visible due to android_fg_scale=50, got %+v", scaledEdge)
	}

	// Verify manifest without android_bg falls back to @color/ic_launcher_background (M24).
	noBGManifest := filepath.Join(root, "manifest-nobg.json")
	if err := os.WriteFile(noBGManifest, []byte(`{"default":"app-icon.png","bg_color":"#223344"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	noBGOut := filepath.Join(root, "manifest-nobg-icons")
	if err := Run(Options{Input: noBGManifest, Output: noBGOut, IOSColor: "#fff"}, noBGOut, nil); err != nil {
		t.Fatalf("Run manifest no bg: %v", err)
	}
	noBGXML := string(mustReadFile(t, filepath.Join(noBGOut, "android", "mipmap-anydpi-v26", "ic_launcher.xml")))
	if !strings.Contains(noBGXML, "@color/ic_launcher_background") {
		t.Fatalf("expected @color/ic_launcher_background fallback in XML:\n%s", noBGXML)
	}
	noBGColorXML := string(mustReadFile(t, filepath.Join(noBGOut, "android", "values", "ic_launcher_background.xml")))
	if !strings.Contains(noBGColorXML, "#223344") {
		t.Fatalf("expected #223344 in ic_launcher_background.xml:\n%s", noBGColorXML)
	}

	// 3. Non-square rejected without --fit; accepted with --fit cover.
	rectPath := filepath.Join(root, "rect.png")
	savePNG(t, rectPath, solidRect(64, 32, color.NRGBA{255, 0, 0, 255}))
	const wantNonSquareErr = "Source image must be square; pass `--fit cover` or `--fit contain` to convert a non-square source"
	if err := Run(Options{Input: rectPath, Output: filepath.Join(root, "bad"), IOSColor: "#fff"}, "", nil); err == nil || err.Error() != wantNonSquareErr {
		t.Fatalf("expected non-square error %q, got %v", wantNonSquareErr, err)
	}
	customOut := filepath.Join(root, "custom-icons")
	if err := Run(Options{Input: rectPath, Output: customOut, IOSColor: "#fff", Fit: FitCover, PNG: []uint32{16, 64}}, customOut, nil); err != nil {
		t.Fatalf("Run custom png: %v", err)
	}
	entries, err := os.ReadDir(customOut)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected exactly 2 custom png files, got %v %v", entries, err)
	}

	// 4. Rejects size 0.
	if err := Run(Options{Input: src, Output: customOut, IOSColor: "#fff", PNG: []uint32{0}}, customOut, nil); err == nil {
		t.Fatal("expected size 0 error")
	}

	// 5. Verify all 12 expected ICNS ostypes are present including ic10 (M25).
	icnsChunks := parseICNSOrdered(t, "default-icns", icnsBytes)
	gotOSTypes := make(map[string]bool, len(icnsChunks))
	for _, c := range icnsChunks {
		gotOSTypes[c.ostype] = true
	}
	for _, want := range []string{"is32", "s8mk", "il32", "l8mk", "ic07", "ic08", "ic09", "ic10", "ic11", "ic12", "ic13", "ic14"} {
		if !gotOSTypes[want] {
			t.Fatalf("missing ICNS ostype %q (got %v)", want, gotOSTypes)
		}
	}

	// 6. Verify iOS icon composites transparent corners onto iosColor (M12).
	transPath := filepath.Join(root, "trans.png")
	savePNG(t, transPath, image.NewNRGBA(image.Rect(0, 0, 64, 64)))
	transOut := filepath.Join(root, "trans-icons")
	if err := Run(Options{Input: transPath, Output: transOut, IOSColor: "#112233"}, transOut, nil); err != nil {
		t.Fatalf("Run transparent: %v", err)
	}
	transIOS := decodeNRGBA(t, "trans-ios", mustReadFile(t, filepath.Join(transOut, "ios", "AppIcon-20x20@1x.png")))
	if got := transIOS.NRGBAAt(0, 0); got != (color.NRGBA{0x11, 0x22, 0x33, 0xff}) {
		t.Fatalf("expected iOS background {17,34,51,255}, got %+v", got)
	}

	// 7. Verify Android mdpi regular radius (0.0833 -> 4px, M10) and round margin (0.04 -> 2px, M23).
	mdpiReg := decodeNRGBA(t, "mdpi-reg", mustReadFile(t, filepath.Join(outDir, "android", "mipmap-mdpi", "ic_launcher.png")))
	if mdpiReg.NRGBAAt(3, 24).A != 0 {
		t.Fatalf("expected mdpi regular (3,24) transparent for margin=radius=4 (0.0833), got %+v", mdpiReg.NRGBAAt(3, 24))
	}
	mdpiRnd := decodeNRGBA(t, "mdpi-rnd", mustReadFile(t, filepath.Join(outDir, "android", "mipmap-mdpi", "ic_launcher_round.png")))
	if mdpiRnd.NRGBAAt(3, 24).A == 0 {
		t.Fatalf("expected mdpi round (3,24) opaque for margin=2 (0.04), got %+v", mdpiRnd.NRGBAAt(3, 24))
	}
}

func mustReadFile(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestResizeLanczosPremulContentBoundsAndRoundMask(t *testing.T) {
	// Lanczos3 support is 3.0 (kills support=2.0 mutation).
	if lanczos3Kernel(2.5) == 0 {
		t.Fatal("lanczos3Kernel(2.5) must be non-zero for support 3.0")
	}
	if lanczos3Kernel(3.0) != 0 {
		t.Fatal("lanczos3Kernel(3.0) must be zero at support boundary")
	}

	// Premultiply + demultiply alpha on semi-transparent solid image:
	// skipping premul or demul shifts RGB dramatically.
	semi := solidRect(16, 16, color.NRGBA{200, 100, 50, 128})
	resizedSemi := resizeImage(semi, 8, 8)
	gotSemi := resizedSemi.NRGBAAt(4, 4)
	if absDiff(gotSemi.R, 200) > 4 || absDiff(gotSemi.G, 100) > 4 || absDiff(gotSemi.B, 50) > 4 || gotSemi.A != 128 {
		t.Fatalf("semi-transparent resize shifted color: got %+v, want near {200,100,50,128}", gotSemi)
	}
	// Edge between opaque red and transparent green: premul must prevent green bleed.
	edge := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if x < 8 {
				edge.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
			} else {
				edge.SetNRGBA(x, y, color.NRGBA{0, 255, 0, 0})
			}
		}
	}
	resizedEdge := resizeImage(edge, 8, 8)
	mid := resizedEdge.NRGBAAt(4, 4)
	if mid.G > 10 {
		t.Fatalf("transparent green bled into adjacent edge pixel without premultiplication: %+v", mid)
	}

	// contentBounds ignores fully transparent pixels.
	canvas := image.NewNRGBA(image.Rect(0, 0, 20, 20))
	for y := 4; y < 10; y++ {
		for x := 6; x < 14; x++ {
			canvas.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
		}
	}
	bx, by, bw, bh, ok := contentBounds(canvas)
	if !ok || bx != 6 || by != 4 || bw != 8 || bh != 6 {
		t.Fatalf("contentBounds = (%d,%d,%d,%d,%v), want (6,4,8,6,true)", bx, by, bw, bh, ok)
	}

	// resizeAsset centers the cropped content horizontally and vertically.
	asset := resizeAsset(canvas, 32, 50)
	if asset.NRGBAAt(2, 16).A != 0 {
		t.Fatalf("expected left margin transparent, got %+v", asset.NRGBAAt(2, 16))
	}
	if asset.NRGBAAt(16, 16).A != 255 {
		t.Fatalf("expected centered pixel opaque, got %+v", asset.NRGBAAt(16, 16))
	}

	// Verify floatToUint8Trunc truncates instead of rounding (M04).
	if got := floatToUint8Trunc(10.9); got != 10 {
		t.Fatalf("floatToUint8Trunc(10.9) = %d, want 10", got)
	}

	// Verify verticalSampleF32 -> horizontalSampleFromF32 axis order (M08) matching image 0.25.10.
	asym := image.NewNRGBA(image.Rect(0, 0, 8, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 8; x++ {
			asym.SetNRGBA(x, y, color.NRGBA{uint8(x * 32), uint8(y * 64), uint8((x ^ y) * 20), 255})
		}
	}
	vh := resizeImageRaw(asym, 4, 8)
	wantVH := horizontalSampleFromF32(verticalSampleF32(asym, 8), 8, 8, 4)
	if !slices.Equal(vh.Pix, wantVH.Pix) {
		t.Fatal("resizeImageRaw did not apply verticalSampleF32 then horizontalSampleFromF32")
	}
	// Swapped order with an 8x4 -> 4x8 image gives different pixels.
	swapped := verticalSampleF32(horizontalSampleFromF32(toF32(asym), 8, 4, 4), 8)
	var differs bool
	for i, v := range vh.Pix {
		if clampRoundByte(swapped[i]) != v {
			differs = true
			break
		}
	}
	if !differs {
		t.Fatal("expected asymmetric resize to distinguish V->H vs H->V axis order")
	}

	// applyRoundMask zeroes out corners outside radius, keeps exact boundary pixel inside corner branch (M05).
	masked := applyRoundMask(solidRect(64, 64, color.NRGBA{10, 20, 30, 255}), 64, 0, 5)
	if masked.NRGBAAt(0, 0).A != 0 {
		t.Fatalf("expected corner (0,0) masked out, got %+v", masked.NRGBAAt(0, 0))
	}
	// (2,1) is in the top-left corner quadrant (x<5, y<5) with (-3)^2+(-4)^2 == 5^2.
	if masked.NRGBAAt(2, 1).A != 255 {
		t.Fatalf("expected exact radius boundary (2,1) opaque (<= r^2), got %+v", masked.NRGBAAt(2, 1))
	}
	if masked.NRGBAAt(32, 32).A != 255 {
		t.Fatalf("expected center (32,32) opaque, got %+v", masked.NRGBAAt(32, 32))
	}

	// applyRoundMask keeps upstream non-premultiplied Lanczos3 resize (M06).
	roundEdge := applyRoundMask(edge, 8, 0, 0)
	if roundEdge.NRGBAAt(4, 4).G <= 10 {
		t.Fatalf("expected applyRoundMask to use non-premultiplied resize (matching upstream), got %+v", roundEdge.NRGBAAt(4, 4))
	}
}

func absDiff(a, b uint8) int {
	d := int(a) - int(b)
	if d < 0 {
		return -d
	}
	return d
}

func toF32(img *image.NRGBA) []float32 {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	out := make([]float32, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			so := y*img.Stride + x*4
			do := (y*w + x) * 4
			out[do+0] = float32(img.Pix[so+0])
			out[do+1] = float32(img.Pix[so+1])
			out[do+2] = float32(img.Pix[so+2])
			out[do+3] = float32(img.Pix[so+3])
		}
	}
	return out
}

func TestICOPNGEntriesAndHeaders(t *testing.T) {
	// Top half opaque red, bottom half transparent blue.
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if y < 8 {
				img.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{0, 0, 255, 0})
			}
		}
	}
	var buf bytes.Buffer
	if err := encodeICO(&buf, []*image.NRGBA{img, solidRect(256, 256, color.NRGBA{10, 20, 30, 255})}); err != nil {
		t.Fatal(err)
	}
	entries := parseICOEntries(t, "test-ico", buf.Bytes())
	if len(entries) != 2 {
		t.Fatalf("ICO entries = %d, want 2", len(entries))
	}
	for i, e := range entries {
		if e.kind != "png" || e.planes != 0 || e.bitCount != 32 || e.colorCount != 0 || e.reserved != 0 {
			t.Fatalf("ICO entry %d header = %+v, want kind=png planes=0 bitCount=32", i, e)
		}
	}
	top := entries[0].img.NRGBAAt(2, 2)
	if top.R != 255 || top.G != 0 || top.B != 0 || top.A != 255 {
		t.Fatalf("ICO[0] top pixel = %+v, want {255,0,0,255}", top)
	}
	bot := entries[0].img.NRGBAAt(2, 14)
	if bot.A != 0 {
		t.Fatalf("ICO[0] bottom pixel alpha = %d, want 0", bot.A)
	}
	if u16ToU8(32768) != 128 || u16ToU8(516) != 2 || u16ToU8(0) != 0 || u16ToU8(65535) != 255 {
		t.Fatalf("u16ToU8 mismatch")
	}
	// Verify toNRGBA applies rounded u16ToU8 to *image.RGBA64 (opaque 16-bit RGB).
	rgb16 := image.NewRGBA64(image.Rect(0, 0, 1, 1))
	rgb16.SetRGBA64(0, 0, color.RGBA64{R: 32768, G: 516, B: 65535, A: 65535})
	if got := toNRGBA(rgb16).NRGBAAt(0, 0); got != (color.NRGBA{128, 2, 255, 255}) {
		t.Fatalf("toNRGBA(RGBA64) = %+v, want {128,2,255,255}", got)
	}
}

func TestICNSPackBitsRoundTripAndSVGSourceStub(t *testing.T) {
	// Mix solid runs (triggers RLE) and varying gradient pixels (triggers literal runs).
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if y < 8 {
				img.SetNRGBA(x, y, color.NRGBA{200, 10, 50, 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{uint8(x * 15), uint8(y * 13), uint8((x + y) * 7), uint8(x * 16)})
			}
		}
	}
	rgb, mask := encodeICNSRGBWithMask(img)
	decoded := decodeICNSRGBMask(t, "icns16", 16, rgb, mask)
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if got, want := decoded.NRGBAAt(x, y), img.NRGBAAt(x, y); got != want {
				t.Fatalf("ICNS PackBits mismatch at (%d,%d): got %+v want %+v", x, y, got, want)
			}
		}
	}
	// Verify rgb/alpha % syntax in parseBGColor (kills parseAlpha % mutation).
	c, err := parseBGColor("rgb(255 0 128 / 50%)")
	if err != nil || androidColor(c) != "#80FF0080" {
		t.Fatalf("parseBGColor percent alpha: got %+v (%v), want #80FF0080", c, err)
	}
	// Verify 4-digit hex #f808 -> #88FF8800.
	c4, err := parseBGColor("#f808")
	if err != nil || androidColor(c4) != "#88FF8800" {
		t.Fatalf("parseBGColor #f808: got %+v (%v), want #88FF8800", c4, err)
	}
	// Verify SVGSource stub preserves Source shape and returns ErrSVGUnsupported.
	var svgSrc Source = SVGSource{Path: "x.svg", Fit: FitContain}
	if w, h := svgSrc.dimensions(); w != 0 || h != 0 {
		t.Fatalf("SVGSource dims = %dx%d, want 0x0", w, h)
	}
	if _, err := svgSrc.resizeExact(64); !errors.Is(err, ErrSVGUnsupported) {
		t.Fatalf("SVGSource.resizeExact err = %v, want ErrSVGUnsupported", err)
	}

	// B3: empty IOSColor must error like upstream instead of defaulting to #fff.
	root := t.TempDir()
	src := filepath.Join(root, "app-icon.png")
	savePNG(t, src, solidRect(16, 16, color.NRGBA{255, 0, 0, 255}))
	if err := Run(Options{Input: src, Output: filepath.Join(root, "out"), IOSColor: ""}, "", nil); err == nil || !strings.Contains(err.Error(), "failed to parse color : invalid RGBA color") {
		t.Fatalf("expected empty ios-color error, got %v", err)
	}

	// B4: strict CSS Color 4 parser checks.
	for _, bad := range []string{
		"",
		"rgb (0, 0, 0)",
		"rgb(1_00, 0, 0)",
		"rgb(0x1p2, 0, 0)",
		"rgb(100%, 0, 0)",
		"rgb(100%, 50, 0)",
		"rgb(10. , 0, 0)",
		"rgb(nan, 0, 0)",
		"rgb(inf, 0, 0)",
		"rgb(none, 0, 0)",
	} {
		if c, err := parseBGColor(bad); err == nil {
			t.Errorf("parseBGColor(%q) unexpectedly succeeded with %+v", bad, c)
		}
	}
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"hwb(none none none / none)", "#00FF0000"},
		{"rgb(255 none 0 / 50%)", "#80FF0000"},
		{"hsl(120grad 100% 50%)", "#33FF00"},
		{"hsl(-120deg 100% 50%)", "#0000FF"},
		{"hsl(0.5turn 100% 50%)", "#00FFFF"},
		{"hsl(none 100% 50%)", "#FF0000"},
		{"rgb(100%, 0%, 50%)", "#FF0080"},
	} {
		c, err := parseBGColor(tc.in)
		if err != nil {
			t.Errorf("parseBGColor(%q) failed: %v", tc.in, err)
			continue
		}
		if got := androidColor(c); got != tc.want {
			t.Errorf("androidColor(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// B5: dotfile extension check matches Rust Path::extension().
	if got := rustPathExt(".svg"); got != "" {
		t.Errorf("rustPathExt(.svg) = %q, want empty", got)
	}
	if got := rustPathExt(".json"); got != "" {
		t.Errorf("rustPathExt(.json) = %q, want empty", got)
	}
	if got := rustPathExt(".config.json"); got != "json" {
		t.Errorf("rustPathExt(.config.json) = %q, want json", got)
	}
	if got := rustPathExt("foo."); got != "" {
		t.Errorf("rustPathExt(foo.) = %q, want empty", got)
	}
	if _, err := readSource(filepath.Join(root, ".svg")); err == nil || err.Error() != "Error loading image" {
		t.Errorf("readSource(.svg) = %v, want Error loading image", err)
	}
}

func TestStrictPackBitsRejectsTrailingBytes(t *testing.T) {
	img := solidRect(16, 16, color.NRGBA{10, 20, 30, 255})
	rgb, _ := encodeICNSRGBWithMask(img)
	if _, err := decodePackBitsStream(rgb, 3*16*16); err != nil {
		t.Fatalf("valid PackBits stream rejected: %v", err)
	}
	if _, err := decodePackBitsStream(append(slices.Clone(rgb), 0x00), 3*16*16); err == nil {
		t.Fatal("expected trailing byte in PackBits stream to fail")
	}
	if _, err := decodePackBitsStream(make([]byte, 3*16*16), 3*16*16); err == nil {
		t.Fatal("expected raw uncompressed bytes to be rejected by strict PackBits decoder")
	}
}

func TestSinfMatchesLibmOnLanczosInputs(t *testing.T) {
	// Pinned inputs covering:
	// - Lanczos3 half-way rounding flip (square/Square310x310Logo.png (77, 246)),
	// - Linux glibc (ARM optimized-routines) vs Cephes 1-ULP cases from run 51477690842,
	// - signed zero, 3*pi32, and large finite arguments via reduceLarge.
	cases := []struct {
		inBits   uint32
		wantBits uint32
	}{
		{0xbe96792a, 0xbe945106}, // -0.29389316 -> -0.28968066 (math.Sin gives 0xbe945105)
		{0x3db089a0, 0x3db051ae}, // +0.08620000 -> +0.08609329 (math.Sin gives 0x3db051ad)
		{0xbf937208, 0xbf69de1f}, // -1.1519175 (Cephes gave 0xbf69de1e)
		{0x3f937208, 0x3f69de1f}, // +1.1519175 (Cephes gave 0x3f69de1e)
		{0x406231d6, 0xbec3ef15}, // +3.5342917 (Cephes gave 0xbec3ef16)
		{0xc06231d6, 0x3ec3ef15}, // -3.5342917 (Cephes gave 0x3ec3ef16)
		{0x3e16cbe4, 0x3e164083}, // +0.14726216 (Cephes gave 0x3e164084)
		{0x00000000, 0x00000000}, // +0 -> +0
		{0x80000000, 0x80000000}, // -0 -> -0
		{0x4116cbe4, 0xb2ccde2e}, // 3*pi32
	}
	for _, tc := range cases {
		in := math.Float32frombits(tc.inBits)
		got := math.Float32bits(sinf(in))
		if got != tc.wantBits {
			t.Errorf("sinf(%g [0x%08x]) = 0x%08x, want 0x%08x", in, tc.inBits, got, tc.wantBits)
		}
	}
	// Large finite arguments must remain finite and match math.Sin closely (reduceLarge).
	for _, big := range []float32{1e20, math.MaxFloat32, -math.MaxFloat32} {
		got := sinf(big)
		want := float32(math.Sin(float64(big)))
		if math.IsNaN(float64(got)) || math.IsInf(float64(got), 0) {
			t.Errorf("sinf(%g) = %g, want finite", big, got)
		} else if math.Abs(float64(got-want)) > 1e-5 {
			t.Errorf("sinf(%g) = %g (0x%08x), want ~%g (0x%08x)", big, got, math.Float32bits(got), want, math.Float32bits(want))
		}
	}
	for _, special := range []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))} {
		if !math.IsNaN(float64(sinf(special))) {
			t.Errorf("sinf(%g) = %g, want NaN", special, sinf(special))
		}
	}
	if got := sinc(0); got != 1 {
		t.Errorf("sinc(0) = %g, want 1", got)
	}
}
