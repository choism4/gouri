//go:build darwin && !ios

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in muda: appKit on top of the Objective-C runtime, and the two classes of upstream,
// src/platform_impl/macos/mod.rs (MudaMenuDelegate) and ns_menu_item.rs (MudaMenuItem).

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
)

// New returns the backend of this process.
func New() (*Backend, error) {
	backendOnce.Do(func() {
		if errBackend = objc.LoadFrameworks(); errBackend != nil {
			return
		}
		b := newBackend(realAppKit{})
		if errBackend = registerClasses(b, "", pureobjc.GetProtocol); errBackend == nil {
			backend = b
		}
	})
	return backend, errBackend
}

// registerClasses defines the two classes. dealloc of the superclass has to run after the Go part, which
// is where define_class! drops the instance variables.
//
// A protocol that no loaded image carries is left out, as objc2 does. The tests give the names a suffix, since a
// process can have each class once.
func registerClasses(b *Backend, suffix string, lookup func(string) *pureobjc.Protocol) error {
	menuItem, object := objc.Class("NSMenuItem"), objc.Class("NSObject")
	action := func(fn func(id)) func(pureobjc.ID, pureobjc.SEL, pureobjc.ID) {
		return func(self pureobjc.ID, _ pureobjc.SEL, _ pureobjc.ID) {
			objc.AutoreleasePool(func() { fn(id(self)) })
		}
	}
	if _, err := pureobjc.RegisterClass(classMenuItem+suffix, menuItem, nil, nil, []pureobjc.MethodDef{
		{Cmd: objc.Sel(string(selCustomAction)), Fn: action(b.nativeCustomAction)},
		{Cmd: objc.Sel(string(selCustomShowAboutPanel)), Fn: action(b.nativeCustomShowAboutPanel)},
		{Cmd: objc.Sel("dealloc"), Fn: func(self pureobjc.ID, dealloc pureobjc.SEL) {
			b.nativeMenuItemDealloc(id(self))
			objc.SendSuperVoid(self, menuItem, dealloc)
		}},
	}); err != nil {
		return fmt.Errorf("register %s: %w", classMenuItem, err)
	}
	var protocols []*pureobjc.Protocol
	if p := lookup("NSMenuDelegate"); p != nil {
		protocols = append(protocols, p)
	}
	if _, err := pureobjc.RegisterClass(classMenuDelegate+suffix, object, protocols, nil, []pureobjc.MethodDef{
		{Cmd: objc.Sel("dealloc"), Fn: func(self pureobjc.ID, dealloc pureobjc.SEL) {
			b.nativeMenuDelegateDealloc(id(self))
			objc.SendSuperVoid(self, object, dealloc)
		}},
	}); err != nil {
		return fmt.Errorf("register %s: %w", classMenuDelegate, err)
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

// goString keeps NUL, which UTF8String does not.
func (realAppKit) goString(o id) (string, bool) {
	if o == 0 {
		return "", false
	}
	const utf8 = uintptr(4)
	return string(objc.GoBytes(pureobjc.ID(o).Send(objc.Sel("dataUsingEncoding:"), utf8))), true
}

// nsString also takes strings that are not UTF-8, which Rust has none of. NSString would be nil.
func nsString(s string) pureobjc.ID { return objc.NSString(strings.ToValidUTF8(s, "\uFFFD")) }

func arguments(args []any) []any {
	out := make([]any, len(args))
	for i, arg := range args {
		switch arg := arg.(type) {
		case id:
			out[i] = pureobjc.ID(arg)
		case sel:
			if out[i] = pureobjc.SEL(0); arg != "" {
				out[i] = objc.Sel(string(arg))
			}
		case string:
			out[i] = nsString(arg)
		case []byte:
			out[i] = objc.NSData(arg)
		case nsPoint:
			out[i] = objc.NSMakePoint(arg.x, arg.y)
		case nsSize:
			out[i] = objc.NSMakeSize(arg.width, arg.height)
		case nsRange:
			out[i] = objc.NSRange{Location: uintptr(arg.location), Length: uintptr(arg.length)}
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
func (realAppKit) sendBool(to id, s sel, args ...any) bool     { return send[bool](to, s, args) }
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
