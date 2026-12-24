//go:build darwin

// Package objc provides reusable Zero-Cgo Objective-C, Foundation, AppKit, WebKit,
// and GCD helpers built on top of github.com/ebitengine/purego/objc.
package objc

import (
	"fmt"
	"runtime"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsUTF8StringEncoding = uintptr(4)
)

// NSPoint mirrors macOS CGPoint / NSPoint with host C struct layout.
type NSPoint struct {
	_ structs.HostLayout
	X float64
	Y float64
}

// NSSize mirrors macOS CGSize / NSSize with host C struct layout.
type NSSize struct {
	_      structs.HostLayout
	Width  float64
	Height float64
}

// NSRect mirrors macOS CGRect / NSRect with host C struct layout.
type NSRect struct {
	_      structs.HostLayout
	Origin NSPoint
	Size   NSSize
}

// NSRange mirrors Foundation NSRange with host C struct layout.
type NSRange struct {
	_        structs.HostLayout
	Location uintptr
	Length   uintptr
}

// NSMakePoint constructs an NSPoint.
func NSMakePoint(x, y float64) NSPoint {
	return NSPoint{X: x, Y: y}
}

// NSMakeSize constructs an NSSize.
func NSMakeSize(width, height float64) NSSize {
	return NSSize{Width: width, Height: height}
}

// NSMakeRect constructs an NSRect.
func NSMakeRect(x, y, width, height float64) NSRect {
	return NSRect{
		Origin: NSPoint{X: x, Y: y},
		Size:   NSSize{Width: width, Height: height},
	}
}

var (
	loadOnce sync.Once
	loadErr  error

	objcAutoreleasePoolPush func() uintptr
	objcAutoreleasePoolPop  func(uintptr)
	objcRetain              func(pureobjc.ID) pureobjc.ID
	objcRelease             func(pureobjc.ID)

	sendBoolNoArgs     func(pureobjc.ID, pureobjc.SEL) bool
	sendUintptrNoArgs  func(pureobjc.ID, pureobjc.SEL) uintptr
	sendFloat64NoArgs  func(pureobjc.ID, pureobjc.SEL) float64
	sendStringNoArgs   func(pureobjc.ID, pureobjc.SEL) string
	sendBoolOneID      func(pureobjc.ID, pureobjc.SEL, pureobjc.ID) bool
	sendBoolOneClass   func(pureobjc.ID, pureobjc.SEL, pureobjc.Class) bool
	sendBoolOneSEL     func(pureobjc.ID, pureobjc.SEL, pureobjc.SEL) bool
	sendBoolOneUintptr func(pureobjc.ID, pureobjc.SEL, uintptr) bool
	sendVoidOneFloat64 func(pureobjc.ID, pureobjc.SEL, float64)
	sendIDFourFloat64  func(pureobjc.ID, pureobjc.SEL, float64, float64, float64, float64) pureobjc.ID

	selCache sync.Map // map[string]pureobjc.SEL
)

// LoadFrameworks idempotently loads libobjc, libSystem, Foundation, Cocoa (UIKit on iOS), and WebKit
// and binds core runtime symbols.
func LoadFrameworks() error {
	loadOnce.Do(func() {
		libObjc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			loadErr = fmt.Errorf("dlopen libobjc.A.dylib: %w", err)
			return
		}

		libSystem, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			loadErr = fmt.Errorf("dlopen libSystem.B.dylib: %w", err)
			return
		}

		ui := "/System/Library/Frameworks/Cocoa.framework/Cocoa"
		if runtime.GOOS == "ios" {
			ui = "/System/Library/Frameworks/UIKit.framework/UIKit"
		}
		frameworks := []string{
			"/System/Library/Frameworks/Foundation.framework/Foundation",
			ui,
			"/System/Library/Frameworks/WebKit.framework/WebKit",
		}
		for _, fw := range frameworks {
			if _, err := purego.Dlopen(fw, purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
				loadErr = fmt.Errorf("dlopen %s: %w", fw, err)
				return
			}
		}

		msgSendFn, err := purego.Dlsym(libObjc, "objc_msgSend")
		if err != nil {
			loadErr = fmt.Errorf("dlsym objc_msgSend: %w", err)
			return
		}
		purego.RegisterFunc(&sendBoolNoArgs, msgSendFn)
		purego.RegisterFunc(&sendUintptrNoArgs, msgSendFn)
		purego.RegisterFunc(&sendFloat64NoArgs, msgSendFn)
		purego.RegisterFunc(&sendStringNoArgs, msgSendFn)
		purego.RegisterFunc(&sendBoolOneID, msgSendFn)
		purego.RegisterFunc(&sendBoolOneClass, msgSendFn)
		purego.RegisterFunc(&sendBoolOneSEL, msgSendFn)
		purego.RegisterFunc(&sendBoolOneUintptr, msgSendFn)
		purego.RegisterFunc(&sendVoidOneFloat64, msgSendFn)
		purego.RegisterFunc(&sendIDFourFloat64, msgSendFn)

		if err := bindMsgSendSuper(libObjc); err != nil {
			loadErr = fmt.Errorf("dlsym objc_msgSendSuper: %w", err)
			return
		}

		purego.RegisterLibFunc(&objcAutoreleasePoolPush, libObjc, "objc_autoreleasePoolPush")
		purego.RegisterLibFunc(&objcAutoreleasePoolPop, libObjc, "objc_autoreleasePoolPop")
		purego.RegisterLibFunc(&objcRetain, libObjc, "objc_retain")
		purego.RegisterLibFunc(&objcRelease, libObjc, "objc_release")

		if err := initDispatch(libSystem); err != nil {
			loadErr = err
			return
		}
	})
	return loadErr
}

// Sel returns a cached Objective-C selector for name.
func Sel(name string) pureobjc.SEL {
	if v, ok := selCache.Load(name); ok {
		return v.(pureobjc.SEL)
	}
	s := pureobjc.RegisterName(name)
	actual, _ := selCache.LoadOrStore(name, s)
	return actual.(pureobjc.SEL)
}

// Class returns the Objective-C Class for name.
func Class(name string) pureobjc.Class {
	_ = LoadFrameworks()
	return pureobjc.GetClass(name)
}

// Retain increments the Objective-C retain count of id and returns id.
// Passing 0 is a safe no-op returning 0.
func Retain(id pureobjc.ID) pureobjc.ID {
	if id == 0 {
		return 0
	}
	_ = LoadFrameworks()
	return objcRetain(id)
}

// Release decrements the Objective-C retain count of id.
// Passing 0 is a safe no-op.
func Release(id pureobjc.ID) {
	if id == 0 {
		return
	}
	_ = LoadFrameworks()
	objcRelease(id)
}

// AutoreleasePool executes fn inside a fresh Objective-C autorelease pool.
func AutoreleasePool(fn func()) {
	if fn == nil {
		return
	}
	_ = LoadFrameworks()
	// Autorelease pools are per thread. Without the lock the goroutine can move
	// to another OS thread inside fn, so objects are autoreleased into (and the
	// pool token popped on) a thread that never pushed it, which corrupts both
	// threads' pool stacks and crashes intermittently. LockOSThread nests, so
	// the main thread (locked from init) stays locked afterwards.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objcAutoreleasePoolPush()
	defer objcAutoreleasePoolPop(pool)
	fn()
}

// NSString creates an autoreleased Foundation NSString from a Go UTF-8 string.
func NSString(s string) pureobjc.ID {
	_ = LoadFrameworks()
	cls := pureobjc.ID(pureobjc.GetClass("NSString"))
	if len(s) == 0 {
		return cls.Send(Sel("string"))
	}
	alloc := cls.Send(Sel("alloc"))
	ptr := unsafe.Pointer(unsafe.StringData(s))
	str := alloc.Send(Sel("initWithBytes:length:encoding:"), ptr, uintptr(len(s)), nsUTF8StringEncoding)
	runtime.KeepAlive(s)
	return str.Send(Sel("autorelease"))
}

// GoString converts a Foundation NSString to a Go string.
// Returns "" if id is 0.
func GoString(id pureobjc.ID) string {
	if id == 0 {
		return ""
	}
	_ = LoadFrameworks()
	return sendStringNoArgs(id, Sel("UTF8String"))
}

// NSData creates an autoreleased Foundation NSData copying b.
func NSData(b []byte) pureobjc.ID {
	_ = LoadFrameworks()
	cls := pureobjc.ID(pureobjc.GetClass("NSData"))
	if len(b) == 0 {
		return cls.Send(Sel("data"))
	}
	id := cls.Send(Sel("dataWithBytes:length:"), unsafe.Pointer(&b[0]), uintptr(len(b)))
	runtime.KeepAlive(b)
	return id
}

// GoBytes copies the contents of a Foundation NSData into a new Go byte slice.
// Returns nil if id is 0.
func GoBytes(id pureobjc.ID) []byte {
	if id == 0 {
		return nil
	}
	_ = LoadFrameworks()
	length := sendUintptrNoArgs(id, Sel("length"))
	if length == 0 {
		return []byte{}
	}
	out := make([]byte, int(length))
	id.Send(Sel("getBytes:length:"), unsafe.Pointer(&out[0]), length)
	runtime.KeepAlive(out)
	return out
}

// NSURL creates an autoreleased Foundation NSURL from raw.
// Returns 0 if raw cannot be parsed as a URL.
func NSURL(raw string) pureobjc.ID {
	_ = LoadFrameworks()
	if raw == "" {
		return 0
	}
	return pureobjc.ID(pureobjc.GetClass("NSURL")).Send(Sel("URLWithString:"), NSString(raw))
}

// NSDictionary creates an autoreleased NSDictionary<NSString*, NSString*> from a Go map.
func NSDictionary(m map[string]string) pureobjc.ID {
	_ = LoadFrameworks()
	dict := pureobjc.ID(pureobjc.GetClass("NSMutableDictionary")).Send(Sel("dictionaryWithCapacity:"), uintptr(len(m)))
	setSel := Sel("setObject:forKey:")
	for k, v := range m {
		dict.Send(setSel, NSString(v), NSString(k))
	}
	return dict
}

// NSArray creates an autoreleased NSArray from the provided Objective-C object IDs.
func NSArray(items ...pureobjc.ID) pureobjc.ID {
	_ = LoadFrameworks()
	arr := pureobjc.ID(pureobjc.GetClass("NSMutableArray")).Send(Sel("arrayWithCapacity:"), uintptr(len(items)))
	addSel := Sel("addObject:")
	for _, item := range items {
		if item != 0 {
			arr.Send(addSel, item)
		}
	}
	return arr
}

// GoStringArray converts an NSArray of NSString (or NSURL via path/absoluteString) into a Go []string.
func GoStringArray(arrID pureobjc.ID) []string {
	if arrID == 0 {
		return nil
	}
	_ = LoadFrameworks()
	count := sendUintptrNoArgs(arrID, Sel("count"))
	out := make([]string, 0, int(count))
	objAtSel := Sel("objectAtIndex:")
	nsStringCls := pureobjc.GetClass("NSString")
	nsURLCls := pureobjc.GetClass("NSURL")
	absStrSel := Sel("absoluteString")
	descSel := Sel("description")
	for i := uintptr(0); i < count; i++ {
		item := arrID.Send(objAtSel, i)
		switch {
		case IsKindOfClass(item, nsStringCls):
			out = append(out, GoString(item))
		case IsKindOfClass(item, nsURLCls):
			out = append(out, GoString(item.Send(absStrSel)))
		default:
			out = append(out, GoString(item.Send(descSel)))
		}
	}
	return out
}

// NSHTTPURLResponse creates an autoreleased NSHTTPURLResponse with HTTP/1.1, statusCode, and headers.
func NSHTTPURLResponse(url pureobjc.ID, statusCode int, headers map[string]string) pureobjc.ID {
	_ = LoadFrameworks()
	var headerDict pureobjc.ID
	if len(headers) > 0 {
		headerDict = NSDictionary(headers)
	}
	resp := pureobjc.ID(pureobjc.GetClass("NSHTTPURLResponse")).Send(Sel("alloc")).Send(
		Sel("initWithURL:statusCode:HTTPVersion:headerFields:"),
		url,
		statusCode,
		NSString("HTTP/1.1"),
		headerDict,
	)
	return resp.Send(Sel("autorelease"))
}

// NSURLResponse creates an autoreleased NSURLResponse for custom scheme handlers.
func NSURLResponse(url pureobjc.ID, mimeType string, expectedLen int, encoding string) pureobjc.ID {
	_ = LoadFrameworks()
	var mimeID, encID pureobjc.ID
	if mimeType != "" {
		mimeID = NSString(mimeType)
	}
	if encoding != "" {
		encID = NSString(encoding)
	}
	resp := pureobjc.ID(pureobjc.GetClass("NSURLResponse")).Send(Sel("alloc")).Send(
		Sel("initWithURL:MIMEType:expectedContentLength:textEncodingName:"),
		url,
		mimeID,
		expectedLen,
		encID,
	)
	return resp.Send(Sel("autorelease"))
}

// NSError creates an autoreleased NSError with the given domain, code, and localized description.
func NSError(domain string, code int, message string) pureobjc.ID {
	_ = LoadFrameworks()
	userInfo := pureobjc.ID(pureobjc.GetClass("NSMutableDictionary")).Send(Sel("dictionaryWithCapacity:"), uintptr(1))
	userInfo.Send(Sel("setObject:forKey:"), NSString(message), NSString("NSLocalizedDescription"))
	return pureobjc.ID(pureobjc.GetClass("NSError")).Send(
		Sel("errorWithDomain:code:userInfo:"),
		NSString(domain),
		code,
		userInfo,
	)
}

// NSErrorString returns the localizedDescription of an NSError, or "" if errID is 0.
func NSErrorString(errID pureobjc.ID) string {
	if errID == 0 {
		return ""
	}
	_ = LoadFrameworks()
	return GoString(errID.Send(Sel("localizedDescription")))
}

// RespondsToSelector reports whether id responds to sel.
func RespondsToSelector(id pureobjc.ID, sel pureobjc.SEL) bool {
	if id == 0 {
		return false
	}
	_ = LoadFrameworks()
	return sendBoolOneSEL(id, Sel("respondsToSelector:"), sel)
}

// IsKindOfClass reports whether id is an instance of cls or a subclass.
func IsKindOfClass(id pureobjc.ID, cls pureobjc.Class) bool {
	if id == 0 || cls == 0 {
		return false
	}
	_ = LoadFrameworks()
	return sendBoolOneClass(id, Sel("isKindOfClass:"), cls)
}

// SendBool sends a no-argument Objective-C message returning BOOL.
func SendBool(id pureobjc.ID, sel pureobjc.SEL) bool {
	if id == 0 {
		return false
	}
	_ = LoadFrameworks()
	return sendBoolNoArgs(id, sel)
}

// SendBoolWithID sends a one-argument Objective-C message returning BOOL.
func SendBoolWithID(id pureobjc.ID, sel pureobjc.SEL, arg pureobjc.ID) bool {
	if id == 0 {
		return false
	}
	_ = LoadFrameworks()
	return sendBoolOneID(id, sel, arg)
}

// SendUintptr sends a no-argument Objective-C message returning NSUInteger/uintptr.
func SendUintptr(id pureobjc.ID, sel pureobjc.SEL) uintptr {
	if id == 0 {
		return 0
	}
	_ = LoadFrameworks()
	return sendUintptrNoArgs(id, sel)
}

// SendBoolWithUintptr sends a one-uintptr-argument Objective-C message returning BOOL.
func SendBoolWithUintptr(id pureobjc.ID, sel pureobjc.SEL, arg uintptr) bool {
	if id == 0 {
		return false
	}
	_ = LoadFrameworks()
	return sendBoolOneUintptr(id, sel, arg)
}

// SendFloat64 sends a no-argument Objective-C message returning CGFloat/double.
func SendFloat64(id pureobjc.ID, sel pureobjc.SEL) float64 {
	if id == 0 {
		return 0
	}
	_ = LoadFrameworks()
	return sendFloat64NoArgs(id, sel)
}

// SendVoidWithFloat64 sends a one-CGFloat/double-argument Objective-C message with no return value.
func SendVoidWithFloat64(id pureobjc.ID, sel pureobjc.SEL, arg float64) {
	if id == 0 {
		return
	}
	_ = LoadFrameworks()
	sendVoidOneFloat64(id, sel, arg)
}

// SendPoint sends a no-argument Objective-C message returning NSPoint/CGPoint.
func SendPoint(id pureobjc.ID, sel pureobjc.SEL) NSPoint {
	if id == 0 {
		return NSPoint{}
	}
	_ = LoadFrameworks()
	return pureobjc.Send[NSPoint](id, sel)
}

// SendPointWithPointAndID sends an Objective-C message taking (NSPoint, id) and returning NSPoint.
func SendPointWithPointAndID(id pureobjc.ID, sel pureobjc.SEL, pt NSPoint, arg pureobjc.ID) NSPoint {
	if id == 0 {
		return NSPoint{}
	}
	_ = LoadFrameworks()
	return pureobjc.Send[NSPoint](id, sel, pt, arg)
}

// SendSize sends a no-argument Objective-C message returning NSSize/CGSize.
func SendSize(id pureobjc.ID, sel pureobjc.SEL) NSSize {
	if id == 0 {
		return NSSize{}
	}
	_ = LoadFrameworks()
	return pureobjc.Send[NSSize](id, sel)
}

// SendRect sends a no-argument Objective-C message returning NSRect/CGRect.
func SendRect(id pureobjc.ID, sel pureobjc.SEL) NSRect {
	if id == 0 {
		return NSRect{}
	}
	_ = LoadFrameworks()
	return pureobjc.Send[NSRect](id, sel)
}

// SendRectWithRect sends an Objective-C message taking NSRect and returning NSRect.
func SendRectWithRect(id pureobjc.ID, sel pureobjc.SEL, r NSRect) NSRect {
	if id == 0 {
		return NSRect{}
	}
	_ = LoadFrameworks()
	return pureobjc.Send[NSRect](id, sel, r)
}

// NSColorSRGB creates an autoreleased NSColor using sRGB components in [0, 1].
func NSColorSRGB(r, g, b, a float64) pureobjc.ID {
	_ = LoadFrameworks()
	cls := Class("NSColor")
	if cls == 0 || sendIDFourFloat64 == nil {
		return 0
	}
	return sendIDFourFloat64(pureobjc.ID(cls), Sel("colorWithSRGBRed:green:blue:alpha:"), r, g, b, a)
}
