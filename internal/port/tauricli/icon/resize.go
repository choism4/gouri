// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/icon.rs (resize_image, content_bounds,
// resize_asset, apply_round_mask) and image 0.25.10 src/imageops/sample.rs +
// src/color.rs (Lanczos3 vertical->horizontal with f32 intermediate, Rgba::blend).

package icon

import (
	"image"
	"image/color"
	"math"
)

// noFMA forces an IEEE-754 float32 rounding boundary so the Go compiler cannot
// fuse multiply-add across separate operations (Rust's f32 `*` and `+` do not fuse).
//
//go:noinline
func noFMA(x float32) float32 {
	return x
}

// noFMA64 forces an IEEE-754 float64 rounding boundary so the Go compiler
// cannot fuse multiply-add across separate operations on arm64 vs amd64.
//
//go:noinline
func noFMA64(x float64) float64 {
	return x
}

// sinf targets the Linux (glibc) single-precision sinf(3) result on every OS
// so the same source image produces identical icons everywhere. Upstream Rust's
// f32::sin delegates to each platform's own C library sinf, so on macOS and
// Windows the last bit can differ from upstream (documented as a departure in
// port/ARCHITECTURE.md; against macOS libSystem sinf on [0, 3*pi), 16,882
// values differ by 1 ULP, max 1.86e-9).
//
// The polynomial coefficients and pi/4 quadrant reduction are adapted from
// Stephen L. Moshier's Cephes single-precision sinf; see LICENSE-CEPHES in
// this directory. Special values: +0 -> +0, -0 -> -0, NaN/Inf -> NaN, and
// |x| > 1e6 delegates to float32(math.Sin(float64(x))) to avoid int64 overflow.
func sinf(x float32) float32 {
	if x == 0 {
		return x // preserve sign of -0 and +0
	}
	xf := float64(x)
	if math.IsNaN(xf) || math.IsInf(xf, 0) {
		return float32(math.NaN())
	}
	if math.Abs(xf) > 1e6 {
		return float32(math.Sin(xf))
	}
	sign := 1.0
	if xf < 0 {
		sign = -1.0
		xf = -xf
	}
	const fopi = 1.2732395447351628 // 4 / pi
	j := int(xf * fopi)
	if j&1 != 0 {
		j++
	}
	y := float64(j)
	j &= 7
	if j > 3 {
		sign = -sign
		j -= 4
	}
	const pio4 = 0.785398163397448309615660845819875721
	z := noFMA64(xf - noFMA64(y*pio4))
	z2 := noFMA64(z * z)
	var r float64
	if j == 1 || j == 2 {
		p := noFMA64(noFMA64(2.443315711809948e-5*z2) - 1.388731625493765e-3)
		p = noFMA64(noFMA64(p*z2) + 4.166664568298827e-2)
		r = noFMA64(noFMA64(noFMA64(noFMA64(p*z2)*z2)-noFMA64(0.5*z2)) + 1.0)
	} else {
		p := noFMA64(noFMA64(-1.9515295891e-4*z2) + 8.3321608736e-3)
		p = noFMA64(noFMA64(p*z2) - 1.6666654611e-1)
		r = noFMA64(noFMA64(noFMA64(p*z2)*z) + z)
	}
	return float32(sign * r)
}

func sinc(t float32) float32 {
	const pi32 float32 = math.Pi
	a := noFMA(t * pi32)
	if t == 0 {
		return 1
	}
	return sinf(a) / a
}

// lanczos3Kernel matches image::imageops::sample::lanczos3_kernel (support 3.0).
func lanczos3Kernel(x float32) float32 {
	if math.Abs(float64(x)) < 3.0 {
		return sinc(x) * sinc(x/3.0)
	}
	return 0
}

// clampRoundByte matches image 0.25.10 FloatNearest(clamp(v, 0.0, 255.0)).to_u8().
func clampRoundByte(v float32) uint8 {
	if v < 0 {
		v = 0
	} else if v > 255 {
		v = 255
	}
	return uint8(math.Round(float64(v)))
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
// image 0.25.10 image::imageops::resize(..., FilterType::Lanczos3):
// identity short-circuit, vertical_sample into an unclamped float32 buffer
// (Rgba32FImage), then horizontal_sample clamping to [0, 255] with FloatNearest.
func resizeImageRaw(src *image.NRGBA, newWidth, newHeight int) *image.NRGBA {
	if newWidth <= 0 || newHeight <= 0 {
		return image.NewNRGBA(image.Rect(0, 0, max(newWidth, 0), max(newHeight, 0)))
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw == 0 || sh == 0 {
		return image.NewNRGBA(image.Rect(0, 0, newWidth, newHeight))
	}
	// Identity short-circuit matches image 0.25.10 src/imageops/sample.rs:984-988.
	if newWidth == sw && newHeight == sh {
		return cropNRGBA(src, 0, 0, sw, sh)
	}
	tmp := verticalSampleF32(src, newHeight)
	return horizontalSampleFromF32(tmp, sw, newHeight, newWidth)
}

// verticalSampleF32 matches image 0.25.10 src/imageops/sample.rs::vertical_sample,
// keeping full unclamped float32 precision in the intermediate Rgba32FImage.
func verticalSampleF32(src *image.NRGBA, newHeight int) []float32 {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	out := make([]float32, w*newHeight*4)

	ratio := float32(h) / float32(newHeight)
	sratio := ratio
	if sratio < 1 {
		sratio = 1
	}
	const baseSupport float32 = 3.0
	support := baseSupport * sratio
	weights := make([]float32, 0, int(math.Ceil(float64(support*2)))+2)

	for outy := 0; outy < newHeight; outy++ {
		inputy := noFMA((float32(outy) + 0.5) * ratio)

		left := int(math.Floor(float64(noFMA(inputy - support))))
		if left < 0 {
			left = 0
		} else if left > h-1 {
			left = h - 1
		}
		right := int(math.Ceil(float64(noFMA(inputy + support))))
		if right < left+1 {
			right = left + 1
		} else if right > h {
			right = h
		}
		inputy = noFMA(inputy - 0.5)

		weights = weights[:0]
		var sum float32
		for i := left; i < right; i++ {
			wt := lanczos3Kernel((float32(i) - inputy) / sratio)
			weights = append(weights, wt)
			sum = noFMA(sum + wt)
		}
		for i := range weights {
			weights[i] /= sum
		}

		dstRow := outy * w * 4
		for x := 0; x < w; x++ {
			var t0, t1, t2, t3 float32
			srcX := (bounds.Min.X + x) * 4
			for j, wt := range weights {
				off := (left+j)*src.Stride + srcX
				t0 = noFMA(t0 + noFMA(float32(src.Pix[off+0])*wt))
				t1 = noFMA(t1 + noFMA(float32(src.Pix[off+1])*wt))
				t2 = noFMA(t2 + noFMA(float32(src.Pix[off+2])*wt))
				t3 = noFMA(t3 + noFMA(float32(src.Pix[off+3])*wt))
			}
			dstOff := dstRow + x*4
			out[dstOff+0] = t0
			out[dstOff+1] = t1
			out[dstOff+2] = t2
			out[dstOff+3] = t3
		}
	}
	return out
}

// horizontalSampleFromF32 matches image 0.25.10 src/imageops/sample.rs::horizontal_sample,
// clamping each channel to [0.0, 255.0] and rounding with FloatNearest only at output.
func horizontalSampleFromF32(src []float32, w, h, newWidth int) *image.NRGBA {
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
		inputx := noFMA((float32(outx) + 0.5) * ratio)

		left := int(math.Floor(float64(noFMA(inputx - support))))
		if left < 0 {
			left = 0
		} else if left > w-1 {
			left = w - 1
		}
		right := int(math.Ceil(float64(noFMA(inputx + support))))
		if right < left+1 {
			right = left + 1
		} else if right > w {
			right = w
		}
		inputx = noFMA(inputx - 0.5)

		weights = weights[:0]
		var sum float32
		for i := left; i < right; i++ {
			wt := lanczos3Kernel((float32(i) - inputx) / sratio)
			weights = append(weights, wt)
			sum = noFMA(sum + wt)
		}
		for i := range weights {
			weights[i] /= sum
		}

		for y := 0; y < h; y++ {
			var t0, t1, t2, t3 float32
			srcRow := y * w * 4
			for j, wt := range weights {
				off := srcRow + (left+j)*4
				t0 = noFMA(t0 + noFMA(src[off+0]*wt))
				t1 = noFMA(t1 + noFMA(src[off+1]*wt))
				t2 = noFMA(t2 + noFMA(src[off+2]*wt))
				t3 = noFMA(t3 + noFMA(src[off+3]*wt))
			}
			dstOff := y*out.Stride + outx*4
			out.Pix[dstOff+0] = clampRoundByte(t0)
			out.Pix[dstOff+1] = clampRoundByte(t1)
			out.Pix[dstOff+2] = clampRoundByte(t2)
			out.Pix[dstOff+3] = clampRoundByte(t3)
		}
	}
	return out
}

// resizeImage mirrors src/icon.rs::resize_image: premultiply alpha (truncating
// to uint8), resize with Lanczos3, then demultiply alpha (NaN -> 0, +Inf -> 255,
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

// overlay composites top over bottom at (ox, oy) matching image 0.25.10
// image::imageops::overlay + Rgba::blend (src/color.rs:868-928): float32
// straight-alpha Porter-Duff source-over, truncating `255.0 * out` to uint8.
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
			if top.Pix[so+3] == 0 {
				continue
			}
			if top.Pix[so+3] == 255 {
				bottom.Pix[do+0] = top.Pix[so+0]
				bottom.Pix[do+1] = top.Pix[so+1]
				bottom.Pix[do+2] = top.Pix[so+2]
				bottom.Pix[do+3] = top.Pix[so+3]
				continue
			}
			const maxT float32 = 255.0
			bgR := float32(bottom.Pix[do+0]) / maxT
			bgG := float32(bottom.Pix[do+1]) / maxT
			bgB := float32(bottom.Pix[do+2]) / maxT
			bgA := float32(bottom.Pix[do+3]) / maxT
			fgR := float32(top.Pix[so+0]) / maxT
			fgG := float32(top.Pix[so+1]) / maxT
			fgB := float32(top.Pix[so+2]) / maxT
			fgA := float32(top.Pix[so+3]) / maxT

			alphaFinal := noFMA(noFMA(bgA+fgA) - noFMA(bgA*fgA))
			if alphaFinal == 0 {
				continue
			}
			bgRA := noFMA(bgR * bgA)
			bgGA := noFMA(bgG * bgA)
			bgBA := noFMA(bgB * bgA)
			fgRA := noFMA(fgR * fgA)
			fgGA := noFMA(fgG * fgA)
			fgBA := noFMA(fgB * fgA)
			invFgA := noFMA(1.0 - fgA)
			outR := noFMA(fgRA+noFMA(bgRA*invFgA)) / alphaFinal
			outG := noFMA(fgGA+noFMA(bgGA*invFgA)) / alphaFinal
			outB := noFMA(fgBA+noFMA(bgBA*invFgA)) / alphaFinal

			bottom.Pix[do+0] = floatToUint8Trunc(maxT * outR)
			bottom.Pix[do+1] = floatToUint8Trunc(maxT * outG)
			bottom.Pix[do+2] = floatToUint8Trunc(maxT * outB)
			bottom.Pix[do+3] = floatToUint8Trunc(maxT * alphaFinal)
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
