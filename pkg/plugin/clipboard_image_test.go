package plugin

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeImageClipboard struct {
	text  string
	img   *Image
	reads int
}

func (f *fakeImageClipboard) WriteText(_ context.Context, s string) error { f.text = s; return nil }
func (f *fakeImageClipboard) ReadText(context.Context) (string, error)    { return f.text, nil }
func (f *fakeImageClipboard) WriteImage(_ context.Context, img *Image) error {
	f.img = img
	return nil
}
func (f *fakeImageClipboard) ReadImage(context.Context) (*Image, error) {
	f.reads++
	if f.img == nil {
		return nil, errClipboardContentNotAvailable()
	}
	return f.img, nil
}

type textOnlyClipboard struct{}

func (textOnlyClipboard) WriteText(context.Context, string) error  { return nil }
func (textOnlyClipboard) ReadText(context.Context) (string, error) { return "", nil }

var testPixels = &Image{RGBA: []byte{255, 0, 0, 255, 0, 255, 0, 128, 0, 0, 255, 0, 9, 8, 7, 6}, Width: 2, Height: 2}

// read_image puts the clipboard image in the calling webview's resource
// table, where Image.rgba()/size() (plugin:image) and resources|close reach
// it, as upstream read_image does with webview.resources_table().
func TestClipboardReadImageReturnsWebviewImageResource(t *testing.T) {
	table := NewResourceTable()
	fake := &fakeImageClipboard{img: testPixels}
	cb := NewClipboardPlugin(WithClipboardPluginBackend(fake), WithClipboardResourceTable(table))
	img := NewImagePlugin(table)

	rid := ridFrom(t, cb.handleReadImage, "main", `{}`)
	if got := rgbaOf(t, img, "main", rid); !bytes.Equal(got, testPixels.RGBA) {
		t.Fatalf("rgba = %v", got)
	}
	if v, err := imageCall(t, img.handleSize, "main", `{"rid":`+jsonNum(rid)+`}`); err != nil || v != (ImageSize{Width: 2, Height: 2}) {
		t.Fatalf("size = %v, %v", v, err)
	}
	if _, err := imageCall(t, img.handleRGBA, "other", `{"rid":`+jsonNum(rid)+`}`); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("another webview reached main's clipboard image: %v", err)
	}

	fake.img = nil
	if _, err := imageCall(t, cb.handleReadImage, "main", `{}`); err == nil || !strings.Contains(err.Error(), ClipboardContentNotAvailableMessage) {
		t.Fatalf("empty clipboard: %v", err)
	}
}

// write_image takes a JsImage: an Image rid of the caller's webview, encoded
// bytes, a path or {rgba, width, height}.
func TestClipboardWriteImageAcceptsEveryJsImageForm(t *testing.T) {
	table := NewResourceTable()
	fake := &fakeImageClipboard{}
	cb := NewClipboardPlugin(WithClipboardPluginBackend(fake), WithClipboardResourceTable(table))
	img := NewImagePlugin(table)

	var pngBuf bytes.Buffer
	src := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	copy(src.Pix, testPixels.RGBA)
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatal(err)
	}
	pngJSON, _ := json.Marshal(func() []int {
		out := make([]int, pngBuf.Len())
		for i, b := range pngBuf.Bytes() {
			out[i] = int(b)
		}
		return out
	}())
	path := filepath.Join(t.TempDir(), "i.png")
	if err := os.WriteFile(path, pngBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	pathJSON, _ := json.Marshal(path)
	rid := ridFrom(t, img.handleNew, "main", `{"rgba":[255,0,0,255,0,255,0,128,0,0,255,0,9,8,7,6],"width":2,"height":2}`)

	for name, arg := range map[string]string{
		"rid":    jsonNum(rid),
		"bytes":  string(pngJSON),
		"path":   string(pathJSON),
		"object": `{"rgba":[255,0,0,255,0,255,0,128,0,0,255,0,9,8,7,6],"width":2,"height":2}`,
	} {
		fake.img = nil
		if _, err := imageCall(t, cb.handleWriteImage, "main", `{"image":`+arg+`}`); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if fake.img == nil || fake.img.Width != 2 || fake.img.Height != 2 || !bytes.Equal(fake.img.RGBA, testPixels.RGBA) {
			t.Fatalf("%s: wrote %+v", name, fake.img)
		}
	}

	fake.img = nil
	for name, args := range map[string]string{
		"other webview's rid": `{"image":` + jsonNum(rid) + `}`,
		"short rgba":          `{"image":{"rgba":[1,2,3],"width":2,"height":2}}`,
		"long rgba":           `{"image":{"rgba":[1,2,3,4,5],"width":1,"height":1}}`,
		"missing image":       `{}`,
	} {
		label := "main"
		if name == "other webview's rid" {
			label = "other"
		}
		if _, err := imageCall(t, cb.handleWriteImage, label, args); err == nil {
			t.Errorf("%s: write succeeded", name)
		}
	}
	if fake.img != nil {
		t.Fatalf("a refused image reached the clipboard: %+v", fake.img)
	}
}

func TestClipboardImageWithoutImageBackendIsUnsupported(t *testing.T) {
	cb := NewClipboardPlugin(WithClipboardPluginBackend(textOnlyClipboard{}))
	for _, c := range []struct {
		h    func(context.Context, json.RawMessage) (any, error)
		args string
	}{{cb.handleReadImage, `{}`}, {cb.handleWriteImage, `{"image":{"rgba":[1,2,3,4],"width":1,"height":1}}`}} {
		if _, err := imageCall(t, c.h, "main", c.args); err == nil || !strings.Contains(err.Error(), ErrCodeUnsupported) {
			t.Fatalf("err = %v, want %s", err, ErrCodeUnsupported)
		}
	}
}

// BuiltinPlugins hands the clipboard plugin the shared resource table, so a
// readImage() rid works with Image.rgba() and resources|close.
func TestBuiltinClipboardSharesResourceTable(t *testing.T) {
	table := NewResourceTable()
	var cb *ClipboardPlugin
	var img *ImagePlugin
	for _, p := range BuiltinPlugins(WithClipboardBackend(&fakeImageClipboard{img: testPixels}), WithResourceTable(table)) {
		switch v := p.(type) {
		case *ClipboardPlugin:
			cb = v
		case *ImagePlugin:
			img = v
		}
	}
	if cb == nil || img == nil {
		t.Fatal("builtin clipboard or image plugin missing")
	}
	rid := ridFrom(t, cb.handleReadImage, "main", `{}`)
	if got := rgbaOf(t, img, "main", rid); !bytes.Equal(got, testPixels.RGBA) {
		t.Fatalf("rgba via the shared table = %v", got)
	}
}

// Upstream arboard src/platform/windows.rs tests firefox_dibv5 and
// chrome_dibv5: the same 5x5 sample as a 24-bit BI_RGB DIBV5 and as Chrome's
// 32-bit BI_RGB DIBV5 with an alpha mask.
func TestDecodeDIBMatchesArboard(t *testing.T) {
	firefox := []byte{
		124, 0, 0, 0, 5, 0, 0, 0, 5, 0, 0, 0, 1, 0, 24, 0, 0, 0, 0, 0, 80, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 0, 0, 0, 0, 255, 0, 0, 0, 0, 255, 0, 0, 0, 0,
		255, 66, 71, 82, 115, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 36, 47, 144, 42, 68, 110, 48, 74, 66, 52, 74,
		49, 57, 80, 55, 0, 36, 53, 138, 45, 79, 98, 52, 82, 58, 56, 84, 52, 62, 91, 58, 0, 37,
		64, 129, 48, 88, 88, 54, 90, 54, 60, 96, 55, 66, 104, 62, 0, 40, 75, 120, 50, 96, 74,
		55, 99, 51, 62, 106, 57, 68, 113, 62, 0, 42, 89, 107, 50, 104, 60, 57, 108, 49, 64,
		114, 56, 71, 123, 65, 0,
	}
	firefoxWant := []byte{
		107, 89, 42, 255, 60, 104, 50, 255, 49, 108, 57, 255, 56, 114, 64, 255, 65, 123, 71,
		255, 120, 75, 40, 255, 74, 96, 50, 255, 51, 99, 55, 255, 57, 106, 62, 255, 62, 113, 68,
		255, 129, 64, 37, 255, 88, 88, 48, 255, 54, 90, 54, 255, 55, 96, 60, 255, 62, 104, 66,
		255, 138, 53, 36, 255, 98, 79, 45, 255, 58, 82, 52, 255, 52, 84, 56, 255, 58, 91, 62,
		255, 144, 47, 36, 255, 110, 68, 42, 255, 66, 74, 48, 255, 49, 74, 52, 255, 55, 80, 57,
		255,
	}
	chrome := []byte{
		124, 0, 0, 0, 5, 0, 0, 0, 5, 0, 0, 0, 1, 0, 32, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255,
		32, 110, 105, 87, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 4, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 32, 38, 145, 192, 38, 65, 111, 158, 46, 73, 68,
		107, 50, 73, 50, 92, 55, 79, 55, 100, 31, 46, 139, 190, 41, 76, 100, 152, 49, 81, 60,
		110, 53, 83, 53, 108, 60, 91, 60, 118, 32, 59, 131, 187, 44, 86, 89, 150, 51, 89, 56,
		121, 57, 95, 57, 127, 63, 103, 63, 139, 35, 71, 122, 186, 46, 95, 76, 150, 52, 99, 54,
		136, 59, 105, 59, 146, 65, 113, 65, 156, 37, 86, 109, 184, 46, 103, 63, 155, 52, 107,
		53, 152, 60, 114, 60, 162, 68, 123, 68, 174,
	}
	chromeWant := []byte{
		109, 86, 37, 184, 63, 103, 46, 155, 53, 107, 52, 152, 60, 114, 60, 162, 68, 123, 68,
		174, 122, 71, 35, 186, 76, 95, 46, 150, 54, 99, 52, 136, 59, 105, 59, 146, 65, 113, 65,
		156, 131, 59, 32, 187, 89, 86, 44, 150, 56, 89, 51, 121, 57, 95, 57, 127, 63, 103, 63,
		139, 139, 46, 31, 190, 100, 76, 41, 152, 60, 81, 49, 110, 53, 83, 53, 108, 60, 91, 60,
		118, 145, 38, 32, 192, 111, 65, 38, 158, 68, 73, 46, 107, 50, 73, 50, 92, 55, 79, 55,
		100,
	}
	for name, c := range map[string]struct{ in, want []byte }{"firefox": {firefox, firefoxWant}, "chrome": {chrome, chromeWant}} {
		before := append([]byte(nil), c.in...)
		img, err := decodeDIB(c.in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !bytes.Equal(c.in, before) {
			t.Errorf("%s: decodeDIB modified its input", name)
		}
		if img.Width != 5 || img.Height != 5 || !bytes.Equal(img.RGBA, c.want) {
			t.Fatalf("%s: %dx%d %v\nwant %v", name, img.Width, img.Height, img.RGBA, c.want)
		}
	}
}

func dibHeader(size uint32, w, h int32, bits uint16, compression uint32, masks [4]uint32, clrUsed uint32) []byte {
	b := make([]byte, size)
	binary.LittleEndian.PutUint32(b[0:], size)
	binary.LittleEndian.PutUint32(b[4:], uint32(w))
	binary.LittleEndian.PutUint32(b[8:], uint32(h))
	binary.LittleEndian.PutUint16(b[12:], 1)
	binary.LittleEndian.PutUint16(b[14:], bits)
	binary.LittleEndian.PutUint32(b[16:], compression)
	binary.LittleEndian.PutUint32(b[32:], clrUsed)
	if size >= 56 {
		for i, m := range masks {
			binary.LittleEndian.PutUint32(b[40+4*i:], m)
		}
	}
	return b
}

func TestDecodeDIBLayouts(t *testing.T) {
	px := func(v ...byte) []byte { return v }
	cases := map[string]struct {
		dib  []byte
		want []byte
	}{
		// BITMAPINFOHEADER (CF_DIB), 32-bit BI_RGB: the high byte is unused.
		"info 32 BI_RGB": {append(dibHeader(40, 1, 1, 32, 0, [4]uint32{}, 0), px(3, 2, 1, 0)...), px(1, 2, 3, 255)},
		// BITMAPINFOHEADER with BI_BITFIELDS: three masks follow the header.
		"info 32 bitfields": {append(append(dibHeader(40, 1, 1, 32, 3, [4]uint32{}, 0),
			px(0, 0, 0xff, 0, 0, 0xff, 0, 0, 0xff, 0, 0, 0)...), px(10, 20, 30, 40)...), px(30, 20, 10, 255)},
		// Top-down (negative height) rows are not flipped.
		"top-down": {append(dibHeader(124, 1, -2, 32, 3, [4]uint32{0xff0000, 0xff00, 0xff, 0xff000000}, 0),
			px(1, 2, 3, 4, 5, 6, 7, 8)...), px(3, 2, 1, 4, 7, 6, 5, 8)},
		// Bottom-up rows are flipped.
		"bottom-up": {append(dibHeader(124, 1, 2, 32, 3, [4]uint32{0xff0000, 0xff00, 0xff, 0xff000000}, 0),
			px(1, 2, 3, 4, 5, 6, 7, 8)...), px(7, 6, 5, 8, 3, 2, 1, 4)},
		// A color table (ClrUsed) sits between header and pixels.
		"color table": {append(append(dibHeader(40, 1, 1, 24, 0, [4]uint32{}, 1), px(9, 9, 9, 0)...), px(3, 2, 1, 0)...), px(1, 2, 3, 255)},
		// 16-bit BI_RGB is 5-5-5.
		"16 bit 555": {append(dibHeader(40, 1, 1, 16, 0, [4]uint32{}, 0), px(0x00, 0x7c, 0, 0)...), px(255, 0, 0, 255)},
	}
	for name, c := range cases {
		img, err := decodeDIB(c.dib)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !bytes.Equal(img.RGBA, c.want) {
			t.Errorf("%s: %v, want %v", name, img.RGBA, c.want)
		}
	}
	for name, dib := range map[string][]byte{
		"short header":   {1, 2, 3},
		"truncated data": append(dibHeader(40, 4, 4, 32, 0, [4]uint32{}, 0), 1, 2, 3),
		"8-bit palette":  append(dibHeader(40, 1, 1, 8, 0, [4]uint32{}, 0), make([]byte, 1024+4)...),
		"zero width":     dibHeader(40, 0, 1, 32, 0, [4]uint32{}, 0),
		"huge":           dibHeader(40, 1<<20, 1<<20, 32, 0, [4]uint32{}, 0),
		"RLE":            dibHeader(40, 1, 1, 32, 1, [4]uint32{}, 0),
	} {
		if _, err := decodeDIB(dib); err == nil {
			t.Errorf("%s: decoded", name)
		}
	}
}

// What Gouri puts on the Windows clipboard decodes back to the same pixels,
// both from the DIBV5 (bottom-up, BGRA, alpha mask) and from the PNG.
func TestEncodeDIBV5AndPNGRoundTrip(t *testing.T) {
	dib := encodeDIBV5(testPixels)
	if binary.LittleEndian.Uint32(dib) != 124 || int32(binary.LittleEndian.Uint32(dib[8:])) <= 0 {
		t.Fatal("not a bottom-up BITMAPV5HEADER (MS Word cannot paste top-down DIBs)")
	}
	back, err := decodeDIB(dib)
	if err != nil || !bytes.Equal(back.RGBA, testPixels.RGBA) {
		t.Fatalf("DIBV5 round trip = %v, %v", back, err)
	}
	pngBytes, err := encodeImagePNG(testPixels)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatal(err)
	}
	if c := color.NRGBAModel.Convert(decoded.At(0, 1)).(color.NRGBA); c != (color.NRGBA{0, 0, 255, 0}) {
		t.Fatalf("PNG pixel (0,1) = %v", c)
	}
	back, err = DecodeImage(pngBytes)
	if err != nil || !bytes.Equal(back.RGBA, testPixels.RGBA) {
		t.Fatalf("PNG round trip = %v, %v", back, err)
	}
}
