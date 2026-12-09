package plugin

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

var (
	pngSignature = []byte("\x89PNG\r\n\x1a\n")
	icoSignature = []byte{0, 0, 1, 0}
)

// imageMagic is the image crate's MAGIC_BYTES table (guess_format): the
// formats it recognizes by signature, with an optional mask (0 bits are
// ignored).
var imageMagic = []struct {
	signature, mask []byte
	format          string
}{
	{pngSignature, nil, "Png"},
	{[]byte{0xff, 0xd8, 0xff}, nil, "Jpeg"},
	{[]byte("GIF89a"), nil, "Gif"},
	{[]byte("GIF87a"), nil, "Gif"},
	{[]byte("RIFF\x00\x00\x00\x00WEBP"), []byte("\xff\xff\xff\xff\x00\x00\x00\x00"), "WebP"},
	{[]byte("MM\x00*"), nil, "Tiff"},
	{[]byte("II*\x00"), nil, "Tiff"},
	{[]byte("DDS "), nil, "Dds"},
	{[]byte("BM"), nil, "Bmp"},
	{icoSignature, nil, "Ico"},
	{[]byte("#?RADIANCE"), nil, "Hdr"},
	{[]byte("\x00\x00\x00\x00ftypavif"), []byte("\xff\xff\x00\x00"), "Avif"},
	{[]byte{0x76, 0x2f, 0x31, 0x01}, nil, "OpenExr"},
	{[]byte("qoif"), nil, "Qoi"},
	{[]byte("P1"), nil, "Pnm"},
	{[]byte("P2"), nil, "Pnm"},
	{[]byte("P3"), nil, "Pnm"},
	{[]byte("P4"), nil, "Pnm"},
	{[]byte("P5"), nil, "Pnm"},
	{[]byte("P6"), nil, "Pnm"},
	{[]byte("P7"), nil, "Pnm"},
	{[]byte("farbfeld"), nil, "Farbfeld"},
}

// guessImageFormat is the image crate's guess_format: the first signature
// that matches, or "".
func guessImageFormat(data []byte) string {
	for _, m := range imageMagic {
		if m.mask == nil {
			if bytes.HasPrefix(data, m.signature) {
				return m.format
			}
			continue
		}
		if len(data) < len(m.signature) {
			continue
		}
		match := true
		for i, sig := range m.signature {
			mask := byte(0xff)
			if i < len(m.mask) {
				mask = m.mask[i]
			}
			if data[i]&mask != sig {
				match = false
				break
			}
		}
		if match {
			return m.format
		}
	}
	return ""
}

// DecodeImage decodes encoded image bytes into 8-bit RGBA, like Tauri's
// Image::from_bytes (image::load_from_memory followed by into_rgba8) built
// with Tauri's image-png and image-ico features: the format is guessed from
// the image crate's signature table, PNG and ICO are decoded, and every other
// recognized format fails with "The image format X is not supported".
// Errors read as Tauri's "failed to process image: …".
func DecodeImage(data []byte) (*Image, error) {
	var (
		img *Image
		err error
	)
	switch format := guessImageFormat(data); format {
	case "Png":
		img, err = decodePNG(data, false)
	case "Ico":
		img, err = decodeICO(data)
	case "":
		err = errors.New("The image format could not be determined")
	default:
		err = fmt.Errorf("The image format %s is not supported", format)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to process image: %w", err)
	}
	return img, nil
}

// MaxImageAlloc is the image crate's default allocation limit
// (Limits::default().max_alloc, 512 MiB). An image whose RGBA8 pixels, or
// whose decoder's own pixel buffer, would need more is refused before any
// pixel is decoded, with the image crate's "Memory limit exceeded".
const MaxImageAlloc = 512 << 20

var errImageMemoryLimit = errors.New("Memory limit exceeded")

// checkImageAlloc refuses width x height at bytesPerPixel when it exceeds
// MaxImageAlloc. The multiplication is done in uint64 from 32-bit factors,
// so it cannot overflow.
func checkImageAlloc(width, height uint64, bytesPerPixel uint64) error {
	if width > 1<<32 || height > 1<<32 || width*height > MaxImageAlloc/bytesPerPixel {
		return errImageMemoryLimit
	}
	return nil
}

// CheckRGBASize refuses an RGBA8 image of width x height whose pixels would
// exceed MaxImageAlloc.
func CheckRGBASize(width, height uint32) error {
	return checkImageAlloc(uint64(width), uint64(height), 4)
}

// pngHasTRNS reports whether a tRNS chunk comes before the image data. It
// only walks chunk headers; DecodeConfig has already validated IHDR.
func pngHasTRNS(data []byte) bool {
	for off := len(pngSignature); off+8 <= len(data); {
		length := uint64(binary.BigEndian.Uint32(data[off : off+4]))
		switch string(data[off+4 : off+8]) {
		case "tRNS":
			return true
		case "IDAT", "IEND":
			return false
		}
		next := uint64(off) + 12 + length
		if next > uint64(len(data)) {
			return false
		}
		off = int(next)
	}
	return false
}

// pngDecodeBytesPerPixel is what decoding one pixel of this PNG holds at
// most, read from IHDR and the presence of tRNS (which DecodeConfig does not
// report). It covers Go's decoder image (image/png reader.go: Gray, Gray16,
// RGBA, RGBA64, NRGBA, NRGBA64 or Paletted), the Adam7 pass images, which
// together are as large again, and the RGBA8 result, which is free when the
// decoder image is already straight 8-bit RGBA (imageToRGBA8 reuses it).
func pngDecodeBytesPerPixel(bitDepth, colorType byte, trns, interlaced bool) uint64 {
	var native uint64
	reuse := false
	switch colorType {
	case 0: // gray
		switch {
		case bitDepth == 16 && trns:
			native = 8 // NRGBA64
		case bitDepth == 16:
			native = 2 // Gray16
		case trns:
			native, reuse = 4, true // NRGBA
		default:
			native = 1 // Gray
		}
	case 2: // truecolor: NRGBA with tRNS, otherwise opaque RGBA
		if bitDepth == 16 {
			native = 8
		} else {
			native, reuse = 4, true
		}
	case 3: // palette
		native = 1
	case 4, 6: // gray+alpha, truecolor+alpha
		if bitDepth == 16 {
			native = 8
		} else {
			native, reuse = 4, true
		}
	default:
		native = 8
	}
	if interlaced {
		native *= 2
	}
	if !reuse {
		native += 4
	}
	return native
}

// pngRowBytes is the size of each of the Go decoder's two scanline buffers
// (cr and pr in image/png reader.go): a filter byte plus the row's bits.
func pngRowBytes(bitDepth, colorType byte, width uint64) uint64 {
	channels := uint64(1) // gray, palette
	switch colorType {
	case 2:
		channels = 3
	case 4:
		channels = 2
	case 6:
		channels = 4
	}
	return 1 + (uint64(bitDepth)*channels*width+7)/8
}

// checkPNGAlloc refuses a PNG whose pixel buffers (bytesPerPixel per pixel)
// plus the decoder's two full-width scanline buffers would exceed
// MaxImageAlloc. A very wide one-row image is all scanline buffer. The math
// cannot overflow: the pixel term is bounded first, and the width is at most
// 2^32 with at most 64 bits per pixel.
func checkPNGAlloc(width, height, bytesPerPixel uint64, bitDepth, colorType byte) error {
	if err := checkImageAlloc(width, height, bytesPerPixel); err != nil {
		return err
	}
	if width*height*bytesPerPixel+2*pngRowBytes(bitDepth, colorType, width) > MaxImageAlloc {
		return errImageMemoryLimit
	}
	return nil
}

// decodePNG reads the PNG header first and refuses, before any pixel buffer
// exists, an image whose decode (pngDecodeBytesPerPixel) would exceed
// MaxImageAlloc. With rgba8Only it also requires 8-bit RGBA (a PNG
// inside an ICO).
func decodePNG(data []byte, rgba8Only bool) (*Image, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width < 0 || cfg.Height < 0 {
		return nil, errors.New("Image size exceeds limit")
	}
	if rgba8Only && cfg.ColorModel != color.NRGBAModel {
		return nil, errors.New("the PNG in the ICO entry is not 8-bit RGBA")
	}
	// IHDR is the first chunk (DecodeConfig checked it): bit depth at offset
	// 24, colour type at 25 and interlace method at 28.
	bpp := pngDecodeBytesPerPixel(data[24], data[25], pngHasTRNS(data), data[28] == 1)
	if err := checkPNGAlloc(uint64(cfg.Width), uint64(cfg.Height), bpp, data[24], data[25]); err != nil {
		return nil, err
	}
	m, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return imageToRGBA8(m), nil
}

// imageToRGBA8 converts m to non-premultiplied 8-bit RGBA. 16-bit channels
// round to 8 bits as the image crate does ((v+128)/257). A tight NRGBA, or a
// tight opaque RGBA, is returned without a copy; the other image types the
// PNG decoder returns are converted from their pixel bytes, without boxing
// each pixel through At.
func imageToRGBA8(m image.Image) *Image {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	result := func(pix []byte) *Image { return &Image{RGBA: pix, Width: uint32(w), Height: uint32(h)} }
	switch m := m.(type) {
	case *image.NRGBA:
		if m.Stride == w*4 && len(m.Pix) == w*h*4 {
			return result(m.Pix)
		}
	case *image.RGBA:
		if m.Stride == w*4 && len(m.Pix) == w*h*4 && opaqueRGBA(m.Pix) {
			return result(m.Pix)
		}
	}
	out := make([]byte, w*h*4)
	o := 0
	var table *[256][4]byte
	if p, ok := m.(*image.Paletted); ok {
		table = paletteRGBA8(p.Palette)
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		switch m := m.(type) {
		case *image.NRGBA:
			i := m.PixOffset(b.Min.X, y)
			o += copy(out[o:], m.Pix[i:i+w*4])
		case *image.Gray:
			row := m.Pix[m.PixOffset(b.Min.X, y):][:w]
			for _, v := range row {
				out[o], out[o+1], out[o+2], out[o+3] = v, v, v, 0xff
				o += 4
			}
		case *image.Gray16:
			row := m.Pix[m.PixOffset(b.Min.X, y):][:w*2]
			for i := 0; i < len(row); i += 2 {
				v := round16(uint16(row[i])<<8 | uint16(row[i+1]))
				out[o], out[o+1], out[o+2], out[o+3] = v, v, v, 0xff
				o += 4
			}
		case *image.NRGBA64:
			row := m.Pix[m.PixOffset(b.Min.X, y):][:w*8]
			for i := 0; i < len(row); i += 2 {
				out[o] = round16(uint16(row[i])<<8 | uint16(row[i+1]))
				o++
			}
		case *image.Paletted:
			row := m.Pix[m.PixOffset(b.Min.X, y):][:w]
			for _, idx := range row {
				copy(out[o:o+4], table[idx][:])
				o += 4
			}
		case *image.RGBA64:
			row := m.Pix[m.PixOffset(b.Min.X, y):][:w*8]
			for i := 0; i < len(row); i += 8 {
				c := color.RGBA64{
					R: uint16(row[i])<<8 | uint16(row[i+1]),
					G: uint16(row[i+2])<<8 | uint16(row[i+3]),
					B: uint16(row[i+4])<<8 | uint16(row[i+5]),
					A: uint16(row[i+6])<<8 | uint16(row[i+7]),
				}
				if c.A == 0xffff {
					out[o], out[o+1], out[o+2], out[o+3] = round16(c.R), round16(c.G), round16(c.B), 0xff
				} else {
					appendNRGBA8(out[o:o:o+4], c)
				}
				o += 4
			}
		default:
			for x := b.Min.X; x < b.Max.X; x++ {
				appendNRGBA8(out[o:o:o+4], m.At(x, y))
				o += 4
			}
		}
	}
	return result(out)
}

// opaqueRGBA reports whether every alpha byte of tight RGBA pixels is 0xff,
// in which case premultiplied and straight RGBA are the same bytes.
func opaqueRGBA(pix []byte) bool {
	for i := 3; i < len(pix); i += 4 {
		if pix[i] != 0xff {
			return false
		}
	}
	return true
}

// paletteRGBA8 converts a palette to straight RGBA8 once. image/png extends
// a decoded image's palette to cover every index its pixels use (opaque
// black past the PLTE entries, as libpng does), so every pixel's index is in
// the table; the unused tail stays zero.
func paletteRGBA8(p color.Palette) *[256][4]byte {
	var table [256][4]byte
	for i := 0; i < len(p) && i < 256; i++ {
		appendNRGBA8(table[i][:0], p[i])
	}
	return &table
}

func round16(v uint16) byte { return byte((uint32(v) + 128) / 257) }

func appendNRGBA8(out []byte, c color.Color) []byte {
	switch c := c.(type) {
	case color.NRGBA:
		return append(out, c.R, c.G, c.B, c.A)
	case color.NRGBA64:
		return append(out, round16(c.R), round16(c.G), round16(c.B), round16(c.A))
	case color.Gray:
		return append(out, c.Y, c.Y, c.Y, 0xff)
	case color.Gray16:
		g := round16(c.Y)
		return append(out, g, g, g, 0xff)
	case color.RGBA:
		if c.A == 0xff {
			return append(out, c.R, c.G, c.B, 0xff)
		}
	case color.RGBA64:
		if c.A == 0xffff {
			return append(out, round16(c.R), round16(c.G), round16(c.B), 0xff)
		}
	}
	n := color.NRGBA64Model.Convert(c).(color.NRGBA64)
	return append(out, round16(n.R), round16(n.G), round16(n.B), round16(n.A))
}

// icoEntry is an ICONDIRENTRY.
type icoEntry struct {
	width, height uint32 // 0 in the file means 256
	bitsPerPixel  uint16
	length        uint32
	offset        uint32
}

// decodeICO decodes the best entry of an .ico file as the image crate's
// IcoDecoder does: the entry with the highest (bits per pixel, area), its
// PNG or BMP (DIB) data, and for BMP data the AND mask.
func decodeICO(data []byte) (*Image, error) {
	if len(data) < 6 {
		return nil, errors.New("ICO header is truncated")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count == 0 {
		return nil, errors.New("ICO file has no entries")
	}
	entries := make([]icoEntry, count)
	for i := range entries {
		off := 6 + 16*i
		if off+16 > len(data) {
			return nil, errors.New("ICO directory is truncated")
		}
		e := data[off : off+16]
		planes := binary.LittleEndian.Uint16(e[4:6])
		bpp := binary.LittleEndian.Uint16(e[6:8])
		if planes > 256 {
			return nil, errors.New("ICO entry has too many color planes")
		}
		if bpp > 256 {
			return nil, errors.New("ICO entry has too many bits per pixel")
		}
		entries[i] = icoEntry{
			width:        realICODimension(e[0]),
			height:       realICODimension(e[1]),
			bitsPerPixel: bpp,
			length:       binary.LittleEndian.Uint32(e[8:12]),
			offset:       binary.LittleEndian.Uint32(e[12:16]),
		}
	}
	best := entries[len(entries)-1]
	for _, e := range entries[:len(entries)-1] {
		if e.bitsPerPixel > best.bitsPerPixel ||
			(e.bitsPerPixel == best.bitsPerPixel && e.width*e.height > best.width*best.height) {
			best = e
		}
	}
	end := uint64(best.offset) + uint64(best.length)
	if end > uint64(len(data)) {
		return nil, errors.New("ICO entry data is truncated")
	}
	entry := data[best.offset:end]
	if bytes.HasPrefix(entry, pngSignature) {
		cfg, err := png.DecodeConfig(bytes.NewReader(entry))
		if err != nil {
			return nil, err
		}
		if cfg.Width < 0 || cfg.Height < 0 || !best.matches(uint32(cfg.Width), uint32(cfg.Height)) {
			return nil, fmt.Errorf("the PNG entry is %dx%d but the ICO directory says %dx%d", cfg.Width, cfg.Height, best.width, best.height)
		}
		return decodePNG(entry, true)
	}
	return decodeICOBitmap(entry, best)
}

func realICODimension(b byte) uint32 {
	if b == 0 {
		return 256
	}
	return uint32(b)
}

func (e icoEntry) matches(width, height uint32) bool {
	return e.width == min(width, 256) && e.height == min(height, 256)
}

// decodeICOBitmap decodes a BITMAPINFOHEADER DIB stored in an ICO entry: the
// header height counts the XOR bitmap and the AND mask, rows are bottom-up
// and padded to 4 bytes, and 32-bit pixels carry alpha. Palette, 16-, 24- and
// 32-bit BI_RGB bitmaps are read.
func decodeICOBitmap(dib []byte, entry icoEntry) (*Image, error) {
	if len(dib) < 40 {
		return nil, errors.New("ICO bitmap header is truncated")
	}
	headerSize := binary.LittleEndian.Uint32(dib[0:4])
	width := int32(binary.LittleEndian.Uint32(dib[4:8]))
	doubleHeight := int32(binary.LittleEndian.Uint32(dib[8:12]))
	bpp := binary.LittleEndian.Uint16(dib[14:16])
	compression := binary.LittleEndian.Uint32(dib[16:20])
	colorsUsed := binary.LittleEndian.Uint32(dib[32:36])
	if headerSize < 40 || uint64(headerSize) > uint64(len(dib)) {
		return nil, errors.New("ICO bitmap header size is invalid")
	}
	if width <= 0 || doubleHeight <= 0 || doubleHeight%2 != 0 {
		return nil, fmt.Errorf("ICO bitmap size %dx%d is invalid", width, doubleHeight)
	}
	if compression != 0 {
		return nil, fmt.Errorf("ICO bitmap compression %d is not supported", compression)
	}
	if err := checkImageAlloc(uint64(width), uint64(doubleHeight/2), 4); err != nil {
		return nil, err
	}
	w, h := int(width), int(doubleHeight/2)
	if !entry.matches(uint32(w), uint32(h)) {
		return nil, fmt.Errorf("the BMP entry is %dx%d but the ICO directory says %dx%d", w, h, entry.width, entry.height)
	}
	pos := int(headerSize)
	var palette [][4]byte
	switch bpp {
	case 1, 2, 4, 8:
		n := int(colorsUsed)
		if n == 0 || n > 1<<bpp {
			n = 1 << bpp
		}
		if pos+4*n > len(dib) {
			return nil, errors.New("ICO bitmap palette is truncated")
		}
		palette = make([][4]byte, n)
		for i := range palette {
			p := dib[pos+4*i:]
			palette[i] = [4]byte{p[2], p[1], p[0], 0xff}
		}
		pos += 4 * n
	case 16, 24, 32:
	default:
		return nil, fmt.Errorf("ICO bitmap depth %d is not supported", bpp)
	}
	rowBytes := (w*int(bpp) + 31) / 32 * 4
	if pos+rowBytes*h > len(dib) {
		return nil, errors.New("ICO bitmap pixel data is truncated")
	}
	out := make([]byte, w*h*4)
	for row := 0; row < h; row++ {
		src := dib[pos+row*rowBytes : pos+(row+1)*rowBytes]
		dst := out[(h-1-row)*w*4:]
		for x := 0; x < w; x++ {
			px := dst[x*4 : x*4+4]
			switch bpp {
			case 32:
				px[0], px[1], px[2], px[3] = src[x*4+2], src[x*4+1], src[x*4], src[x*4+3]
			case 24:
				px[0], px[1], px[2], px[3] = src[x*3+2], src[x*3+1], src[x*3], 0xff
			case 16:
				v := binary.LittleEndian.Uint16(src[x*2:])
				px[0], px[1], px[2], px[3] = expand5(v>>10), expand5(v>>5), expand5(v), 0xff
			default:
				perByte := 8 / int(bpp)
				shift := uint(8 - int(bpp)*(x%perByte+1))
				idx := int(src[x/perByte]>>shift) & (1<<bpp - 1)
				if idx >= len(palette) {
					return nil, fmt.Errorf("ICO bitmap palette index %d is out of range", idx)
				}
				c := palette[idx]
				copy(px, c[:])
			}
		}
	}
	pos += rowBytes * h
	maskRowBytes := (w + 31) / 32 * 4
	switch remaining := len(dib) - pos; {
	case remaining >= maskRowBytes*h:
		for row := 0; row < h; row++ {
			mask := dib[pos+row*maskRowBytes:]
			for x := 0; x < w; x++ {
				if mask[x/8]&(0x80>>(x%8)) != 0 {
					out[((h-1-row)*w+x)*4+3] = 0
				}
			}
		}
	case remaining == 0:
		// The AND mask is optional.
	default:
		return nil, errors.New("ICO bitmap mask is truncated")
	}
	return &Image{RGBA: out, Width: uint32(w), Height: uint32(h)}, nil
}

// expand5 widens the low 5 bits of v to 8 bits.
func expand5(v uint16) byte {
	c := byte(v & 0x1f)
	return c<<3 | c>>2
}
