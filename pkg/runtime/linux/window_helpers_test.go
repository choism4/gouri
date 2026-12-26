package linux

import (
	"bytes"
	"image/png"
	"reflect"
	"testing"

	"github.com/choism4/gouri/pkg/core"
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

func TestResolveLinuxAppIdentityAndEncodeIconRGBAToPNG(t *testing.T) {
	prg, name := ResolveLinuxAppIdentity(core.Config{
		Identifier:  "  com.example.linux-app  ",
		ProductName: "  Linux Sample  ",
	})
	if prg != "com.example.linux-app" || name != "Linux Sample" {
		t.Fatalf("ResolveLinuxAppIdentity = (%q, %q), want (com.example.linux-app, Linux Sample)", prg, name)
	}

	rgba := []byte{
		0xFF, 0x00, 0x00, 0xFF,
		0x00, 0xFF, 0x00, 0x80,
		0x00, 0x00, 0xFF, 0xFF,
		0x10, 0x20, 0x30, 0x00,
	}
	pngBytes, err := EncodeIconRGBAToPNG(rgba, 2, 2)
	if err != nil {
		t.Fatalf("EncodeIconRGBAToPNG() error: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil || cfg.Width != 2 || cfg.Height != 2 {
		t.Fatalf("encoded PNG config = (%+v, %v), want 2x2", cfg, err)
	}

	if _, err := EncodeIconRGBAToPNG(rgba, 0, 2); err == nil {
		t.Fatalf("EncodeIconRGBAToPNG(0x2) expected error")
	}
	if _, err := EncodeIconRGBAToPNG(rgba[:8], 2, 2); err == nil {
		t.Fatalf("EncodeIconRGBAToPNG(short buffer) expected error")
	}
}
