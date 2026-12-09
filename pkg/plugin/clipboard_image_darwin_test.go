//go:build darwin

package plugin

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

// craftTIFF builds a little-endian TIFF of width x height with spp samples of
// bps bits each in a single strip, deflate-compressed when deflate is set.
func craftTIFF(width, height uint32, spp, bps uint16, pixels []byte, deflate bool) []byte {
	type entry struct {
		tag, typ uint16
		count    uint32
		value    uint32
	}
	const (
		short = 3
		long  = 4
	)
	compression := uint32(1)
	if deflate {
		compression = 8
	}
	photometric := uint32(1) // BlackIsZero
	if spp >= 3 {
		photometric = 2 // RGB
	}
	entries := []entry{
		{256, long, 1, width},
		{257, long, 1, height},
		{258, short, 1, uint32(bps)}, // patched below for spp > 1
		{259, short, 1, compression},
		{262, short, 1, photometric},
		{273, long, 1, 0}, // strip offset, patched below
		{277, short, 1, uint32(spp)},
		{278, long, 1, height},
		{279, long, 1, uint32(len(pixels))},
	}
	if spp == 4 {
		entries = append(entries, entry{338, short, 1, 2}) // unassociated alpha
	}
	ifdSize := 2 + 12*len(entries) + 4
	bpsOff := uint32(8 + ifdSize)
	dataOff := bpsOff
	if spp > 1 {
		dataOff += uint32(2 * spp)
	}
	var b bytes.Buffer
	b.WriteString("II*\x00")
	_ = binary.Write(&b, binary.LittleEndian, uint32(8))
	_ = binary.Write(&b, binary.LittleEndian, uint16(len(entries)))
	for _, e := range entries {
		switch {
		case e.tag == 258 && spp > 1:
			e.count, e.value = uint32(spp), bpsOff
		case e.tag == 273:
			e.value = dataOff
		}
		_ = binary.Write(&b, binary.LittleEndian, e.tag)
		_ = binary.Write(&b, binary.LittleEndian, e.typ)
		_ = binary.Write(&b, binary.LittleEndian, e.count)
		if e.typ == short && e.count == 1 {
			_ = binary.Write(&b, binary.LittleEndian, uint16(e.value))
			_ = binary.Write(&b, binary.LittleEndian, uint16(0))
		} else {
			_ = binary.Write(&b, binary.LittleEndian, e.value)
		}
	}
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))
	if spp > 1 {
		for i := uint16(0); i < spp; i++ {
			_ = binary.Write(&b, binary.LittleEndian, bps)
		}
	}
	b.Write(pixels)
	return b.Bytes()
}

// zeroStrip deflates n zero bytes: a bitmap of n bytes in about n/1000.
func zeroStrip(n int) []byte {
	var b bytes.Buffer
	w, _ := zlib.NewWriterLevel(&b, zlib.BestCompression)
	zero := make([]byte, 1<<20)
	for n > 0 {
		k := min(n, len(zero))
		_, _ = w.Write(zero[:k])
		n -= k
	}
	_ = w.Close()
	return b.Bytes()
}

func tiffToPNGBytes(t *testing.T, tiff []byte) ([]byte, error) {
	t.Helper()
	if err := objc.LoadFrameworks(); err != nil {
		t.Skipf("frameworks: %v", err)
	}
	var (
		png []byte
		err error
	)
	objc.AutoreleasePool(func() { png, err = tiffToPNG(objc.NSData(tiff)) })
	return png, err
}

func TestTIFFToPNGConvertsSmallImage(t *testing.T) {
	tiff := craftTIFF(2, 1, 4, 8, []byte{255, 0, 0, 255, 0, 0, 255, 128}, false)
	png, err := tiffToPNGBytes(t, tiff)
	if err != nil {
		t.Fatalf("tiffToPNG: %v", err)
	}
	img, err := DecodeImage(png)
	if err != nil {
		t.Fatalf("DecodeImage: %v", err)
	}
	if img.Width != 2 || img.Height != 1 || !bytes.Equal(img.RGBA, []byte{255, 0, 0, 255, 0, 0, 255, 128}) {
		t.Fatalf("image = %dx%d %v", img.Width, img.Height, img.RGBA)
	}
}

// A 140 KiB deflated grey TIFF of 12000x12000 pixels, 550 MiB as RGBA8: refused
// from its header, before AppKit allocates the bitmap.
func TestTIFFToPNGRefusesHugeDeclaredSizeBeforeDecoding(t *testing.T) {
	tiff := craftTIFF(12000, 12000, 1, 8, zeroStrip(12000*12000), true)
	if len(tiff) > 200<<10 {
		t.Fatalf("crafted TIFF is %d bytes", len(tiff))
	}
	_, err := tiffToPNGBytes(t, tiff)
	if err == nil || !strings.Contains(err.Error(), errImageMemoryLimit.Error()) {
		t.Fatalf("tiffToPNG error = %v, want the memory limit", err)
	}
}

// 8193x8193 is within the limit as RGBA8 (256 MiB) but not at the 16-bit RGBA
// the TIFF declares (just over 512 MiB), which AppKit decodes it at.
func TestTIFFToPNGBudgetsDeclaredSampleDepth(t *testing.T) {
	tiff := craftTIFF(8193, 8193, 4, 16, zeroStrip(8193*8193*8), true)
	w, h, bpp, err := func() (w, h, bpp uint64, err error) {
		objc.AutoreleasePool(func() { w, h, bpp, err = tiffDimensions(objc.NSData(tiff)) })
		return
	}()
	if err != nil {
		t.Fatalf("tiffDimensions: %v", err)
	}
	if w != 8193 || h != 8193 || bpp != 8 {
		t.Fatalf("tiffDimensions = %d x %d, %d B/px; want 8193 x 8193, 8 B/px", w, h, bpp)
	}
	if _, err := tiffToPNGBytes(t, tiff); err == nil || !strings.Contains(err.Error(), errImageMemoryLimit.Error()) {
		t.Fatalf("tiffToPNG error = %v, want the memory limit", err)
	}
}
