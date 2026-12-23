// GDK/GLib/GdkPixbuf types, constants and interface used by the translated
// Linux keyboard and icon files. Upstream gets these from gtk/gdk/glib crates;
// this file is not a translation.

package linux

// RawKey mirrors gtk::gdk::keys::Key (a GDK keysym value).
type RawKey = uint32

// KeymapKey mirrors GdkKeymapKey (12 bytes: guint keycode, gint group, gint level).
type KeymapKey struct {
	Keycode uint32
	Group   int32
	Level   int32
}

// EventKey abstracts the two fields read from gtk::gdk::EventKey by keyboard.rs.
type EventKey interface {
	HardwareKeycode() uint16
	Keyval() RawKey
}

// GDKColorspaceRGB mirrors GDK_COLORSPACE_RGB.
const GDKColorspaceRGB int32 = 0

// GDK keyval constants referenced by keyboard.rs (verified against gdkkeysyms.h).
const (
	GDKKeyBackSpace         RawKey = 0xff08
	GDKKeyTab               RawKey = 0xff09
	GDKKeyClear             RawKey = 0xff0b
	GDKKeyReturn            RawKey = 0xff0d
	GDKKeyPause             RawKey = 0xff13
	GDKKeyScrollLock        RawKey = 0xff14
	GDKKeyEscape            RawKey = 0xff1b
	GDKKeyDelete            RawKey = 0xffff
	GDKKeyISO_Left_Tab      RawKey = 0xfe20
	GDKKeyISO_Level3_Shift  RawKey = 0xfe03
	GDKKeyMuhenkan          RawKey = 0xff22
	GDKKeyHenkan            RawKey = 0xff23
	GDKKeyHiragana_Katakana RawKey = 0xff27
	GDKKeyZenkaku_Hankaku   RawKey = 0xff2a
	GDKKeyHome              RawKey = 0xff50
	GDKKeyLeft              RawKey = 0xff51
	GDKKeyUp                RawKey = 0xff52
	GDKKeyRight             RawKey = 0xff53
	GDKKeyDown              RawKey = 0xff54
	GDKKeyPageUp            RawKey = 0xff55
	GDKKeyPageDown          RawKey = 0xff56
	GDKKeyEnd               RawKey = 0xff57
	GDKKeyPrint             RawKey = 0xff61
	GDKKeyInsert            RawKey = 0xff63
	GDKKeyMenu              RawKey = 0xff67
	GDKKeyNumLock           RawKey = 0xff7f
	GDKKeyKPSpace           RawKey = 0xff80
	GDKKeyKPTab             RawKey = 0xff89
	GDKKeyKPEnter           RawKey = 0xff8d
	GDKKeyKPF1              RawKey = 0xff91
	GDKKeyKPF2              RawKey = 0xff92
	GDKKeyKPF3              RawKey = 0xff93
	GDKKeyKPF4              RawKey = 0xff94
	GDKKeyKPHome            RawKey = 0xff95
	GDKKeyKPLeft            RawKey = 0xff96
	GDKKeyKPUp              RawKey = 0xff97
	GDKKeyKPRight           RawKey = 0xff98
	GDKKeyKPDown            RawKey = 0xff99
	GDKKeyKPPageUp          RawKey = 0xff9a
	GDKKeyKPPageDown        RawKey = 0xff9b
	GDKKeyKPEnd             RawKey = 0xff9c
	GDKKeyKPBegin           RawKey = 0xff9d
	GDKKeyKPInsert          RawKey = 0xff9e
	GDKKeyKPDelete          RawKey = 0xff9f
	GDKKeyKPEqual           RawKey = 0xffbd
	GDKKeyKPMultiply        RawKey = 0xffaa
	GDKKeyKPAdd             RawKey = 0xffab
	GDKKeyKPSeparator       RawKey = 0xffac
	GDKKeyKPSubtract        RawKey = 0xffad
	GDKKeyKPDecimal         RawKey = 0xffae
	GDKKeyKPDivide          RawKey = 0xffaf
	GDKKeyKP0               RawKey = 0xffb0
	GDKKeyKP1               RawKey = 0xffb1
	GDKKeyKP2               RawKey = 0xffb2
	GDKKeyKP3               RawKey = 0xffb3
	GDKKeyKP4               RawKey = 0xffb4
	GDKKeyKP5               RawKey = 0xffb5
	GDKKeyKP6               RawKey = 0xffb6
	GDKKeyKP7               RawKey = 0xffb7
	GDKKeyKP8               RawKey = 0xffb8
	GDKKeyKP9               RawKey = 0xffb9
	GDKKeyF1                RawKey = 0xffbe
	GDKKeyF2                RawKey = 0xffbf
	GDKKeyF3                RawKey = 0xffc0
	GDKKeyF4                RawKey = 0xffc1
	GDKKeyF5                RawKey = 0xffc2
	GDKKeyF6                RawKey = 0xffc3
	GDKKeyF7                RawKey = 0xffc4
	GDKKeyF8                RawKey = 0xffc5
	GDKKeyF9                RawKey = 0xffc6
	GDKKeyF10               RawKey = 0xffc7
	GDKKeyF11               RawKey = 0xffc8
	GDKKeyF12               RawKey = 0xffc9
	GDKKeyF13               RawKey = 0xffca
	GDKKeyF14               RawKey = 0xffcb
	GDKKeyF15               RawKey = 0xffcc
	GDKKeyF16               RawKey = 0xffcd
	GDKKeyF17               RawKey = 0xffce
	GDKKeyF18               RawKey = 0xffcf
	GDKKeyF19               RawKey = 0xffd0
	GDKKeyF20               RawKey = 0xffd1
	GDKKeyF21               RawKey = 0xffd2
	GDKKeyF22               RawKey = 0xffd3
	GDKKeyF23               RawKey = 0xffd4
	GDKKeyF24               RawKey = 0xffd5
	GDKKeyShiftL            RawKey = 0xffe1
	GDKKeyShiftR            RawKey = 0xffe2
	GDKKeyControlL          RawKey = 0xffe3
	GDKKeyControlR          RawKey = 0xffe4
	GDKKeyCapsLock          RawKey = 0xffe5
	GDKKeyMetaL             RawKey = 0xffe7
	GDKKeyMetaR             RawKey = 0xffe8
	GDKKeyAltL              RawKey = 0xffe9
	GDKKeyAltR              RawKey = 0xffea
	GDKKeySuperL            RawKey = 0xffeb
	GDKKeySuperR            RawKey = 0xffec
	GDKKeyWakeUp            RawKey = 0x1008ff2b
	GDKKeyLaunch0           RawKey = 0x1008ff40
	GDKKeyLaunch1           RawKey = 0x1008ff41
)

// linuxKeySys holds every GDK, GLib, GObject, and GdkPixbuf call used by
// keyboard.go and icon.go.
type linuxKeySys interface {
	// GdkKeyvalToUnicode mirrors gdk_keyval_to_unicode (returns 0 if none).
	GdkKeyvalToUnicode(keyval RawKey) rune
	// GdkKeymapGetDefault returns a borrowed GdkKeymap* (must NOT be unreffed).
	GdkKeymapGetDefault() uintptr
	// GdkKeymapGetEntriesForKeycode calls gdk_keymap_get_entries_for_keycode
	// and copies results out, freeing the GLib-allocated arrays via g_free.
	GdkKeymapGetEntriesForKeycode(keymap uintptr, keycode uint32) (keys []KeymapKey, keyvals []RawKey, ok bool)
	// GdkPixbufCalculateRowstride mirrors gdk_pixbuf_calculate_rowstride.
	GdkPixbufCalculateRowstride(colorspace int32, hasAlpha bool, bitsPerSample, width, height int32) int32
	// GdkPixbufNewFromRGBA allocates an owned GdkPixbuf (released via GObjectUnref)
	// and copies rgba pixels into GdkPixbuf-owned storage.
	GdkPixbufNewFromRGBA(rgba []byte, width, height, rowStride int32) uintptr
	// GObjectUnref calls g_object_unref on an owned GObject pointer.
	GObjectUnref(obj uintptr)
}

// gdkKeySys is installed by gdk_sys_linux.go on Linux desktop and by fakes in tests.
var gdkKeySys linuxKeySys

// UnrefPixbuf releases an owned GdkPixbuf handle returned by PlatformIcon.ToPixbuf.
// Passing 0 is a no-op.
func UnrefPixbuf(pixbuf uintptr) {
	if pixbuf == 0 || gdkKeySys == nil {
		return
	}
	gdkKeySys.GObjectUnref(pixbuf)
}
