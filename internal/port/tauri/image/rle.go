// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package image

import "errors"

var errCorruptRLE = errors.New("failed to process image: Format error decoding Bmp: Corrupt RLE data")

// rleRGBA reads a bottom-up BI_RLE4 or BI_RLE8 bitmap. The ICO mask, if
// present, starts at the decoder's final position in the byte stream.
func (d *dib) rleRGBA(src []byte, icon bool) ([]byte, int, error) {
	w, h := d.width, d.height
	if uint64(w)*uint64(h) > 512<<20/4 {
		return nil, 0, errors.New("failed to process image: Memory limit exceeded")
	}
	out := make([]byte, w*h*4)
	// image 0.25.10 decodes BMP into RGB and expands to opaque RGBA.
	// In ICO it writes the same RGB channels into a zeroed RGBA buffer.
	if !icon {
		for i := 3; i < len(out); i += 4 {
			out[i] = 255
		}
	}
	x, y, pos := 0, 0, 0
	for y < h {
		if len(src)-pos < 2 {
			return nil, 0, errIncompleteImage
		}
		count, op := int(src[pos]), src[pos+1]
		pos += 2
		literal := count == 0
		var indices []byte
		if literal {
			switch op {
			case 0: // end of scan line
				x, y = 0, y+1
				continue
			case 1: // end of bitmap
				return out, pos, nil
			case 2: // delta from the current pixel
				if len(src)-pos < 2 {
					return nil, 0, errIncompleteImage
				}
				x += int(src[pos])
				y += int(src[pos+1])
				pos += 2
				if x > w || y >= h {
					return nil, 0, errCorruptRLE
				}
				continue
			}
			count = int(op)
			size := count
			if d.bpp == 4 {
				size = (count + 1) / 2
			}
			// Literal runs are padded to a word boundary.
			padded := size + size%2
			if len(src)-pos < padded {
				return nil, 0, errIncompleteImage
			}
			indices = src[pos : pos+size]
			pos += padded
		}
		if count > w-x {
			// The RLE8 repeat path in image takes the remaining pixels.
			if literal || d.bpp != 8 {
				return nil, 0, errCorruptRLE
			}
			count = w - x
		}
		dst := ((h-1-y)*w + x) * 4
		for i := 0; i < count; i++ {
			idx := op
			if d.bpp == 4 {
				if literal {
					idx = indices[i/2]
				}
				if i%2 == 0 {
					idx >>= 4
				} else {
					idx &= 0x0f
				}
			} else if literal {
				idx = indices[i]
			}
			c := d.palette[idx]
			out[dst], out[dst+1], out[dst+2] = c.R, c.G, c.B
			dst += 4
		}
		x += count
	}
	return out, pos, nil
}
