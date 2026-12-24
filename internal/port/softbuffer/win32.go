// Copyright 2022 Kirill Chibisov
// SPDX-License-Identifier: MIT
// From softbuffer 0.4.6 src/backends/win32.rs.

// Package softbuffer provides the Win32 surface used by tauri-runtime-wry.
// The event thread serializes paints and Close. The allocator thread owns DC
// creation and disposal. The surface borrows its HWND until Close.
package softbuffer

import (
	"errors"
	"math"
	"runtime"
	"sync"
)

type api struct {
	get, compatible                  func(uintptr) uintptr
	release                          func(uintptr, uintptr)
	deleteDC, deleteBitmap, validate func(uintptr)
	dib                              func(uintptr, *bitmapInfo) (uintptr, *uint32)
	selectObject                     func(uintptr, uintptr) uintptr
	blit                             func(uintptr, uintptr, int32, int32)
	flush                            func() bool
}
type buffer struct {
	dc, bitmap, previous uintptr
	pixels               []uint32
	w, h                 int32
	presented            bool
}

func (b *buffer) drop(a *api) {
	if b == nil {
		return
	}
	// A selected bitmap cannot be deleted. Restore the stock bitmap before
	// DeleteObject, or drop the DC first if restoring the selection fails.
	old := a.selectObject(b.dc, b.previous)
	if old == 0 || old == ^uintptr(0) {
		allocate(func() { a.deleteDC(b.dc) })
		a.deleteBitmap(b.bitmap)
		return
	}
	a.deleteBitmap(b.bitmap)
	allocate(func() { a.deleteDC(b.dc) })
}

var errAllocation = errors.New("softbuffer: GDI allocation failed")
var ErrClosed = errors.New("softbuffer: window or surface closed")
var ErrBusy = errors.New("softbuffer: paint already in progress")
var ErrUnimplemented = errors.New("softbuffer: unimplemented")

func (b *buffer) pixelsSlice() []uint32 {
	if b == nil {
		return nil
	}
	return b.pixels
}

func newBuffer(a *api, windowDC uintptr, w, h int32) (*buffer, error) {
	var dc uintptr
	allocate(func() { dc = a.compatible(windowDC) })
	if dc == 0 {
		return nil, errAllocation
	}
	info := bitmapInfo{Size: 40, Width: w, Height: -h, Planes: 1, Bits: 32, Compression: 3, Masks: [3]uint32{0xff0000, 0xff00, 0xff}}
	bitmap, pixels := a.dib(dc, &info)
	var old uintptr
	if bitmap != 0 && pixels != nil {
		old = a.selectObject(dc, bitmap)
	}
	if old == 0 || old == ^uintptr(0) {
		if bitmap != 0 {
			a.deleteBitmap(bitmap)
		}
		allocate(func() { a.deleteDC(dc) })
		return nil, errAllocation
	}
	return &buffer{dc: dc, bitmap: bitmap, previous: old, w: w, h: h, pixels: pixelSlice(pixels, int(w)*int(h))}, nil
}

type Surface struct{ *owner }
type owner struct {
	a            *api
	window, dc   uintptr
	b            *buffer
	closed, busy bool
}

func (s *Surface) Window() uintptr {
	if s == nil || s.owner == nil || s.closed {
		return 0
	}
	return s.window
}

// Fetch mirrors <Win32Impl as SurfaceInterface<D, W>>::fetch (softbuffer 0.4.6
// src/backends/win32.rs:277), which always returns SoftBufferError::Unimplemented.
func (s *Surface) Fetch() ([]uint32, error) {
	return nil, ErrUnimplemented
}

func (s *Surface) Close() {
	if s == nil || s.owner == nil || s.closed {
		return
	}
	s.closed = true
	if !s.busy {
		s.drop()
	}
}
func (s *Surface) drop() {
	allocate(func() { s.a.release(s.window, s.dc) })
	s.b.drop(s.a)
	s.b = nil
	s.dc = 0
}

type bitmapInfo struct {
	Size          uint32
	Width, Height int32
	Planes, Bits  uint16
	Compression   uint32
	Other         [5]uint32
	Masks         [3]uint32
}

func newSurface(a *api, w uintptr) (*Surface, error) {
	if w == 0 {
		return nil, ErrClosed
	}
	var dc uintptr
	allocate(func() { dc = a.get(w) })
	if dc == 0 {
		return nil, errAllocation
	}
	return &Surface{&owner{a: a, window: w, dc: dc}}, nil
}

// Frame is valid only inside Paint. BufferMut lends memory through Present.
// Reject nested paints and defer disposal until borrowed pixels are returned.
type Frame struct{ *frameState }
type frameState struct {
	s        *Surface
	live     func() bool
	borrowed bool
}

func (s *Surface) Paint(live func() bool, draw func(*Frame) error) error {
	if s.closed || !live() {
		return ErrClosed
	}
	if s.busy {
		return ErrBusy
	}
	s.busy = true
	f := &Frame{&frameState{s: s, live: live}}
	defer func() {
		f.s = nil
		s.busy = false
		if s.closed {
			s.drop()
		}
	}()
	return draw(f)
}
func (f *Frame) valid() bool {
	return f != nil && f.frameState != nil && f.s != nil && !f.s.closed && f.live()
}
func (f *Frame) Resize(w, h uint32) error {
	if !f.valid() {
		return ErrClosed
	}
	if f.borrowed {
		return ErrBusy
	}
	// Bound the image byte count to a DWORD and a Go addressable slice.
	// Never expose a longer slice than a GDI DIB can hold.
	if w == 0 || h == 0 || w > math.MaxInt32 || h > math.MaxInt32 || uint64(w)*uint64(h) > min(uint64(math.MaxUint32), uint64(math.MaxInt))/4 {
		return errors.New("softbuffer: size out of range")
	}
	s := f.s
	if b := s.b; b != nil && b.w == int32(w) && b.h == int32(h) {
		return nil
	}
	b, err := newBuffer(s.a, s.dc, int32(w), int32(h))
	if err != nil {
		return err
	}
	old := s.b
	s.b = b
	old.drop(s.a)
	if !f.valid() {
		return ErrClosed
	}
	return nil
}
func (f *Frame) BufferMut() ([]uint32, error) {
	if !f.valid() {
		return nil, ErrClosed
	}
	if f.borrowed {
		return nil, ErrBusy
	}
	b := f.s.b
	if b == nil {
		return nil, errors.New("softbuffer: resize before drawing")
	}
	// Complete pending GDI reads before writing the DIB again.
	if b.presented && !f.s.a.flush() {
		return nil, errors.New("softbuffer: GdiFlush failed")
	}
	if !f.valid() {
		return nil, ErrClosed
	}
	f.borrowed = true
	return b.pixels, nil
}
// Pixels mirrors <BufferImpl as BufferInterface>::pixels (softbuffer 0.4.6
// src/backends/win32.rs:286). Returns an error instead of panicking when the
// frame is invalid or no buffer has been allocated yet.
func (f *Frame) Pixels() ([]uint32, error) {
	if !f.valid() {
		return nil, ErrClosed
	}
	if f.s.b == nil {
		return nil, errors.New("softbuffer: resize before reading pixels")
	}
	return f.s.b.pixelsSlice(), nil
}

// Age mirrors <BufferImpl as BufferInterface>::age (softbuffer 0.4.6
// src/backends/win32.rs:295): returns 1 if the current buffer has been
// presented, otherwise 0.
func (f *Frame) Age() uint8 {
	if f.valid() && f.s.b != nil && f.s.b.presented {
		return 1
	}
	return 0
}

func (f *Frame) Present() error {
	if !f.valid() {
		return ErrClosed
	}
	if !f.borrowed {
		return errors.New("softbuffer: no buffer")
	}
	s := f.s
	b := s.b
	s.a.blit(s.dc, b.dc, b.w, b.h)
	b.presented = true
	f.borrowed = false
	if !f.valid() {
		return ErrClosed
	}
	s.a.validate(s.window)
	return nil
}

var allocator = sync.OnceValue(func() chan func() {
	commands := make(chan func())
	go func() {
		runtime.LockOSThread()
		for fn := range commands {
			fn()
		}
	}()
	return commands
})

func allocate(fn func()) {
	done := make(chan struct{})
	allocator() <- func() { fn(); close(done) }
	<-done
}
