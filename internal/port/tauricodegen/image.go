// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-codegen 2.7.6, src/image.rs.
//
// Departures per port/ARCHITECTURE.md (Panics rule):
//   - Open/decode/non-RGBA/empty-ICO failures return *EmbeddedAssetsError
//     instead of panicking.
// Parts with no meaning without Rust:
//   - proc_macro2::TokenStream / quote! / ToTokens impl: replaced by EmitGo()
//     referencing relative forward-slash //go:embed paths.
// Note on 16-bit PNGs:
//   - png 0.18 returns raw native RGBA bytes (4*w*h for 8-bit, 8*w*h big-endian
//     for 16-bit) without downscaling. Go's image/png downscales 16-bit to 8-bit,
//     so 16-bit PNGs are decoded directly from the IDAT zlib stream here.
// Note on ICO decoder separation:
//   - Upstream uses two different ICO crates: tauri 2.12.7 decodes icons with
//     image 0.25.10 (internal/port/tauri/image), whereas tauri-codegen 2.7.6
//     uses ico 0.6.0 (picking by (width*height, bits_per_pixel) with last win
//     on exact ties via Iterator::max_by_key). Both decoders stay separate.

package tauricodegen

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"strconv"
)

// IconFormat identifies how a CachedIcon is consumed.
type IconFormat uint8

const (
	// IconFormatRaw embeds the unmodified icon file bytes.
	IconFormatRaw IconFormat = iota
	// IconFormatImage embeds decoded raw RGBA bytes with dimensions.
	IconFormatImage
)

// CachedIcon mirrors tauri_codegen::image::CachedIcon.
type CachedIcon struct {
	Cache  Cached
	Format IconFormat
	Width  uint32
	Height uint32
	// RGBA/raw bytes written to cache (useful for direct comparison in tests).
	Data []byte
}

// NewCachedIcon validates the icon extension (.png or .ico, case-sensitive)
// and caches decoded RGBA bytes, matching CachedIcon::new.
func NewCachedIcon(outDir, iconPath string) (CachedIcon, error) {
	return newCachedIconWithRoot(outDir, "", iconPath)
}

func newCachedIconWithRoot(outDir, writeRoot, iconPath string) (CachedIcon, error) {
	ext, ok := rustExtension(iconPath)
	if !ok {
		return CachedIcon{}, &EmbeddedAssetsError{
			Kind:      ErrInvalidImageExtension,
			Extension: "",
			Path:      iconPath,
		}
	}
	switch ext {
	case "png":
		return newPNGCachedIconWithRoot(outDir, writeRoot, iconPath)
	case "ico":
		return newICOCachedIconWithRoot(outDir, writeRoot, iconPath)
	default:
		return CachedIcon{}, &EmbeddedAssetsError{
			Kind:      ErrInvalidImageExtension,
			Extension: ext,
			Path:      iconPath,
		}
	}
}

// NewRawCachedIcon caches the icon file without manipulation, matching CachedIcon::new_raw.
func NewRawCachedIcon(outDir, iconPath string) (CachedIcon, error) {
	return newRawCachedIconWithRoot(outDir, "", iconPath)
}

func newRawCachedIconWithRoot(outDir, writeRoot, iconPath string) (CachedIcon, error) {
	buf, err := openIcon(iconPath)
	if err != nil {
		return CachedIcon{}, err
	}
	cache, err := newCachedWithRoot(outDir, writeRoot, buf)
	if err != nil {
		return CachedIcon{}, err
	}
	return CachedIcon{
		Cache:  cache,
		Format: IconFormatRaw,
		Data:   buf,
	}, nil
}

// NewICOCachedIcon parses an ICO file, picks the largest (and deepest for ties)
// entry, decodes it to RGBA bytes, and caches them, matching CachedIcon::new_ico.
func NewICOCachedIcon(outDir, iconPath string) (CachedIcon, error) {
	return newICOCachedIconWithRoot(outDir, "", iconPath)
}

func newICOCachedIconWithRoot(outDir, writeRoot, iconPath string) (CachedIcon, error) {
	buf, err := openIcon(iconPath)
	if err != nil {
		return CachedIcon{}, err
	}
	entries, err := parseICOEntries(buf)
	if err != nil {
		return CachedIcon{}, &EmbeddedAssetsError{
			Kind:    ErrIconDecode,
			Path:    iconPath,
			Message: fmt.Sprintf("failed to parse icon %s", iconPath),
			Err:     err,
		}
	}
	entry, ok := largestICOEntry(entries)
	if !ok {
		return CachedIcon{}, &EmbeddedAssetsError{
			Kind:    ErrIconDecode,
			Path:    iconPath,
			Message: fmt.Sprintf("icon %s has no entries", iconPath),
		}
	}
	rgba, w, h, err := decodeICOEntry(entry)
	if err != nil {
		return CachedIcon{}, &EmbeddedAssetsError{
			Kind:    ErrIconDecode,
			Path:    iconPath,
			Message: fmt.Sprintf("failed to decode icon %s", iconPath),
			Err:     err,
		}
	}
	cache, err := newCachedWithRoot(outDir, writeRoot, rgba)
	if err != nil {
		return CachedIcon{}, err
	}
	return CachedIcon{
		Cache:  cache,
		Format: IconFormatImage,
		Width:  w,
		Height: h,
		Data:   rgba,
	}, nil
}

// NewPNGCachedIcon decodes a PNG icon as native RGBA bytes, rejecting any
// non-RGBA PNG, matching CachedIcon::new_png.
func NewPNGCachedIcon(outDir, iconPath string) (CachedIcon, error) {
	return newPNGCachedIconWithRoot(outDir, "", iconPath)
}

func newPNGCachedIconWithRoot(outDir, writeRoot, iconPath string) (CachedIcon, error) {
	buf, err := openIcon(iconPath)
	if err != nil {
		return CachedIcon{}, err
	}
	rgba, w, h, err := decodeNativeRGBAPNG(buf, iconPath)
	if err != nil {
		return CachedIcon{}, err
	}
	cache, err := newCachedWithRoot(outDir, writeRoot, rgba)
	if err != nil {
		return CachedIcon{}, err
	}
	return CachedIcon{
		Cache:  cache,
		Format: IconFormatImage,
		Width:  w,
		Height: h,
		Data:   rgba,
	}, nil
}

func openIcon(path string) ([]byte, error) {
	buf, err := os.ReadFile(path)
	if err != nil {
		return nil, &EmbeddedAssetsError{
			Kind:    ErrAssetRead,
			Path:    path,
			Message: fmt.Sprintf("failed to open icon %s", path),
			Err:     err,
		}
	}
	return buf, nil
}

// EmitGo returns a Go expression string referencing the embedded icon file.
func (i CachedIcon) EmitGo(fsVar string) string {
	readExpr := fmt.Sprintf("mustReadEmbed(%s, %s)", fsVar, strconv.Quote(i.Cache.RelPath))
	if i.Format == IconFormatRaw {
		return readExpr
	}
	return fmt.Sprintf("tauricodegen.EmbeddedIcon{RGBA: %s, Width: %d, Height: %d}", readExpr, i.Width, i.Height)
}

// EmbeddedIcon is the Go representation of an embedded RGBA icon.
type EmbeddedIcon struct {
	RGBA   []byte
	Width  uint32
	Height uint32
}

type icoEntry struct {
	width        uint32
	height       uint32
	bitsPerPixel uint16
	data         []byte
}

func parseICOEntries(buf []byte) ([]icoEntry, error) {
	if len(buf) < 6 {
		return nil, errors.New("ICO header truncated")
	}
	reserved := binary.LittleEndian.Uint16(buf[0:2])
	resType := binary.LittleEndian.Uint16(buf[2:4])
	count := binary.LittleEndian.Uint16(buf[4:6])
	if reserved != 0 || resType != 1 {
		return nil, fmt.Errorf("invalid ICO header: reserved=%d type=%d", reserved, resType)
	}
	if len(buf) < 6+int(count)*16 {
		return nil, errors.New("ICO directory truncated")
	}
	entries := make([]icoEntry, 0, count)
	for i := 0; i < int(count); i++ {
		off := 6 + i*16
		w := uint32(buf[off])
		if w == 0 {
			w = 256
		}
		h := uint32(buf[off+1])
		if h == 0 {
			h = 256
		}
		bpp := binary.LittleEndian.Uint16(buf[off+6 : off+8])
		size := binary.LittleEndian.Uint32(buf[off+8 : off+12])
		imgOff := binary.LittleEndian.Uint32(buf[off+12 : off+16])
		if uint64(imgOff)+uint64(size) > uint64(len(buf)) {
			return nil, fmt.Errorf("ICO entry %d out of bounds", i)
		}
		entryData := buf[imgOff : imgOff+size]
		if bytes.HasPrefix(entryData, pngSignature) && len(entryData) >= 24 && string(entryData[12:16]) == "IHDR" {
			pw := binary.BigEndian.Uint32(entryData[16:20])
			ph := binary.BigEndian.Uint32(entryData[20:24])
			if pw > 0 && ph > 0 {
				w, h = pw, ph
			}
		}
		entries = append(entries, icoEntry{
			width:        w,
			height:       h,
			bitsPerPixel: bpp,
			data:         entryData,
		})
	}
	return entries, nil
}

// largestICOEntry picks the largest entry by (width*height, bitsPerPixel),
// taking the LAST entry on exact ties to match Rust's Iterator::max_by_key
// in tauri-codegen 2.7.6 src/image.rs::largest_ico_entry.
func largestICOEntry(entries []icoEntry) (icoEntry, bool) {
	if len(entries) == 0 {
		return icoEntry{}, false
	}
	best := entries[0]
	for _, e := range entries[1:] {
		bestArea := uint64(best.width) * uint64(best.height)
		area := uint64(e.width) * uint64(e.height)
		if area > bestArea || (area == bestArea && e.bitsPerPixel >= best.bitsPerPixel) {
			best = e
		}
	}
	return best, true
}

var pngSignature = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}

func decodeICOEntry(e icoEntry) ([]byte, uint32, uint32, error) {
	if bytes.HasPrefix(e.data, pngSignature) {
		img, err := png.Decode(bytes.NewReader(e.data))
		if err != nil {
			return nil, 0, 0, err
		}
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		rgba := make([]byte, w*h*4)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
				idx := (y*w + x) * 4
				rgba[idx+0] = c.R
				rgba[idx+1] = c.G
				rgba[idx+2] = c.B
				rgba[idx+3] = c.A
			}
		}
		return rgba, uint32(w), uint32(h), nil
	}
	return decodeICODIB(e.data, e.width, e.height)
}

func decodeICODIB(data []byte, dirW, dirH uint32) ([]byte, uint32, uint32, error) {
	if len(data) < 40 {
		return nil, 0, 0, errors.New("DIB header truncated")
	}
	headerSize := binary.LittleEndian.Uint32(data[0:4])
	if headerSize < 40 || uint64(headerSize) > uint64(len(data)) {
		return nil, 0, 0, fmt.Errorf("unsupported DIB header size %d", headerSize)
	}
	rawW := int32(binary.LittleEndian.Uint32(data[4:8]))
	rawH := int32(binary.LittleEndian.Uint32(data[8:12]))
	planes := binary.LittleEndian.Uint16(data[12:14])
	bpp := binary.LittleEndian.Uint16(data[14:16])
	compression := binary.LittleEndian.Uint32(data[16:20])
	colorsUsed := binary.LittleEndian.Uint32(data[32:36])

	if planes != 1 {
		return nil, 0, 0, fmt.Errorf("unsupported DIB planes %d", planes)
	}
	if compression != 0 {
		return nil, 0, 0, fmt.Errorf("unsupported DIB compression %d", compression)
	}
	if rawW <= 0 || rawH == 0 {
		return nil, 0, 0, fmt.Errorf("invalid DIB dimensions %dx%d", rawW, rawH)
	}
	topDown := rawH < 0
	if rawH < 0 {
		rawH = -rawH
	}
	w := int(rawW)
	h := int(rawH / 2)
	if h == 0 {
		h = int(dirH)
	}
	if w != int(dirW) || h != int(dirH) {
		return nil, 0, 0, fmt.Errorf("DIB dimensions %dx%d do not match directory %dx%d", w, h, dirW, dirH)
	}

	pos := int(headerSize)
	var palette [][4]byte
	if bpp <= 8 {
		numColors := int(colorsUsed)
		if numColors == 0 {
			numColors = 1 << bpp
		}
		if pos+numColors*4 > len(data) {
			return nil, 0, 0, errors.New("DIB palette truncated")
		}
		palette = make([][4]byte, numColors)
		for i := 0; i < numColors; i++ {
			b := data[pos+i*4]
			g := data[pos+i*4+1]
			r := data[pos+i*4+2]
			palette[i] = [4]byte{r, g, b, 255}
		}
		pos += numColors * 4
	}

	xorStride := ((w*int(bpp) + 31) / 32) * 4
	if pos+xorStride*h > len(data) {
		return nil, 0, 0, errors.New("DIB pixel data truncated")
	}
	xorData := data[pos : pos+xorStride*h]
	pos += xorStride * h

	andStride := ((w + 31) / 32) * 4
	hasAND := pos+andStride*h <= len(data)
	var andData []byte
	if hasAND {
		andData = data[pos : pos+andStride*h]
	}

	rgba := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		srcY := y
		if !topDown {
			srcY = h - 1 - y
		}
		row := xorData[srcY*xorStride : (srcY+1)*xorStride]
		for x := 0; x < w; x++ {
			dst := (y*w + x) * 4
			switch bpp {
			case 32:
				rgba[dst+0] = row[x*4+2]
				rgba[dst+1] = row[x*4+1]
				rgba[dst+2] = row[x*4+0]
				rgba[dst+3] = row[x*4+3]
			case 24:
				rgba[dst+0] = row[x*3+2]
				rgba[dst+1] = row[x*3+1]
				rgba[dst+2] = row[x*3+0]
				rgba[dst+3] = 255
			case 8:
				idx := int(row[x])
				if idx < len(palette) {
					copy(rgba[dst:dst+4], palette[idx][:])
				}
			case 4:
				var idx int
				if x%2 == 0 {
					idx = int(row[x/2] >> 4)
				} else {
					idx = int(row[x/2] & 0x0f)
				}
				if idx < len(palette) {
					copy(rgba[dst:dst+4], palette[idx][:])
				}
			case 1:
				bit := (row[x/8] >> uint(7-(x%8))) & 1
				if int(bit) < len(palette) {
					copy(rgba[dst:dst+4], palette[bit][:])
				}
			default:
				return nil, 0, 0, fmt.Errorf("unsupported DIB bits per pixel %d", bpp)
			}
		}
	}

	// Apply AND mask only for bpp < 32 (matching ico 0.6 decoding semantics;
	// verified against the Rust oracle in testdata).
	if hasAND && bpp < 32 {
		for y := 0; y < h; y++ {
			srcY := y
			if !topDown {
				srcY = h - 1 - y
			}
			maskRow := andData[srcY*andStride : (srcY+1)*andStride]
			for x := 0; x < w; x++ {
				if ((maskRow[x/8] >> uint(7-(x%8))) & 1) == 1 {
					rgba[(y*w+x)*4+3] = 0
				}
			}
		}
	}

	return rgba, dirW, dirH, nil
}

// decodeNativeRGBAPNG parses a PNG and requires IHDR color type 6 (RGBA),
// returning raw row bytes matching png 0.18 (8-bit: 4*w*h, 16-bit: 8*w*h BE).
func decodeNativeRGBAPNG(buf []byte, iconPath string) ([]byte, uint32, uint32, error) {
	if !bytes.HasPrefix(buf, pngSignature) {
		return nil, 0, 0, &EmbeddedAssetsError{
			Kind:    ErrIconDecode,
			Path:    iconPath,
			Message: fmt.Sprintf("failed to read icon %s: invalid PNG signature", iconPath),
		}
	}
	var width, height uint32
	var bitDepth, colorType, interlace byte
	var idat bytes.Buffer
	haveIHDR := false
	pos := len(pngSignature)
	for pos+8 <= len(buf) {
		length := binary.BigEndian.Uint32(buf[pos : pos+4])
		chunkType := string(buf[pos+4 : pos+8])
		pos += 8
		if uint64(pos)+uint64(length)+4 > uint64(len(buf)) {
			return nil, 0, 0, &EmbeddedAssetsError{
				Kind:    ErrIconDecode,
				Path:    iconPath,
				Message: fmt.Sprintf("failed to read icon %s: truncated chunk %s", iconPath, chunkType),
			}
		}
		chunkData := buf[pos : pos+int(length)]
		pos += int(length) + 4 // skip CRC
		switch chunkType {
		case "IHDR":
			if len(chunkData) != 13 {
				return nil, 0, 0, &EmbeddedAssetsError{
					Kind:    ErrIconDecode,
					Path:    iconPath,
					Message: fmt.Sprintf("failed to read icon %s: invalid IHDR length", iconPath),
				}
			}
			width = binary.BigEndian.Uint32(chunkData[0:4])
			height = binary.BigEndian.Uint32(chunkData[4:8])
			bitDepth = chunkData[8]
			colorType = chunkData[9]
			interlace = chunkData[12]
			haveIHDR = true
		case "IDAT":
			idat.Write(chunkData)
		case "IEND":
			pos = len(buf)
		}
	}
	if !haveIHDR {
		return nil, 0, 0, &EmbeddedAssetsError{
			Kind:    ErrIconDecode,
			Path:    iconPath,
			Message: fmt.Sprintf("failed to read icon %s: missing IHDR chunk", iconPath),
		}
	}
	if colorType != 6 {
		return nil, 0, 0, &EmbeddedAssetsError{
			Kind:    ErrIconDecode,
			Path:    iconPath,
			Message: fmt.Sprintf("icon %s is not RGBA", iconPath),
		}
	}
	if (bitDepth != 8 && bitDepth != 16) || width == 0 || height == 0 {
		return nil, 0, 0, &EmbeddedAssetsError{
			Kind:    ErrIconDecode,
			Path:    iconPath,
			Message: fmt.Sprintf("failed to read icon %s: unsupported RGBA PNG %dx%d depth=%d", iconPath, width, height, bitDepth),
		}
	}

	if interlace != 0 {
		return decodeInterlacedRGBAPNGPassOrder(idat.Bytes(), width, height, bitDepth, iconPath)
	}

	if bitDepth == 8 {
		img, err := png.Decode(bytes.NewReader(buf))
		if err != nil {
			return nil, 0, 0, &EmbeddedAssetsError{
				Kind:    ErrIconDecode,
				Path:    iconPath,
				Message: fmt.Sprintf("failed to read icon %s", iconPath),
				Err:     err,
			}
		}
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		rgba := make([]byte, w*h*4)
		if nrgba, ok := img.(*image.NRGBA); ok {
			for y := 0; y < h; y++ {
				rowOff := y * nrgba.Stride
				copy(rgba[y*w*4:(y+1)*w*4], nrgba.Pix[rowOff:rowOff+w*4])
			}
		} else {
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
					idx := (y*w + x) * 4
					rgba[idx+0] = c.R
					rgba[idx+1] = c.G
					rgba[idx+2] = c.B
					rgba[idx+3] = c.A
				}
			}
		}
		return rgba, width, height, nil
	}

	// 16-bit RGBA non-interlaced: decode raw scanlines directly so we preserve all 8 bytes/pixel (BE).
	zr, err := zlib.NewReader(&idat)
	if err != nil {
		return nil, 0, 0, &EmbeddedAssetsError{
			Kind:    ErrIconDecode,
			Path:    iconPath,
			Message: fmt.Sprintf("failed to read icon %s", iconPath),
			Err:     err,
		}
	}
	defer zr.Close()

	const bpp = 8 // 4 channels * 2 bytes
	rowLen := int(width) * bpp
	out := make([]byte, int(height)*rowLen)
	prev := make([]byte, rowLen)
	cur := make([]byte, rowLen)
	filter := make([]byte, 1)

	for y := 0; y < int(height); y++ {
		if _, err := io.ReadFull(zr, filter); err != nil {
			return nil, 0, 0, &EmbeddedAssetsError{Kind: ErrIconDecode, Path: iconPath, Err: err}
		}
		if _, err := io.ReadFull(zr, cur); err != nil {
			return nil, 0, 0, &EmbeddedAssetsError{Kind: ErrIconDecode, Path: iconPath, Err: err}
		}
		unfilterPNGRow(filter[0], cur, prev, bpp)
		copy(out[y*rowLen:(y+1)*rowLen], cur)
		copy(prev, cur)
	}
	return out, width, height, nil
}

// adam7Pass defines the starting (x, y) offset and (dx, dy) step of each Adam7 pass.
var adam7Passes = [7]struct{ x0, y0, dx, dy int }{
	{0, 0, 8, 8},
	{4, 0, 8, 8},
	{0, 4, 4, 8},
	{2, 0, 4, 4},
	{0, 2, 2, 4},
	{1, 0, 2, 2},
	{0, 1, 1, 2},
}

// decodeInterlacedRGBAPNGPassOrder matches tauri-codegen 2.7.6 src/image.rs:76-99,
// which calls png 0.18 reader.next_row() and appends every unfiltered Adam7 pass
// row in pass order (NOT deinterlaced into raster order).
func decodeInterlacedRGBAPNGPassOrder(idatBytes []byte, width, height uint32, bitDepth byte, iconPath string) ([]byte, uint32, uint32, error) {
	zr, err := zlib.NewReader(bytes.NewReader(idatBytes))
	if err != nil {
		return nil, 0, 0, &EmbeddedAssetsError{
			Kind:    ErrIconDecode,
			Path:    iconPath,
			Message: fmt.Sprintf("failed to read icon %s", iconPath),
			Err:     err,
		}
	}
	defer zr.Close()

	bpp := 4
	if bitDepth == 16 {
		bpp = 8
	}
	var out []byte
	filter := make([]byte, 1)
	w, h := int(width), int(height)
	for _, pass := range adam7Passes {
		pw := 0
		if w > pass.x0 {
			pw = (w - pass.x0 + pass.dx - 1) / pass.dx
		}
		ph := 0
		if h > pass.y0 {
			ph = (h - pass.y0 + pass.dy - 1) / pass.dy
		}
		if pw == 0 || ph == 0 {
			continue
		}
		rowLen := pw * bpp
		prev := make([]byte, rowLen)
		cur := make([]byte, rowLen)
		for y := 0; y < ph; y++ {
			if _, err := io.ReadFull(zr, filter); err != nil {
				return nil, 0, 0, &EmbeddedAssetsError{Kind: ErrIconDecode, Path: iconPath, Err: err}
			}
			if _, err := io.ReadFull(zr, cur); err != nil {
				return nil, 0, 0, &EmbeddedAssetsError{Kind: ErrIconDecode, Path: iconPath, Err: err}
			}
			unfilterPNGRow(filter[0], cur, prev, bpp)
			out = append(out, cur...)
			copy(prev, cur)
		}
	}
	return out, width, height, nil
}

func unfilterPNGRow(filterType byte, cur, prev []byte, bpp int) {
	switch filterType {
	case 0: // None
	case 1: // Sub
		for i := bpp; i < len(cur); i++ {
			cur[i] += cur[i-bpp]
		}
	case 2: // Up
		for i := 0; i < len(cur); i++ {
			cur[i] += prev[i]
		}
	case 3: // Average
		for i := 0; i < len(cur); i++ {
			var a int
			if i >= bpp {
				a = int(cur[i-bpp])
			}
			cur[i] += byte((a + int(prev[i])) / 2)
		}
	case 4: // Paeth
		for i := 0; i < len(cur); i++ {
			var a, c byte
			if i >= bpp {
				a = cur[i-bpp]
				c = prev[i-bpp]
			}
			cur[i] += paethPredictor(a, prev[i], c)
		}
	}
}

func paethPredictor(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa := p - int(a)
	if pa < 0 {
		pa = -pa
	}
	pb := p - int(b)
	if pb < 0 {
		pb = -pb
	}
	pc := p - int(c)
	if pc < 0 {
		pc = -pc
	}
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}
