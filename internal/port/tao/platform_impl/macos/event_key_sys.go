// macOS Carbon / CoreFoundation / NSEvent interfaces for event_key.go.
// Upstream gets these from objc2, objc2_app_kit, core_foundation and ffi.rs;
// this file is not a translation.

package macos

// NSEventModifierFlags mirrors AppKit's NSEventModifierFlags bits used by event.rs.
type NSEventModifierFlags uint64

// NSEventModifierFlags constants.
const (
	NSEventModifierFlagShift   NSEventModifierFlags = 1 << 17
	NSEventModifierFlagControl NSEventModifierFlags = 1 << 18
	NSEventModifierFlagOption  NSEventModifierFlags = 1 << 19
	NSEventModifierFlagCommand NSEventModifierFlags = 1 << 20
)

// Contains reports whether every bit of other is set.
func (f NSEventModifierFlags) Contains(other NSEventModifierFlags) bool {
	return f&other == other
}

// Carbon UCKeyTranslate constants.
const (
	kUCKeyActionDisplay          uint16 = 3
	kUCKeyTranslateNoDeadKeysBit uint32 = 1 << 0
)

// KeyEventSource abstracts the NSEvent properties read by event.rs.
type KeyEventSource interface {
	KeyCode() uint16
	Characters() string
	CharactersIgnoringModifiers() string
	ModifierFlags() NSEventModifierFlags
}

// keySys abstracts the Carbon/CoreFoundation calls made by get_modifierless_char.
type keySys interface {
	TISCopyCurrentKeyboardLayoutInputSource() uintptr
	TISGetInputSourcePropertyUnicodeKeyLayoutData(inputSource uintptr) uintptr
	CFDataGetBytePtr(cfData uintptr) uintptr
	CFRelease(cfType uintptr)
	LMGetKbdType() uint8
	UCKeyTranslate(
		layoutPtr uintptr,
		virtualKeyCode uint16,
		keyAction uint16,
		modifierKeyState uint32,
		keyboardType uint32,
		keyTranslateOptions uint32,
		deadKeyState *uint32,
		out []uint16,
	) (actualLen int, status int32)
}

// macKeySys is installed by event_key_darwin.go on macOS and by fakes in tests.
var macKeySys keySys
