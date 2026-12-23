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
//   the caller, who must release it via UnrefPixbuf / g_object_unref. Pixels are
//   copied into the GdkPixbuf's own buffer so Go GC cannot invalidate them.
// - Each shared library is loaded independently via purego.Dlopen and every
//   symbol is resolved with purego.Dlsym (returning an error rather than panicking).
//   A complete binding struct is published atomically only after all symbols in
//   that library resolve; a missing pixbuf library does not disable GDK/GLib calls.
// - Typed pointers returned by purego are sliced directly with unsafe.Slice; no
//   integer address is converted back to unsafe.Pointer.

package linux

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

func init() { gdkKeySys = puregoLinuxKeySys{} }

type gdkBindings struct {
	keyvalToUnicode  func(keyval uint32) uint32
	keymapGetDefault func() uintptr
	keymapGetEntries func(keymap uintptr, keycode uint32, keys **KeymapKey, keyvals **RawKey, nKeys *int32) int32
}

type glibBindings struct {
	gFree func(ptr unsafe.Pointer)
}

type gobjBindings struct {
	gObjectUnref func(obj uintptr)
}

type pixbufBindings struct {
	calcRowstride func(colorspace, hasAlpha, bitsPerSample, width, height int32) int32
	newPixbuf     func(colorspace, hasAlpha, bitsPerSample, width, height int32) uintptr
	getPixels     func(pixbuf uintptr) *byte
	getRowstride  func(pixbuf uintptr) int32
	getByteLength func(pixbuf uintptr) uintptr
}

var (
	gdkOnce    sync.Once
	gdkFns     *gdkBindings
	gdkLoadErr error

	glibOnce    sync.Once
	glibFns     *glibBindings
	glibLoadErr error

	gobjOnce    sync.Once
	gobjFns     *gobjBindings
	gobjLoadErr error

	pixbufOnce    sync.Once
	pixbufFns     *pixbufBindings
	pixbufLoadErr error
)

func registerSym(fptr any, handle uintptr, libName, symName string) error {
	sym, err := purego.Dlsym(handle, symName)
	if err != nil {
		return fmt.Errorf("%s: dlsym %s: %w", libName, symName, err)
	}
	if sym == 0 {
		return fmt.Errorf("%s: symbol %s resolved to null", libName, symName)
	}
	purego.RegisterFunc(fptr, sym)
	return nil
}

func loadGDKLib() (*gdkBindings, error) {
	gdkOnce.Do(func() {
		const lib = "libgdk-3.so.0"
		h, err := purego.Dlopen(lib, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			gdkLoadErr = fmt.Errorf("dlopen %s: %w", lib, err)
			return
		}
		var b gdkBindings
		if err := registerSym(&b.keyvalToUnicode, h, lib, "gdk_keyval_to_unicode"); err != nil {
			gdkLoadErr = err
			return
		}
		if err := registerSym(&b.keymapGetDefault, h, lib, "gdk_keymap_get_default"); err != nil {
			gdkLoadErr = err
			return
		}
		if err := registerSym(&b.keymapGetEntries, h, lib, "gdk_keymap_get_entries_for_keycode"); err != nil {
			gdkLoadErr = err
			return
		}
		gdkFns = &b
	})
	return gdkFns, gdkLoadErr
}

func loadGLibLib() (*glibBindings, error) {
	glibOnce.Do(func() {
		const lib = "libglib-2.0.so.0"
		h, err := purego.Dlopen(lib, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			glibLoadErr = fmt.Errorf("dlopen %s: %w", lib, err)
			return
		}
		var b glibBindings
		if err := registerSym(&b.gFree, h, lib, "g_free"); err != nil {
			glibLoadErr = err
			return
		}
		glibFns = &b
	})
	return glibFns, glibLoadErr
}

func loadGObjLib() (*gobjBindings, error) {
	gobjOnce.Do(func() {
		const lib = "libgobject-2.0.so.0"
		h, err := purego.Dlopen(lib, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			gobjLoadErr = fmt.Errorf("dlopen %s: %w", lib, err)
			return
		}
		var b gobjBindings
		if err := registerSym(&b.gObjectUnref, h, lib, "g_object_unref"); err != nil {
			gobjLoadErr = err
			return
		}
		gobjFns = &b
	})
	return gobjFns, gobjLoadErr
}

func loadPixbufLib() (*pixbufBindings, error) {
	pixbufOnce.Do(func() {
		const lib = "libgdk_pixbuf-2.0.so.0"
		h, err := purego.Dlopen(lib, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			pixbufLoadErr = fmt.Errorf("dlopen %s: %w", lib, err)
			return
		}
		var b pixbufBindings
		if err := registerSym(&b.calcRowstride, h, lib, "gdk_pixbuf_calculate_rowstride"); err != nil {
			pixbufLoadErr = err
			return
		}
		if err := registerSym(&b.newPixbuf, h, lib, "gdk_pixbuf_new"); err != nil {
			pixbufLoadErr = err
			return
		}
		if err := registerSym(&b.getPixels, h, lib, "gdk_pixbuf_get_pixels"); err != nil {
			pixbufLoadErr = err
			return
		}
		if err := registerSym(&b.getRowstride, h, lib, "gdk_pixbuf_get_rowstride"); err != nil {
			pixbufLoadErr = err
			return
		}
		if err := registerSym(&b.getByteLength, h, lib, "gdk_pixbuf_get_byte_length"); err != nil {
			pixbufLoadErr = err
			return
		}
		pixbufFns = &b
	})
	return pixbufFns, pixbufLoadErr
}

// GDKLoadError reports any failure loading libgdk-3.so.0 or resolving its symbols.
func GDKLoadError() error {
	_, err := loadGDKLib()
	return err
}

// GLibLoadError reports any failure loading libglib-2.0.so.0 or resolving its symbols.
func GLibLoadError() error {
	_, err := loadGLibLib()
	return err
}

// GObjectLoadError reports any failure loading libgobject-2.0.so.0 or resolving its symbols.
func GObjectLoadError() error {
	_, err := loadGObjLib()
	return err
}

// PixbufLoadError reports any failure loading libgdk_pixbuf-2.0.so.0 or resolving its symbols.
func PixbufLoadError() error {
	_, err := loadPixbufLib()
	return err
}

type puregoLinuxKeySys struct{}

func (puregoLinuxKeySys) GdkKeyvalToUnicode(keyval RawKey) rune {
	f, err := loadGDKLib()
	if err != nil {
		return 0
	}
	return rune(f.keyvalToUnicode(keyval))
}

func (puregoLinuxKeySys) GdkKeymapGetDefault() uintptr {
	f, err := loadGDKLib()
	if err != nil {
		return 0
	}
	return f.keymapGetDefault()
}

func (puregoLinuxKeySys) GdkKeymapGetEntriesForKeycode(keymap uintptr, keycode uint32) ([]KeymapKey, []RawKey, bool) {
	if keymap == 0 {
		return nil, nil, false
	}
	gdk, err := loadGDKLib()
	if err != nil {
		return nil, nil, false
	}
	glib, err := loadGLibLib()
	if err != nil {
		return nil, nil, false
	}
	var keysPtr *KeymapKey
	var keyvalsPtr *RawKey
	var nKeys int32
	found := gdk.keymapGetEntries(keymap, keycode, &keysPtr, &keyvalsPtr, &nKeys)
	defer func() {
		if keysPtr != nil {
			glib.gFree(unsafe.Pointer(keysPtr))
		}
		if keyvalsPtr != nil {
			glib.gFree(unsafe.Pointer(keyvalsPtr))
		}
	}()
	if found == 0 || nKeys <= 0 || keysPtr == nil || keyvalsPtr == nil {
		return nil, nil, false
	}
	n := int(nKeys)
	rawKeys := unsafe.Slice(keysPtr, n)
	rawVals := unsafe.Slice(keyvalsPtr, n)
	keys := make([]KeymapKey, n)
	copy(keys, rawKeys)
	vals := make([]RawKey, n)
	copy(vals, rawVals)
	return keys, vals, true
}

func (puregoLinuxKeySys) GdkPixbufCalculateRowstride(colorspace int32, hasAlpha bool, bitsPerSample, width, height int32) int32 {
	f, err := loadPixbufLib()
	if err != nil {
		return -1
	}
	var alpha int32
	if hasAlpha {
		alpha = 1
	}
	return f.calcRowstride(colorspace, alpha, bitsPerSample, width, height)
}

func (puregoLinuxKeySys) GdkPixbufNewFromRGBA(rgba []byte, width, height, rowStride int32) uintptr {
	if width <= 0 || height <= 0 {
		return 0
	}
	rowBytes := int64(width) * 4
	if int64(rowStride) < rowBytes {
		return 0
	}
	srcRequired := int64(height-1)*int64(rowStride) + rowBytes
	if int64(len(rgba)) < srcRequired {
		return 0
	}
	pf, err := loadPixbufLib()
	if err != nil {
		return 0
	}
	gobj, err := loadGObjLib()
	if err != nil {
		return 0
	}
	pb := pf.newPixbuf(GDKColorspaceRGB, 1, 8, width, height)
	if pb == 0 {
		return 0
	}
	dstPtr := pf.getPixels(pb)
	dstLen := int64(pf.getByteLength(pb))
	dstStride := int64(pf.getRowstride(pb))
	if dstPtr == nil || dstLen <= 0 || dstStride < rowBytes {
		gobj.gObjectUnref(pb)
		return 0
	}
	dstRequired := int64(height-1)*dstStride + rowBytes
	if dstLen < dstRequired {
		gobj.gObjectUnref(pb)
		return 0
	}
	dst := unsafe.Slice(dstPtr, int(dstLen))
	srcStride := int64(rowStride)
	if srcStride == dstStride {
		if int64(len(rgba)) < dstRequired {
			gobj.gObjectUnref(pb)
			return 0
		}
		copy(dst[:int(dstRequired)], rgba[:int(dstRequired)])
	} else {
		for y := int64(0); y < int64(height); y++ {
			sOff := y * srcStride
			dOff := y * dstStride
			if sOff+rowBytes > int64(len(rgba)) || dOff+rowBytes > dstLen {
				gobj.gObjectUnref(pb)
				return 0
			}
			copy(dst[int(dOff):int(dOff+rowBytes)], rgba[int(sOff):int(sOff+rowBytes)])
		}
	}
	return pb
}

func (puregoLinuxKeySys) GObjectUnref(obj uintptr) {
	if obj == 0 {
		return
	}
	f, err := loadGObjLib()
	if err != nil {
		return
	}
	f.gObjectUnref(obj)
}
