// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/image/mod.rs.
//
// With the image crate's default features disabled, image-png enables PNG
// and image-ico enables PNG, BMP and ICO. See DecoderFor.
//
// Pixel decoding notes vs Go stdlib / Rust `image 0.25.10`:
//   - 16-bit PNG samples (NRGBA64, RGBA64, Gray16) are rounded via
//     `(v + 128) / 257` (matching `image 0.25.10` `FromColor`).
//   - Bad CRCs on ancillary (non-critical, lowercase first letter) PNG chunks
//     are ignored (matching Rust's `png` crate); critical chunk CRCs stay strict.
//   - ICO decoding follows `image 0.25.10` `src/codecs/ico/decoder.rs`:
//     selects highest `(bits_per_pixel, width * height)`, supports 1/2/4/8/16/24/32bpp
//     DIBs, applies the AND mask at every depth (including 32bpp), checks entry
//     dimensions against enclosed PNG/BMP headers, requires embedded PNGs to be
//     8-bit RGBA, and validates exact XOR+mask data sizes.

// Package image implements Tauri's Image resource, PNG/ICO/BMP decoding, JsImage,
// and image plugin commands.
package image

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	stdimage "image"
	"image/color"
	"image/png"
	"io"
	"math/bits"
	"os"
	"syscall"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

var pngMagic = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}

// Image mirrors tauri::image::Image<'a> (row-major top-down straight RGBA).
// Implements resources.Resource; closing is a no-op (owned byte slice is GC'd).
type Image struct {
	rgba     []byte
	borrowed bool
	width    uint32
	height   uint32
}

// ResourceName implements resources.Resource.
func (i *Image) ResourceName() string { return "tauri::image::Image" }

// Close implements resources.Resource.
func (i *Image) Close() {}

// String mirrors fmt::Debug for Image without dumping every pixel byte.
func (i Image) String() string {
	kind := "Owned"
	if i.borrowed {
		kind = "Borrowed"
	}
	return fmt.Sprintf("Image { rgba: Cow::%s([u8; %d]), width: %d, height: %d }", kind, len(i.rgba), i.width, i.height)
}

// New mirrors Image::new (borrows rgba without cloning).
func New(rgba []byte, width, height uint32) Image {
	return Image{rgba: rgba, borrowed: true, width: width, height: height}
}

// NewOwned mirrors Image::new_owned (takes ownership of rgba).
func NewOwned(rgba []byte, width, height uint32) Image {
	return Image{rgba: rgba, borrowed: false, width: width, height: height}
}

// RGBA returns the row-major top-down straight RGBA buffer.
func (i Image) RGBA() []byte { return i.rgba }

// Width returns the image width in pixels.
func (i Image) Width() uint32 { return i.width }

// Height returns the image height in pixels.
func (i Image) Height() uint32 { return i.height }

// ToOwned clones the RGBA slice if borrowed, matching Image::to_owned.
func (i Image) ToOwned() Image {
	if !i.borrowed {
		return i
	}
	cp := make([]byte, len(i.rgba))
	copy(cp, i.rgba)
	return Image{rgba: cp, borrowed: false, width: i.width, height: i.height}
}

// CheckRGBASize mirrors check_rgba_size in src/image/mod.rs:394-409.
// Uses uint64 arithmetic to prevent overflow on large dimensions.
func CheckRGBASize(img Image) error {
	expected := uint64(img.width) * uint64(img.height) * 4
	if uint64(len(img.rgba)) != expected {
		return fmt.Errorf("invalid icon: RGBA buffer has %d bytes but a %dx%d image needs %d",
			len(img.rgba), img.width, img.height, expected)
	}
	return nil
}

// Decoder is the set of image formats compiled into the source Tauri app.
// Go callers with no source manifest retain the full decoder.
type Decoder uint8

const (
	AllFormats Decoder = iota
	PNGOnly
	NoFormats
)

// DecoderFor reflects the Cargo features of the image crate. Its ICO
// decoder also enables PNG, which can be embedded in icon files.
func DecoderFor(png, ico bool) Decoder {
	if ico {
		return AllFormats
	}
	if png {
		return PNGOnly
	}
	return NoFormats
}

func (d Decoder) DisabledError(command string) error {
	return fmt.Errorf("%s is only supported if the `image-ico` or `image-png` Cargo features are enabled", command)
}

// FromBytes mirrors Image::from_bytes with both Tauri image features.
func FromBytes(data []byte) (Image, error) { return AllFormats.FromBytes(data) }

func (d Decoder) FromBytes(data []byte) (Image, error) {
	if d == NoFormats {
		return Image{}, d.DisabledError("from_bytes")
	}
	return d.decode(data)
}

func formatIOError(err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		msg := errno.Error()
		if len(msg) > 0 && msg[0] >= 'a' && msg[0] <= 'z' {
			msg = string(msg[0]-('a'-'A')) + msg[1:]
		}
		return fmt.Errorf("%s (os error %d)", msg, int(errno))
	}
	return err
}

// FromPath mirrors Image::from_path.
func FromPath(p string) (Image, error) { return AllFormats.FromPath(p) }

func (d Decoder) FromPath(p string) (Image, error) {
	if d == NoFormats {
		return Image{}, d.DisabledError("from_path")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return Image{}, formatIOError(err)
	}
	return d.FromBytes(data)
}

func decodePNG(data []byte) (Image, error) {
	cleaned := fixAncillaryPNGCRCs(data)
	// The decoder of the standard library makes room for the image that the header promises, however little follows. The
	// limit is that of image 0.25.10, 512 MiB.
	head, err := png.DecodeConfig(bytes.NewReader(cleaned))
	if err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return Image{}, errors.New("failed to process image: unexpected end of file")
		}
		return Image{}, fmt.Errorf("failed to process image: %w", err)
	}
	perPixel := uint64(4)
	switch head.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model:
		perPixel = 8
	case color.Gray16Model:
		perPixel = 2
	case color.GrayModel:
		perPixel = 1
	}
	if _, ok := head.ColorModel.(color.Palette); ok {
		perPixel = 1
	}
	if uint64(head.Width)*uint64(head.Height) > 512<<20/perPixel {
		return Image{}, errors.New("failed to process image: Memory limit exceeded")
	}
	img, err := png.Decode(bytes.NewReader(cleaned))
	if err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return Image{}, errors.New("failed to process image: unexpected end of file")
		}
		return Image{}, fmt.Errorf("failed to process image: %w", err)
	}
	return imageToNRGBA8(img)
}

// fixAncillaryPNGCRCs recomputes mismatched CRCs on ancillary (non-critical,
// lowercase first byte) PNG chunks while leaving critical chunk CRCs untouched,
// matching the Rust `png` crate behavior accepted by `image 0.25.10`.
func fixAncillaryPNGCRCs(data []byte) []byte {
	if !bytes.HasPrefix(data, pngMagic) {
		return data
	}
	var out []byte
	pos := len(pngMagic)
	for pos+8 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		if length < 0 || uint64(pos)+8+uint64(length)+4 > uint64(len(data)) {
			break
		}
		chunkType := data[pos+4 : pos+8]
		crcOff := pos + 8 + length
		// Bit 5 of first byte == 1 (lowercase ASCII) => ancillary chunk.
		if chunkType[0]&0x20 != 0 {
			want := crc32.ChecksumIEEE(data[pos+4 : crcOff])
			got := binary.BigEndian.Uint32(data[crcOff : crcOff+4])
			if got != want {
				if out == nil {
					out = make([]byte, len(data))
					copy(out, data)
				}
				binary.BigEndian.PutUint32(out[crcOff:crcOff+4], want)
			}
		}
		pos = crcOff + 4
		if string(chunkType) == "IEND" {
			break
		}
	}
	if out != nil {
		return out
	}
	return data
}

func scale16To8(hi, lo byte) byte {
	v := uint32(hi)<<8 | uint32(lo)
	return byte((v + 128) / 257)
}

// imageToNRGBA8 converts any stdlib image.Image to straight (non-premultiplied)
// row-major top-down 8-bit RGBA bytes.
func imageToNRGBA8(img stdimage.Image) (Image, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return Image{}, fmt.Errorf("failed to process image: invalid dimensions %dx%d", w, h)
	}
	// Guard allocation against integer overflow.
	total := uint64(w) * uint64(h) * 4
	if total > 1<<30 {
		return Image{}, fmt.Errorf("failed to process image: image too large (%dx%d)", w, h)
	}
	out := make([]byte, int(total))

	switch src := img.(type) {
	case *stdimage.NRGBA:
		rowBytes := w * 4
		for y := 0; y < h; y++ {
			off := y * src.Stride
			copy(out[y*rowBytes:(y+1)*rowBytes], src.Pix[off:off+rowBytes])
		}
	case *stdimage.NRGBA64:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				so := y*src.Stride + x*8
				do := (y*w + x) * 4
				out[do] = scale16To8(src.Pix[so], src.Pix[so+1])
				out[do+1] = scale16To8(src.Pix[so+2], src.Pix[so+3])
				out[do+2] = scale16To8(src.Pix[so+4], src.Pix[so+5])
				out[do+3] = scale16To8(src.Pix[so+6], src.Pix[so+7])
			}
		}
	case *stdimage.RGBA64:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				so := y*src.Stride + x*8
				do := (y*w + x) * 4
				a := uint32(src.Pix[so+6])<<8 | uint32(src.Pix[so+7])
				if a == 0xffff {
					out[do] = scale16To8(src.Pix[so], src.Pix[so+1])
					out[do+1] = scale16To8(src.Pix[so+2], src.Pix[so+3])
					out[do+2] = scale16To8(src.Pix[so+4], src.Pix[so+5])
					out[do+3] = 0xff
				} else if a == 0 {
					out[do], out[do+1], out[do+2], out[do+3] = 0, 0, 0, 0
				} else {
					r := (uint32(src.Pix[so])<<8 | uint32(src.Pix[so+1])) * 0xffff / a
					g := (uint32(src.Pix[so+2])<<8 | uint32(src.Pix[so+3])) * 0xffff / a
					bl := (uint32(src.Pix[so+4])<<8 | uint32(src.Pix[so+5])) * 0xffff / a
					out[do] = byte((r + 128) / 257)
					out[do+1] = byte((g + 128) / 257)
					out[do+2] = byte((bl + 128) / 257)
					out[do+3] = byte((a + 128) / 257)
				}
			}
		}
	case *stdimage.Gray:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := src.Pix[y*src.Stride+x]
				do := (y*w + x) * 4
				out[do], out[do+1], out[do+2], out[do+3] = v, v, v, 0xff
			}
		}
	case *stdimage.Gray16:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				so := y*src.Stride + x*2
				v := scale16To8(src.Pix[so], src.Pix[so+1])
				do := (y*w + x) * 4
				out[do], out[do+1], out[do+2], out[do+3] = v, v, v, 0xff
			}
		}
	case *stdimage.Paletted:
		pal := make([]color.NRGBA, len(src.Palette))
		for i, c := range src.Palette {
			pal[i] = color.NRGBAModel.Convert(c).(color.NRGBA)
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				idx := src.Pix[y*src.Stride+x]
				var c color.NRGBA
				if int(idx) < len(pal) {
					c = pal[idx]
				}
				do := (y*w + x) * 4
				out[do], out[do+1], out[do+2], out[do+3] = c.R, c.G, c.B, c.A
			}
		}
	default:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
				do := (y*w + x) * 4
				out[do], out[do+1], out[do+2], out[do+3] = c.R, c.G, c.B, c.A
			}
		}
	}
	return Image{rgba: out, borrowed: false, width: uint32(w), height: uint32(h)}, nil
}

type icoEntry struct {
	width      uint32
	height     uint32
	colorCount uint8
	bitCount   uint16
	bytesInRes uint32
	offset     uint32
}

// lookup3BitTo8Bit matches image 0.25.10 src/codecs/bmp/decoder.rs.
var lookup3BitTo8Bit = [8]byte{0, 36, 73, 109, 146, 182, 219, 255}

// lookup4BitTo8Bit matches image 0.25.10 src/codecs/bmp/decoder.rs.
var lookup4BitTo8Bit = [16]byte{
	0, 17, 34, 51, 68, 85, 102, 119, 136, 153, 170, 187, 204, 221, 238, 255,
}

// lookup5BitTo8Bit matches image 0.25.10 src/codecs/bmp/decoder.rs.
var lookup5BitTo8Bit = [32]byte{
	0, 8, 16, 25, 33, 41, 49, 58, 66, 74, 82, 90, 99, 107, 115, 123,
	132, 140, 148, 156, 165, 173, 181, 189, 197, 206, 214, 222, 230, 239, 247, 255,
}

// lookup6BitTo8Bit matches image 0.25.10 src/codecs/bmp/decoder.rs.
var lookup6BitTo8Bit = [64]byte{
	0, 4, 8, 12, 16, 20, 24, 28, 32, 36, 40, 45, 49, 53, 57, 61,
	65, 69, 73, 77, 81, 85, 89, 93, 97, 101, 105, 109, 113, 117, 121, 125,
	130, 134, 138, 142, 146, 150, 154, 158, 162, 166, 170, 174, 178, 182, 186, 190,
	194, 198, 202, 206, 210, 215, 219, 223, 227, 231, 235, 239, 243, 247, 251, 255,
}

const (
	bmpCoreHeaderSize uint32 = 12
	bmpInfoHeaderSize uint32 = 40
	bmpV2HeaderSize   uint32 = 52
	bmpV3HeaderSize   uint32 = 56
	bmpV4HeaderSize   uint32 = 108
	bmpV5HeaderSize   uint32 = 124
)

// bmpBitfield mirrors image 0.25.10 src/codecs/bmp/decoder.rs Bitfield.
type bmpBitfield struct {
	shift uint32
	len   uint32
}

func bmpBitfieldFromMask(mask, maxLen uint32) (bmpBitfield, error) {
	if mask == 0 {
		return bmpBitfield{shift: 0, len: 0}, nil
	}
	shift := uint32(bits.TrailingZeros32(mask))
	length := uint32(bits.TrailingZeros32(^(mask >> shift)))
	if int(length) != bits.OnesCount32(mask) {
		return bmpBitfield{}, errors.New("failed to process image: bitfield mask is not contiguous")
	}
	if length+shift > maxLen {
		return bmpBitfield{}, errors.New("failed to process image: bitfield mask exceeds bit depth")
	}
	if length > 8 {
		shift += length - 8
		length = 8
	}
	return bmpBitfield{shift: shift, len: length}, nil
}

func (bf bmpBitfield) read(data uint32) byte {
	data >>= bf.shift
	switch bf.len {
	case 1:
		return byte((data & 0x1) * 0xff)
	case 2:
		return byte((data & 0x3) * 0x55)
	case 3:
		return lookup3BitTo8Bit[data&0x7]
	case 4:
		return lookup4BitTo8Bit[data&0xf]
	case 5:
		return lookup5BitTo8Bit[data&0x1f]
	case 6:
		return lookup6BitTo8Bit[data&0x3f]
	case 7:
		return byte(((data & 0x7f) << 1) | ((data & 0x7f) >> 6))
	case 8:
		return byte(data & 0xff)
	default:
		panic(fmt.Sprintf("invalid bmpBitfield length %d", bf.len))
	}
}

// bmpBitfields mirrors image 0.25.10 src/codecs/bmp/decoder.rs Bitfields.
type bmpBitfields struct {
	r, g, b, a bmpBitfield
}

func bmpBitfieldsFromMask(rMask, gMask, bMask, aMask, maxLen uint32) (bmpBitfields, error) {
	r, err := bmpBitfieldFromMask(rMask, maxLen)
	if err != nil {
		return bmpBitfields{}, err
	}
	g, err := bmpBitfieldFromMask(gMask, maxLen)
	if err != nil {
		return bmpBitfields{}, err
	}
	b, err := bmpBitfieldFromMask(bMask, maxLen)
	if err != nil {
		return bmpBitfields{}, err
	}
	a, err := bmpBitfieldFromMask(aMask, maxLen)
	if err != nil {
		return bmpBitfields{}, err
	}
	if r.len == 0 || g.len == 0 || b.len == 0 {
		return bmpBitfields{}, errors.New("failed to process image: missing bitfield mask")
	}
	return bmpBitfields{r: r, g: g, b: b, a: a}, nil
}

func icoMatchesDims(entry icoEntry, w, h uint32) bool {
	if w > 256 {
		w = 256
	}
	if h > 256 {
		h = 256
	}
	return entry.width == w && entry.height == h
}

// decodeICO decodes an ICO container selecting the best entry per `image 0.25.10`
// (`src/codecs/ico/decoder.rs`: highest bit depth, then largest area).
func decodeICO(data []byte) (Image, error) {
	if len(data) < 6 {
		return Image{}, errors.New("failed to process image: truncated ICO header")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count == 0 {
		return Image{}, errors.New("failed to process image: ICO directory contains no image")
	}
	dirEnd := uint64(6) + uint64(count)*16
	if dirEnd > uint64(len(data)) {
		return Image{}, errors.New("failed to process image: truncated ICO directory")
	}
	entries := make([]icoEntry, count)
	for i := 0; i < count; i++ {
		off := 6 + i*16
		planes := binary.LittleEndian.Uint16(data[off+4 : off+6])
		if planes > 256 {
			return Image{}, errors.New("failed to process image: ICO image entry has too many color planes or too large hotspot value")
		}
		bpp := binary.LittleEndian.Uint16(data[off+6 : off+8])
		if bpp > 256 {
			return Image{}, errors.New("failed to process image: ICO image entry has too many bits per pixel or too large hotspot value")
		}
		w := uint32(data[off])
		if w == 0 {
			w = 256
		}
		h := uint32(data[off+1])
		if h == 0 {
			h = 256
		}
		entries[i] = icoEntry{
			width:      w,
			height:     h,
			colorCount: data[off+2],
			bitCount:   bpp,
			bytesInRes: binary.LittleEndian.Uint32(data[off+8 : off+12]),
			offset:     binary.LittleEndian.Uint32(data[off+12 : off+16]),
		}
	}
	// Match image 0.25.10 best_entry: start from the last entry and maximize
	// (bits_per_pixel, real_width * real_height).
	best := entries[len(entries)-1]
	bestArea := best.width * best.height
	for _, e := range entries[:len(entries)-1] {
		area := e.width * e.height
		if e.bitCount > best.bitCount || (e.bitCount == best.bitCount && area > bestArea) {
			best = e
			bestArea = area
		}
	}
	start := uint64(best.offset)
	end := start + uint64(best.bytesInRes)
	if end < start || end > uint64(len(data)) {
		return Image{}, errors.New("failed to process image: ICO entry out of bounds")
	}
	payload := data[start:end]
	if bytes.HasPrefix(payload, pngMagic) {
		return decodeICOPNG(payload, best)
	}
	return decodeICODIB(payload, best)
}

func decodeICOPNG(payload []byte, entry icoEntry) (Image, error) {
	if len(payload) < len(pngMagic) {
		return Image{}, errors.New("failed to process image: Entry specified a length that is shorter than PNG header!")
	}
	// Parse IHDR to verify exact 8-bit RGBA and matching dimensions.
	if len(payload) < len(pngMagic)+8+13+4 {
		return Image{}, errors.New("failed to process image: truncated PNG IHDR inside ICO")
	}
	ihdrType := string(payload[len(pngMagic)+4 : len(pngMagic)+8])
	ihdrLen := binary.BigEndian.Uint32(payload[len(pngMagic) : len(pngMagic)+4])
	if ihdrType != "IHDR" || ihdrLen != 13 {
		return Image{}, errors.New("failed to process image: invalid PNG IHDR inside ICO")
	}
	ihdr := payload[len(pngMagic)+8 : len(pngMagic)+8+13]
	w := binary.BigEndian.Uint32(ihdr[0:4])
	h := binary.BigEndian.Uint32(ihdr[4:8])
	bitDepth := ihdr[8]
	colorType := ihdr[9]
	if !icoMatchesDims(entry, w, h) {
		return Image{}, fmt.Errorf("failed to process image: Entry(%d, %d) and PNG(%d, %d) dimensions do not match!",
			entry.width, entry.height, w, h)
	}
	if colorType != 6 || bitDepth != 8 {
		return Image{}, errors.New("failed to process image: The PNG is not in RGBA format!")
	}
	return decodePNG(payload)
}

// dib is a bitmap without a file header, as in an ICO file and on the clipboard of Windows.
type dib struct {
	size          uint32 // of the header
	width, height int    // height is positive
	topDown       bool
	bpp           uint16
	bitfields     bool
	rle           bool
	fields        bmpBitfields
	palette       []color.NRGBA
	data          int // where the pixels start
}

func readDIB(payload []byte) (dib, error) {
	if len(payload) < 4 {
		return dib{}, errors.New("failed to process image: truncated ICO DIB header")
	}
	headerSize := binary.LittleEndian.Uint32(payload[0:4])
	switch headerSize {
	case bmpCoreHeaderSize, bmpInfoHeaderSize, bmpV2HeaderSize, bmpV3HeaderSize, bmpV4HeaderSize, bmpV5HeaderSize:
	default:
		return dib{}, fmt.Errorf("failed to process image: invalid ICO DIB header size %d", headerSize)
	}
	if uint64(headerSize) > uint64(len(payload)) {
		return dib{}, fmt.Errorf("failed to process image: truncated ICO DIB header (size=%d)", headerSize)
	}

	const (
		biRGB       = 0
		biRLE8      = 1
		biRLE4      = 2
		biBitfields = 3
	)
	var wSigned, hSigned int32
	var planes, bpp uint16
	var compression, clrUsed uint32
	if headerSize == bmpCoreHeaderSize {
		wSigned = int32(binary.LittleEndian.Uint16(payload[4:6]))
		hSigned = int32(binary.LittleEndian.Uint16(payload[6:8]))
		planes = binary.LittleEndian.Uint16(payload[8:10])
		bpp = binary.LittleEndian.Uint16(payload[10:12])
		if planes != 1 || (bpp != 1 && bpp != 4 && bpp != 8 && bpp != 24) || wSigned <= 0 || hSigned == 0 {
			return dib{}, fmt.Errorf("failed to process image: unsupported ICO core DIB (planes=%d bpp=%d %dx%d)", planes, bpp, wSigned, hSigned)
		}
	} else {
		wSigned = int32(binary.LittleEndian.Uint32(payload[4:8]))
		hSigned = int32(binary.LittleEndian.Uint32(payload[8:12]))
		planes = binary.LittleEndian.Uint16(payload[12:14])
		bpp = binary.LittleEndian.Uint16(payload[14:16])
		compression = binary.LittleEndian.Uint32(payload[16:20])
		clrUsed = binary.LittleEndian.Uint32(payload[32:36])
		compressed := compression == biRLE4 && bpp == 4 || compression == biRLE8 && bpp == 8
		if compressed && hSigned < 0 {
			return dib{}, fmt.Errorf("failed to process image: Format error decoding Bmp: Invalid image type %d for top-down image.", compression)
		}
		bitfields := compression == biBitfields && (bpp == 16 || bpp == 32)
		if planes != 1 || (!compressed && compression != biRGB && !bitfields) || wSigned <= 0 || hSigned == 0 {
			return dib{}, fmt.Errorf("failed to process image: unsupported ICO DIB (planes=%d compression=%d bpp=%d %dx%d)", planes, compression, bpp, wSigned, hSigned)
		}
	}
	switch bpp {
	case 1, 2, 4, 8, 16, 24, 32:
	default:
		return dib{}, fmt.Errorf("failed to process image: unsupported ICO bit depth %d", bpp)
	}
	h := int64(hSigned)
	if h < 0 {
		h = -h
	}
	pos := int(headerSize)
	var bf bmpBitfields
	if compression == biBitfields {
		if len(payload) < 52 {
			return dib{}, errors.New("failed to process image: truncated ICO BI_BITFIELDS masks")
		}
		rMask := binary.LittleEndian.Uint32(payload[40:44])
		gMask := binary.LittleEndian.Uint32(payload[44:48])
		bMask := binary.LittleEndian.Uint32(payload[48:52])
		var aMask uint32
		if headerSize == bmpV3HeaderSize || headerSize == bmpV4HeaderSize || headerSize == bmpV5HeaderSize {
			aMask = binary.LittleEndian.Uint32(payload[52:56])
		}
		var err error
		bf, err = bmpBitfieldsFromMask(rMask, gMask, bMask, aMask, uint32(bpp))
		if err != nil {
			return dib{}, err
		}
		// Match image 0.25.10 src/codecs/bmp/decoder.rs:836-846:
		// Info (40), V4 (108), and V5 (124) skip 12 bytes after the header.
		if headerSize == bmpInfoHeaderSize || headerSize == bmpV4HeaderSize || headerSize == bmpV5HeaderSize {
			pos += 12
		}
	}
	var palette []color.NRGBA
	if bpp <= 8 {
		maxPalette := uint32(1) << bpp
		paletteSize := maxPalette
		if clrUsed != 0 {
			if clrUsed > maxPalette {
				return dib{}, fmt.Errorf("failed to process image: palette size %d exceeds max %d for %dbpp", clrUsed, maxPalette, bpp)
			}
			paletteSize = clrUsed
		}
		bytesPerColor := 4
		if headerSize == bmpCoreHeaderSize {
			bytesPerColor = 3
		}
		const maxPaletteEntries = 256
		readCount := int(paletteSize)
		if readCount > maxPaletteEntries {
			readCount = maxPaletteEntries
		}
		if uint64(pos)+uint64(readCount)*uint64(bytesPerColor) > uint64(len(payload)) {
			return dib{}, errors.New("failed to process image: truncated ICO palette")
		}
		palette = make([]color.NRGBA, maxPaletteEntries)
		for i := range palette {
			palette[i].A = 0xff
		}
		for i := 0; i < readCount; i++ {
			off := pos + i*bytesPerColor
			palette[i] = color.NRGBA{
				B: payload[off],
				G: payload[off+1],
				R: payload[off+2],
				A: 0xff,
			}
		}
		pos += int(paletteSize) * bytesPerColor
		if pos > len(payload) {
			return dib{}, errors.New("failed to process image: truncated ICO palette")
		}
	}

	return dib{
		size: headerSize, width: int(wSigned), height: int(h), topDown: hSigned < 0, bpp: bpp,
		bitfields: compression == biBitfields, rle: compression == biRLE4 || compression == biRLE8,
		fields: bf, palette: palette, data: pos,
	}, nil
}

func (d *dib) stride() int { return (d.width*int(d.bpp) + 31) / 32 * 4 }

// readPixels returns the number of encoded bytes consumed up to the AND mask.
func (d *dib) readPixels(src []byte, offset int, icon bool, short error) ([]byte, int, error) {
	if offset < 0 || offset > len(src) {
		return nil, 0, short
	}
	src = src[offset:]
	if d.rle {
		return d.rleRGBA(src, icon)
	}
	size := uint64(d.stride()) * uint64(d.height)
	if size > uint64(len(src)) {
		return nil, 0, short
	}
	out, err := d.rgba(src[:size], icon)
	return out, int(size), err
}

// rgba converts the rows of the bitmap. alpha says that the fourth byte of a pixel is its alpha when no mask says so.
func (d *dib) rgba(rows []byte, alpha bool) ([]byte, error) {
	w, h, bpp, bf, palette := d.width, d.height, d.bpp, d.fields, d.palette
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		srcY := y
		if !d.topDown {
			srcY = h - 1 - y
		}
		row := rows[srcY*d.stride():]
		for x := 0; x < w; x++ {
			do := (y*w + x) * 4
			switch bpp {
			case 32:
				if d.bitfields {
					px := binary.LittleEndian.Uint32(row[x*4 : x*4+4])
					out[do] = bf.r.read(px)
					out[do+1] = bf.g.read(px)
					out[do+2] = bf.b.read(px)
					if bf.a.len != 0 {
						out[do+3] = bf.a.read(px)
					} else {
						out[do+3] = 0xff
					}
				} else {
					out[do] = row[x*4+2]
					out[do+1] = row[x*4+1]
					out[do+2] = row[x*4]
					out[do+3] = 0xff
					if alpha {
						out[do+3] = row[x*4+3]
					}
				}
			case 24:
				out[do] = row[x*3+2]
				out[do+1] = row[x*3+1]
				out[do+2] = row[x*3]
				out[do+3] = 0xff
			case 16:
				px := uint32(binary.LittleEndian.Uint16(row[x*2 : x*2+2]))
				if d.bitfields {
					out[do] = bf.r.read(px)
					out[do+1] = bf.g.read(px)
					out[do+2] = bf.b.read(px)
					if bf.a.len != 0 {
						out[do+3] = bf.a.read(px)
					} else {
						out[do+3] = 0xff
					}
				} else {
					out[do] = lookup5BitTo8Bit[(px>>10)&0x1f]
					out[do+1] = lookup5BitTo8Bit[(px>>5)&0x1f]
					out[do+2] = lookup5BitTo8Bit[px&0x1f]
					out[do+3] = 0xff
				}
			case 8:
				idx := int(row[x])
				if idx < len(palette) {
					c := palette[idx]
					out[do], out[do+1], out[do+2], out[do+3] = c.R, c.G, c.B, 0xff
				}
			case 4:
				b := row[x/2]
				var idx int
				if x%2 == 0 {
					idx = int(b >> 4)
				} else {
					idx = int(b & 0x0f)
				}
				if idx < len(palette) {
					c := palette[idx]
					out[do], out[do+1], out[do+2], out[do+3] = c.R, c.G, c.B, 0xff
				}
			case 2:
				b := row[x/4]
				shift := uint(6 - 2*(x%4))
				idx := int((b >> shift) & 0x03)
				if idx < len(palette) {
					c := palette[idx]
					out[do], out[do+1], out[do+2], out[do+3] = c.R, c.G, c.B, 0xff
				}
			case 1:
				idx := int((row[x/8] >> uint(7-(x%8))) & 1)
				if idx < len(palette) {
					c := palette[idx]
					out[do], out[do+1], out[do+2], out[do+3] = c.R, c.G, c.B, 0xff
				}
			default:
				return nil, fmt.Errorf("failed to process image: unsupported ICO bit depth %d", bpp)
			}
		}
	}
	return out, nil
}

// FromDIB reads what the clipboard of Windows has as CF_DIB and CF_DIBV5, as BmpDecoder::new_without_file_header of
// image 0.25.10 does.
func FromDIB(data []byte) (Image, error) {
	d, err := readDIB(data)
	if err != nil {
		return Image{}, err
	}
	size := uint64(d.stride()) * uint64(d.height)
	if uint64(d.width)*uint64(d.height)*4 > 1<<30 || d.width > 0xffff || d.height > 0xffff {
		return Image{}, fmt.Errorf("failed to process image: DIB too large (%dx%d)", d.width, d.height)
	}
	// The decoder skips the three masks after a header of version 4 or 5, but these headers have the masks inside, and
	// not every program repeats them. Without this, the image of such a program could not be read.
	if d.bitfields && (d.size == bmpV4HeaderSize || d.size == bmpV5HeaderSize) && uint64(len(data)) < uint64(d.data)+size {
		d.data -= 12
	}
	out, _, err := d.readPixels(data, d.data, false, errors.New("failed to process image: truncated DIB pixel data"))
	if err != nil {
		return Image{}, err
	}
	return NewOwned(out, uint32(d.width), uint32(d.height)), nil
}

func decodeICODIB(payload []byte, entry icoEntry) (Image, error) {
	d, err := readDIB(payload)
	if err != nil {
		return Image{}, err
	}
	w := d.width
	// Match image 0.25.10 src/codecs/bmp/decoder.rs:637-653,865-873:
	// unconditionally halve abs(biHeight) for ICO-embedded BMPs so mismatched
	// entries fail dimension validation.
	d.height /= 2
	h := d.height
	if h <= 0 || !icoMatchesDims(entry, uint32(w), uint32(h)) {
		return Image{}, fmt.Errorf("failed to process image: Entry(%d, %d) and BMP(%d, %d) dimensions do not match!",
			entry.width, entry.height, w, h)
	}
	if uint64(w)*uint64(h)*4 > 1<<30 {
		return Image{}, fmt.Errorf("failed to process image: ICO DIB too large (%dx%d)", w, h)
	}

	out, used, err := d.readPixels(payload, d.data, true, errors.New("failed to process image: truncated ICO pixel data"))
	if err != nil {
		return Image{}, err
	}
	pos := d.data + used

	andRowStride := ((w + 31) / 32) * 4
	andSize := uint64(andRowStride) * uint64(h)
	remaining := uint64(len(payload)) - uint64(pos)
	var andData []byte
	if remaining >= andSize {
		andData = payload[pos : pos+int(andSize)]
	} else if remaining != 0 {
		return Image{}, errors.New("failed to process image: Format error decoding Ico: ICO image data size did not match expected size")
	}

	// Apply AND mask at every depth including 32bpp, ALWAYS indexing the mask
	// bottom-up regardless of biHeight sign (matching image 0.25.10
	// src/codecs/ico/decoder.rs:348-361).
	if andData != nil {
		for y := 0; y < h; y++ {
			dstY := h - 1 - y
			maskRow := andData[y*andRowStride:]
			for x := 0; x < w; x++ {
				if (maskRow[x/8]>>uint(7-(x%8)))&1 == 1 {
					out[(dstY*w+x)*4+3] = 0
				}
			}
		}
	}
	return Image{rgba: out, borrowed: false, width: uint32(w), height: uint32(h)}, nil
}

// JsImageKind identifies the decoded variant of JsImage.
type JsImageKind int

const (
	JsImagePath JsImageKind = iota
	JsImageBytes
	JsImageResource
	JsImageRGBA
)

// JsImage mirrors tauri::image::JsImage (`#[serde(untagged)]`).
// Variant order matches upstream exactly: Path, Bytes, Resource, Rgba.
type JsImage struct {
	Kind     JsImageKind
	Path     string
	Bytes    []byte
	Resource resources.ResourceId
	RGBA     []byte
	Width    uint32
	Height   uint32
}

// UnmarshalJSON mirrors serde untagged deserialization for JsImage.
func (j *JsImage) UnmarshalJSON(data []byte) error {
	if _, err := serdejson.Parse(data); err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return errors.New("empty JsImage JSON")
	}
	switch trimmed[0] {
	case '"':
		var p string
		if err := json.Unmarshal(trimmed, &p); err != nil {
			return err
		}
		*j = JsImage{Kind: JsImagePath, Path: p}
		return nil
	case '[':
		var nums []*int
		if err := json.Unmarshal(trimmed, &nums); err != nil {
			return err
		}
		bs := make([]byte, len(nums))
		for i, n := range nums {
			if n == nil {
				return fmt.Errorf("byte element %d must be an integer, not null", i)
			}
			if *n < 0 || *n > 255 {
				return fmt.Errorf("byte value %d out of range 0..255", *n)
			}
			bs[i] = byte(*n)
		}
		*j = JsImage{Kind: JsImageBytes, Bytes: bs}
		return nil
	case '{':
		// Reject case-insensitive field matches (e.g. "Width") by checking exact keys.
		var m map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &m); err != nil {
			return err
		}
		rawRGBA, hasRGBA := m["rgba"]
		rawW, hasW := m["width"]
		rawH, hasH := m["height"]
		if !hasRGBA || !hasW || !hasH {
			return errors.New("JsImage object requires exact lowercase keys rgba, width, and height")
		}
		var nums []*int
		if err := json.Unmarshal(rawRGBA, &nums); err != nil || nums == nil {
			return errors.New("JsImage rgba must be a non-null array of bytes")
		}
		bs := make([]byte, len(nums))
		for i, n := range nums {
			if n == nil {
				return fmt.Errorf("byte element %d must be an integer, not null", i)
			}
			if *n < 0 || *n > 255 {
				return fmt.Errorf("byte value %d out of range 0..255", *n)
			}
			bs[i] = byte(*n)
		}
		var width, height *uint32
		if err := json.Unmarshal(rawW, &width); err != nil || width == nil {
			return errors.New("JsImage width must be a non-null u32")
		}
		if err := json.Unmarshal(rawH, &height); err != nil || height == nil {
			return errors.New("JsImage height must be a non-null u32")
		}
		*j = JsImage{Kind: JsImageRGBA, RGBA: bs, Width: *width, Height: *height}
		return nil
	default:
		if trimmed[0] < '0' || trimmed[0] > '9' {
			return fmt.Errorf("invalid JsImage JSON: %s", string(trimmed))
		}
		var rid resources.ResourceId
		if err := json.Unmarshal(trimmed, &rid); err != nil {
			return err
		}
		*j = JsImage{Kind: JsImageResource, Resource: rid}
		return nil
	}
}

// IntoImg mirrors JsImage::into_img using the given ResourceTable.
func (j JsImage) IntoImg(table *resources.ResourceTable) (*Image, error) {
	return AllFormats.IntoImg(j, table)
}

func (d Decoder) IntoImg(j JsImage, table *resources.ResourceTable) (*Image, error) {
	switch j.Kind {
	case JsImageResource:
		if table == nil {
			return nil, &resources.BadResourceIdError{ID: j.Resource}
		}
		return resources.Get[*Image](table, j.Resource)
	case JsImagePath:
		if d == NoFormats {
			return nil, errors.New("expected RGBA image data, found a file path")
		}
		img, err := d.FromPath(j.Path)
		if err != nil {
			return nil, err
		}
		return &img, nil
	case JsImageBytes:
		if d == NoFormats {
			return nil, errors.New("expected RGBA image data, found raw bytes")
		}
		img, err := d.FromBytes(j.Bytes)
		if err != nil {
			return nil, err
		}
		return &img, nil
	case JsImageRGBA:
		img := NewOwned(j.RGBA, j.Width, j.Height)
		return &img, nil
	default:
		return nil, errors.New("invalid JsImage kind")
	}
}
