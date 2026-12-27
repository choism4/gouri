//go:build darwin && !ios

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in tray-icon: appKit on top of the Objective-C runtime, and the class TaoTrayTarget of
// src/platform_impl/macos/mod.rs.

package macos

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

var (
	backendOnce sync.Once
	backend     *Backend
	errBackend  error

	cgMainDisplayID     func() uint32
	cgDisplayPixelsHigh func(display uint32) uint
)

// New returns the backend of this process.
func New() (*Backend, error) {
	backendOnce.Do(func() {
		if errBackend = objc.LoadFrameworks(); errBackend != nil {
			return
		}
		var coreGraphics uintptr
		coreGraphics, errBackend = purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics",
			purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if errBackend != nil {
			return
		}
		purego.RegisterLibFunc(&cgMainDisplayID, coreGraphics, "CGMainDisplayID")
		purego.RegisterLibFunc(&cgDisplayPixelsHigh, coreGraphics, "CGDisplayPixelsHigh")

		b := newBackend(realAppKit{})
		if errBackend = registerClass(b); errBackend == nil {
			backend = b
		}
	})
	return backend, errBackend
}

// registerClass defines TaoTrayTarget. dealloc of the superclass has to run after the Go part, which is
// where define_class! drops the instance variables.
func registerClass(b *Backend) error {
	view := objc.Class("NSView")
	methods := []pureobjc.MethodDef{
		{Cmd: objc.Sel("updateTrackingAreas"), Fn: func(self pureobjc.ID, _ pureobjc.SEL) {
			objc.AutoreleasePool(func() { b.nativeUpdateTrackingAreas(id(self)) })
		}},
		{Cmd: objc.Sel("dealloc"), Fn: func(self pureobjc.ID, dealloc pureobjc.SEL) {
			b.nativeDealloc(id(self))
			objc.SendSuperVoid(self, view, dealloc)
		}},
	}
	for _, name := range []sel{"mouseDown:", "mouseUp:", "rightMouseDown:", "rightMouseUp:", "otherMouseDown:",
		"otherMouseUp:", "mouseEntered:", "mouseExited:", "mouseMoved:"} {
		methods = append(methods, pureobjc.MethodDef{Cmd: objc.Sel(string(name)), Fn: func(self pureobjc.ID, _ pureobjc.SEL, event pureobjc.ID) {
			objc.AutoreleasePool(func() { b.nativeMouse(id(self), name, id(event)) })
		}})
	}
	if _, err := pureobjc.RegisterClass(classTrayTarget, view, nil, nil, methods); err != nil {
		return fmt.Errorf("register %s: %w", classTrayTarget, err)
	}
	return nil
}

type realAppKit struct{}

func (realAppKit) isMainThread() bool     { return objc.IsMainThread() }
func (realAppKit) dispatchMain(fn func()) { objc.DispatchMainAsync(fn) }
func (realAppKit) pool(fn func())         { objc.AutoreleasePool(fn) }
func (realAppKit) class(name string) id   { return id(objc.Class(name)) }
func (realAppKit) retain(o id)            { objc.Retain(pureobjc.ID(o)) }
func (realAppKit) release(o id)           { objc.Release(pureobjc.ID(o)) }

func (realAppKit) constant(symbol string) id {
	address, err := purego.Dlsym(purego.RTLD_DEFAULT, symbol)
	if err != nil {
		return 0
	}
	return **(**id)(unsafe.Pointer(&address))
}

func (realAppKit) superUpdateTrackingAreas(view id) {
	objc.SendSuperVoid(pureobjc.ID(view), objc.Class("NSView"), objc.Sel("updateTrackingAreas"))
}

func (realAppKit) mainDisplayPixelsHigh() int { return int(cgDisplayPixelsHigh(cgMainDisplayID())) }

func arguments(args []any) []any {
	out := make([]any, len(args))
	for i, arg := range args {
		switch arg := arg.(type) {
		case id:
			out[i] = pureobjc.ID(arg)
		case string:
			// NSString is nil for what is not UTF-8. Rust has no such strings.
			out[i] = objc.NSString(strings.ToValidUTF8(arg, "\uFFFD"))
		case []byte:
			out[i] = objc.NSData(arg)
		case nsSize:
			out[i] = objc.NSMakeSize(arg.width, arg.height)
		case nsRect:
			out[i] = objc.NSMakeRect(arg.origin.x, arg.origin.y, arg.size.width, arg.size.height)
		default:
			out[i] = arg // bool, int, uint64, float64
		}
	}
	return out
}

func send[T any](to id, s sel, args []any) T {
	return pureobjc.Send[T](pureobjc.ID(to), objc.Sel(string(s)), arguments(args)...)
}

func (realAppKit) send(to id, s sel, args ...any) id           { return id(send[pureobjc.ID](to, s, args)) }
func (realAppKit) sendInt(to id, s sel, args ...any) int       { return send[int](to, s, args) }
func (realAppKit) sendFloat(to id, s sel, args ...any) float64 { return send[float64](to, s, args) }
func (realAppKit) sendPoint(to id, s sel, args ...any) nsPoint {
	p := send[objc.NSPoint](to, s, args)
	return nsPoint{p.X, p.Y}
}
func (realAppKit) sendSize(to id, s sel, args ...any) nsSize {
	z := send[objc.NSSize](to, s, args)
	return nsSize{z.Width, z.Height}
}
func (realAppKit) sendRect(to id, s sel, args ...any) nsRect {
	r := send[objc.NSRect](to, s, args)
	return nsRect{nsPoint{r.Origin.X, r.Origin.Y}, nsSize{r.Size.Width, r.Size.Height}}
}
