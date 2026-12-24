// Copyright (c) 1999-2022, Arm Limited.
// SPDX-License-Identifier: MIT
//
// Translated from ARM optimized-routines single-precision sinf (as used by
// Linux glibc sysdeps/ieee754/flt-32/{s_sinf.c,s_sincosf.h,s_sincosf_data.c,
// sincosf_poly.h}); see LICENSE-ARM-OPTIMIZED-ROUTINES in this directory.
//
// Target: matches Linux (glibc) sinf(3) bit-for-bit on every OS so the same
// source image produces identical icons everywhere. Upstream Rust's f32::sin
// delegates to each platform's own C library sinf, so on macOS and Windows
// the last bit can differ from upstream (documented as a departure in
// port/ARCHITECTURE.md).

package icon

import "math"

// noFMA64 forces an IEEE-754 float64 rounding boundary so the Go compiler
// cannot fuse multiply-add across separate operations on arm64 vs amd64.
//
//go:noinline
func noFMA64(x float64) float64 {
	return x
}

type sincosPoly struct {
	sign           [4]float64
	hpiInv         float64
	hpi            float64
	c0, c1, c2, c3 float64
	c4             float64
	s1, s2, s3     float64
}

var sincosfTable = [2]sincosPoly{
	{
		sign:   [4]float64{1.0, -1.0, -1.0, 1.0},
		hpiInv: 0x1.45f306dc9c883p+23,
		hpi:    0x1.921fb54442d18p0,
		c0:     0x1p0,
		c1:     -0x1.ffffffd0c621cp-2,
		c2:     0x1.55553e1068f19p-5,
		c3:     -0x1.6c087e89a359dp-10,
		c4:     0x1.99343027bf8c3p-16,
		s1:     -0x1.555545995a603p-3,
		s2:     0x1.1107605230bc4p-7,
		s3:     -0x1.994eb3774cf24p-13,
	},
	{
		sign:   [4]float64{1.0, -1.0, -1.0, 1.0},
		hpiInv: 0x1.45f306dc9c883p+23,
		hpi:    0x1.921fb54442d18p0,
		c0:     -0x1p0,
		c1:     0x1.ffffffd0c621cp-2,
		c2:     -0x1.55553e1068f19p-5,
		c3:     0x1.6c087e89a359dp-10,
		c4:     -0x1.99343027bf8c3p-16,
		s1:     -0x1.555545995a603p-3,
		s2:     0x1.1107605230bc4p-7,
		s3:     -0x1.994eb3774cf24p-13,
	},
}

// Table with 4/PI to 192 bit precision (8 new bits per entry).
var invPIO4 = [24]uint32{
	0xa2, 0xa2f9, 0xa2f983, 0xa2f9836e,
	0xf9836e4e, 0x836e4e44, 0x6e4e4415, 0x4e441529,
	0x441529fc, 0x1529fc27, 0x29fc2757, 0xfc2757d1,
	0x2757d1f5, 0x57d1f534, 0xd1f534dd, 0xf534ddc0,
	0x34ddc0db, 0xddc0db62, 0xc0db6295, 0xdb629599,
	0x6295993c, 0x95993c43, 0x993c4390, 0x3c439041,
}

const (
	sinfPI63  float64 = 0x1.921fb54442d18p-62 // 2*PI * 2^-64
	sinfPIO4  float32 = 0x1.921fb6p-1
	sinfTiny  float32 = 0x1p-12
	sinfFast  float32 = 120.0
	sinfInf32 uint32  = 0x7f800000
)

func absTop12(x float32) uint32 {
	return (math.Float32bits(x) >> 20) & 0x7ff
}

func sinfPoly(x, x2 float64, p *sincosPoly, n uint32) float32 {
	if n&1 == 0 {
		x3 := noFMA64(x * x2)
		s1 := noFMA64(p.s2 + noFMA64(x2*p.s3))
		x7 := noFMA64(x3 * x2)
		s := noFMA64(x + noFMA64(x3*p.s1))
		return float32(noFMA64(s + noFMA64(x7*s1)))
	}
	x4 := noFMA64(x2 * x2)
	c2 := noFMA64(p.c3 + noFMA64(x2*p.c4))
	c1 := noFMA64(p.c0 + noFMA64(x2*p.c1))
	x6 := noFMA64(x4 * x2)
	c := noFMA64(c1 + noFMA64(x4*p.c2))
	return float32(noFMA64(c + noFMA64(x6*c2)))
}

func reduceFast(x float64, p *sincosPoly) (float64, uint32) {
	r := noFMA64(x * p.hpiInv)
	n := (int32(r) + 0x800000) >> 24
	return noFMA64(x - noFMA64(float64(n)*p.hpi)), uint32(n)
}

func reduceLarge(xi uint32) (float64, uint32) {
	base := (xi >> 26) & 15
	shift := (xi >> 23) & 7
	xi = (xi & 0xffffff) | 0x800000
	xi <<= shift

	// Match C unsigned 32-bit multiply for xi * arr[0].
	res0 := uint64(xi * invPIO4[base])
	res1 := uint64(xi) * uint64(invPIO4[base+4])
	res2 := uint64(xi) * uint64(invPIO4[base+8])
	res0 = (res2 >> 32) | (res0 << 32)
	res0 += res1

	n := (res0 + (uint64(1) << 61)) >> 62
	res0 -= n << 62
	x := float64(int64(res0))
	return noFMA64(x * sinfPI63), uint32(n)
}

// sinf matches Linux glibc's single-precision sinf(3).
// Special values: +0 -> +0, -0 -> -0, NaN/Inf -> NaN, large finite arguments
// reduced via 192-bit 4/pi fixed-point arithmetic (reduceLarge).
func sinf(y float32) float32 {
	x := float64(y)
	p := &sincosfTable[0]
	top := absTop12(y)

	if top < absTop12(sinfPIO4) {
		if top < absTop12(sinfTiny) {
			return y // preserves +0, -0, and subnormals
		}
		return sinfPoly(x, noFMA64(x*x), p, 0)
	}
	if top < absTop12(sinfFast) {
		xr, n := reduceFast(x, p)
		s := p.sign[n&3]
		if n&2 != 0 {
			p = &sincosfTable[1]
		}
		return sinfPoly(noFMA64(xr*s), noFMA64(xr*xr), p, n)
	}
	if top < (sinfInf32 >> 20) {
		xi := math.Float32bits(y)
		sign := xi >> 31
		xr, n := reduceLarge(xi)
		idx := n + sign
		s := p.sign[idx&3]
		if idx&2 != 0 {
			p = &sincosfTable[1]
		}
		return sinfPoly(noFMA64(xr*s), noFMA64(xr*xr), p, n)
	}
	return y - y // NaN for NaN, +Inf, -Inf (__math_invalidf)
}
