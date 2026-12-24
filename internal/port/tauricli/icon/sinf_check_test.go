// SPDX-License-Identifier: Apache-2.0 OR MIT

package icon

import (
	"bufio"
	"encoding/binary"
	"io"
	"math"
	"os"
	"testing"
)

// lanczosOutputSizes lists every target edge length passed to Lanczos3 resize
// across desktop PNG, Appx, ICNS, ICO, Android (regular, foreground, and
// applyRoundMask inner sizes), and iOS outputs.
var lanczosOutputSizes = []int{
	16, 20, 24, 29, 30, 32, 40, 44, 48, 50,
	58, 60, 64, 66, 71, 72, 76, 80, 87, 88,
	89, 96, 107, 108, 120, 128, 132, 142, 144, 150,
	152, 160, 162, 167, 176, 180, 192, 216, 256, 284,
	310, 324, 432, 512, 1024,
}

// TestDumpLanczosSinfArgs writes every unique float32 argument passed to sinf
// when resizing edge lengths 16..1024 to lanczosOutputSizes as raw
// little-endian uint32 bit patterns. Set TAURI_ICON_DUMP_SINF_ARGS to run it.
func TestDumpLanczosSinfArgs(t *testing.T) {
	outPath := os.Getenv("TAURI_ICON_DUMP_SINF_ARGS")
	if outPath == "" {
		t.Skip("TAURI_ICON_DUMP_SINF_ARGS unset")
	}
	const baseSupport float32 = 3.0
	const pi32 float32 = math.Pi
	// |a| <= 3*pi32 (0x4116cbe4): flat bitset per sign avoids Go map/GC overhead.
	const maxMag uint32 = 0x4116cbe4
	const wordsPerSign = (maxMag >> 3) + 1
	seenPos := make([]byte, wordsPerSign)
	seenNeg := make([]byte, wordsPerSign)

	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create %s: %v", outPath, err)
	}
	bw := bufio.NewWriterSize(f, 1<<20)
	var b4 [4]byte
	var count uint64
	emit := func(a float32) {
		bits := math.Float32bits(a)
		mag := bits & 0x7fffffff
		if mag > maxMag {
			// Still emit unconditionally if ever outside bound.
			binary.LittleEndian.PutUint32(b4[:], bits)
			if _, err := bw.Write(b4[:]); err != nil {
				t.Fatalf("write %s: %v", outPath, err)
			}
			count++
			return
		}
		var seen []byte
		if bits&0x80000000 != 0 {
			seen = seenNeg
		} else {
			seen = seenPos
		}
		idx := mag >> 3
		mask := byte(1 << (mag & 7))
		if seen[idx]&mask != 0 {
			return
		}
		seen[idx] |= mask
		binary.LittleEndian.PutUint32(b4[:], bits)
		if _, err := bw.Write(b4[:]); err != nil {
			t.Fatalf("write %s: %v", outPath, err)
		}
		count++
	}
	emitPair := func(x float32) {
		if x == 0 || math.Abs(float64(x)) >= 3.0 {
			return
		}
		emit(noFMA(x * pi32))
		emit(noFMA((x / 3.0) * pi32))
	}
	for inLen := 16; inLen <= 1024; inLen++ {
		for _, outLen := range lanczosOutputSizes {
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
					emitPair((float32(i) - inp) / sratio)
				}
			}
		}
	}
	if err := bw.Flush(); err != nil {
		f.Close()
		t.Fatalf("flush %s: %v", outPath, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", outPath, err)
	}
	if count == 0 {
		t.Fatal("dumped 0 sinf arguments")
	}
	t.Logf("dumped %d unique sinf arguments to %s", count, outPath)
}

// TestCheckSinfAgainstRefFile compares Go sinf bit-for-bit against a binary
// file of little-endian (argBits, refBits) uint32 pairs produced by the
// platform C library's sinf(3). Set TAURI_ICON_CHECK_SINF_PAIRS to run it.
func TestCheckSinfAgainstRefFile(t *testing.T) {
	inPath := os.Getenv("TAURI_ICON_CHECK_SINF_PAIRS")
	if inPath == "" {
		t.Skip("TAURI_ICON_CHECK_SINF_PAIRS unset")
	}
	f, err := os.Open(inPath)
	if err != nil {
		t.Fatalf("open %s: %v", inPath, err)
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 1<<20)
	var rec [8]byte
	var checked, diffs uint64
	for {
		_, err := io.ReadFull(br, rec[:])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read %s after %d records: %v", inPath, checked, err)
		}
		argBits := binary.LittleEndian.Uint32(rec[0:4])
		refBits := binary.LittleEndian.Uint32(rec[4:8])
		a := math.Float32frombits(argBits)
		goBits := math.Float32bits(sinf(a))
		checked++
		if goBits != refBits {
			diffs++
			if diffs <= 20 {
				t.Errorf("sinf(0x%08x [%g]): go=0x%08x ref=0x%08x", argBits, a, goBits, refBits)
			}
		}
	}
	if checked == 0 {
		t.Fatalf("reference file %s contained 0 pairs", inPath)
	}
	t.Logf("sinf check: checked=%d diffs=%d", checked, diffs)
	if diffs != 0 {
		t.Fatalf("sinf mismatch against reference sinf: diffs=%d of checked=%d", diffs, checked)
	}
}
