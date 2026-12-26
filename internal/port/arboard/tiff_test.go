package arboard

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"testing"
)

// The files were made with tiffcp of libtiff 4.7. "deflate" and "lzw", but not "lzw-noise", have predictor 2.
func TestTIFFOfLibtiff(t *testing.T) {
	noise := ImageData{90, 60, nil}
	x := uint32(1)
	for range 90 * 60 {
		x = (x*1103515245 + 12345) & math.MaxInt32
		noise.Bytes = append(noise.Bytes, byte((x>>16)%97), byte((x>>20)%97), byte((x>>12)%97), 255)
	}
	// tiff 0.11.3 gives wrong colours for this one: it takes the predictor back after it has thrown away the fourth sample.
	extra := sample(20, 11)
	for i := 3; i < len(extra.Bytes); i += 4 {
		extra.Bytes[i] = 255
	}
	for name, want := range map[string]ImageData{
		"lzw-noise": noise, "lzw-strips": sample(60, 45), "deflate-tiles": sample(60, 45), "packbits": sample(60, 45),
		"deflate-planes": sample(60, 45), "lzw-extra": extra,
	} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile("testdata/" + name + ".tiff")
			if err != nil {
				t.Fatal(err)
			}
			got, err := decodeTIFF(b)
			same3(t, got, want, err)
			for _, n := range []int{0, 7, 9, 100, len(b) / 2} { // None of them can be read, and none may panic.
				if _, err := decodeTIFF(b[:n]); err != ErrConversionFailure {
					t.Errorf("%d bytes: %v", n, err)
				}
			}
			for i := 0; i < len(b); i += 1 + len(b)/4000 {
				broken := bytes.Clone(b)
				broken[i] ^= 0xff
				_, _ = decodeTIFF(broken)
			}
		})
	}
}

func tiff(order binary.AppendByteOrder, tags map[uint16][]uint16, pixels []byte) []byte {
	b := []byte("II")
	if order == binary.AppendByteOrder(binary.BigEndian) {
		b = []byte("MM")
	}
	b = order.AppendUint32(order.AppendUint16(b, 42), uint32(8+len(pixels)))
	b = append(b, pixels...)
	b = order.AppendUint16(b, uint16(len(tags)))
	values := uint32(len(b) + 12*len(tags) + 4)
	var more []byte
	for tag, v := range tags {
		var data []byte
		for _, x := range v {
			data = order.AppendUint16(data, x)
		}
		b = order.AppendUint32(order.AppendUint16(order.AppendUint16(b, tag), 3), uint32(len(v)))
		if len(data) > 4 {
			b = order.AppendUint32(b, values+uint32(len(more)))
			more = append(more, data...)
		} else {
			b = append(b, append(data, 0, 0, 0, 0)[:4]...)
		}
	}
	return append(order.AppendUint32(b, 0), more...)
}

func TestTIFFFormats(t *testing.T) {
	be, little := binary.AppendByteOrder(binary.BigEndian), binary.AppendByteOrder(binary.LittleEndian)
	floats := func(order binary.AppendByteOrder, v ...float32) (b []byte) {
		for _, f := range v {
			b = order.AppendUint32(b, math.Float32bits(f))
		}
		return b
	}
	nan := float32(math.NaN())
	for name, c := range map[string]struct {
		order       binary.AppendByteOrder
		photo, bits uint16
		samples     uint16
		more        map[uint16][]uint16
		pixels      []byte
		want        []byte // two pixels, or nil if it cannot be read
	}{
		"RGB":                 {little, photoRGB, 8, 3, nil, []byte{1, 2, 3, 4, 5, 6}, []byte{1, 2, 3, 255, 4, 5, 6, 255}},
		"RGBA":                {little, photoRGB, 8, 4, map[uint16][]uint16{tagExtraSamples: {2}}, []byte{1, 2, 3, 4, 5, 6, 7, 8}, []byte{1, 2, 3, 4, 5, 6, 7, 8}},
		"16 bits":             {be, photoRGB, 16, 3, nil, []byte{0, 128, 0, 129, 127, 127, 127, 128, 255, 127, 255, 128}, []byte{0, 1, 127, 255, 127, 255, 255, 255}},
		"16 bits, predictor":  {little, photoRGB, 16, 3, map[uint16][]uint16{tagPredictor: {2}}, []byte{0, 1, 0, 2, 0, 3, 0, 1, 0, 1, 0, 1}, []byte{1, 2, 3, 255, 2, 3, 4, 255}},
		"float":               {be, photoRGB, 32, 3, map[uint16][]uint16{tagSampleFormat: {3, 3, 3}}, floats(be, 0, .5, 1, -3, 7, nan), []byte{0, 128, 255, 255, 0, 255, 255, 255}},
		"grey":                {little, blackIsZero, 8, 1, nil, []byte{9, 200}, []byte{9, 9, 9, 255, 200, 200, 200, 255}},
		"white is zero":       {little, whiteIsZero, 8, 1, nil, []byte{9, 200}, []byte{246, 246, 246, 255, 55, 55, 55, 255}},
		"one bit":             {little, blackIsZero, 1, 1, nil, []byte{0x40}, []byte{0, 0, 0, 255, 255, 255, 255, 255}},
		"one bit, inverted":   {little, whiteIsZero, 1, 1, nil, []byte{0x40}, []byte{255, 255, 255, 255, 0, 0, 0, 255}},
		"CMYK":                {little, photoCMYK, 8, 4, nil, []byte{0, 100, 255, 0, 0, 100, 255, 128}, []byte{255, 155, 0, 255, 126, 77, 0, 255}},
		"palette":             {little, 3, 8, 1, map[uint16][]uint16{320: make([]uint16, 768)}, []byte{9, 200}, nil},
		"JPEG":                {little, photoRGB, 8, 3, map[uint16][]uint16{tagCompression: {7}}, []byte{1, 2, 3, 4, 5, 6}, nil},
		"4 bits":              {little, blackIsZero, 4, 1, nil, []byte{0x12}, nil},
		"unknown predictor":   {little, photoRGB, 8, 3, map[uint16][]uint16{tagPredictor: {4}}, []byte{1, 2, 3, 4, 5, 6}, nil},
		"too few samples":     {little, photoRGB, 8, 2, nil, []byte{1, 2, 3, 4}, nil},
		"too large":           {little, photoRGB, 8, 3, map[uint16][]uint16{tagWidth: {65535}, tagHeight: {65535}}, []byte{1, 2, 3, 4, 5, 6}, nil},
		"no width":            {little, photoRGB, 8, 3, map[uint16][]uint16{tagWidth: {0}}, []byte{1, 2, 3, 4, 5, 6}, nil},
		"rows of no strip":    {little, photoRGB, 8, 3, map[uint16][]uint16{tagHeight: {4}, tagRowsPerStrip: {1}}, []byte{1, 2, 3, 4, 5, 6}, nil},
		"strips without rows": {little, photoRGB, 8, 3, map[uint16][]uint16{tagRowsPerStrip: {0}}, []byte{1, 2, 3, 4, 5, 6}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			tags := map[uint16][]uint16{
				tagWidth: {2}, tagHeight: {1}, tagBitsPerSample: bytesOf(c.bits, int(c.samples)), tagPhotometric: {c.photo},
				tagStripOffsets: {8}, tagSamplesPerPixel: {c.samples}, tagStripByteCounts: {uint16(len(c.pixels))},
			}
			for k, v := range c.more {
				tags[k] = v
			}
			got, err := decodeTIFF(tiff(c.order, tags, c.pixels))
			if c.want == nil {
				if err != ErrConversionFailure {
					t.Error(got, err)
				}
				return
			}
			same3(t, got, ImageData{2, 1, c.want}, err)
		})
	}
}

func bytesOf(v uint16, n int) []uint16 {
	all := make([]uint16, n)
	for i := range all {
		all[i] = v
	}
	return all
}
