package plugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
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

// pngHeader is a PNG with a signature, an IHDR, an empty IDAT and an IEND:
// enough for a decoder to allocate the pixel buffer.
func pngHeader(width, height uint32, bitDepth, colorType byte) []byte {
	return pngHeaderInterlace(width, height, bitDepth, colorType, 0)
}

func pngHeaderInterlace(width, height uint32, bitDepth, colorType, interlace byte) []byte {
	return pngHeaderChunks(width, height, bitDepth, colorType, interlace, nil)
}

// pngHeaderChunks is pngHeaderInterlace with a tRNS chunk when trns is set.
func pngHeaderChunks(width, height uint32, bitDepth, colorType, interlace byte, trns []byte) []byte {
	chunk := func(typ string, data []byte) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, uint32(len(data)))
		b.WriteString(typ)
		b.Write(data)
		_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(typ), data...)))
		return b.Bytes()
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], width)
	binary.BigEndian.PutUint32(ihdr[4:], height)
	ihdr[8], ihdr[9], ihdr[12] = bitDepth, colorType, interlace
	out := append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", ihdr)...)
	if trns != nil {
		out = append(out, chunk("tRNS", trns)...)
	}
	// An empty zlib stream: the decoder allocates the image when it reaches
	// IDAT, then runs out of data.
	out = append(out, chunk("IDAT", []byte{0x78, 0x9c, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01})...)
	return append(out, chunk("IEND", nil)...)
}

// allocatedDuring reports how many bytes fn allocated.
func allocatedDuring(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// Regression: a tiny crafted header made the Go decoders allocate the full
// pixel buffer (1.5 GB for a 68-byte PNG). Like the image crate's 512 MiB
// max_alloc, images over the limit are refused from their header.
func TestDecodeImageRefusesImagesOverTheAllocationLimit(t *testing.T) {
	bmpHeader := func(width, doubleHeight int32) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.LittleEndian, struct {
			Size                       uint32
			Width, Height              int32
			Planes, BitCount           uint16
			Compression, SizeImage     uint32
			XPels, YPels, Used, Import uint32
		}{40, width, doubleHeight, 1, 32, 0, 0, 0, 0, 0, 0})
		return b.Bytes()
	}
	cases := map[string][]byte{
		"16-bit RGBA PNG 20000x20000":   pngHeader(20000, 20000, 16, 6),
		"8-bit gray PNG 50000x50000":    pngHeader(50000, 50000, 8, 0),
		"8-bit RGBA PNG 12000x12000":    pngHeader(12000, 12000, 8, 6),
		"ICO with a 100000px PNG entry": icoFile(icoTestEntry{0, 0, 32, pngHeader(100000, 100000, 8, 6)}),
		"ICO with a 2^31-1 BMP entry":   icoFile(icoTestEntry{0, 0, 32, bmpHeader(1<<31-1, 1<<31-2)}),
	}
	if len(cases["16-bit RGBA PNG 20000x20000"]) > 80 {
		t.Fatalf("crafted PNG header is %d bytes", len(cases["16-bit RGBA PNG 20000x20000"]))
	}
	for name, data := range cases {
		var err error
		if n := allocatedDuring(func() { _, err = DecodeImage(data) }); n > 16<<20 {
			t.Errorf("%s: allocated %d bytes before failing", name, n)
		}
		if err == nil || !strings.Contains(err.Error(), "failed to process image: Memory limit exceeded") {
			t.Errorf("%s: err = %v, want the memory limit error", name, err)
		}
	}
	// At the limit is fine; one row more is not.
	if err := CheckRGBASize(16384, 8192); err != nil {
		t.Fatalf("16384x8192 (exactly 512 MiB) refused: %v", err)
	}
	if err := CheckRGBASize(16384, 8193); err == nil {
		t.Fatal("16384x8193 accepted")
	}
	if err := CheckRGBASize(1<<32-1, 1<<32-1); err == nil {
		t.Fatal("4294967295x4294967295 accepted")
	}

	// new and {rgba, width, height} refuse sizes over the limit too.
	p := NewImagePlugin(NewResourceTable())
	if _, err := imageCall(t, p.handleNew, "main", `{"rgba":[0,0,0,0],"width":65536,"height":65536}`); err == nil ||
		!strings.Contains(err.Error(), "Memory limit exceeded") {
		t.Fatalf("new 65536x65536: %v", err)
	}
	if _, err := p.table.ImageFromJS("main", json.RawMessage(`{"rgba":[0],"width":4294967295,"height":2}`)); err == nil ||
		!strings.Contains(err.Error(), "Memory limit exceeded") {
		t.Fatalf("JsImage rgba 4294967295x2: %v", err)
	}
}

// jpegHeader is a JPEG with a start-of-frame of the given marker (0xC2 is
// progressive) and component count, a start of scan, then end of image.
func jpegHeader(sof byte, width, height uint16, components byte) []byte {
	b := []byte{0xff, 0xd8, 0xff, sof}
	length := 8 + 3*int(components)
	b = append(b, byte(length>>8), byte(length), 8, byte(height>>8), byte(height), byte(width>>8), byte(width), components)
	for c := byte(1); c <= components; c++ {
		b = append(b, c, 0x11, 0)
	}
	// A DC-first start of scan over every component: image/jpeg allocates a
	// progressive image's coefficient buffers here, before any entropy data.
	b = append(b, 0xff, 0xda, 0, 6+2*components, components)
	for c := byte(1); c <= components; c++ {
		b = append(b, c, 0)
	}
	b = append(b, 0, 0, 0)
	return append(b, 0xff, 0xd9)
}

// Regression: image/jpeg allocated a progressive image's coefficient buffers
// from a 41-byte header (1.9 GB, 2.5 GB for CMYK). Tauri decodes only PNG and
// ICO (image-png and image-ico), so every other format the image crate
// recognizes is refused by its signature with the crate's error, and nothing
// is decoded.
func TestDecodeImageRefusesFormatsTauriDoesNotDecode(t *testing.T) {
	for name, tc := range map[string]struct {
		data   []byte
		format string
	}{
		"progressive JPEG 16384x8192":      {jpegHeader(0xc2, 16384, 8192, 3), "Jpeg"},
		"progressive CMYK JPEG 16384x8192": {jpegHeader(0xc2, 16384, 8192, 4), "Jpeg"},
		"baseline JPEG":                    {jpegHeader(0xc0, 1, 1, 3), "Jpeg"},
		"GIF":                              {[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), "Gif"},
		"WebP":                             {[]byte("RIFF\x10\x00\x00\x00WEBPVP8 "), "WebP"},
		"BMP":                              {[]byte("BM\x00\x00"), "Bmp"},
	} {
		var err error
		if n := allocatedDuring(func() { _, err = DecodeImage(tc.data) }); n > 1<<20 {
			t.Errorf("%s: allocated %d bytes", name, n)
		}
		want := "failed to process image: The image format " + tc.format + " is not supported"
		if err == nil || err.Error() != want {
			t.Errorf("%s: err = %v, want %q", name, err, want)
		}
	}
	if _, err := DecodeImage([]byte("not an image")); err == nil ||
		err.Error() != "failed to process image: The image format could not be determined" {
		t.Fatalf("unknown bytes: %v", err)
	}
}

// Regression: an interlaced (Adam7) 16-bit PNG under the limit by its image
// buffer still peaked at 1.8 GB, because Go's decoder also holds the pass
// images. Their size is counted, so a 6000x6000 16-bit interlaced PNG (288 MB
// image + 288 MB of passes) is refused before decoding.
func TestDecodeImageCountsInterlacePasses(t *testing.T) {
	data := pngHeaderInterlace(6000, 6000, 16, 6, 1)
	var err error
	if n := allocatedDuring(func() { _, err = DecodeImage(data) }); n > 16<<20 {
		t.Errorf("allocated %d bytes before failing", n)
	}
	if err == nil || !strings.Contains(err.Error(), "Memory limit exceeded") {
		t.Fatalf("interlaced 16-bit 6000x6000: %v", err)
	}
	// A small interlaced PNG still decodes.
	src := image.NewNRGBA64(image.Rect(0, 0, 3, 3))
	src.SetNRGBA64(2, 2, color.NRGBA64{R: 0xffff, A: 0xffff})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeImage(buf.Bytes()); err != nil {
		t.Fatalf("small PNG: %v", err)
	}
}

// Regression: DecodeConfig does not see tRNS, so a Gray16 PNG with tRNS was
// budgeted at 2 bytes per pixel while Go decodes it into NRGBA64 (an 82-byte
// 16384x8192 file allocated 1 GiB, 2.5 GB once filled). Every PNG is now
// budgeted at the worst case: 8 bytes per pixel to decode (doubled when
// interlaced) plus 4 for the RGBA8 result.
func TestDecodeImageBudgetsPNGAtTheDecoderWorstCase(t *testing.T) {
	for name, data := range map[string][]byte{
		"Gray16+tRNS 16384x8192": pngHeaderChunks(16384, 8192, 16, 0, 0, []byte{0, 0}),
		"Gray8+tRNS 16384x8192":  pngHeaderChunks(16384, 8192, 8, 0, 0, []byte{0, 0}),
		"Gray8+tRNS 7000x7000":   pngHeaderChunks(7000, 7000, 8, 0, 0, []byte{0, 0}),
	} {
		if len(data) > 82 {
			t.Fatalf("%s: crafted PNG is %d bytes", name, len(data))
		}
		var err error
		if n := allocatedDuring(func() { _, err = DecodeImage(data) }); n > 16<<20 {
			t.Errorf("%s: allocated %d bytes before failing", name, n)
		}
		if err == nil || !strings.Contains(err.Error(), "failed to process image: Memory limit exceeded") {
			t.Errorf("%s: err = %v, want the memory limit error", name, err)
		}
	}
	// The bound: 12 bytes per pixel, 20 interlaced, within 512 MiB.
	if pngDecodeBytesPerPixel(false) != 12 || pngDecodeBytesPerPixel(true) != 20 {
		t.Fatalf("budget = %d/%d bytes per pixel", pngDecodeBytesPerPixel(false), pngDecodeBytesPerPixel(true))
	}
}

// Regression: the budget left out the decoder's two full-width scanline
// buffers. A 44739242x1 RGBA16 PNG fits 12 B/px but its rows add 2 x 358 MB
// (1 GB allocated in all); the same in RGBA8 through an ICO adds 2 x 179 MB.
// Pixel buffers plus 2*(1+rowBytes) must fit 512 MiB.
func TestDecodeImageBudgetsScanlineBuffers(t *testing.T) {
	const wide = 44739242 // the widest one-row image under 12 B/px
	for name, data := range map[string][]byte{
		"RGBA16 44739242x1":        pngHeader(wide, 1, 16, 6),
		"RGBA8 44739242x1 via ICO": icoFile(icoTestEntry{0, 1, 32, pngHeader(wide, 1, 8, 6)}),
	} {
		var err error
		if n := allocatedDuring(func() { _, err = DecodeImage(data) }); n > 16<<20 {
			t.Errorf("%s: allocated %d bytes before failing", name, n)
		}
		if err == nil || !strings.Contains(err.Error(), "failed to process image: Memory limit exceeded") {
			t.Errorf("%s: err = %v, want the memory limit error", name, err)
		}
	}
	if got := pngRowBytes(16, 6, wide); got != 1+8*wide {
		t.Fatalf("RGBA16 row = %d bytes", got)
	}
	if got := pngRowBytes(1, 0, 9); got != 3 {
		t.Fatalf("1-bit gray 9 px row = %d bytes, want 3", got)
	}
}
