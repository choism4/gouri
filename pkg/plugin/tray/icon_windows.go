//go:build windows

package tray

import (
	"image"
	"image/draw"
)

// IconBitsFromImage converts img into CreateIcon inputs: top-down 32-bpp BGRA color
// bits with straight alpha, and a 1-bpp AND mask (WORD-aligned rows) that marks fully
// transparent pixels.
func IconBitsFromImage(img image.Image) (bgra, andMask []byte, w, h int) {
	bounds := img.Bounds()
	w, h = bounds.Dx(), bounds.Dy()
	rgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), img, bounds.Min, draw.Src)
	bgra = make([]byte, w*h*4)
	stride := ((w + 15) / 16) * 2
	andMask = make([]byte, stride*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := rgba.PixOffset(x, y)
			r, g, bl, a := rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], rgba.Pix[i+3]
			o := (y*w + x) * 4
			bgra[o], bgra[o+1], bgra[o+2], bgra[o+3] = bl, g, r, a
			if a == 0 {
				andMask[y*stride+x/8] |= 0x80 >> uint(x%8)
			}
		}
	}
	return bgra, andMask, w, h
}
