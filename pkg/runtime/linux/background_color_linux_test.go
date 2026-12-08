//go:build linux

package linux

import "testing"

func TestWindowBackgroundCSSMatchesTao(t *testing.T) {
	if got := windowBackgroundCSS([4]uint8{255, 0, 16, 255}); got != "window { background-color: rgba(255,0,16,1); }" {
		t.Fatalf("css = %q", got)
	}
	if got := windowBackgroundCSS([4]uint8{1, 2, 3, 0}); got != "window { background-color: rgba(1,2,3,0); }" {
		t.Fatalf("css = %q", got)
	}
}
