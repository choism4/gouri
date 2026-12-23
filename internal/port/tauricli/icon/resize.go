// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/icon.rs (resize_image, content_bounds,
// resize_asset, apply_round_mask) and image::imageops::sample Lanczos3 filter.

package icon

import (
	"image"
	"image/color"
	"math"
)

func sinc(t float32) float32 {
	a := t * math.Pi
	if t == 0 {
		return 1
	}
	return float32(math.Sin(float64(a)) / float64(a))
}

// lanczos3Kernel matches image::imageops::sample::lanczos3_kernel (support 3.0).
func lanczos3Kernel(x float32) float32 {
	if math.Abs(float64(x)) < 3.0 {
		return sinc(x) * sinc(x/3.0)
	}
	return 0
}

func clampToByte(v float32) uint8 {
	r := math.Round(float64(v))
	if r < 0 {
		return 0
	}
	if r > 255 {
		return 255
	}
	return uint8(r)
}

func floatToUint8Trunc(v float32) uint8 {
	if math.IsNaN(float64(v)) || v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}

// resizeImageRaw applies separable Lanczos3 resampling matching
// image::imageops::resize(..., FilterType::Lanczos3) without premultiplication.
func resizeImageRaw(src *image.NRGBA, newWidth, newHeight int) *image.NRGBA {
	if newWidth <= 0 || newHeight <= 0 {
		return image.NewNRGBA(image.Rect(0, 0, max(newWidth, 0), max(newHeight, 0)))
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw == 0 || sh == 0 {
		return image.NewNRGBA(image.Rect(0, 0, newWidth, newHeight))
	}
	tmp := horizontalSample(src, newWidth)
	return verticalSample(tmp, newHeight)
}

// horizontalSample matches image::imageops::sample::horizontal_sample using
// Lanczos3 (support 3.0) with normalized weights.
func horizontalSample(src *image.NRGBA, newWidth int) *image.NRGBA {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, newWidth, h))

	ratio := float32(w) / float32(newWidth)
	sratio := ratio
	if sratio < 1 {
		sratio = 1
	}
	const baseSupport float32 = 3.0
	support := baseSupport * sratio
	weights := make([]float32, 0, int(math.Ceil(float64(support*2)))+2)

	for outx := 0; outx < newWidth; outx++ {
		inputx := (float32(outx) + 0.5) * ratio
		left := int(math.Floor(float64(inputx - support)))
		if left < 0 {
			left = 0
		}
		right := int(math.Ceil(float64(inputx + support)))
		if right > w {
			right = w
		}
		weights = weights[:0]
		var sum float32
		for i := left; i < right; i++ {
			wt := lanczos3Kernel((float32(i) - inputx + 0.5) / sratio)
			weights = append(weights, wt)
			sum += wt
		}
		for i := range weights {
			weights[i] /= sum
		}
		for y := 0; y < h; y++ {
			var t0, t1, t2, t3 float32
			srcRow := (y)*src.Stride + bounds.Min.X*4
			for j, wt := range weights {
				off := srcRow + (left+j)*4
				t0 += float32(src.Pix[off+0]) * wt
				t1 += float32(src.Pix[off+1]) * wt
				t2 += float32(src.Pix[off+2]) * wt
				t3 += float32(src.Pix[off+3]) * wt
			}
			dstOff := y*out.Stride + outx*4
			out.Pix[dstOff+0] = clampToByte(t0)
			out.Pix[dstOff+1] = clampToByte(t1)
			out.Pix[dstOff+2] = clampToByte(t2)
			out.Pix[dstOff+3] = clampToByte(t3)
		}
	}
	return out
}

// verticalSample matches image::imageops::sample::vertical_sample using
// Lanczos3 (support 3.0) with normalized weights.
func verticalSample(src *image.NRGBA, newHeight int) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, newHeight))

	ratio := float32(h) / float32(newHeight)
	sratio := ratio
	if sratio < 1 {
		sratio = 1
	}
	const baseSupport float32 = 3.0
	support := baseSupport * sratio
	weights := make([]float32, 0, int(math.Ceil(float64(support*2)))+2)

	for outy := 0; outy < newHeight; outy++ {
		inputy := (float32(outy) + 0.5) * ratio
		left := int(math.Floor(float64(inputy - support)))
		if left < 0 {
			left = 0
		}
		right := int(math.Ceil(float64(inputy + support)))
		if right > h {
			right = h
		}
		weights = weights[:0]
		var sum float32
		for i := left; i < right; i++ {
			wt := lanczos3Kernel((float32(i) - inputy + 0.5) / sratio)
			weights = append(weights, wt)
			sum += wt
		}
		for i := range weights {
			weights[i] /= sum
		}
		dstRow := outy * out.Stride
		for x := 0; x < w; x++ {
			var t0, t1, t2, t3 float32
			xOff := x * 4
			for j, wt := range weights {
				off := (left+j)*src.Stride + xOff
				t0 += float32(src.Pix[off+0]) * wt
				t1 += float32(src.Pix[off+1]) * wt
				t2 += float32(src.Pix[off+2]) * wt
				t3 += float32(src.Pix[off+3]) * wt
			}
			dstOff := dstRow + xOff
			out.Pix[dstOff+0] = clampToByte(t0)
			out.Pix[dstOff+1] = clampToByte(t1)
			out.Pix[dstOff+2] = clampToByte(t2)
			out.Pix[dstOff+3] = clampToByte(t3)
		}
	}
	return out
}

// resizeImage mirrors src/icon.rs::resize_image: premultiply alpha (truncating
// to uint8), resize with Lanczos3, then demultiply alpha (NaN/zero -> 0,
// truncating to uint8).
func resizeImage(src *image.NRGBA, newWidth, newHeight int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	pre := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			so := y*src.Stride + x*4
			do := y*pre.Stride + x*4
			a := float32(src.Pix[so+3]) / 255.0
			pre.Pix[do+0] = floatToUint8Trunc(float32(src.Pix[so+0]) * a)
			pre.Pix[do+1] = floatToUint8Trunc(float32(src.Pix[so+1]) * a)
			pre.Pix[do+2] = floatToUint8Trunc(float32(src.Pix[so+2]) * a)
			pre.Pix[do+3] = src.Pix[so+3]
		}
	}
	resized := resizeImageRaw(pre, newWidth, newHeight)
	rw, rh := resized.Bounds().Dx(), resized.Bounds().Dy()
	for y := 0; y < rh; y++ {
		for x := 0; x < rw; x++ {
			o := y*resized.Stride + x*4
			a := float32(resized.Pix[o+3]) / 255.0
			resized.Pix[o+0] = floatToUint8Trunc(float32(resized.Pix[o+0]) / a)
			resized.Pix[o+1] = floatToUint8Trunc(float32(resized.Pix[o+1]) / a)
			resized.Pix[o+2] = floatToUint8Trunc(float32(resized.Pix[o+2]) / a)
		}
	}
	return resized
}

// overlay composites top over bottom at (ox, oy) using standard Porter-Duff
// source-over straight-alpha blending (matching image::imageops::overlay).
func overlay(bottom, top *image.NRGBA, ox, oy int) {
	bw, bh := bottom.Bounds().Dx(), bottom.Bounds().Dy()
	tw, th := top.Bounds().Dx(), top.Bounds().Dy()
	for y := 0; y < th; y++ {
		dy := oy + y
		if dy < 0 || dy >= bh {
			continue
		}
		for x := 0; x < tw; x++ {
			dx := ox + x
			if dx < 0 || dx >= bw {
				continue
			}
			so := y*top.Stride + x*4
			do := dy*bottom.Stride + dx*4
			sa := float64(top.Pix[so+3]) / 255.0
			if sa <= 0 {
				continue
			}
			if sa >= 1 {
				bottom.Pix[do+0] = top.Pix[so+0]
				bottom.Pix[do+1] = top.Pix[so+1]
				bottom.Pix[do+2] = top.Pix[so+2]
				bottom.Pix[do+3] = top.Pix[so+3]
				continue
			}
			da := float64(bottom.Pix[do+3]) / 255.0
			outA := sa + da*(1-sa)
			if outA <= 0 {
				bottom.Pix[do+0], bottom.Pix[do+1], bottom.Pix[do+2], bottom.Pix[do+3] = 0, 0, 0, 0
				continue
			}
			for c := 0; c < 3; c++ {
				sc := float64(top.Pix[so+c]) / 255.0
				dc := float64(bottom.Pix[do+c]) / 255.0
				outC := (sc*sa + dc*da*(1-sa)) / outA
				bottom.Pix[do+c] = unitToByte(outC)
			}
			bottom.Pix[do+3] = unitToByte(outA)
		}
	}
}

func fillNRGBA(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := y*img.Stride + x*4
			img.Pix[o+0] = c.R
			img.Pix[o+1] = c.G
			img.Pix[o+2] = c.B
			img.Pix[o+3] = c.A
		}
	}
	return img
}

func cropNRGBA(src *image.NRGBA, x0, y0, w, h int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		so := (y0+y)*src.Stride + x0*4
		do := y * dst.Stride
		copy(dst.Pix[do:do+w*4], src.Pix[so:so+w*4])
	}
	return dst
}

// contentBounds finds the bounding box of non-transparent pixels in img.
// Mirrors src/icon.rs::content_bounds.
func contentBounds(img *image.NRGBA) (x, y, w, h int, ok bool) {
	bw, bh := img.Bounds().Dx(), img.Bounds().Dy()
	minX, minY := bw, bh
	maxX, maxY := 0, 0
	for py := 0; py < bh; py++ {
		for px := 0; px < bw; px++ {
			if img.Pix[py*img.Stride+px*4+3] > 0 {
				ok = true
				if px < minX {
					minX = px
				}
				if py < minY {
					minY = py
				}
				if px > maxX {
					maxX = px
				}
				if py > maxY {
					maxY = py
				}
			}
		}
	}
	if !ok {
		return 0, 0, 0, 0, false
	}
	return minX, minY, maxX - minX + 1, maxY - minY + 1, true
}

// resizeAsset mirrors src/icon.rs::resize_asset.
func resizeAsset(img *image.NRGBA, targetSize int, scalePercent float32) *image.NRGBA {
	cropped := img
	if x, y, cw, ch, ok := contentBounds(img); ok {
		cropped = cropNRGBA(img, x, y, cw, ch)
	}
	cw, ch := cropped.Bounds().Dx(), cropped.Bounds().Dy()
	maxDim := float32(max(cw, ch))
	scale := (float32(targetSize) * (scalePercent / 100.0)) / maxDim

	newW := int(math.Round(float64(float32(cw) * scale)))
	newH := int(math.Round(float64(float32(ch) * scale)))
	resized := resizeImage(cropped, newW, newH)

	canvas := image.NewNRGBA(image.Rect(0, 0, targetSize, targetSize))
	var offsetX, offsetY int
	if newW > targetSize {
		offsetX = -((newW - targetSize) / 2)
	} else {
		offsetX = (targetSize - newW) / 2
	}
	if newH > targetSize {
		offsetY = -((newH - targetSize) / 2)
	} else {
		offsetY = (targetSize - newH) / 2
	}
	overlay(canvas, resized, offsetX, offsetY)
	return canvas
}

// applyRoundMask mirrors src/icon.rs::apply_round_mask (note: upstream uses
// non-premultiplied Lanczos3 resize here).
func applyRoundMask(img *image.NRGBA, targetSize, margin, radius int) *image.NRGBA {
	innerSize := targetSize - 2*margin
	if innerSize < 0 {
		innerSize = 0
	}
	if radius > innerSize/2 {
		radius = innerSize / 2
	}
	resized := resizeImageRaw(img, innerSize, innerSize)
	out := image.NewNRGBA(image.Rect(0, 0, targetSize, targetSize))
	overlay(out, resized, margin, margin)

	for y := 0; y < targetSize; y++ {
		for x := 0; x < targetSize; x++ {
			if x >= margin+radius && x < targetSize-margin-radius &&
				y >= margin+radius && y < targetSize-margin-radius {
				continue
			}
			var cx, cy int
			switch {
			case x < margin+radius && y < margin+radius:
				cx, cy = margin+radius, margin+radius
			case x >= targetSize-margin-radius && y < margin+radius:
				cx, cy = targetSize-margin-radius, margin+radius
			case x < margin+radius && y >= targetSize-margin-radius:
				cx, cy = margin+radius, targetSize-margin-radius
			case x >= targetSize-margin-radius && y >= targetSize-margin-radius:
				cx, cy = targetSize-margin-radius, targetSize-margin-radius
			default:
				continue
			}
			dx := x - cx
			dy := y - cy
			if dx*dx+dy*dy > radius*radius {
				o := y*out.Stride + x*4
				out.Pix[o+0], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = 0, 0, 0, 0
			}
		}
	}
	return out
}
