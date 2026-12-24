// Copyright 2019-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream, where the objc2 crates do this: the real calls behind MacOSLiquidGlassSys and
// MacOSVibrancySys, and the classes of ns_glass_effect_view_tagged.rs and
// ns_visual_effect_view_tagged.rs. No decision is made here.

//go:build darwin && !ios

package windowvibrancy

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

type appKit struct{}

// NativeLiquidGlass returns the real AppKit. Nothing is loaded before its first use.
func NativeLiquidGlass() MacOSLiquidGlassSys { return appKit{} }

// NativeVibrancy returns the real AppKit. Nothing is loaded before its first use.
func NativeVibrancy() MacOSVibrancySys { return appKit{} }

func get[T any](to uintptr, sel string, args ...any) T {
	return pureobjc.Send[T](pureobjc.ID(to), objc.Sel(sel), args...)
}

func send(to uintptr, sel string, args ...any) uintptr {
	return uintptr(get[pureobjc.ID](to, sel, args...))
}

func class(name string) uintptr { return uintptr(objc.Class(name)) }

func native(r NSRect) objc.NSRect { return objc.NSMakeRect(r.X, r.Y, r.Width, r.Height) }

// runtimeFunctions are what purego/objc does not have. appKitVersion is the address of
// NSAppKitVersionNumber.
var runtimeFunctions = sync.OnceValue(func() (f struct {
	set           func(object, key, value, policy uintptr)
	get           func(object, key uintptr) uintptr
	appKitVersion uintptr
}) {
	if objc.LoadFrameworks() != nil {
		return f // no class is found either
	}
	purego.RegisterLibFunc(&f.set, purego.RTLD_DEFAULT, "objc_setAssociatedObject")
	purego.RegisterLibFunc(&f.get, purego.RTLD_DEFAULT, "objc_getAssociatedObject")
	f.appKitVersion, _ = purego.Dlsym(purego.RTLD_DEFAULT, "NSAppKitVersionNumber")
	return f
})

// The runtime compares the address of a key, not its text.
var movedContentKey, backgroundViewKey byte

func associationKey(key string) uintptr {
	switch key {
	case MovedContentKey:
		return uintptr(unsafe.Pointer(&movedContentKey))
	case BackgroundViewKey:
		return uintptr(unsafe.Pointer(&backgroundViewKey))
	}
	panic("windowvibrancy: unknown association key " + key)
}

func (appKit) SetAssociatedObject(object uintptr, key string, value, policy uintptr) {
	runtimeFunctions().set(object, associationKey(key), value, policy)
}
func (appKit) GetAssociatedObject(object uintptr, key string) uintptr {
	return runtimeFunctions().get(object, associationKey(key))
}

func (appKit) IsMainThread() bool { return objc.IsMainThread() }
func (appKit) AppKitVersion() float64 {
	address := runtimeFunctions().appKitVersion
	if address == 0 {
		return 0
	}
	return **(**float64)(unsafe.Pointer(&address))
}
func (appKit) Retain(object uintptr)  { objc.Retain(pureobjc.ID(object)) }
func (appKit) Release(object uintptr) { objc.Release(pureobjc.ID(object)) }

func (appKit) ColorRGBA(r, g, b, a float64) uintptr {
	return send(class("NSColor"), "colorWithRed:green:blue:alpha:", r, g, b, a)
}
func (appKit) WindowBackgroundColor() uintptr {
	return send(class("NSColor"), "windowBackgroundColor")
}

func (appKit) InitBox(bounds NSRect) uintptr {
	return send(send(class("NSBox"), "alloc"), "initWithFrame:", native(bounds))
}
func (appKit) SetBoxType(box uintptr, t uint64)          { send(box, "setBoxType:", t) }
func (appKit) SetTransparent(box uintptr, on bool)       { send(box, "setTransparent:", on) }
func (appKit) SetBorderWidth(box uintptr, width float64) { send(box, "setBorderWidth:", width) }
func (appKit) SetFillColor(box, color uintptr)           { send(box, "setFillColor:", color) }

// glassViews are the ivars of the live NSGlassEffectViewTagged. Main thread only.
var glassViews = map[uintptr]*GlassEffectViewTagged{}

// glassClass is 0 before macOS 26, which has no NSGlassEffectView.
var glassClass = sync.OnceValue(func() pureobjc.Class {
	super := objc.Class("NSGlassEffectView")
	if super == 0 {
		return 0
	}
	cls, err := pureobjc.RegisterClass("NSGlassEffectViewTagged", super, nil, nil, []pureobjc.MethodDef{
		{Cmd: objc.Sel("tag"), Fn: func(self pureobjc.ID, _ pureobjc.SEL) int {
			if v := glassViews[uintptr(self)]; v != nil {
				return int(v.GetTag())
			}
			return -1 // of NSView
		}},
		{Cmd: objc.Sel("dealloc"), Fn: func(self pureobjc.ID, cmd pureobjc.SEL) {
			delete(glassViews, uintptr(self))
			objc.SendSuperVoid(self, super, cmd)
		}},
	})
	if err != nil {
		return 0
	}
	return cls
})

func (appKit) InitGlassEffectView(bounds NSRect, tag int64) uintptr {
	cls := glassClass()
	if cls == 0 {
		return 0
	}
	view := send(uintptr(cls), "alloc")
	if view == 0 {
		return 0
	}
	glassViews[view] = &GlassEffectViewTagged{Tag: tag}
	return send(view, "initWithFrame:", native(bounds))
}

// effectViews are the ivars of the live NSVisualEffectViewTagged. Main thread only.
var effectViews = map[uintptr]*VisualEffectViewTagged{}

var effectClass = sync.OnceValue(func() pureobjc.Class {
	super := objc.Class("NSVisualEffectView")
	if super == 0 {
		return 0
	}
	cls, err := pureobjc.RegisterClass("NSVisualEffectViewTagged", super, nil, nil, []pureobjc.MethodDef{
		{Cmd: objc.Sel("tag"), Fn: func(self pureobjc.ID, _ pureobjc.SEL) int {
			if v := effectViews[uintptr(self)]; v != nil {
				return int(v.GetTag())
			}
			return -1 // of NSView
		}},
		{Cmd: objc.Sel("dealloc"), Fn: func(self pureobjc.ID, cmd pureobjc.SEL) {
			delete(effectViews, uintptr(self))
			objc.SendSuperVoid(self, super, cmd)
		}},
	})
	if err != nil {
		return 0
	}
	return cls
})

func (appKit) InitVisualEffectView(bounds NSRect, tag int64) uintptr {
	cls := effectClass()
	if cls == 0 {
		return 0
	}
	view := send(uintptr(cls), "alloc")
	if view == 0 {
		return 0
	}
	effectViews[view] = &VisualEffectViewTagged{Tag: tag}
	return send(view, "initWithFrame:", native(bounds))
}
func (appKit) SetMaterial(view uintptr, material NSVisualEffectMaterial) {
	send(view, "setMaterial:", int(material))
}
func (appKit) SetBlendingMode(view uintptr, mode uint64) { send(view, "setBlendingMode:", int(mode)) }
func (appKit) SetState(view uintptr, state NSVisualEffectState) {
	send(view, "setState:", int(state))
}

func (appKit) SetGlassStyle(glass uintptr, style NSGlassEffectViewStyle) {
	send(glass, "setStyle:", int(style))
}

// SetCornerRadius is for both views. That of NSVisualEffectView is not in the documentation; upstream uses it too.
func (appKit) SetCornerRadius(view uintptr, radius float64) {
	send(view, "setCornerRadius:", radius)
}
func (appKit) SetTintColor(glass, color uintptr) { send(glass, "setTintColor:", color) }
func (appKit) SetEffectIsInteractive(glass uintptr, on bool) bool {
	v := glassViews[glass]
	if v == nil {
		return false
	}
	v.RespondsToSetInteractive = get[bool](glass, "respondsToSelector:", objc.Sel("setEffectIsInteractive:"))
	if !v.SetEffectIsInteractive(on) {
		return false
	}
	send(glass, "setEffectIsInteractive:", on)
	return true
}
func (appKit) GlassContentView(glass uintptr) uintptr { return send(glass, "contentView") }

func (appKit) Bounds(view uintptr) NSRect {
	r := get[objc.NSRect](view, "bounds")
	return NSRect{X: r.Origin.X, Y: r.Origin.Y, Width: r.Size.Width, Height: r.Size.Height}
}
func (appKit) SetFrame(view uintptr, frame NSRect) { send(view, "setFrame:", native(frame)) }
func (appKit) SetAutoresizingMask(view uintptr, mask uint64) {
	send(view, "setAutoresizingMask:", mask)
}
func (appKit) HasLayer(view uintptr) bool          { return send(view, "layer") != 0 }
func (appKit) SetWantsLayer(view uintptr, on bool) { send(view, "setWantsLayer:", on) }
func (appKit) LayerCornerRadius(view uintptr) float64 {
	return get[float64](send(view, "layer"), "cornerRadius")
}
func (appKit) SetLayerCornerRadius(view uintptr, r float64) {
	send(send(view, "layer"), "setCornerRadius:", r)
}
func (appKit) LayerMasksToBounds(view uintptr) bool {
	return get[bool](send(view, "layer"), "masksToBounds")
}
func (appKit) SetLayerMasksToBounds(view uintptr, on bool) {
	send(send(view, "layer"), "setMasksToBounds:", on)
}
func (appKit) AddSubview(parent, child uintptr) { send(parent, "addSubview:", child) }
func (appKit) AddSubviewPositionedRelativeTo(parent, child uintptr, mode int64, relativeTo uintptr) {
	send(parent, "addSubview:positioned:relativeTo:", child, int(mode), relativeTo)
}
func (appKit) ViewWithTag(parent uintptr, tag int64) uintptr {
	return send(parent, "viewWithTag:", int(tag))
}
func (appKit) RemoveFromSuperview(view uintptr) { send(view, "removeFromSuperview") }
