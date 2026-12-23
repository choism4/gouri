//go:build darwin && !ios

package objc

import (
	"sync/atomic"
	"testing"

	pureobjc "github.com/ebitengine/purego/objc"
)

// Cocoa routinely isa-swizzles live views (KVO "NSKVONotifying_*", accessibility),
// so an object's dynamic class can be a runtime subclass of the class that defines
// an override. A super call that derives the superclass from the receiver's
// dynamic class then lands back in the override and recurses until the stack
// overflows (GouriWKWebView drag-and-drop crash). The override must reach the
// defining class's superclass regardless of isa.
func TestSendSuperIgnoresDynamicSubclass(t *testing.T) {
	if err := LoadFrameworks(); err != nil {
		t.Fatalf("LoadFrameworks: %v", err)
	}
	sel := Sel("gouriSuperProbe:")

	base, err := pureobjc.RegisterClass("GouriSuperProbeBase", Class("NSObject"), nil, nil,
		[]pureobjc.MethodDef{{
			Cmd: sel,
			Fn: func(self pureobjc.ID, cmd pureobjc.SEL, arg pureobjc.ID) uintptr {
				return uintptr(arg) + 7
			},
		}})
	if err != nil {
		t.Fatalf("register base: %v", err)
	}

	var overrideCalls atomic.Int32
	override, err := pureobjc.RegisterClass("GouriSuperProbeOverride", base, nil, nil,
		[]pureobjc.MethodDef{{
			Cmd: sel,
			Fn: func(self pureobjc.ID, cmd pureobjc.SEL, arg pureobjc.ID) uintptr {
				if overrideCalls.Add(1) > 1 {
					return 0 // recursion detected; stop before the stack overflows
				}
				return SendSuperUintptrWithID(self, base, cmd, arg)
			},
		}})
	if err != nil {
		t.Fatalf("register override: %v", err)
	}

	// Stand-in for the runtime subclass Cocoa installs on a live object.
	dynamic, err := pureobjc.RegisterClass("GouriSuperProbeDynamic", override, nil, nil, nil)
	if err != nil {
		t.Fatalf("register dynamic subclass: %v", err)
	}

	obj := pureobjc.ID(dynamic).Send(Sel("alloc")).Send(Sel("init"))
	defer Release(obj)

	got := pureobjc.Send[uintptr](obj, sel, pureobjc.ID(35))
	if calls := overrideCalls.Load(); calls != 1 {
		t.Fatalf("override ran %d times; super call re-entered the override", calls)
	}
	if got != 42 {
		t.Fatalf("super result = %d, want 42 (base implementation)", got)
	}

	// Bool-returning variant used by performDragOperation:.
	boolSel := Sel("gouriSuperProbeBool:")
	boolBase, err := pureobjc.RegisterClass("GouriSuperProbeBoolBase", Class("NSObject"), nil, nil,
		[]pureobjc.MethodDef{{
			Cmd: boolSel,
			Fn:  func(self pureobjc.ID, cmd pureobjc.SEL, arg pureobjc.ID) bool { return arg == 1 },
		}})
	if err != nil {
		t.Fatalf("register bool base: %v", err)
	}
	var boolCalls atomic.Int32
	boolOverride, err := pureobjc.RegisterClass("GouriSuperProbeBoolOverride", boolBase, nil, nil,
		[]pureobjc.MethodDef{{
			Cmd: boolSel,
			Fn: func(self pureobjc.ID, cmd pureobjc.SEL, arg pureobjc.ID) bool {
				if boolCalls.Add(1) > 1 {
					return false
				}
				return SendSuperBoolWithID(self, boolBase, cmd, arg)
			},
		}})
	if err != nil {
		t.Fatalf("register bool override: %v", err)
	}
	boolDynamic, err := pureobjc.RegisterClass("GouriSuperProbeBoolDynamic", boolOverride, nil, nil, nil)
	if err != nil {
		t.Fatalf("register bool dynamic subclass: %v", err)
	}
	boolObj := pureobjc.ID(boolDynamic).Send(Sel("alloc")).Send(Sel("init"))
	defer Release(boolObj)
	if !pureobjc.Send[bool](boolObj, boolSel, pureobjc.ID(1)) || boolCalls.Load() != 1 {
		t.Fatalf("bool super call: calls=%d", boolCalls.Load())
	}
}
