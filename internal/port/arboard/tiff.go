// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// What arboard uses of image 0.25.10 (Apache-2.0 OR MIT, The image-rs Developers), src/codecs/tiff.rs, and of tiff 0.11.3
// (MIT, HeroicKatora and others), src/decoder: the first image of a TIFF file as RGBA. On macOS it is the form in which
// every image on the clipboard can be had.
//
// Not here are compression with JPEG and as in a fax, and files larger than 4 GiB.

package arboard

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"math"
	"slices"
)

// The tags of TIFF 6.0 that matter for the pixels.
const (
	tagWidth           = 256
	tagHeight          = 257
	tagBitsPerSample   = 258
	tagCompression     = 259
	tagPhotometric     = 262
	tagStripOffsets    = 273
	tagSamplesPerPixel = 277
	tagRowsPerStrip    = 278
	tagStripByteCounts = 279
	tagPlanarConfig    = 284
	tagPredictor       = 317
	tagTileWidth       = 322
	tagTileLength      = 323
	tagTileOffsets     = 324
	tagTileByteCounts  = 325
	tagExtraSamples    = 338
	tagSampleFormat    = 339
)

const (
	whiteIsZero = 0
	blackIsZero = 1
	photoRGB    = 2
	photoCMYK   = 5
)

var usedTags = []uint16{tagWidth, tagHeight, tagBitsPerSample, tagCompression, tagPhotometric, tagStripOffsets, tagSamplesPerPixel,
	tagRowsPerStrip, tagStripByteCounts, tagPlanarConfig, tagPredictor, tagTileWidth, tagTileLength, tagTileOffsets, tagTileByteCounts,
	tagExtraSamples, tagSampleFormat}

type tiffReader struct {
	data  []byte
	order binary.ByteOrder
	tags  map[uint16][]uint32
}

// decodeTIFF returns ErrConversionFailure for everything that it cannot read, as arboard does.
func decodeTIFF(data []byte) (ImageData, error) {
	t := tiffReader{data: data}
	img, ok := t.decode()
	if !ok {
		return ImageData{}, ErrConversionFailure
	}
	return img, nil
}

// at returns n bytes of the file, or nil.
func (t *tiffReader) at(offset, n uint32) []byte {
	if uint64(offset)+uint64(n) > uint64(len(t.data)) {
		return nil
	}
	return t.data[offset:][:n:n]
}

func (t *tiffReader) directory() bool {
	switch {
	case len(t.data) < 8:
		return false
	case string(t.data[:2]) == "II":
		t.order = binary.LittleEndian
	case string(t.data[:2]) == "MM":
		t.order = binary.BigEndian
	default:
		return false
	}
	if t.order.Uint16(t.data[2:]) != 42 {
		return false
	}
	start := t.order.Uint32(t.data[4:])
	count := t.at(start, 2)
	if count == nil || start > math.MaxUint32-2 {
		return false
	}
	entries := t.at(start+2, 12*uint32(t.order.Uint16(count)))
	if entries == nil {
		return false
	}
	t.tags = map[uint16][]uint32{}
	for e := entries; len(e) >= 12; e = e[12:] {
		tag := t.order.Uint16(e)
		if !slices.Contains(usedTags, tag) {
			continue
		}
		size := map[uint16]uint32{1: 1, 3: 2, 4: 4}[t.order.Uint16(e[2:])] // BYTE, SHORT and LONG
		n := t.order.Uint32(e[4:])
		if size == 0 || n > math.MaxUint32/4 {
			continue
		}
		b := e[8:12]
		if size*n > 4 {
			if b = t.at(t.order.Uint32(b), size*n); b == nil {
				return false
			}
		}
		values := make([]uint32, n)
		for i := range values {
			switch size {
			case 1:
				values[i] = uint32(b[i])
			case 2:
				values[i] = uint32(t.order.Uint16(b[2*i:]))
			case 4:
				values[i] = t.order.Uint32(b[4*i:])
			}
		}
		t.tags[tag] = values
	}
	return true
}

// one returns the first value of a tag, or other if the file does not have it.
func (t *tiffReader) one(tag uint16, other uint32) uint32 {
	if v := t.tags[tag]; len(v) > 0 {
		return v[0]
	}
	return other
}

func same(v []uint32) bool {
	for _, x := range v {
		if x != v[0] {
			return false
		}
	}
	return true
}

func (t *tiffReader) decode() (ImageData, bool) {
	var none ImageData
	if !t.directory() {
		return none, false
	}
	width, height := int(t.one(tagWidth, 0)), int(t.one(tagHeight, 0))
	samples := int(t.one(tagSamplesPerPixel, 1))
	extra := t.tags[tagExtraSamples]
	bitsOf, formats := t.tags[tagBitsPerSample], t.tags[tagSampleFormat]
	if len(bitsOf) == 0 {
		bitsOf = []uint32{1}
	}
	bits := int(bitsOf[0])
	if width == 0 || height == 0 || samples == 0 || len(extra) > samples || !same(bitsOf) || !same(formats) ||
		len(bitsOf) != samples && len(bitsOf) != 1 {
		return none, false
	}
	photometric := t.one(tagPhotometric, math.MaxUint32)
	colours := 0 // the samples of a pixel that count
	alpha := false
	switch photometric {
	case photoRGB, photoCMYK:
		base := 3
		if photometric == photoCMYK {
			base = 4
		}
		switch samples - len(extra) {
		case base:
			colours = base
			alpha = len(extra) > 0 && (extra[0] == 1 || extra[0] == 2)
		case base + 1:
			colours, alpha = base, true
		default:
			return none, false
		}
		if alpha {
			if photometric == photoCMYK {
				return none, false
			}
			colours++
		}
	case blackIsZero, whiteIsZero:
		if samples != 1 {
			return none, false
		}
		colours = 1
	default:
		return none, false // Palettes too: the library does not know them.
	}
	const unsigned, float = 1, 3
	format := uint32(unsigned)
	if len(formats) > 0 {
		format = formats[0]
	}
	switch {
	case bits == 1 && colours == 1 && format == unsigned:
	case (bits == 8 || bits == 16) && format == unsigned:
	case bits == 32 && photometric == photoRGB && (format == float || len(formats) == 0):
	default:
		return none, false
	}
	// The limit of the library is 512 MiB.
	if uint64(width)*uint64(height) > (512<<20)/uint64(max(4, (colours*bits+7)/8)) {
		return none, false
	}
	pixels, ok := t.pixels(width, height, bits, samples, colours, photometric == whiteIsZero)
	if !ok {
		return none, false
	}
	return ImageData{width, height, toRGBA(pixels, width, height, bits, colours, photometric == photoCMYK)}, true
}

// pixels returns the samples that count, one pixel after the other and each row from a whole byte, in little endian.
func (t *tiffReader) pixels(width, height, bits, samples, colours int, invert bool) ([]byte, bool) {
	chunkWidth, chunkHeight := width, int(t.one(tagRowsPerStrip, uint32(height)))
	offsets, counts := t.tags[tagStripOffsets], t.tags[tagStripByteCounts]
	tiles := len(t.tags[tagTileOffsets]) > 0
	if tiles {
		if len(offsets) > 0 {
			return nil, false
		}
		chunkWidth, chunkHeight = int(t.one(tagTileWidth, 0)), int(t.one(tagTileLength, 0))
		offsets, counts = t.tags[tagTileOffsets], t.tags[tagTileByteCounts]
	}
	if chunkWidth <= 0 || chunkHeight <= 0 || chunkWidth > 1<<24 {
		return nil, false
	}
	planes, inChunk := 1, samples // the samples of a pixel that are together
	switch t.one(tagPlanarConfig, 1) {
	case 1:
	case 2:
		planes, inChunk = samples, 1
	default:
		return nil, false
	}
	across, down := (width-1)/chunkWidth+1, (height-1)/chunkHeight+1
	if len(offsets) != len(counts) || len(offsets) != across*down*planes || across > 1 && bits < 8 {
		return nil, false
	}
	predictor := t.one(tagPredictor, 1)
	if predictor < 1 || predictor > 3 || predictor == 2 && bits < 8 || predictor == 3 && bits != 32 {
		return nil, false
	}
	size := bits / 8 // of a sample; zero for single bits
	// Without limits, large tiles of a small image would take all memory.
	chunkStride := (chunkWidth*inChunk*bits + 7) / 8
	if chunkStride > 128<<20 || chunkStride*min(chunkHeight, height) > 512<<20 || chunkStride*height > (1<<30)/(across*planes) {
		return nil, false
	}
	outStride := (width*colours*bits + 7) / 8
	out := make([]byte, outStride*height)
	for i := range offsets {
		plane, down, right := i/(across*down), i/across%down, i%across
		if plane >= colours {
			break // samples that do not count
		}
		rows := min(chunkHeight, height-down*chunkHeight)
		// Some programs write a wrong count. What is missing shows when the data is read.
		data := t.data[min(uint64(offsets[i]), uint64(len(t.data))):]
		if t.one(tagCompression, 1) != 1 {
			data = data[:min(uint64(counts[i]), uint64(len(data)))]
		}
		chunk, ok := t.unpack(data, chunkStride*rows)
		if !ok {
			return nil, false
		}
		for y := range rows {
			row := chunk[y*chunkStride:][:chunkStride]
			t.unpredict(row, bits, inChunk, predictor)
			if invert {
				for i := range row {
					row[i] ^= 0xff
				}
			}
			to := out[(down*chunkHeight+y)*outStride:][:outStride]
			if size == 0 || planes == 1 && samples == colours {
				copy(to[right*chunkStride:], row)
				continue
			}
			columns := min(chunkWidth, width-right*chunkWidth)
			n := min(inChunk, colours) * size
			for x := range columns {
				copy(to[((right*chunkWidth+x)*colours+plane)*size:][:n], row[x*inChunk*size:])
			}
		}
	}
	return out, true
}

// unpredict takes back what makes a row smaller when it is compressed, and turns its samples into little endian.
func (t *tiffReader) unpredict(row []byte, bits, samples int, predictor uint32) {
	if predictor == 3 { // the bytes of the numbers one after the other, the highest ones first
		for i := samples; i < len(row); i++ {
			row[i] += row[i-samples]
		}
		in, n := bytes.Clone(row), len(row)/4
		for i := range n {
			for b := range 4 {
				row[4*i+b] = in[(3-b)*n+i]
			}
		}
		return
	}
	if t.order == binary.BigEndian {
		switch bits {
		case 16:
			for i := 0; i+1 < len(row); i += 2 {
				row[i], row[i+1] = row[i+1], row[i]
			}
		case 32:
			for i := 0; i+3 < len(row); i += 4 {
				row[i], row[i+1], row[i+2], row[i+3] = row[i+3], row[i+2], row[i+1], row[i]
			}
		}
	}
	if predictor != 2 {
		return
	}
	switch bits {
	case 8:
		for i := samples; i < len(row); i++ {
			row[i] += row[i-samples]
		}
	case 16:
		for i := 2 * samples; i+1 < len(row); i += 2 {
			le.PutUint16(row[i:], le.Uint16(row[i:])+le.Uint16(row[i-2*samples:]))
		}
	case 32:
		for i := 4 * samples; i+3 < len(row); i += 4 {
			le.PutUint32(row[i:], le.Uint32(row[i:])+le.Uint32(row[i-4*samples:]))
		}
	}
}

var le = binary.LittleEndian

// unpack returns exactly n bytes, which the caller may change.
func (t *tiffReader) unpack(data []byte, n int) ([]byte, bool) {
	out := make([]byte, n)
	switch t.one(tagCompression, 1) {
	case 1:
		return out, copy(out, data) == n
	case 5:
		return out, unLZW(out, data)
	case 8, 32946:
		z, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, false
		}
		_, err = io.ReadFull(z, out)
		return out, err == nil
	case 32773: // PackBits
		done := 0
		for done < n && len(data) >= 2 {
			switch k := int(int8(data[0])); {
			case k >= 0:
				k = min(k+1, len(data)-1)
				done += copy(out[done:], data[1:][:k])
				data = data[1+k:]
			case k == -128:
				data = data[1:]
			default:
				for range min(1-k, n-done) {
					out[done] = data[1]
					done++
				}
				data = data[2:]
			}
		}
		return out, done == n
	}
	return nil, false
}

// unLZW is the LZW of TIFF: the highest bit first, and a code gets its next bit one entry earlier than in a GIF, which
// compress/lzw cannot do.
func unLZW(out, data []byte) bool {
	const clear, end, first = 256, 257, 258
	var (
		prefix [4096]uint16
		suffix [4096]byte
		length [4096]int
	)
	for i := range 256 {
		suffix[i], length[i] = byte(i), 1
	}
	next, width, last := first, 9, -1
	var acc uint32
	have, done := 0, 0
	for done < len(out) {
		for have < width {
			if len(data) == 0 {
				return false
			}
			acc = acc<<8 | uint32(data[0])
			data = data[1:]
			have += 8
		}
		have -= width
		code := int(acc >> have & (1<<width - 1))
		switch {
		case code == clear:
			next, width, last = first, 9, -1
			continue
		case code == end:
			return false
		case code > next || code >= first && last < 0 || code == next && next == len(prefix):
			return false
		}
		n := 0
		if code == next { // It is the last text and its first byte again.
			n = length[last] + 1
		} else {
			n = length[code]
		}
		start := done
		c := code
		if code == next {
			c = last
			n--
		}
		for i := n - 1; i >= 0; i-- {
			if start+i < len(out) {
				out[start+i] = suffix[c]
			}
			c = int(prefix[c])
		}
		// The first byte can be behind the end of out only if there is no room for anything, which ends the loop.
		firstByte := out[start]
		done = min(start+n, len(out))
		if code == next && done < len(out) {
			out[done] = firstByte
			done++
		}
		if last >= 0 && next < len(prefix) {
			prefix[next], suffix[next], length[next] = uint16(last), firstByte, length[last]+1
			next++
			if next == 1<<width-1 && width < 12 {
				width++
			}
		}
		last = code
	}
	return true
}

// toRGBA is into_rgba8 of the image library.
func toRGBA(in []byte, width, height, bits, colours int, cmyk bool) []byte {
	out := make([]byte, 4*width*height)
	if bits == 1 {
		stride := (width + 7) / 8
		for i := range width * height {
			x, y := i%width, i/width
			v := byte(0)
			if in[y*stride+x/8]>>(7-x%8)&1 == 1 {
				v = 0xff
			}
			out[4*i], out[4*i+1], out[4*i+2], out[4*i+3] = v, v, v, 0xff
		}
		return out
	}
	if bits == 8 && colours == 4 && !cmyk {
		copy(out, in)
		return out
	}
	size := bits / 8
	sample := func(i int) byte {
		switch size {
		case 1:
			return in[i]
		case 2:
			return byte((uint32(le.Uint16(in[2*i:])) + 128) / 257)
		}
		f := math.Float32frombits(le.Uint32(in[4*i:]))
		if !(f < 1) { // also what is not a number
			f = 1
		}
		return byte(math.Round(float64(max(f, 0) * 255)))
	}
	for i := range width * height {
		p := out[4*i:][:4]
		s := i * colours
		switch {
		case cmyk && size == 1:
			k := 1 - float32(in[s+3])/255
			p[0], p[1], p[2] = byte((255-float32(in[s]))*k), byte((255-float32(in[s+1]))*k), byte((255-float32(in[s+2]))*k)
		case cmyk:
			k := 1 - float32(le.Uint16(in[2*(s+3):]))/65535
			for c := range 3 {
				v := uint16((65535 - float32(le.Uint16(in[2*(s+c):]))) * k)
				p[c] = byte((uint32(v) + 128) / 257)
			}
		case colours == 1:
			p[0] = sample(s)
			p[1], p[2] = p[0], p[0]
		default:
			p[0], p[1], p[2] = sample(s), sample(s+1), sample(s+2)
		}
		p[3] = 0xff
		if colours == 4 && !cmyk {
			p[3] = sample(s + 3)
		}
	}
	return out
}
