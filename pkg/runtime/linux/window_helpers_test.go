package linux

import (
	"reflect"
	"testing"
)

func TestParseTextURIList(t *testing.T) {
	raw := []byte("# comment line\r\nfile:///tmp/hello%20world.txt\r\nhttps://example.com/ignored\r\nfile:///var/data/notes.md\r\n\r\n")
	got := ParseTextURIList(raw)
	want := []string{"/tmp/hello world.txt", "/var/data/notes.md"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseTextURIList = %v, want %v", got, want)
	}

	if empty := ParseTextURIList(nil); len(empty) != 0 {
		t.Fatalf("ParseTextURIList(nil) = %v, want empty", empty)
	}
}

func TestNormalizeWindowTheme(t *testing.T) {
	dark, isDef, err := NormalizeWindowTheme("Dark")
	if err != nil || !dark || isDef {
		t.Fatalf("NormalizeWindowTheme(Dark) = (%v, %v, %v)", dark, isDef, err)
	}
	dark, isDef, err = NormalizeWindowTheme("light")
	if err != nil || dark || isDef {
		t.Fatalf("NormalizeWindowTheme(light) = (%v, %v, %v)", dark, isDef, err)
	}
	dark, isDef, err = NormalizeWindowTheme("  ")
	if err != nil || dark || !isDef {
		t.Fatalf("NormalizeWindowTheme('') = (%v, %v, %v)", dark, isDef, err)
	}
	if _, _, err := NormalizeWindowTheme("sepia"); err == nil {
		t.Fatalf("expected error for invalid theme")
	}
}

func TestDecodeGDKWindowState(t *testing.T) {
	min, max, fs := DecodeGDKWindowState(gdkWindowStateIconified | gdkWindowStateFullscreen)
	if !min || max || !fs {
		t.Fatalf("DecodeGDKWindowState = (%v, %v, %v), want (true, false, true)", min, max, fs)
	}
	min, max, fs = DecodeGDKWindowState(gdkWindowStateMaximized)
	if min || !max || fs {
		t.Fatalf("DecodeGDKWindowState = (%v, %v, %v), want (false, true, false)", min, max, fs)
	}
}

func TestCallBoolCallbackSafeRecoversPanic(t *testing.T) {
	if got := callBoolCallbackSafe(nil, "panic_test", true, func() bool { panic("oops") }); !got {
		t.Fatalf("expected fallback true on panic")
	}
	if got := callBoolCallbackSafe(nil, "ok_test", true, func() bool { return false }); got {
		t.Fatalf("expected false, got true")
	}
}
