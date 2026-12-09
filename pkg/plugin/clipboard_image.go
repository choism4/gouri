package plugin

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math/bits"
)

const (
	// CmdClipboardReadImage is plugin:clipboard-manager|read_image: it reads
	// the clipboard image into the caller's resource table and returns its rid.
	CmdClipboardReadImage = "plugin:clipboard-manager|read_image"
	// CmdClipboardWriteImage is plugin:clipboard-manager|write_image {image}:
	// image is a JsImage (rid, encoded bytes, path or {rgba, width, height}).
	CmdClipboardWriteImage = "plugin:clipboard-manager|write_image"
)

// ClipboardImageBackend is an optional extension of ClipboardBackend for
// images. Pixels are 8-bit RGBA, row-major and not premultiplied, like
// arboard's ImageData. ReadImage reports an empty clipboard, or one without
// an image, with the content-not-available error.
type ClipboardImageBackend interface {
	ReadImage(ctx context.Context) (*Image, error)
	WriteImage(ctx context.Context, img *Image) error
}

// WithClipboardResourceTable sets the resource table readImage() adds images
// to and writeImage() resolves image rids from. It must be the table the
// image plugin serves for the rids to work with Image methods; BuiltinPlugins
// passes its shared table.
func WithClipboardResourceTable(table *ResourceTable) ClipboardOption {
	return func(p *ClipboardPlugin) {
		if table != nil {
			p.resources = table
		}
	}
}

func (p *ClipboardPlugin) registerImageOn(b CommandBinder) {
	if p.resources == nil {
		p.resources = NewResourceTable()
	}
	b.Bind(CmdClipboardReadImage, p.handleReadImage)
	b.Bind(CmdClipboardWriteImage, p.handleWriteImage)
}

func (p *ClipboardPlugin) imageBackend() (ClipboardImageBackend, error) {
	ib, ok := p.backend.(ClipboardImageBackend)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "clipboard backend does not support images")
	}
	return ib, nil
}

func (p *ClipboardPlugin) handleReadImage(ctx context.Context, _ json.RawMessage) (any, error) {
	ib, err := p.imageBackend()
	if err != nil {
		return nil, err
	}
	img, err := ib.ReadImage(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkRGBALen(img); err != nil {
		return nil, codedErrf(ErrCodeInternal, "clipboard image: %v", err)
	}
	if p.resources == nil {
		p.resources = NewResourceTable()
	}
	return p.resources.Add(callerWebviewLabel(ctx), img), nil
}

func (p *ClipboardPlugin) handleWriteImage(ctx context.Context, payload json.RawMessage) (any, error) {
	ib, err := p.imageBackend()
	if err != nil {
		return nil, err
	}
	var args struct {
		Image json.RawMessage `json:"image"`
	}
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "clipboard writeImage payload: %v", err)
	}
	if len(bytes.TrimSpace(args.Image)) == 0 || bytes.Equal(bytes.TrimSpace(args.Image), []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "clipboard writeImage requires \"image\"")
	}
	if p.resources == nil {
		p.resources = NewResourceTable()
	}
	img, err := p.resources.ImageFromJS(callerWebviewLabel(ctx), args.Image)
	if err != nil {
		return nil, err
	}
	if err := checkRGBALen(img); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "failed to process image: %v", err)
	}
	return nil, ib.WriteImage(ctx, img)
}

// checkRGBALen requires exactly width*height*4 bytes: native backends copy
// the pixels by that size.
func checkRGBALen(img *Image) error {
	if img == nil {
		return errors.New("no image")
	}
	hi, n := bits.Mul64(uint64(img.Width)*uint64(img.Height), 4)
	if hi != 0 || uint64(len(img.RGBA)) != n {
		return fmt.Errorf("rgba has %d bytes, want %dx%dx4", len(img.RGBA), img.Width, img.Height)
	}
	return nil
}

// encodeImagePNG encodes img as an RGBA PNG, as arboard does for the Windows
// "PNG" format and the Linux image/png target.
func encodeImagePNG(img *Image) ([]byte, error) {
	if err := checkRGBALen(img); err != nil {
		return nil, err
	}
	nrgba := &image.NRGBA{Pix: img.RGBA, Stride: int(img.Width) * 4, Rect: image.Rect(0, 0, int(img.Width), int(img.Height))}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, nrgba); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

const (
	dibInfoHeaderSize = 40
	dibV5HeaderSize   = 124
	biRGB             = 0
	biBitfields       = 3
	lcsSRGB           = 0x73524742
	lcsGMImages       = 4
)

// encodeDIBV5 is arboard's add_cf_dibv5: a BITMAPV5HEADER for 32-bit
// BI_BITFIELDS BGRA with an alpha mask, rows bottom-up (MS Word cannot paste
// a top-down DIB).
func encodeDIBV5(img *Image) []byte {
	w, h := int(img.Width), int(img.Height)
	out := make([]byte, dibV5HeaderSize+w*h*4)
	le := binary.LittleEndian
	le.PutUint32(out[0:], dibV5HeaderSize)
	le.PutUint32(out[4:], uint32(w))
	le.PutUint32(out[8:], uint32(h))
	le.PutUint16(out[12:], 1)
	le.PutUint16(out[14:], 32)
	le.PutUint32(out[16:], biBitfields)
	le.PutUint32(out[20:], uint32(w*h*4))
	le.PutUint32(out[40:], 0x00ff0000)
	le.PutUint32(out[44:], 0x0000ff00)
	le.PutUint32(out[48:], 0x000000ff)
	le.PutUint32(out[52:], 0xff000000)
	le.PutUint32(out[56:], lcsSRGB)
	le.PutUint32(out[108:], lcsGMImages)
	px := out[dibV5HeaderSize:]
	for y := 0; y < h; y++ {
		src := img.RGBA[y*w*4 : (y+1)*w*4]
		dst := px[(h-1-y)*w*4:]
		for x := 0; x < w; x++ {
			r, g, b, a := src[4*x], src[4*x+1], src[4*x+2], src[4*x+3]
			dst[4*x], dst[4*x+1], dst[4*x+2], dst[4*x+3] = b, g, r, a
		}
	}
	return out
}

var errDIBUnsupported = errors.New("The image format could not be determined")

// decodeDIB decodes a packed DIB (CF_DIB or CF_DIBV5: a BITMAPINFOHEADER,
// V4 or V5 header, optional masks and color table, then pixels) into RGBA,
// like arboard's read_cf_dibv5 with the image crate's BMP decoder. It reads
// 16-, 24- and 32-bit BI_RGB and BI_BITFIELDS bitmaps, which is what
// Windows synthesizes and browsers put on the clipboard; palette and RLE
// bitmaps are refused. As in arboard, a 32-bit BI_RGB header with an alpha
// mask (Chrome, Electron) is read as BI_BITFIELDS so the alpha survives.
func decodeDIB(dib []byte) (*Image, error) {
	le := binary.LittleEndian
	if len(dib) < dibInfoHeaderSize {
		return nil, errors.New("DIB is shorter than a BITMAPINFOHEADER")
	}
	hdrSize := le.Uint32(dib[0:])
	if hdrSize < dibInfoHeaderSize || uint64(hdrSize) > uint64(len(dib)) {
		return nil, fmt.Errorf("DIB header size %d is invalid", hdrSize)
	}
	width := int32(le.Uint32(dib[4:]))
	height := int32(le.Uint32(dib[8:]))
	bitCount := le.Uint16(dib[14:])
	compression := le.Uint32(dib[16:])
	clrUsed := le.Uint32(dib[32:])
	if width <= 0 || height == 0 || height == -1<<31 {
		return nil, fmt.Errorf("DIB size %dx%d is invalid", width, height)
	}
	topDown := height < 0
	if topDown {
		height = -height
	}
	w, h := uint64(width), uint64(height)
	if err := checkImageAlloc(w, h, 4); err != nil {
		return nil, err
	}

	var masks [4]uint32
	offset := uint64(hdrSize)
	switch {
	case compression == biBitfields && hdrSize == dibInfoHeaderSize:
		if uint64(len(dib)) < offset+12 {
			return nil, errors.New("DIB bitfield masks are truncated")
		}
		masks[0], masks[1], masks[2] = le.Uint32(dib[40:]), le.Uint32(dib[44:]), le.Uint32(dib[48:])
		offset += 12
	case hdrSize >= 56:
		masks = [4]uint32{le.Uint32(dib[40:]), le.Uint32(dib[44:]), le.Uint32(dib[48:]), le.Uint32(dib[52:])}
	case hdrSize >= 52:
		masks = [4]uint32{le.Uint32(dib[40:]), le.Uint32(dib[44:]), le.Uint32(dib[48:])}
	}
	// arboard maybe_tweak_header.
	if bitCount == 32 && compression == biRGB && masks[3] == 0xff000000 {
		compression = biBitfields
		if masks[0] == 0 && masks[1] == 0 && masks[2] == 0 {
			masks[0], masks[1], masks[2] = 0xff0000, 0xff00, 0xff
		}
	}
	switch compression {
	case biRGB:
		switch bitCount {
		case 16:
			masks = [4]uint32{0x7c00, 0x03e0, 0x001f, 0}
		case 24, 32:
			masks = [4]uint32{0xff0000, 0xff00, 0xff, 0}
		default:
			return nil, errDIBUnsupported
		}
	case biBitfields:
		if bitCount != 16 && bitCount != 32 {
			return nil, errDIBUnsupported
		}
		if hdrSize < 56 && hdrSize != dibInfoHeaderSize {
			masks[3] = 0
		}
	default:
		return nil, errDIBUnsupported
	}
	offset += uint64(clrUsed) * 4

	bpp := uint64(bitCount) / 8
	stride := (w*bpp + 3) &^ 3
	if offset > uint64(len(dib)) || (uint64(len(dib))-offset)/stride < h {
		return nil, errors.New("DIB pixel data is truncated")
	}
	px := dib[offset:]

	ch := [4]struct {
		shift uint
		max   uint32
	}{}
	for i, m := range masks {
		if m != 0 {
			ch[i].shift = uint(bits.TrailingZeros32(m))
			ch[i].max = m >> ch[i].shift
		}
	}
	scale := func(v uint32, c int) byte {
		if masks[c] == 0 {
			if c == 3 {
				return 255
			}
			return 0
		}
		v = (v & masks[c]) >> ch[c].shift
		if ch[c].max == 255 {
			return byte(v)
		}
		return byte((v*255 + ch[c].max/2) / ch[c].max)
	}

	out := make([]byte, w*h*4)
	for y := uint64(0); y < h; y++ {
		srcRow := y
		if !topDown {
			srcRow = h - 1 - y
		}
		row := px[srcRow*stride:]
		dst := out[y*w*4:]
		for x := uint64(0); x < w; x++ {
			var v uint32
			switch bpp {
			case 2:
				v = uint32(le.Uint16(row[2*x:]))
			case 3:
				v = uint32(row[3*x]) | uint32(row[3*x+1])<<8 | uint32(row[3*x+2])<<16
			case 4:
				v = le.Uint32(row[4*x:])
			}
			dst[4*x] = scale(v, 0)
			dst[4*x+1] = scale(v, 1)
			dst[4*x+2] = scale(v, 2)
			dst[4*x+3] = scale(v, 3)
		}
	}
	return &Image{RGBA: out, Width: uint32(w), Height: uint32(h)}, nil
}
