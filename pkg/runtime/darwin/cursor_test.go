//go:build darwin

package darwin

import (
	"testing"

	"github.com/choism4/gouri/pkg/plugin"
)

func TestMacCursorForCoversEveryTauriIcon(t *testing.T) {
	// tao macOS util::Cursor, spot-checked.
	want := map[string]cursorSource{
		"hand":       {"native", "pointingHandCursor"},
		"nwseResize": {"undocumented", "_windowResizeNorthWestSouthEastCursor"},
		"progress":   {"undocumented", "busyButClickableCursor"},
		"allScroll":  {"webkit", "move"},
		"cell":       {"webkit", "cell"},
	}
	for _, icon := range plugin.CursorIcons {
		src, ok := macCursorFor(icon)
		if !ok || src.name == "" {
			t.Fatalf("macCursorFor(%q) has no cursor", icon)
		}
		if w, check := want[icon]; check && src != w {
			t.Fatalf("macCursorFor(%q) = %+v, want %+v", icon, src, w)
		}
	}
}
