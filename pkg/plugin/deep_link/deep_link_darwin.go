//go:build darwin && !ios

package deep_link

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

const kCFStringEncodingUTF8 uint32 = 0x08000100

var (
	lsOnce sync.Once
	lsErr  error

	cfStringCreateWithCString func(alloc uintptr, cStr *byte, encoding uint32) uintptr
	cfStringGetCString        func(theString uintptr, buffer *byte, bufferSize int64, encoding uint32) bool
	cfRelease                 func(cf uintptr)

	lsSetDefaultHandlerForURLScheme  func(inURLScheme uintptr, inHandlerBundleID uintptr) int32
	lsCopyDefaultHandlerForURLScheme func(inURLScheme uintptr) uintptr
)

func loadLaunchServices() error {
	lsOnce.Do(func() {
		cfLib, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			lsErr = fmt.Errorf("dlopen CoreFoundation: %w", err)
			return
		}
		csLib, err := purego.Dlopen("/System/Library/Frameworks/CoreServices.framework/CoreServices", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			lsErr = fmt.Errorf("dlopen CoreServices: %w", err)
			return
		}
		bind := func(lib uintptr, fn any, sym string) bool {
			addr, symErr := purego.Dlsym(lib, sym)
			if symErr != nil {
				lsErr = fmt.Errorf("dlsym %s: %w", sym, symErr)
				return false
			}
			purego.RegisterFunc(fn, addr)
			return true
		}
		if !bind(cfLib, &cfStringCreateWithCString, "CFStringCreateWithCString") {
			return
		}
		if !bind(cfLib, &cfStringGetCString, "CFStringGetCString") {
			return
		}
		if !bind(cfLib, &cfRelease, "CFRelease") {
			return
		}
		if !bind(csLib, &lsSetDefaultHandlerForURLScheme, "LSSetDefaultHandlerForURLScheme") {
			return
		}
		if !bind(csLib, &lsCopyDefaultHandlerForURLScheme, "LSCopyDefaultHandlerForURLScheme") {
			return
		}
	})
	return lsErr
}

func makeCFString(s string) uintptr {
	b := append([]byte(s), 0)
	return cfStringCreateWithCString(0, &b[0], kCFStringEncodingUTF8)
}

func cfStringToGo(cf uintptr) string {
	if cf == 0 {
		return ""
	}
	buf := make([]byte, 1024)
	if !cfStringGetCString(cf, &buf[0], int64(len(buf)), kCFStringEncodingUTF8) {
		return ""
	}
	for i, ch := range buf {
		if ch == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

func resolveBundleID(cfg RegistrationConfig) string {
	if err := objc.LoadFrameworks(); err == nil {
		var bundleID string
		objc.AutoreleasePool(func() {
			if cls := objc.Class("NSBundle"); cls != 0 {
				if mainBundle := pureobjc.ID(cls).Send(objc.Sel("mainBundle")); mainBundle != 0 {
					bundleID = strings.TrimSpace(objc.GoString(mainBundle.Send(objc.Sel("bundleIdentifier"))))
				}
			}
		})
		if bundleID != "" {
			return bundleID
		}
	}
	return strings.TrimSpace(cfg.Identifier)
}

type darwinBackend struct{}

func defaultBackend() Backend {
	return &darwinBackend{}
}

func (b *darwinBackend) Register(scheme string, cfg RegistrationConfig) error {
	if err := loadLaunchServices(); err != nil {
		return err
	}
	bundleID := resolveBundleID(cfg)
	if bundleID == "" {
		return fmt.Errorf("macOS LaunchServices scheme registration requires an application bundle identifier")
	}
	cfScheme := makeCFString(scheme)
	if cfScheme == 0 {
		return fmt.Errorf("CFStringCreateWithCString failed for scheme %q", scheme)
	}
	defer cfRelease(cfScheme)

	cfBundle := makeCFString(bundleID)
	if cfBundle == 0 {
		return fmt.Errorf("CFStringCreateWithCString failed for bundleID %q", bundleID)
	}
	defer cfRelease(cfBundle)

	_ = unsafe.Pointer(nil)
	status := lsSetDefaultHandlerForURLScheme(cfScheme, cfBundle)
	if status != 0 {
		return fmt.Errorf("LSSetDefaultHandlerForURLScheme(%q, %q) returned OSStatus %d", scheme, bundleID, status)
	}
	return nil
}

func (b *darwinBackend) IsRegistered(scheme string, cfg RegistrationConfig) (bool, error) {
	if err := loadLaunchServices(); err != nil {
		return false, err
	}
	bundleID := resolveBundleID(cfg)
	if bundleID == "" {
		return false, nil
	}
	cfScheme := makeCFString(scheme)
	if cfScheme == 0 {
		return false, nil
	}
	defer cfRelease(cfScheme)

	handlerCF := lsCopyDefaultHandlerForURLScheme(cfScheme)
	if handlerCF == 0 {
		return false, nil
	}
	defer cfRelease(handlerCF)

	handlerID := strings.TrimSpace(cfStringToGo(handlerCF))
	return strings.EqualFold(handlerID, bundleID), nil
}
