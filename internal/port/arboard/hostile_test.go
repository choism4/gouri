package arboard

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"runtime"
	"testing"
)

// allocated says how much memory f asks for.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// Another program decides what is on the clipboard. Little data must not take much memory, and nothing may panic.
func TestHostileImages(t *testing.T) {
	be := binary.BigEndian
	hugePNG := func(width, height uint32) []byte {
		b := bytes.Clone(pngSignature)
		for _, c := range []struct {
			kind string
			data []byte
		}{{"IHDR", append(be.AppendUint32(be.AppendUint32(nil, width), height), 8, 6, 0, 0, 0)}, {"IDAT", nil}, {"IEND", nil}} {
			b = be.AppendUint32(b, uint32(len(c.data)))
			b = append(append(b, c.kind...), c.data...)
			b = be.AppendUint32(b, crc32.ChecksumIEEE(append([]byte(c.kind), c.data...)))
		}
		return b
	}
	tiff := func(tags [][2]uint32, repeat int) []byte {
		b := append([]byte("II*\x00"), 8, 0, 0, 0)
		b = le.AppendUint16(b, uint16(len(tags)*repeat))
		for range repeat {
			for _, tag := range tags {
				b = le.AppendUint16(le.AppendUint16(b, uint16(tag[0])), 4)
				b = le.AppendUint32(le.AppendUint32(b, 1), tag[1])
			}
		}
		return append(b, make([]byte, 64)...)
	}
	tiled := func(width, height, tileWidth, tileHeight uint32) []byte {
		return tiff([][2]uint32{{tagWidth, width}, {tagHeight, height}, {tagBitsPerSample, 8}, {tagPhotometric, 1}, {tagTileWidth, tileWidth},
			{tagTileLength, tileHeight}, {tagTileOffsets, 8}, {tagTileByteCounts, 1 << 20}}, 1)
	}
	dib := func(width, height int32, bits uint16) []byte {
		b := make([]byte, dibV5Size)
		le.PutUint32(b, dibV5Size)
		le.PutUint32(b[4:], uint32(width))
		le.PutUint32(b[8:], uint32(height))
		le.PutUint16(b[12:], 1)
		le.PutUint16(b[14:], bits)
		return b
	}
	many := tiff([][2]uint32{{700, 0}}, 2000) // tags of no interest, each with all of the file as its value
	for i := range 2000 {
		le.PutUint32(many[10+12*i+4:], uint32(len(many)/4))
	}
	for name, c := range map[string]struct {
		decode func([]byte) (ImageData, error)
		data   []byte
	}{
		"PNG that would not fit":     {decodePNG, hugePNG(200000, 200000)},
		"PNG beyond every size":      {decodePNG, hugePNG(1<<30, 1<<20)},
		"TIFF with a tile too large": {decodeTIFF, tiled(1, 1<<26, 1<<24, 1<<26)},
		"TIFF with wide tiles":       {decodeTIFF, tiled(1, 1<<20, 1<<24, 1<<20)},
		"TIFF with many tags":        {decodeTIFF, many},
		"DIB without bits":           {decodeDIBV5, dib(16384, 16384, 0)},
		"DIB with odd bits":          {decodeDIBV5, dib(16384, 16384, 5)},
	} {
		if n := allocated(func() {
			if img, err := c.decode(c.data); err == nil {
				t.Errorf("%s: %dx%d", name, img.Width, img.Height)
			}
		}); n > 32<<20 {
			t.Errorf("%s: %d MiB for %d bytes", name, n>>20, len(c.data))
		}
	}
}

// Some programs write wrong counts. An image that is not compressed is all there.
func TestTIFFWithWrongCount(t *testing.T) {
	for _, count := range []uint32{0, 5, 6, 1 << 30} {
		b := append([]byte("II*\x00"), 14, 0, 0, 0, 1, 2, 3, 4, 5, 6)
		tags := [][2]uint32{{tagWidth, 3}, {tagHeight, 2}, {tagBitsPerSample, 8}, {tagPhotometric, 1}, {tagStripOffsets, 8}, {tagRowsPerStrip, 2}, {tagStripByteCounts, count}}
		b = le.AppendUint16(b, uint16(len(tags)))
		for _, tag := range tags {
			b = le.AppendUint16(le.AppendUint16(b, uint16(tag[0])), 4)
			b = le.AppendUint32(le.AppendUint32(b, 1), tag[1])
		}
		img, err := decodeTIFF(b)
		if err != nil || img.Bytes[0] != 1 || img.Bytes[4*5] != 6 {
			t.Errorf("count %d: %v %v", count, img, err)
		}
	}
}

// Chrome sends a header without masks. What follows the pixels, such as a colour profile, must not shift them.
func TestDIBV5WithoutMasksAndMoreData(t *testing.T) {
	for _, more := range []int{0, 11, 12, 100} {
		b := encodeDIBV5(ImageData{2, 1, []byte{1, 2, 3, 4, 5, 6, 7, 8}})
		le.PutUint32(b[16:], 0) // BI_RGB, with the masks in the header
		img, err := decodeDIBV5(append(b, make([]byte, more)...))
		if err != nil || !bytes.Equal(img.Bytes, []byte{1, 2, 3, 4, 5, 6, 7, 8}) {
			t.Errorf("%d bytes more: %v %v", more, img.Bytes, err)
		}
	}
}
