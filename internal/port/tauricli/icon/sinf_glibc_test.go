//go:build linux && cgo && sinf_glibc_check

// SPDX-License-Identifier: Apache-2.0 OR MIT

package icon

/*
#cgo LDFLAGS: -lm
#include <math.h>
*/
import "C"

import (
	"math"
	"testing"
)

// TestSinfMatchesGlibcOnAllResizeArgs compares every float32 argument produced
// by Lanczos3 resizing edge lengths 16..1024 to all icon output sizes (including
// Android applyRoundMask inner sizes) bit-for-bit between Go's sinf and Linux
// glibc's libm sinf.
func TestSinfMatchesGlibcOnAllResizeArgs(t *testing.T) {
	outSizes := []int{
		16, 20, 24, 29, 30, 32, 40, 44, 48, 50,
		58, 60, 64, 66, 71, 72, 76, 80, 87, 88,
		89, 96, 107, 108, 120, 128, 132, 142, 144, 150,
		152, 160, 162, 167, 176, 180, 192, 216, 256, 284,
		310, 324, 432, 512, 1024,
	}
	const baseSupport float32 = 3.0
	const pi32 float32 = math.Pi
	var checked, diffs uint64
	check := func(a float32) {
		checked++
		goBits := math.Float32bits(sinf(a))
		cBits := math.Float32bits(float32(C.sinf(C.float(a))))
		if goBits != cBits {
			diffs++
			if diffs <= 20 {
				t.Errorf("sinf(0x%08x [%g]): go=0x%08x glibc=0x%08x", math.Float32bits(a), a, goBits, cBits)
			}
		}
	}
	checkPair := func(x float32) {
		if x == 0 || math.Abs(float64(x)) >= 3.0 {
			return
		}
		check(noFMA(x * pi32))
		check(noFMA((x / 3.0) * pi32))
	}
	for inLen := 16; inLen <= 1024; inLen++ {
		for _, outLen := range outSizes {
			if inLen == outLen {
				continue
			}
			ratio := float32(inLen) / float32(outLen)
			sratio := ratio
			if sratio < 1 {
				sratio = 1
			}
			support := baseSupport * sratio
			for outIdx := 0; outIdx < outLen; outIdx++ {
				inp := noFMA((float32(outIdx) + 0.5) * ratio)
				left := int(math.Floor(float64(noFMA(inp - support))))
				if left < 0 {
					left = 0
				} else if left > inLen-1 {
					left = inLen - 1
				}
				right := int(math.Ceil(float64(noFMA(inp + support))))
				if right < left+1 {
					right = left + 1
				} else if right > inLen {
					right = inLen
				}
				inp = noFMA(inp - 0.5)
				for i := left; i < right; i++ {
					checkPair((float32(i) - inp) / sratio)
				}
			}
		}
	}
	t.Logf("sinf glibc check (edges 16..1024 -> %d output sizes): checked=%d diffs=%d", len(outSizes), checked, diffs)
	if diffs != 0 {
		t.Fatalf("sinf mismatch against Linux glibc: diffs=%d of checked=%d", diffs, checked)
	}
}
