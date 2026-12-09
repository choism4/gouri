//go:build linux

package linux

import "testing"

// tauriCursorIcons is Tauri's CursorIcon (plugin.CursorIcons; pkg/plugin
// imports this package, so the list is repeated here).
var tauriCursorIcons = []string{
	"default", "crosshair", "hand", "arrow", "move", "text", "wait", "help", "progress",
	"notAllowed", "contextMenu", "cell", "verticalText", "alias", "copy", "noDrop",
	"grab", "grabbing", "allScroll", "zoomIn", "zoomOut",
	"eResize", "nResize", "neResize", "nwResize", "sResize", "seResize", "swResize", "wResize",
	"ewResize", "nsResize", "neswResize", "nwseResize", "colResize", "rowResize",
}

func TestCSSCursorNameCoversEveryTauriIcon(t *testing.T) {
	// tao linux CursorIcon::to_str, spot-checked.
	want := map[string]string{
		"hand": "pointer", "notAllowed": "not-allowed", "eResize": "e-resize", "neResize": "ne-resize",
		"nwseResize": "nwse-resize", "colResize": "col-resize", "zoomIn": "zoom-in", "default": "default",
	}
	for _, icon := range tauriCursorIcons {
		name, ok := cssCursorName(icon)
		if !ok || name == "" {
			t.Fatalf("cssCursorName(%q) has no cursor", icon)
		}
		if w, check := want[icon]; check && name != w {
			t.Fatalf("cssCursorName(%q) = %q, want %q", icon, name, w)
		}
	}
	if _, ok := cssCursorName("pointer"); ok {
		t.Fatal("cssCursorName accepted a CSS name that is not a Tauri CursorIcon")
	}
}
