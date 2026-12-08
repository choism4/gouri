package plugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func imageCall(t *testing.T, h func(context.Context, json.RawMessage) (any, error), label, args string) (any, error) {
	t.Helper()
	return h(ipc.WithWindowLabel(context.Background(), label), json.RawMessage(args))
}

func ridFrom(t *testing.T, h func(context.Context, json.RawMessage) (any, error), label, args string) ResourceID {
	t.Helper()
	v, err := imageCall(t, h, label, args)
	if err != nil {
		t.Fatal(err)
	}
	rid, ok := v.(ResourceID)
	if !ok {
		t.Fatalf("result %T %v is not a resource id", v, v)
	}
	return rid
}

func rgbaOf(t *testing.T, p *ImagePlugin, label string, rid ResourceID) []byte {
	t.Helper()
	v, err := imageCall(t, p.handleRGBA, label, `{"rid":`+jsonNum(rid)+`}`)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := v.(map[string]string)
	if !ok {
		t.Fatalf("rgba result %T is not a binary response", v)
	}
	b, err := base64.StdEncoding.DecodeString(m[ipc.BinaryResponseKey])
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func jsonNum(rid ResourceID) string {
	b, _ := json.Marshal(rid)
	return string(b)
}

func encodePNG(t *testing.T, m image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func byteArrayJSON(b []byte) string {
	parts := make([]string, len(b))
	for i, v := range b {
		parts[i] = jsonNum(ResourceID(v))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func TestImageCommandsMatchTauri(t *testing.T) {
	table := NewResourceTable()
	p := NewImagePlugin(table)
	res := NewResourcesPlugin(table)

	// new keeps the buffer and size it was given.
	rid := ridFrom(t, p.handleNew, "main", `{"rgba":[1,2,3,4,5,6,7,8],"width":2,"height":1}`)
	if got := rgbaOf(t, p, "main", rid); !bytes.Equal(got, []byte{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatalf("rgba = %v", got)
	}
	size, err := imageCall(t, p.handleSize, "main", `{"rid":`+jsonNum(rid)+`}`)
	if err != nil || size != (ImageSize{Width: 2, Height: 1}) {
		t.Fatalf("size = %v, %v", size, err)
	}

	// Resources belong to the webview that created them.
	if _, err := imageCall(t, p.handleSize, "other", `{"rid":`+jsonNum(rid)+`}`); err == nil ||
		!strings.Contains(err.Error(), "The resource id "+jsonNum(rid)+" is invalid.") {
		t.Fatalf("another webview read the image: %v", err)
	}

	// from_bytes decodes PNG to straight RGBA.
	src := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	src.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 128})
	src.SetNRGBA(1, 1, color.NRGBA{G: 10, B: 20, A: 255})
	pngBytes := encodePNG(t, src)
	fromBytes := ridFrom(t, p.handleFromBytes, "main", `{"bytes":`+byteArrayJSON(pngBytes)+`}`)
	if got := rgbaOf(t, p, "main", fromBytes); !bytes.Equal(got, src.Pix) {
		t.Fatalf("from_bytes rgba = %v, want %v", got, src.Pix)
	}

	// from_path reads the file.
	path := filepath.Join(t.TempDir(), "icon.png")
	if err := os.WriteFile(path, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	pathArg, _ := json.Marshal(map[string]string{"path": path})
	fromPath := ridFrom(t, p.handleFromPath, "main", string(pathArg))
	if got := rgbaOf(t, p, "main", fromPath); !bytes.Equal(got, src.Pix) {
		t.Fatalf("from_path rgba = %v", got)
	}

	// Undecodable bytes fail like Tauri's image error.
	if _, err := imageCall(t, p.handleFromBytes, "main", `{"bytes":[1,2,3]}`); err == nil ||
		!strings.Contains(err.Error(), "failed to process image: The image format could not be determined") {
		t.Fatalf("from_bytes of junk: %v", err)
	}
	// Vec<u8> takes integers 0..255 only.
	for _, bad := range []string{`{"bytes":[256]}`, `{"bytes":[-1]}`, `{"bytes":[1.5]}`, `{"bytes":"AAE="}`} {
		if _, err := imageCall(t, p.handleFromBytes, "main", bad); err == nil || !strings.Contains(err.Error(), ErrCodeInvalidArgs) {
			t.Fatalf("%s: %v", bad, err)
		}
	}

	// plugin:resources|close drops the image.
	if _, err := imageCall(t, res.handleClose, "main", `{"rid":`+jsonNum(rid)+`}`); err != nil {
		t.Fatal(err)
	}
	if _, err := imageCall(t, p.handleSize, "main", `{"rid":`+jsonNum(rid)+`}`); err == nil {
		t.Fatal("closed image is still readable")
	}
	if _, err := imageCall(t, res.handleClose, "main", `{"rid":`+jsonNum(rid)+`}`); err == nil ||
		!strings.Contains(err.Error(), ErrCodeNotFound) {
		t.Fatalf("closing twice: %v", err)
	}
}

func TestResourceTableDropsClosedWebviews(t *testing.T) {
	table := NewResourceTable()
	open := map[string]bool{"main": true, "second": true}
	table.setWindowExists(func(label string) bool { return open[label] })
	rid := table.Add("second", &Image{})
	if _, err := table.Image("second", rid); err != nil {
		t.Fatal(err)
	}
	open["second"] = false
	table.Add("main", &Image{})
	table.mu.Lock()
	_, kept := table.tables["second"]
	table.mu.Unlock()
	if kept {
		t.Fatal("the closed webview's resources were kept")
	}
}

func TestImageFromJSResolvesEveryJsImageForm(t *testing.T) {
	table := NewResourceTable()
	rid := table.Add("main", &Image{RGBA: []byte{9, 9, 9, 9}, Width: 1, Height: 1})
	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 1, G: 2, B: 3, A: 4})
	pngBytes := encodePNG(t, src)
	path := filepath.Join(t.TempDir(), "i.png")
	if err := os.WriteFile(path, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	pathJSON, _ := json.Marshal(path)
	for name, tc := range map[string]struct {
		raw  string
		want []byte
	}{
		"resource": {jsonNum(rid), []byte{9, 9, 9, 9}},
		"path":     {string(pathJSON), src.Pix},
		"bytes":    {byteArrayJSON(pngBytes), src.Pix},
		"rgba":     {`{"rgba":[5,6,7,8],"width":1,"height":1}`, []byte{5, 6, 7, 8}},
	} {
		img, err := table.ImageFromJS("main", json.RawMessage(tc.raw))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !bytes.Equal(img.RGBA, tc.want) || img.Width != 1 || img.Height != 1 {
			t.Fatalf("%s: got %v %dx%d", name, img.RGBA, img.Width, img.Height)
		}
	}
	if _, err := table.ImageFromJS("other", json.RawMessage(jsonNum(rid))); err == nil {
		t.Fatal("another webview's resource id resolved")
	}
}

func TestDecodeImageRounds16BitPNGLikeImageCrate(t *testing.T) {
	src := image.NewNRGBA64(image.Rect(0, 0, 1, 1))
	src.SetNRGBA64(0, 0, color.NRGBA64{R: 0x8080, G: 0x807f, B: 0xffff, A: 0x0101})
	img, err := DecodeImage(encodePNG(t, src))
	if err != nil {
		t.Fatal(err)
	}
	// (v+128)/257: 0x8080 → 128, 0x807f → 128, 0x0101 → 1.
	if want := []byte{128, 128, 255, 1}; !bytes.Equal(img.RGBA, want) {
		t.Fatalf("rgba = %v, want %v", img.RGBA, want)
	}
}

// icoFile builds an .ico with the given entries (header fields and data).
type icoTestEntry struct {
	w, h byte
	bpp  uint16
	data []byte
}

func icoFile(entries ...icoTestEntry) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, [3]uint16{0, 1, uint16(len(entries))})
	off := 6 + 16*len(entries)
	for _, e := range entries {
		buf.Write([]byte{e.w, e.h, 0, 0})
		_ = binary.Write(&buf, binary.LittleEndian, [2]uint16{1, e.bpp})
		_ = binary.Write(&buf, binary.LittleEndian, [2]uint32{uint32(len(e.data)), uint32(off)})
		off += len(e.data)
	}
	for _, e := range entries {
		buf.Write(e.data)
	}
	return buf.Bytes()
}

// dib builds a BITMAPINFOHEADER bitmap (bottom-up rows given top-down).
func dib(w, h int, bpp uint16, palette [][4]byte, rowsTopDown [][]byte, maskTopDown [][]byte) []byte {
	var buf bytes.Buffer
	hdr := struct {
		Size                       uint32
		Width, Height              int32
		Planes, BitCount           uint16
		Compression, SizeImage     uint32
		XPels, YPels, Used, Import uint32
	}{40, int32(w), int32(2 * h), 1, bpp, 0, 0, 0, 0, uint32(len(palette)), 0}
	_ = binary.Write(&buf, binary.LittleEndian, hdr)
	for _, c := range palette {
		buf.Write(c[:])
	}
	for i := len(rowsTopDown) - 1; i >= 0; i-- {
		buf.Write(rowsTopDown[i])
	}
	for i := len(maskTopDown) - 1; i >= 0; i-- {
		buf.Write(maskTopDown[i])
	}
	return buf.Bytes()
}

func TestDecodeICOLikeImageCrate(t *testing.T) {
	// 32-bit BGRA, 2x2, with an AND mask clearing the top-left pixel.
	bmp32 := dib(2, 2, 32, nil,
		[][]byte{{1, 2, 3, 200, 4, 5, 6, 255}, {7, 8, 9, 255, 10, 11, 12, 100}},
		[][]byte{{0x80, 0, 0, 0}, {0, 0, 0, 0}})
	img, err := DecodeImage(icoFile(icoTestEntry{2, 2, 32, bmp32}))
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{3, 2, 1, 0, 6, 5, 4, 255, 9, 8, 7, 255, 12, 11, 10, 100}
	if !bytes.Equal(img.RGBA, want) || img.Width != 2 || img.Height != 2 {
		t.Fatalf("32-bit ico = %v %dx%d, want %v", img.RGBA, img.Width, img.Height, want)
	}

	// 4-bit palette, 2x1, no mask: opaque palette colours.
	bmp4 := dib(2, 1, 4, [][4]byte{{0, 0, 255, 0}, {255, 0, 0, 0}}, [][]byte{{0x10, 0, 0, 0}}, nil)
	img, err = DecodeImage(icoFile(icoTestEntry{2, 1, 4, bmp4}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{0, 0, 255, 255, 255, 0, 0, 255}; !bytes.Equal(img.RGBA, want) {
		t.Fatalf("4-bit ico = %v, want %v", img.RGBA, want)
	}

	// The entry with the most bits per pixel wins over a larger one; a PNG
	// entry decodes as PNG.
	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 50, G: 60, B: 70, A: 80})
	big24 := dib(2, 2, 24, nil, [][]byte{{1, 1, 1, 1, 1, 1, 0, 0}, {1, 1, 1, 1, 1, 1, 0, 0}}, nil)
	img, err = DecodeImage(icoFile(icoTestEntry{2, 2, 24, big24}, icoTestEntry{1, 1, 32, encodePNG(t, src)}))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(img.RGBA, src.Pix) || img.Width != 1 {
		t.Fatalf("best entry = %v %dx%d, want the 32-bit PNG entry", img.RGBA, img.Width, img.Height)
	}

	// A directory size that disagrees with the bitmap is an error.
	if _, err := DecodeImage(icoFile(icoTestEntry{4, 4, 32, bmp32})); err == nil {
		t.Fatal("mismatched ICO entry size decoded")
	}
}
