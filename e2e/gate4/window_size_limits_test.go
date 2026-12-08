//go:build gate4

package gate4

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

// TestMaxSizeAndSizeConstraintsBoundTheWindow checks setMaxSize and
// setSizeConstraints against the native window: a maximum smaller than the
// window shrinks it, as tao does; clearing it lets the window grow again; and
// a constraint on one axis leaves the other alone.
func TestMaxSizeAndSizeConstraintsBoundTheWindow(t *testing.T) {
	a := LaunchWithoutInput(t)

	invoke := func(cmd string, args any) json.RawMessage {
		t.Helper()
		var out struct {
			Value json.RawMessage `json:"value"`
			Error string          `json:"error"`
		}
		a.Page("main", "windowInvoke", map[string]any{"cmd": cmd, "args": args}, &out)
		if out.Error != "" {
			t.Fatalf("%s rejected: %s", cmd, out.Error)
		}
		return out.Value
	}
	var scale float64
	if err := jsonInto(invoke("scale_factor", nil), &scale); err != nil || scale <= 0 {
		t.Fatalf("scale_factor = %v (%v)", scale, err)
	}
	logicalInner := func() (float64, float64) {
		t.Helper()
		var s struct{ Width, Height float64 }
		if err := jsonInto(invoke("inner_size", nil), &s); err != nil {
			t.Fatal(err)
		}
		return s.Width / scale, s.Height / scale
	}

	w0, h0 := logicalInner()
	if w0 < 800 || h0 < 560 {
		t.Fatalf("initial inner size %.0fx%.0f, want the configured 900x640", w0, h0)
	}

	invoke("set_max_size", map[string]any{"value": map[string]any{"Logical": map[string]int{"width": 700, "height": 500}}})
	Eventually(t, 5*time.Second, "window shrinks to the 700x500 max size", func() bool {
		w, h := logicalInner()
		return w <= 701 && h <= 501
	})

	invoke("set_max_size", map[string]any{"value": nil})
	a.MustCall("main", "set-size", map[string]int{"w": int(math.Round(860 * scale)), "h": int(math.Round(600 * scale))})
	Eventually(t, 5*time.Second, "window grows past the cleared max size", func() bool {
		w, h := logicalInner()
		return w > 800 && h > 560
	})

	_, hBefore := logicalInner()
	invoke("set_size_constraints", map[string]any{"value": map[string]any{
		"minWidth": nil, "minHeight": nil, "maxWidth": map[string]int{"Logical": 600}, "maxHeight": nil,
	}})
	Eventually(t, 5*time.Second, "width shrinks to the 600 max width, height unchanged", func() bool {
		w, h := logicalInner()
		return w <= 601 && math.Abs(h-hBefore) <= 1
	})
	a.AssertAlive()
}
