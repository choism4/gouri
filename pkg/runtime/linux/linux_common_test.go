package linux

import (
	"errors"
	"strings"
	"testing"
)

func TestResolveLibrariesOrderPrefer41(t *testing.T) {
	var opened []string
	available := map[string]uintptr{
		"libglib-2.0.so.0":              0x101,
		"libgobject-2.0.so.0":           0x102,
		"libgio-2.0.so.0":               0x103,
		"libgdk-3.so.0":                 0x104,
		"libgtk-3.so.0":                 0x105,
		"libwebkit2gtk-4.1.so.0":        0x106,
		"libjavascriptcoregtk-4.1.so.0": 0x107,
		"libsoup-3.0.so.0":              0x108,
		"libwebkit2gtk-4.0.so.0":        0x206,
		"libjavascriptcoregtk-4.0.so.0": 0x207,
		"libsoup-2.4.so.0":              0x208,
	}

	res, err := resolveLibraries(func(name string) (uintptr, error) {
		opened = append(opened, name)
		if h, ok := available[name]; ok {
			return h, nil
		}
		return 0, errors.New("not found")
	})
	if err != nil {
		t.Fatalf("resolveLibraries() error: %v", err)
	}
	if res.WebKitABI != WebKitABI41 {
		t.Fatalf("WebKitABI = %q, want %q", res.WebKitABI, WebKitABI41)
	}
	if res.WebKitName != "libwebkit2gtk-4.1.so.0" {
		t.Fatalf("WebKitName = %q, want libwebkit2gtk-4.1.so.0", res.WebKitName)
	}
	if res.JSCName != "libjavascriptcoregtk-4.1.so.0" {
		t.Fatalf("JSCName = %q, want libjavascriptcoregtk-4.1.so.0", res.JSCName)
	}
	if res.SoupName != "libsoup-3.0.so.0" {
		t.Fatalf("SoupName = %q, want libsoup-3.0.so.0", res.SoupName)
	}
	for _, name := range opened {
		if strings.Contains(name, "4.0") || strings.Contains(name, "2.4") {
			t.Fatalf("should not probe 4.0/2.4 libraries when 4.1 succeeds, saw %q (all=%v)", name, opened)
		}
	}
}

func TestResolveLibrariesFallbackTo40(t *testing.T) {
	var opened []string
	available := map[string]uintptr{
		"libglib-2.0.so.0":              0x101,
		"libgobject-2.0.so.0":           0x102,
		"libgio-2.0.so.0":               0x103,
		"libgdk-3.so.0":                 0x104,
		"libgtk-3.so.0":                 0x105,
		"libwebkit2gtk-4.0.so.0":        0x206,
		"libjavascriptcoregtk-4.0.so.0": 0x207,
		"libsoup-2.4.so.0":              0x208,
	}

	res, err := resolveLibraries(func(name string) (uintptr, error) {
		opened = append(opened, name)
		if h, ok := available[name]; ok {
			return h, nil
		}
		return 0, errors.New("not found")
	})
	if err != nil {
		t.Fatalf("resolveLibraries() error: %v", err)
	}
	if res.WebKitABI != WebKitABI40 {
		t.Fatalf("WebKitABI = %q, want %q", res.WebKitABI, WebKitABI40)
	}
	if res.WebKitName != "libwebkit2gtk-4.0.so.0" {
		t.Fatalf("WebKitName = %q, want libwebkit2gtk-4.0.so.0", res.WebKitName)
	}
	if res.JSCName != "libjavascriptcoregtk-4.0.so.0" {
		t.Fatalf("JSCName = %q, want libjavascriptcoregtk-4.0.so.0", res.JSCName)
	}
	if res.SoupName != "libsoup-2.4.so.0" {
		t.Fatalf("SoupName = %q, want libsoup-2.4.so.0", res.SoupName)
	}

	// Verify 4.1 was tried BEFORE 4.0.
	idx41, idx40 := -1, -1
	for i, name := range opened {
		if name == "libwebkit2gtk-4.1.so.0" && idx41 < 0 {
			idx41 = i
		}
		if name == "libwebkit2gtk-4.0.so.0" && idx40 < 0 {
			idx40 = i
		}
	}
	if idx41 < 0 || idx40 < 0 || idx41 >= idx40 {
		t.Fatalf("expected 4.1 tried before 4.0, got order: %v", opened)
	}
}

func TestResolveLibrariesActionableMissingError(t *testing.T) {
	// Missing WebKitGTK after GTK core succeeds.
	available := map[string]uintptr{
		"libglib-2.0.so.0":    0x101,
		"libgobject-2.0.so.0": 0x102,
		"libgio-2.0.so.0":     0x103,
		"libgdk-3.so.0":       0x104,
		"libgtk-3.so.0":       0x105,
	}
	_, err := resolveLibraries(func(name string) (uintptr, error) {
		if h, ok := available[name]; ok {
			return h, nil
		}
		return 0, errors.New("cannot open shared object file")
	})
	if err == nil {
		t.Fatal("expected error when WebKitGTK libraries are missing")
	}
	if !errors.Is(err, ErrLibraryMissing) {
		t.Fatalf("expected errors.Is(err, ErrLibraryMissing), got %v", err)
	}
	msg := err.Error()
	for _, want := range []string{
		"libwebkit2gtk-4.1.so.0",
		"libwebkit2gtk-4.0.so.0",
		"apt-get install",
		"dnf install",
		"pacman -S",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing actionable hint %q in error:\n%s", want, msg)
		}
	}

	// Missing GTK3.
	_, errGTK := resolveLibraries(func(string) (uintptr, error) {
		return 0, errors.New("no such file")
	})
	if !errors.Is(errGTK, ErrLibraryMissing) {
		t.Fatalf("expected ErrLibraryMissing for missing core GTK libs, got %v", errGTK)
	}
}
