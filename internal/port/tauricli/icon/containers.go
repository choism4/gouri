// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Pure-Go PNG, ICO, and ICNS encoders matching tauri-cli 2.12.6 src/icon.rs.

package icon

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
)

// writePNG encodes img using PNG best compression (matching write_png).
func writePNG(w io.Writer, img *image.NRGBA) error {
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	return enc.Encode(w, img)
}

func encodePNGBytes(img *image.NRGBA) ([]byte, error) {
	var buf bytes.Buffer
	if err := writePNG(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodeICO writes a Windows .ico containing frames for [16, 24, 32, 48, 64, 256].
// Per src/icon.rs::ico and the ICO specification, 256x256 is PNG-compressed and
// smaller layers are stored as 32-bit BGRA BMP DIBs with a 1-bpp AND mask.
func encodeICO(w io.Writer, frames []*image.NRGBA) error {
	type icoPayload struct {
		size int
		data []byte
	}
	payloads := make([]icoPayload, len(frames))
	for i, img := range frames {
		size := img.Bounds().Dx()
		if size >= 256 {
			data, err := encodePNGBytes(img)
			if err != nil {
				return err
			}
			payloads[i] = icoPayload{size: size, data: data}
		} else {
			payloads[i] = icoPayload{size: size, data: encodeICOBMP(img)}
		}
	}

	var buf bytes.Buffer
	// ICONDIR header (6 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // type: icon
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(payloads)))

	offset := uint32(6 + 16*len(payloads))
	for _, p := range payloads {
		dim := byte(p.size)
		if p.size >= 256 {
			dim = 0
		}
		buf.WriteByte(dim)                                               // bWidth
		buf.WriteByte(dim)                                               // bHeight
		buf.WriteByte(0)                                                 // bColorCount
		buf.WriteByte(0)                                                 // bReserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))           // wPlanes
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))          // wBitCount
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(p.data))) // dwBytesInRes
		_ = binary.Write(&buf, binary.LittleEndian, offset)              // dwImageOffset
		offset += uint32(len(p.data))
	}
	for _, p := range payloads {
		buf.Write(p.data)
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func encodeICOBMP(img *image.NRGBA) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	andRowBytes := ((w + 31) / 32) * 4
	xorSize := w * h * 4
	andSize := andRowBytes * h
	var buf bytes.Buffer
	buf.Grow(40 + xorSize + andSize)
	// BITMAPINFOHEADER (40 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // BI_RGB
	_ = binary.Write(&buf, binary.LittleEndian, uint32(xorSize+andSize))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))

	// Bottom-up BGRA pixels.
	for y := h - 1; y >= 0; y-- {
		row := y * img.Stride
		for x := 0; x < w; x++ {
			o := row + x*4
			buf.WriteByte(img.Pix[o+2]) // B
			buf.WriteByte(img.Pix[o+1]) // G
			buf.WriteByte(img.Pix[o+0]) // R
			buf.WriteByte(img.Pix[o+3]) // A
		}
	}
	// Bottom-up 1-bpp AND mask (1 = transparent pixel).
	andRow := make([]byte, andRowBytes)
	for y := h - 1; y >= 0; y-- {
		clear(andRow)
		row := y * img.Stride
		for x := 0; x < w; x++ {
			if img.Pix[row+x*4+3] == 0 {
				andRow[x/8] |= 0x80 >> (uint(x) % 8)
			}
		}
		buf.Write(andRow)
	}
	return buf.Bytes()
}

type icnsChunk struct {
	ostype string
	data   []byte
}

// packBitsChannel compresses a single 8-bit color channel using the Apple ICNS
// PackBits-like RLE scheme used by is32 and il32 chunks.
func packBitsChannel(ch []byte) []byte {
	var out []byte
	n := len(ch)
	i := 0
	for i < n {
		// Check for run of >= 3 identical bytes.
		run := 1
		for i+run < n && run < 130 && ch[i+run] == ch[i] {
			run++
		}
		if run >= 3 {
			out = append(out, byte(run+125), ch[i])
			i += run
			continue
		}
		// Literal run up to 128 bytes.
		start := i
		for i < n && i-start < 128 {
			if i+2 < n && ch[i] == ch[i+1] && ch[i] == ch[i+2] {
				break
			}
			i++
		}
		out = append(out, byte(i-start-1))
		out = append(out, ch[start:i]...)
	}
	return out
}

func encodeICNSRGBWithMask(img *image.NRGBA) (rgb []byte, mask []byte) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	n := w * h
	r := make([]byte, n)
	g := make([]byte, n)
	b := make([]byte, n)
	mask = make([]byte, n)
	idx := 0
	for y := 0; y < h; y++ {
		row := y * img.Stride
		for x := 0; x < w; x++ {
			o := row + x*4
			r[idx] = img.Pix[o+0]
			g[idx] = img.Pix[o+1]
			b[idx] = img.Pix[o+2]
			mask[idx] = img.Pix[o+3]
			idx++
		}
	}
	rgb = append(rgb, packBitsChannel(r)...)
	rgb = append(rgb, packBitsChannel(g)...)
	rgb = append(rgb, packBitsChannel(b)...)
	return rgb, mask
}

// encodeICNS writes a macOS .icns container containing all chunks.
func encodeICNS(w io.Writer, chunks []icnsChunk) error {
	total := uint32(8)
	for _, c := range chunks {
		if len(c.ostype) != 4 {
			return fmt.Errorf("invalid icns ostype %q", c.ostype)
		}
		total += uint32(8 + len(c.data))
	}
	var hdr [8]byte
	copy(hdr[0:4], "icns")
	binary.BigEndian.PutUint32(hdr[4:8], total)
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	for _, c := range chunks {
		copy(hdr[0:4], c.ostype)
		binary.BigEndian.PutUint32(hdr[4:8], uint32(8+len(c.data)))
		if _, err := w.Write(hdr[:]); err != nil {
			return err
		}
		if _, err := w.Write(c.data); err != nil {
			return err
		}
	}
	return nil
}
