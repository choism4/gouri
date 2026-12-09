//go:build linux

package linux

import (
	"testing"

	"github.com/ebitengine/purego"
)

func TestColorSchemeThemeMatchesTao(t *testing.T) {
	for scheme, want := range map[uint32]string{0: "light", 1: "dark", 2: "light", 7: "light"} {
		if got := colorSchemeTheme(scheme); got != want {
			t.Fatalf("colorSchemeTheme(%d) = %q, want %q", scheme, got, want)
		}
	}
}

// The portal's Settings.Read answers (v) holding v holding u; unwrapUint32
// must reach the uint32 through any nesting and reject other types.
func TestPortalReplyUnwrapsNestedVariants(t *testing.T) {
	l, err := loadNativeLibs()
	if err != nil {
		t.Skipf("GTK/WebKitGTK libraries are not installed: %v", err)
	}
	p := l.portal()
	if !p.complete() {
		t.Fatal("GIO/GLib portal symbols did not bind")
	}
	var newUint32 func(uint32) uintptr
	var newVariant func(uintptr) uintptr
	var refSink func(uintptr) uintptr
	purego.RegisterLibFunc(&newUint32, l.resolved.GLib, "g_variant_new_uint32")
	purego.RegisterLibFunc(&newVariant, l.resolved.GLib, "g_variant_new_variant")
	purego.RegisterLibFunc(&refSink, l.resolved.GLib, "g_variant_ref_sink")

	v := refSink(newVariant(newVariant(newUint32(1))))
	if n, ok := p.unwrapUint32(v); !ok || n != 1 {
		t.Fatalf("unwrapUint32(<<uint32 1>>) = %d, %v", n, ok)
	}
	s := refSink(newVariant(p.gVariantNewString("dark")))
	if _, ok := p.unwrapUint32(s); ok {
		t.Fatal("unwrapUint32 accepted a string")
	}
	if theme, ok := l.portalTheme(); ok && theme != "light" && theme != "dark" {
		t.Fatalf("portalTheme() = %q", theme)
	}
}
