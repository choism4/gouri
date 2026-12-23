//go:build linux && !android

// Real purego bindings for GDK, GLib, GObject, and GdkPixbuf.
//
// Ownership contract:
// - gdk_keymap_get_default returns a borrowed GdkKeymap* owned by the GdkDisplay;
//   callers must NOT call g_object_unref on it.
// - gdk_keymap_get_entries_for_keycode allocates `keys` and `keyvals` with GLib's
//   allocator; GdkKeymapGetEntriesForKeycode copies them into Go slices and frees
//   both non-null pointers with g_free before returning (even if n_entries <= 0).
// - gdk_pixbuf_new returns a newly allocated GdkPixbuf* with refcount 1 owned by
//   the caller, who must release it via GObjectUnref (g_object_unref). Pixels are
//   copied into the GdkPixbuf's own buffer so Go GC cannot invalidate them.

package linux

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

func init() { gdkKeySys = puregoLinuxKeySys{} }

type gdkLibFns struct {
	keyvalToUnicode     func(keyval uint32) uint32
	keymapGetDefault    func() uintptr
	keymapGetEntries    func(keymap uintptr, keycode uint32, keys *uintptr, keyvals *uintptr, nKeys *int32) int32
	gFree               func(ptr uintptr)
	gObjectUnref        func(obj uintptr)
	pixbufCalcRowstride func(colorspace, hasAlpha, bitsPerSample, width, height int32) int32
	pixbufNew           func(colorspace, hasAlpha, bitsPerSample, width, height int32) uintptr
	pixbufGetPixels     func(pixbuf uintptr) uintptr
	pixbufGetRowstride  func(pixbuf uintptr) int32
	pixbufGetByteLength func(pixbuf uintptr) uintptr
	initErr             error
}

var (
	gdkOnce sync.Once
	gdkFns  gdkLibFns
)

func loadGDK() *gdkLibFns {
	gdkOnce.Do(func() {
		gdk, err := purego.Dlopen("libgdk-3.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			gdkFns.initErr = err
			return
		}
		glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			gdkFns.initErr = err
			return
		}
		gobj, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			gdkFns.initErr = err
			return
		}
		pixbuf, err := purego.Dlopen("libgdk_pixbuf-2.0.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			gdkFns.initErr = err
			return
		}
		purego.RegisterLibFunc(&gdkFns.keyvalToUnicode, gdk, "gdk_keyval_to_unicode")
		purego.RegisterLibFunc(&gdkFns.keymapGetDefault, gdk, "gdk_keymap_get_default")
		purego.RegisterLibFunc(&gdkFns.keymapGetEntries, gdk, "gdk_keymap_get_entries_for_keycode")
		purego.RegisterLibFunc(&gdkFns.gFree, glib, "g_free")
		purego.RegisterLibFunc(&gdkFns.gObjectUnref, gobj, "g_object_unref")
		purego.RegisterLibFunc(&gdkFns.pixbufCalcRowstride, pixbuf, "gdk_pixbuf_calculate_rowstride")
		purego.RegisterLibFunc(&gdkFns.pixbufNew, pixbuf, "gdk_pixbuf_new")
		purego.RegisterLibFunc(&gdkFns.pixbufGetPixels, pixbuf, "gdk_pixbuf_get_pixels")
		purego.RegisterLibFunc(&gdkFns.pixbufGetRowstride, pixbuf, "gdk_pixbuf_get_rowstride")
		purego.RegisterLibFunc(&gdkFns.pixbufGetByteLength, pixbuf, "gdk_pixbuf_get_byte_length")
	})
	return &gdkFns
}

type puregoLinuxKeySys struct{}

func (puregoLinuxKeySys) GdkKeyvalToUnicode(keyval RawKey) rune {
	f := loadGDK()
	if f.initErr != nil {
		return 0
	}
	return rune(f.keyvalToUnicode(keyval))
}

func (puregoLinuxKeySys) GdkKeymapGetDefault() uintptr {
	f := loadGDK()
	if f.initErr != nil {
		return 0
	}
	return f.keymapGetDefault()
}

func (puregoLinuxKeySys) GdkKeymapGetEntriesForKeycode(keymap uintptr, keycode uint32) ([]KeymapKey, []RawKey, bool) {
	f := loadGDK()
	if f.initErr != nil || keymap == 0 {
		return nil, nil, false
	}
	var keysPtr uintptr
	var keyvalsPtr uintptr
	var nKeys int32
	found := f.keymapGetEntries(keymap, keycode, &keysPtr, &keyvalsPtr, &nKeys)
	defer func() {
		if keysPtr != 0 {
			f.gFree(keysPtr)
		}
		if keyvalsPtr != 0 {
			f.gFree(keyvalsPtr)
		}
	}()
	if found == 0 || nKeys <= 0 || keysPtr == 0 || keyvalsPtr == 0 {
		return nil, nil, false
	}
	n := int(nKeys)
	rawKeys := unsafe.Slice((*KeymapKey)(unsafe.Pointer(keysPtr)), n)
	rawVals := unsafe.Slice((*RawKey)(unsafe.Pointer(keyvalsPtr)), n)
	keys := make([]KeymapKey, n)
	copy(keys, rawKeys)
	vals := make([]RawKey, n)
	copy(vals, rawVals)
	return keys, vals, true
}

func (puregoLinuxKeySys) GdkPixbufCalculateRowstride(colorspace int32, hasAlpha bool, bitsPerSample, width, height int32) int32 {
	f := loadGDK()
	if f.initErr != nil {
		return -1
	}
	var alpha int32
	if hasAlpha {
		alpha = 1
	}
	return f.pixbufCalcRowstride(colorspace, alpha, bitsPerSample, width, height)
}

func (puregoLinuxKeySys) GdkPixbufNewFromRGBA(rgba []byte, width, height, rowStride int32) uintptr {
	f := loadGDK()
	if f.initErr != nil || width <= 0 || height <= 0 {
		return 0
	}
	pb := f.pixbufNew(GDKColorspaceRGB, 1, 8, width, height)
	if pb == 0 {
		return 0
	}
	dstPtr := f.pixbufGetPixels(pb)
	dstLen := int(f.pixbufGetByteLength(pb))
	dstStride := int(f.pixbufGetRowstride(pb))
	if dstPtr == 0 || dstLen <= 0 {
		f.gObjectUnref(pb)
		return 0
	}
	dst := unsafe.Slice((*byte)(unsafe.Pointer(dstPtr)), dstLen)
	srcStride := int(rowStride)
	if srcStride == dstStride && len(rgba) <= len(dst) {
		copy(dst, rgba)
	} else {
		rowBytes := int(width) * 4
		for y := 0; y < int(height); y++ {
			sOff := y * srcStride
			dOff := y * dstStride
			if sOff+rowBytes > len(rgba) || dOff+rowBytes > len(dst) {
				break
			}
			copy(dst[dOff:dOff+rowBytes], rgba[sOff:sOff+rowBytes])
		}
	}
	return pb
}

func (puregoLinuxKeySys) GObjectUnref(obj uintptr) {
	f := loadGDK()
	if f.initErr != nil || obj == 0 {
		return
	}
	f.gObjectUnref(obj)
}
