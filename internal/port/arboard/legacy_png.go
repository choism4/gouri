// SPDX-License-Identifier: MIT OR Apache-2.0
// Adapted from png 0.18.1 (encoder.rs, filter/mod.rs) and fdeflate 0.3.7
// (compress.rs, tables.rs) by the image-rs developers. Only the default
// image 0.25.10 PngEncoder path for RGBA8 is needed by arboard.

package arboard

import (
	"bytes"
	"encoding/binary"
	"hash/adler32"
	"math/bits"
)

// ResourcePNG reproduces the encoded image returned by clipboard-manager
// 2.0.0 and 2.0.1. Compression is visible byte for byte to Image.rgba().
// Regular clipboard writes use encodePNG and only need matching pixels.
func (img ImageData) ResourcePNG() ([]byte, error) {
	if !img.valid() {
		return nil, ErrConversionFailure
	}
	return img.wrapPNG(pngData(img)), nil
}

// pngData writes the zlib payload for IDAT.
func pngData(img ImageData) []byte {
	stride := img.Width * 4
	rawSize := len(img.Bytes) + img.Height
	// Match StoredOnlyCompressor::compressed_size, including its estimate
	// when rawSize is an exact multiple of the maximum block size.
	const block = 65535
	limit := ((rawSize-1)/block)*(block+5) + rawSize%block + 11
	// A compressed stream needs the header and checksum even before
	// the first symbol. Small icons can go directly to stored blocks.
	if limit <= len(pngDeflateHeader)+4 {
		return storedPNG(img, make([]byte, 0, rawSize+11))
	}
	var z pngDeflater
	// The last header byte only has five significant bits.
	z.out = append(z.out, pngDeflateHeader[:53]...)
	z.write(uint32(pngDeflateHeader[53]), 5)
	checksum := adler32.New()
	prev := make([]byte, stride)
	row := make([]byte, stride+1)
	for y := range img.Height {
		line := img.Bytes[y*stride:][:stride]
		filterPNGRow(prev, line, row)
		checksum.Write(row)
		z.row(row)
		if len(z.out) > limit {
			return storedPNG(img, z.out[:0])
		}
		// Reserve based on a sample of the actual compression ratio so
		// flat images don't need a full uncompressed output allocation.
		if y == 7 && img.Height > 8 {
			estimate := min(limit, len(z.out)/8*img.Height+stride)
			if estimate > cap(z.out) {
				buf := make([]byte, len(z.out), estimate)
				copy(buf, z.out)
				z.out = buf
			}
		}
		prev = line
	}
	z.symbol(256)
	if z.used != 0 {
		z.out = append(z.out, byte(z.pending))
	}
	if len(z.out)+4 > limit {
		return storedPNG(img, z.out[:0])
	}
	return binary.BigEndian.AppendUint32(z.out, checksum.Sum32())
}

func storedPNG(img ImageData, out []byte) []byte {
	out = append(out, 0x78, 0x01)
	stride := img.Width * 4
	remaining := len(img.Bytes) + img.Height
	checksum := adler32.New()
	left := 0
	for y := range img.Height {
		// Uncompressed rows always use filter 0.
		for _, part := range [2][]byte{{0}, img.Bytes[y*stride:][:stride]} {
			checksum.Write(part)
			for len(part) > 0 {
				if left == 0 {
					left = min(remaining, 65535)
					var last byte
					if left == remaining {
						last = 1
					}
					out = append(out, last)
					out = binary.LittleEndian.AppendUint16(out, uint16(left))
					out = binary.LittleEndian.AppendUint16(out, ^uint16(left))
				}
				n := min(left, len(part))
				out = append(out, part[:n]...)
				remaining -= n
				left -= n
				part = part[n:]
			}
		}
	}
	return binary.BigEndian.AppendUint32(out, checksum.Sum32())
}

// Adaptive filtering tries Up, Sub, Average and Paeth in that order. Ties
// go to the last candidate, except that a zero cost ends the search.
func filterPNGRow(prev, line, row []byte) {
	if bytes.Equal(prev, line) {
		row[0] = 2
		clear(row[1:])
		return
	}
	// Sum the magnitudes of the signed residuals for all four filters
	// in one pass. Only materialize the winning filter.
	var up, sub, avg, paeth uint64
	for i, v := range line {
		var a, c byte
		if i >= 4 {
			a, c = line[i-4], prev[i-4]
		}
		b := prev[i]
		up += pngCost(v - b)
		sub += pngCost(v - a)
		avg += pngCost(v - byte((int(a)+int(b))/2))
		paeth += pngCost(v - pngPaeth(a, b, c))
	}
	filter, cost := byte(2), up
	for i, n := range [...]uint64{sub, avg, paeth} {
		if cost > 0 && n <= cost {
			filter, cost = [...]byte{1, 3, 4}[i], n
		}
	}
	row[0] = filter
	for i, v := range line {
		var a, c byte
		if i >= 4 {
			a, c = line[i-4], prev[i-4]
		}
		b := prev[i]
		switch filter {
		case 2:
			v -= b
		case 1:
			v -= a
		case 3:
			v -= byte((int(a) + int(b)) / 2)
		case 4:
			v -= pngPaeth(a, b, c)
		}
		row[i+1] = v
	}
}

func pngCost(b byte) uint64 { return uint64(min(b, -b)) }

// This is the threshold form of the Paeth predictor from png's
// filter_paeth_stbi. Comparisons stay in the range [-510, 765].
func pngPaeth(a, b, c byte) byte {
	threshold := 3*int(c) - int(a) - int(b)
	lo, hi := min(a, b), max(a, b)
	out := c
	if int(hi) <= threshold {
		out = lo
	}
	if threshold <= int(lo) {
		out = hi
	}
	return out
}

// fdeflate uses a single predetermined code tree. The header advertises
// these code lengths, followed by one distance code for distance 1.
var pngDeflateHeader = [...]byte{
	120, 1, 237, 192, 3, 160, 36, 89, 150, 198, 241, 255, 119, 238, 141, 200,
	204, 167, 114, 75, 99, 174, 109, 219, 182, 109, 219, 182, 109, 219, 182, 109,
	105, 140, 158, 150, 74, 175, 158, 50, 51, 34, 238, 249, 118, 183, 106, 122,
	166, 135, 59, 107, 213, 15,
}

var pngCodeLengths = [...]uint8{
	2, 3, 4, 5, 5, 6, 6, 7, 7, 7, 8, 8, 8, 8, 8, 9,
	9, 9, 9, 9, 9, 9, 10, 10, 10, 10, 10, 10, 10, 10, 10, 11,
	11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12,
	12, 12, 12, 12, 12, 12, 11, 11, 11, 11, 11, 11, 11, 11, 11, 11,
	10, 11, 10, 10, 10, 10, 10, 10, 10, 10, 10, 9, 9, 9, 9, 9,
	8, 9, 8, 8, 8, 8, 8, 7, 7, 7, 6, 6, 6, 5, 4, 3,
	12, 12, 12, 9, 9, 11, 10, 11, 11, 10, 11, 11, 11, 11, 11, 11,
	12, 11, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 12, 9,
}

var pngCodes = func() (codes [len(pngCodeLengths)]uint32) {
	var code uint32
	for length := uint8(1); length <= 12; length++ {
		for i, n := range pngCodeLengths {
			if n == length {
				codes[i] = bits.Reverse32(code) >> (32 - n)
				code++
			}
		}
		code <<= 1
	}
	return
}()

type pngDeflater struct {
	out     []byte
	pending uint32
	used    uint8
}

func (z *pngDeflater) write(v uint32, n uint8) {
	z.pending |= v << z.used
	z.used += n
	for z.used >= 8 {
		z.out = append(z.out, byte(z.pending))
		z.pending >>= 8
		z.used -= 8
	}
}

func (z *pngDeflater) symbol(s int) {
	z.write(pngCodes[s], pngCodeLengths[s])
}

// A run starts with a zero literal. Matches copy the preceding zero, with
// a single zero distance bit following the length and its extra bits.
func (z *pngDeflater) zeros(n int) {
	z.symbol(0)
	n--
	for n >= 258 {
		z.symbol(285)
		z.write(0, 1)
		n -= 258
	}
	if n <= 4 {
		z.write(0, uint8(n)*pngCodeLengths[0])
		return
	}
	n -= 3
	extra := max(0, bits.Len(uint(n))-3)
	z.symbol(257 + 4*extra + (n >> extra))
	z.write(uint32(n&((1<<extra)-1)), uint8(extra+1))
}

// Only runs touching the end of an eight-byte chunk use length codes.
// The unaligned tail of each row is always written as literals.
func (z *pngDeflater) row(row []byte) {
	run := 0
	for len(row) >= 8 {
		chunk := row[:8]
		row = row[8:]
		word := binary.LittleEndian.Uint64(chunk)
		if word == 0 {
			run += 8
			continue
		}
		if run != 0 {
			prefix := bits.TrailingZeros64(word) / 8
			z.zeros(run + prefix)
			chunk = chunk[prefix:]
		}
		run = bits.LeadingZeros64(word) / 8
		for _, b := range chunk[:len(chunk)-run] {
			z.symbol(int(b))
		}
	}
	if run != 0 {
		z.zeros(run)
	}
	for _, b := range row {
		z.symbol(int(b))
	}
}
