//go:build darwin && !ios

package objc

import (
	"runtime"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

// objcSuper mirrors the Objective-C runtime's struct objc_super.
type objcSuper struct {
	receiver   pureobjc.ID
	superClass pureobjc.Class
}

var (
	msgSendSuperUintptrOneID func(*objcSuper, pureobjc.SEL, pureobjc.ID) uintptr
	msgSendSuperBoolOneID    func(*objcSuper, pureobjc.SEL, pureobjc.ID) bool
	msgSendSuperVoidNoArgs   func(*objcSuper, pureobjc.SEL)
)

func bindMsgSendSuper(libObjc uintptr) error {
	fn, err := purego.Dlsym(libObjc, "objc_msgSendSuper")
	if err != nil {
		return err
	}
	purego.RegisterFunc(&msgSendSuperUintptrOneID, fn)
	purego.RegisterFunc(&msgSendSuperBoolOneID, fn)
	purego.RegisterFunc(&msgSendSuperVoidNoArgs, fn)
	return nil
}

// SendSuperUintptrWithID calls the implementation of sel that superCls provides on
// self, i.e. [super sel:arg] from a method defined on a direct subclass of superCls.
//
// Pass the superclass of the class that defines the calling override, never a class
// derived from self: Cocoa isa-swizzles live objects (KVO, accessibility), so self's
// dynamic class may be a runtime subclass of the override's class, and a lookup based
// on it lands back in the override and recurses until the stack overflows.
// purego/objc.SendSuper derives the class from self and is unsafe in overrides.
func SendSuperUintptrWithID(self pureobjc.ID, superCls pureobjc.Class, sel pureobjc.SEL, arg pureobjc.ID) uintptr {
	if self == 0 || superCls == 0 || msgSendSuperUintptrOneID == nil {
		return 0
	}
	sup := &objcSuper{receiver: self, superClass: superCls}
	out := msgSendSuperUintptrOneID(sup, sel, arg)
	runtime.KeepAlive(sup)
	return out
}

// SendSuperBoolWithID is the BOOL-returning variant of SendSuperUintptrWithID.
func SendSuperBoolWithID(self pureobjc.ID, superCls pureobjc.Class, sel pureobjc.SEL, arg pureobjc.ID) bool {
	if self == 0 || superCls == 0 || msgSendSuperBoolOneID == nil {
		return false
	}
	sup := &objcSuper{receiver: self, superClass: superCls}
	out := msgSendSuperBoolOneID(sup, sel, arg)
	runtime.KeepAlive(sup)
	return out
}

// SendSuperVoid is the no-argument, void-returning variant of SendSuperUintptrWithID.
func SendSuperVoid(self pureobjc.ID, superCls pureobjc.Class, sel pureobjc.SEL) {
	if self == 0 || superCls == 0 || msgSendSuperVoidNoArgs == nil {
		return
	}
	sup := &objcSuper{receiver: self, superClass: superCls}
	msgSendSuperVoidNoArgs(sup, sel)
	runtime.KeepAlive(sup)
}
