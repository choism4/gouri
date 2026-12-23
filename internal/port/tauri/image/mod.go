// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/image/mod.rs.
//
// Supported formats match Cargo features `image-png` and `image-ico`
// (image 0.25.10 with default-features = false): PNG and ICO only.
// JPEG, GIF, BMP, WebP, etc. are rejected.
//
// Pixel decoding differences vs Go stdlib / Rust `image 0.25.10`:
//   - Verified byte-for-byte against real `image 0.25.10` in image_test.go (17/17).
//   - Go stdlib `image/png` produces 16-bit samples (NRGBA64/Gray16); naive `>> 8`
//     truncation differs from `image 0.25.10` (e.g. 0x01ff -> 0x01 vs 0x02). We use
//     `(v + 128) / 257` (exact match to `image 0.25.10` `FromColor` on png_rgba16
//     and png_gray16).
//   - For 32bpp ICO DIBs whose alpha bytes are all 0, `image 0.25.10` preserves
//     alpha = 0 instead of recovering alpha from the AND mask (unlike Windows
//     `LoadImageW` in src/image/mod.rs:321-335). decodeICODIB applies the AND
//     mask only when bpp < 32 to match `image 0.25.10`.
//   - Windows `FromIconResource` / `FromAppIconResource` (LoadImageW / GDI) are
//     not implemented in this headless slice and are marked `missing` in the ledger.

// Package image implements Tauri's Image resource, PNG/ICO decoding, JsImage,
// and image plugin commands.
package image

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	stdimage "image"
	"image/color"
	"image/png"
	"os"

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

// FromBytes mirrors Image::from_bytes supporting PNG and ICO only (matching
// Cargo features `image-png` and `image-ico` on `image 0.25.10`).
func FromBytes(data []byte) (Image, error) {
	if bytes.HasPrefix(data, pngMagic) {
		return decodePNG(data)
	}
	if len(data) >= 6 && data[0] == 0 && data[1] == 0 && data[2] == 1 && data[3] == 0 {
		return decodeICO(data)
	}
	return Image{}, fmt.Errorf("failed to process image: The image format could not be determined")
}

// FromPath mirrors Image::from_path.
func FromPath(p string) (Image, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return Image{}, err
	}
	return FromBytes(data)
}

func decodePNG(data []byte) (Image, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return Image{}, fmt.Errorf("failed to process image: %w", err)
	}
	return imageToNRGBA8(img)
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

// decodeICO decodes an ICO container selecting the best entry per `image 0.25.10`
// (`ico::IconDir` / `codecs::ico::IcoDecoder`: largest width, then height, then bpp).
func decodeICO(data []byte) (Image, error) {
	if len(data) < 6 {
		return Image{}, errors.New("failed to process image: truncated ICO header")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count == 0 {
		return Image{}, errors.New("failed to process image: ICO contains no entries")
	}
	dirEnd := uint64(6) + uint64(count)*16
	if dirEnd > uint64(len(data)) {
		return Image{}, errors.New("failed to process image: truncated ICO directory")
	}
	bestIdx := -1
	var best icoEntry
	entries := make([]icoEntry, count)
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := uint32(data[off])
		if w == 0 {
			w = 256
		}
		h := uint32(data[off+1])
		if h == 0 {
			h = 256
		}
		e := icoEntry{
			width:      w,
			height:     h,
			colorCount: data[off+2],
			bitCount:   binary.LittleEndian.Uint16(data[off+6 : off+8]),
			bytesInRes: binary.LittleEndian.Uint32(data[off+8 : off+12]),
			offset:     binary.LittleEndian.Uint32(data[off+12 : off+16]),
		}
		entries[i] = e
		// Match image 0.25.10 IcoDecoder best_entry: maximize (width, bit_count, height).
		if bestIdx < 0 ||
			e.width > best.width ||
			(e.width == best.width && e.bitCount > best.bitCount) ||
			(e.width == best.width && e.bitCount == best.bitCount && e.height > best.height) {
			bestIdx = i
			best = e
		}
	}
	start := uint64(best.offset)
	end := start + uint64(best.bytesInRes)
	if end < start || end > uint64(len(data)) {
		return Image{}, errors.New("failed to process image: ICO entry out of bounds")
	}
	payload := data[start:end]
	if bytes.HasPrefix(payload, pngMagic) {
		return decodePNG(payload)
	}
	return decodeICODIB(payload, best)
}

func decodeICODIB(payload []byte, entry icoEntry) (Image, error) {
	if len(payload) < 40 {
		return Image{}, errors.New("failed to process image: truncated ICO DIB header")
	}
	headerSize := binary.LittleEndian.Uint32(payload[0:4])
	if headerSize < 40 || uint64(headerSize) > uint64(len(payload)) {
		return Image{}, fmt.Errorf("failed to process image: invalid ICO DIB header size %d", headerSize)
	}
	wSigned := int32(binary.LittleEndian.Uint32(payload[4:8]))
	hSigned := int32(binary.LittleEndian.Uint32(payload[8:12]))
	planes := binary.LittleEndian.Uint16(payload[12:14])
	bpp := binary.LittleEndian.Uint16(payload[14:16])
	compression := binary.LittleEndian.Uint32(payload[16:20])
	clrUsed := binary.LittleEndian.Uint32(payload[32:36])

	if planes != 1 || compression != 0 || wSigned <= 0 || hSigned == 0 {
		return Image{}, fmt.Errorf("failed to process image: unsupported ICO DIB (planes=%d compression=%d %dx%d)", planes, compression, wSigned, hSigned)
	}
	w := int(wSigned)
	// In ICO DIBs, biHeight is normally 2 * imageHeight (XOR + AND mask).
	h := int(hSigned)
	if h < 0 {
		h = -h
	}
	if h%2 == 0 && uint32(h/2) == entry.height {
		h /= 2
	}
	if uint64(w)*uint64(h)*4 > 1<<30 {
		return Image{}, fmt.Errorf("failed to process image: ICO DIB too large (%dx%d)", w, h)
	}

	pos := int(headerSize)
	var palette []color.NRGBA
	if bpp <= 8 {
		numColors := int(clrUsed)
		if numColors == 0 {
			numColors = 1 << bpp
		}
		if uint64(pos)+uint64(numColors)*4 > uint64(len(payload)) {
			return Image{}, errors.New("failed to process image: truncated ICO palette")
		}
		palette = make([]color.NRGBA, numColors)
		for i := 0; i < numColors; i++ {
			palette[i] = color.NRGBA{
				B: payload[pos+i*4],
				G: payload[pos+i*4+1],
				R: payload[pos+i*4+2],
				A: 0xff,
			}
		}
		pos += numColors * 4
	}

	xorRowStride := ((w*int(bpp) + 31) / 32) * 4
	xorSize := uint64(xorRowStride) * uint64(h)
	if uint64(pos)+xorSize > uint64(len(payload)) {
		return Image{}, errors.New("failed to process image: truncated ICO pixel data")
	}
	xorData := payload[pos : pos+int(xorSize)]
	pos += int(xorSize)

	andRowStride := ((w + 31) / 32) * 4
	andSize := uint64(andRowStride) * uint64(h)
	var andData []byte
	if uint64(pos)+andSize <= uint64(len(payload)) {
		andData = payload[pos : pos+int(andSize)]
	}

	out := make([]byte, w*h*4)
	allAlphaZero := true
	topDown := hSigned < 0
	for y := 0; y < h; y++ {
		srcY := y
		if !topDown {
			srcY = h - 1 - y
		}
		row := xorData[srcY*xorRowStride:]
		for x := 0; x < w; x++ {
			do := (y*w + x) * 4
			switch bpp {
			case 32:
				out[do] = row[x*4+2]
				out[do+1] = row[x*4+1]
				out[do+2] = row[x*4]
				out[do+3] = row[x*4+3]
				if out[do+3] != 0 {
					allAlphaZero = false
				}
			case 24:
				out[do] = row[x*3+2]
				out[do+1] = row[x*3+1]
				out[do+2] = row[x*3]
				out[do+3] = 0xff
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
			case 1:
				idx := int((row[x/8] >> uint(7-(x%8))) & 1)
				if idx < len(palette) {
					c := palette[idx]
					out[do], out[do+1], out[do+2], out[do+3] = c.R, c.G, c.B, 0xff
				}
			default:
				return Image{}, fmt.Errorf("failed to process image: unsupported ICO bit depth %d", bpp)
			}
		}
	}

	// Apply AND mask only when bpp < 32 (matching image 0.25.10 ICO decoder;
	// 32bpp DIBs preserve their literal alpha bytes even when all are 0).
	if andData != nil && bpp < 32 {
		for y := 0; y < h; y++ {
			srcY := y
			if !topDown {
				srcY = h - 1 - y
			}
			maskRow := andData[srcY*andRowStride:]
			for x := 0; x < w; x++ {
				if (maskRow[x/8]>>uint(7-(x%8)))&1 == 1 {
					out[(y*w+x)*4+3] = 0
				}
			}
		}
	}
	_ = allAlphaZero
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
		var nums []int
		if err := json.Unmarshal(trimmed, &nums); err != nil {
			return err
		}
		bs := make([]byte, len(nums))
		for i, n := range nums {
			if n < 0 || n > 255 {
				return fmt.Errorf("byte value %d out of range 0..255", n)
			}
			bs[i] = byte(n)
		}
		*j = JsImage{Kind: JsImageBytes, Bytes: bs}
		return nil
	case '{':
		var raw struct {
			RGBA   []int   `json:"rgba"`
			Width  *uint32 `json:"width"`
			Height *uint32 `json:"height"`
		}
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return err
		}
		if raw.RGBA == nil || raw.Width == nil || raw.Height == nil {
			return errors.New("JsImage object requires rgba, width, and height")
		}
		bs := make([]byte, len(raw.RGBA))
		for i, n := range raw.RGBA {
			if n < 0 || n > 255 {
				return fmt.Errorf("byte value %d out of range 0..255", n)
			}
			bs[i] = byte(n)
		}
		*j = JsImage{Kind: JsImageRGBA, RGBA: bs, Width: *raw.Width, Height: *raw.Height}
		return nil
	default:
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
	switch j.Kind {
	case JsImageResource:
		if table == nil {
			return nil, &resources.BadResourceIdError{ID: j.Resource}
		}
		return resources.Get[*Image](table, j.Resource)
	case JsImagePath:
		img, err := FromPath(j.Path)
		if err != nil {
			return nil, err
		}
		return &img, nil
	case JsImageBytes:
		img, err := FromBytes(j.Bytes)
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
