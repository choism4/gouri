//go:build darwin

package plugin

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"syscall"
	"testing"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
)

// craftTIFF builds a little-endian TIFF of width x height with spp samples of
// bps bits each in a single strip, deflate-compressed when deflate is set.
func craftTIFF(width, height uint32, spp, bps uint16, pixels []byte, deflate bool, extra ...tiffTag) []byte {
	type entry = tiffTag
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
	entries = append(entries, extra...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].tag < entries[j].tag })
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

// tiffTag is an IFD entry whose value fits in its 4 bytes.
type tiffTag struct {
	tag, typ uint16
	count    uint32
	value    uint32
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

func decodeTIFFBytes(t *testing.T, tiff []byte) (*Image, error) {
	t.Helper()
	if err := objc.LoadFrameworks(); err != nil {
		t.Skipf("frameworks: %v", err)
	}
	var (
		img *Image
		err error
	)
	objc.AutoreleasePool(func() { img, err = decodeTIFF(objc.NSData(tiff)) })
	return img, err
}

func TestDecodeTIFFSmallImage(t *testing.T) {
	// Straight RGBA8 with a half-transparent pixel: un-premultiplying gives
	// the stored colour back.
	want := []byte{255, 0, 0, 255, 0, 0, 255, 128}
	img, err := decodeTIFFBytes(t, craftTIFF(2, 1, 4, 8, want, false))
	if err != nil {
		t.Fatalf("decodeTIFF: %v", err)
	}
	if img.Width != 2 || img.Height != 1 || !bytes.Equal(img.RGBA, want) {
		t.Fatalf("image = %dx%d %v", img.Width, img.Height, img.RGBA)
	}
	// Grey is converted to RGB with the grey level kept.
	img, err = decodeTIFFBytes(t, craftTIFF(2, 1, 1, 8, []byte{0, 255}, false))
	if err != nil {
		t.Fatalf("decodeTIFF grey: %v", err)
	}
	if !bytes.Equal(img.RGBA, []byte{0, 0, 0, 255, 255, 255, 255, 255}) {
		t.Fatalf("grey image = %v", img.RGBA)
	}
}

func TestUnpremultiply(t *testing.T) {
	px := []byte{64, 32, 0, 128, 10, 10, 10, 0, 1, 2, 3, 255, 200, 200, 200, 100}
	unpremultiply(px)
	want := []byte{128, 64, 0, 128, 10, 10, 10, 0, 1, 2, 3, 255, 255, 255, 255, 100}
	if !bytes.Equal(px, want) {
		t.Fatalf("unpremultiply = %v, want %v", px, want)
	}
}

// A 140 KiB deflated grey TIFF of 12000x12000 pixels, 549 MiB as RGBA8: refused
// from its header, before anything is decoded.
func TestDecodeTIFFRefusesHugeDeclaredSizeBeforeDecoding(t *testing.T) {
	tiff := craftTIFF(12000, 12000, 1, 8, zeroStrip(12000*12000), true)
	if len(tiff) > 200<<10 {
		t.Fatalf("crafted TIFF is %d bytes", len(tiff))
	}
	_, err := decodeTIFFBytes(t, tiff)
	if err == nil || !strings.Contains(err.Error(), errImageMemoryLimit.Error()) {
		t.Fatalf("decodeTIFF error = %v, want the memory limit", err)
	}
}

// The TIFFs of the #103 review that passed the size check but made AppKit's
// TIFF to PNG round trip peak at 2 to 4 times the budget (1052, 1577 and
// 856 MB). Each decodes in a process of its own, whose peak RSS must stay
// within ImageIO's decode buffer, the inflated strip it may keep besides,
// and the RGBA8 result, plus a fixed allowance for the runtime and the
// frameworks: below twice the (native + 4) B/px the budget checks.
var peakTIFFs = map[string]struct {
	build  func() []byte
	w, h   uint32
	native int64 // bytes per pixel of ImageIO's decode buffer
	// refused: the budget refuses it from its header, before decoding.
	refused bool
}{
	"rgba16-8192x4096-orientation6": {func() []byte {
		return craftTIFF(8192, 4096, 4, 16, zeroStrip(8192*4096*8), true, tiffTag{274, 3, 1, 6})
	}, 8192, 4096, 8, false},
	"float32-rgba-5000x5000": {func() []byte {
		return craftTIFF(5000, 5000, 4, 32, zeroStrip(5000*5000*16), true, tiffTag{339, 3, 1, 3})
	}, 5000, 5000, 16, false},
	"rgb8-11000x11000": {func() []byte {
		return craftTIFF(11000, 11000, 3, 8, zeroStrip(11000*11000*3), true)
	}, 11000, 11000, 4, true},
	"rgb8-8000x8000": {func() []byte {
		return craftTIFF(8000, 8000, 3, 8, zeroStrip(8000*8000*3), true)
	}, 8000, 8000, 4, false},
}

const peakTIFFEnv = "GOURI_TEST_PEAK_TIFF"

// peakAllowance is what a child uses besides the decoded image: the Go
// runtime, the frameworks, the crafted TIFF, and ImageIO's strip buffers.
const peakAllowance = 160 << 20

func TestDecodeTIFFPeakRSS(t *testing.T) {
	if name := os.Getenv(peakTIFFEnv); name != "" {
		c := peakTIFFs[name]
		tiff := c.build()
		img, err := decodeTIFFBytes(t, tiff)
		var ru syscall.Rusage
		_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
		if err != nil {
			fmt.Printf("PEAK 0 0 %d %v\n", ru.Maxrss, err)
			return
		}
		fmt.Printf("PEAK %d %d %d\n", img.Width, img.Height, ru.Maxrss) // bytes on macOS
		return
	}
	if testing.Short() {
		t.Skip("decodes three large images")
	}
	for name, c := range peakTIFFs {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestDecodeTIFFPeakRSS$", "-test.count=1")
			cmd.Env = append(os.Environ(), peakTIFFEnv+"="+name)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("child: %v\n%s", err, out)
			}
			var w, h uint32
			var rss int64
			at := bytes.Index(out, []byte("PEAK "))
			if at < 0 {
				t.Fatalf("child output: %s", out)
			}
			line := string(out[at:])
			if _, err := fmt.Sscanf(line, "PEAK %d %d %d", &w, &h, &rss); err != nil {
				t.Fatalf("child output: %s", out)
			}
			if c.refused {
				if w != 0 || !strings.Contains(line, errImageMemoryLimit.Error()) || rss > peakAllowance {
					t.Fatalf("want a refusal from the header within %d MB, got %s", peakAllowance>>20, line)
				}
				return
			}
			if w != c.w || h != c.h {
				t.Fatalf("decoded %dx%d, want %dx%d (orientation is not applied)", w, h, c.w, c.h)
			}
			bound := int64(c.w) * int64(c.h) * (2*c.native + 4)
			t.Logf("peak RSS %d MB; bound %d MB", rss>>20, bound>>20)
			if rss > bound+peakAllowance {
				t.Fatalf("peak RSS %d MB exceeds %d MB plus %d MB", rss>>20, bound>>20, peakAllowance>>20)
			}
		})
	}
}
