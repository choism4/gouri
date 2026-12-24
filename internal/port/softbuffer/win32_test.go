// SPDX-License-Identifier: MIT
package softbuffer

import (
	"errors"
	"slices"
	"testing"
	"unsafe"
)

func TestPaintLifetime(t *testing.T) {
	var calls []string
	note := func(s string) { calls = append(calls, s) }
	var selected = map[uintptr]uintptr{}
	var seq uintptr = 10
	var count int
	var fail bool
	live := true
	var pixels []uint32
	a := &api{
		get:        func(w uintptr) uintptr { note("get"); return 1 },
		compatible: func(dc uintptr) uintptr { seq++; selected[seq] = 9; count++; return seq },
		release: func(w, dc uintptr) {
			if w != 42 || dc != 1 {
				panic("wrong release")
			}
			note("release")
		},
		deleteDC: func(dc uintptr) {
			if selected[dc] != 9 {
				panic("bitmap still selected")
			}
			delete(selected, dc)
			count--
		},
		deleteBitmap: func(b uintptr) {
			for _, v := range selected {
				if b == v {
					panic("deleting selected bitmap")
				}
			}
			count--
		},
		dib: func(dc uintptr, i *bitmapInfo) (uintptr, *uint32) {
			if unsafe.Sizeof(*i) != 52 || i.Size != 40 || i.Width != 4 || i.Height >= 0 || i.Planes != 1 || i.Bits != 32 || i.Compression != 3 || i.Masks != [3]uint32{0xff0000, 0xff00, 0xff} {
				t.Fatal(i)
			}
			if fail {
				return 0, nil
			}
			count++
			pixels = make([]uint32, -i.Height*i.Width)
			return dc + 100, &pixels[0]
		},
		selectObject: func(dc, b uintptr) uintptr { old := selected[dc]; selected[dc] = b; return old },
		flush:        func() bool { note("flush"); return true },
		validate:     func(w uintptr) { note("validate") },
		blit: func(dst, src uintptr, w, h int32) {
			if pixels[len(pixels)-1] != 0x123456 || w != 4 || h != 3 || dst != 1 || src != 11 {
				t.Fatal("wrong blit")
			}
			note("blit")
		},
	}
	s, err := newSurface(a, 42)
	if err != nil {
		t.Fatal(err)
	}
	alias := *s
	alive := func() bool { return live }
	var expired Frame
	err = s.Paint(alive, func(f *Frame) error {
		expired = *f
		if _, e := f.BufferMut(); e == nil {
			t.Fatal("unallocated")
		}
		for _, size := range [][2]uint32{{0, 1}, {1, 0}, {1 << 31, 1}, {65536, 65536}} {
			if f.Resize(size[0], size[1]) == nil {
				t.Fatal(size)
			}
		}
		if e := f.Resize(4, 3); e != nil {
			return e
		}
		if e := f.Resize(4, 3); e != nil || seq != 11 {
			t.Fatal("lost buffer")
		}
		p, e := f.BufferMut()
		if e != nil || len(p) != 12 {
			t.Fatal(e)
		}
		p[11] = 0x123456
		if f.Resize(4, 5) != ErrBusy || alias.Paint(alive, nil) != ErrBusy {
			t.Fatal("replaced live pixels")
		}
		return f.Present()
	})
	if err != nil || expired.Resize(4, 3) != ErrClosed {
		t.Fatal(err)
	}
	err = s.Paint(alive, func(f *Frame) error {
		fail = true
		if f.Resize(4, 2) == nil || count != 2 {
			t.Fatal("failed resize leaked")
		}
		p, e := f.BufferMut()
		if e != nil || p[11] != 0x123456 {
			t.Fatal("lost old buffer")
		}
		a.blit = func(uintptr, uintptr, int32, int32) {
			live = false
			alias.Close()
			if count != 2 {
				t.Fatal("released in blit")
			}
			note("destroy")
		}
		return f.Present()
	})
	s.Close()
	if !errors.Is(err, ErrClosed) || count != 0 || !slices.Equal(calls, []string{"get", "blit", "validate", "flush", "destroy", "release"}) {
		t.Fatal(err, count, calls)
	}
}
func TestNoDC(t *testing.T) {
	a := &api{get: func(uintptr) uintptr { return 0 }}
	if _, e := newSurface(a, 0); e != ErrClosed {
		t.Fatal(e)
	}
	if _, e := newSurface(a, 1); e != errAllocation {
		t.Fatal(e)
	}
}

func TestWindowFetchPixelsAndAge(t *testing.T) {
	var seq uintptr = 20
	var selected = map[uintptr]uintptr{}
	var pixels []uint32
	a := &api{
		get:          func(uintptr) uintptr { return 7 },
		compatible:   func(uintptr) uintptr { seq++; selected[seq] = 9; return seq },
		release:      func(uintptr, uintptr) {},
		deleteDC:     func(dc uintptr) { delete(selected, dc) },
		deleteBitmap: func(uintptr) {},
		dib: func(dc uintptr, i *bitmapInfo) (uintptr, *uint32) {
			pixels = make([]uint32, -i.Height*i.Width)
			return dc + 100, &pixels[0]
		},
		selectObject: func(dc, b uintptr) uintptr { old := selected[dc]; selected[dc] = b; return old },
		flush:        func() bool { return true },
		validate:     func(uintptr) {},
		blit:         func(uintptr, uintptr, int32, int32) {},
	}
	var nilSurf *Surface
	if got := nilSurf.Window(); got != 0 {
		t.Fatalf("nil surface Window() = %d, want 0", got)
	}
	s, err := newSurface(a, 99)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Window(); got != 99 {
		t.Fatalf("Window() = %d, want 99", got)
	}
	if _, err := s.Fetch(); !errors.Is(err, ErrUnimplemented) {
		t.Fatalf("Fetch() err = %v, want ErrUnimplemented", err)
	}
	var nilBuf *buffer
	if got := nilBuf.pixelsSlice(); got != nil {
		t.Fatalf("nil buffer pixelsSlice() = %v, want nil", got)
	}
	if err := s.Paint(func() bool { return true }, func(f *Frame) error {
		if _, err := f.Pixels(); err == nil {
			t.Fatal("Pixels() before Resize must error")
		}
		if age := f.Age(); age != 0 {
			t.Fatalf("Age() before Resize = %d, want 0", age)
		}
		if err := f.Resize(2, 2); err != nil {
			return err
		}
		if age := f.Age(); age != 0 {
			t.Fatalf("Age() before Present = %d, want 0", age)
		}
		mut, err := f.BufferMut()
		if err != nil {
			return err
		}
		mut[0] = 0xabcdef
		ro, err := f.Pixels()
		if err != nil || len(ro) != 4 || ro[0] != 0xabcdef {
			t.Fatalf("Pixels() = (%v, %v)", ro, err)
		}
		if err := f.Present(); err != nil {
			return err
		}
		if age := f.Age(); age != 1 {
			t.Fatalf("Age() after Present = %d, want 1", age)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if got := s.Window(); got != 0 {
		t.Fatalf("closed surface Window() = %d, want 0", got)
	}
	var closedFrame Frame
	if _, err := closedFrame.Pixels(); !errors.Is(err, ErrClosed) {
		t.Fatalf("closed Frame.Pixels() err = %v, want ErrClosed", err)
	}
	if age := closedFrame.Age(); age != 0 {
		t.Fatalf("closed Frame.Age() = %d, want 0", age)
	}
}
