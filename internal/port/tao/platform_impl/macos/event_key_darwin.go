//go:build darwin && !ios

package macos

import (
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

func init() { macKeySys = carbonKeySys{} }

type carbonFns struct {
	tisCopyCurrent       func() uintptr
	tisGetInputProp      func(inputSource, propertyKey uintptr) uintptr
	cfDataGetBytePtr     func(cfData uintptr) uintptr
	cfRelease            func(cfType uintptr)
	lmGetKbdType         func() uint8
	ucKeyTranslate       func(layout uintptr, vk, action uint16, mods, kbdType, opts uint32, deadKeyState *uint32, maxLen uintptr, actualLen *uintptr, out *uint16) int32
	unicodeKeyLayoutData uintptr
	initErr              error
}

var (
	carbonOnce sync.Once
	carbon     carbonFns
)

func loadCarbon() *carbonFns {
	carbonOnce.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			carbon.initErr = err
			return
		}
		hi, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			carbon.initErr = err
			return
		}
		purego.RegisterLibFunc(&carbon.cfDataGetBytePtr, cf, "CFDataGetBytePtr")
		purego.RegisterLibFunc(&carbon.cfRelease, cf, "CFRelease")
		purego.RegisterLibFunc(&carbon.tisCopyCurrent, hi, "TISCopyCurrentKeyboardLayoutInputSource")
		purego.RegisterLibFunc(&carbon.tisGetInputProp, hi, "TISGetInputSourceProperty")
		purego.RegisterLibFunc(&carbon.lmGetKbdType, hi, "LMGetKbdType")
		purego.RegisterLibFunc(&carbon.ucKeyTranslate, hi, "UCKeyTranslate")
		sym, err := purego.Dlsym(hi, "kTISPropertyUnicodeKeyLayoutData")
		if err != nil {
			carbon.initErr = err
			return
		}
		var memcpy func(dst *uintptr, src uintptr, n uintptr)
		purego.RegisterLibFunc(&memcpy, purego.RTLD_DEFAULT, "memcpy")
		memcpy(&carbon.unicodeKeyLayoutData, sym, unsafe.Sizeof(carbon.unicodeKeyLayoutData))
	})
	return &carbon
}

type carbonKeySys struct{}

func (carbonKeySys) TISCopyCurrentKeyboardLayoutInputSource() uintptr {
	c := loadCarbon()
	if c.initErr != nil {
		return 0
	}
	return c.tisCopyCurrent()
}

func (carbonKeySys) TISGetInputSourcePropertyUnicodeKeyLayoutData(inputSource uintptr) uintptr {
	c := loadCarbon()
	if c.initErr != nil {
		return 0
	}
	return c.tisGetInputProp(inputSource, c.unicodeKeyLayoutData)
}

func (carbonKeySys) CFDataGetBytePtr(cfData uintptr) uintptr {
	c := loadCarbon()
	if c.initErr != nil {
		return 0
	}
	return c.cfDataGetBytePtr(cfData)
}

func (carbonKeySys) CFRelease(cfType uintptr) {
	c := loadCarbon()
	if c.initErr != nil || cfType == 0 {
		return
	}
	c.cfRelease(cfType)
}

func (carbonKeySys) LMGetKbdType() uint8 {
	c := loadCarbon()
	if c.initErr != nil {
		return 0
	}
	return c.lmGetKbdType()
}

func (carbonKeySys) UCKeyTranslate(
	layoutPtr uintptr,
	virtualKeyCode uint16,
	keyAction uint16,
	modifierKeyState uint32,
	keyboardType uint32,
	keyTranslateOptions uint32,
	deadKeyState *uint32,
	out []uint16,
) (int, int32) {
	c := loadCarbon()
	if c.initErr != nil {
		return 0, -1
	}
	var actualLen uintptr
	var p *uint16
	if len(out) > 0 {
		p = &out[0]
	}
	status := c.ucKeyTranslate(
		layoutPtr,
		virtualKeyCode,
		keyAction,
		modifierKeyState,
		keyboardType,
		keyTranslateOptions,
		deadKeyState,
		uintptr(len(out)),
		&actualLen,
		p,
	)
	runtime.KeepAlive(out)
	return int(actualLen), status
}
