package plugin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
)

// dpiPair is one tauri::Size / tauri::Position argument decoded from JS, in
// either logical or physical pixels.
type dpiPair struct {
	A, B    float64
	Logical bool
}

// physical converts the pair to physical pixels with Rust's f64::round
// (halfway away from zero), as tauri's dpi conversions do.
func (d dpiPair) physical(scale float64) (int, int) {
	if !d.Logical {
		return int(math.Round(d.A)), int(math.Round(d.B))
	}
	return int(math.Round(d.A * scale)), int(math.Round(d.B * scale))
}

// decodeDPIValue decodes the `value` argument @tauri-apps/api sends for Size
// and Position commands: {"Logical": {a, b}} or {"Physical": {a, b}}, where
// a/b are "width"/"height" or "x"/"y". ok is false for a missing or null value.
func decodeDPIValue(raw json.RawMessage, a, b string) (pair dpiPair, ok bool, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return dpiPair{}, false, nil
	}
	var tagged map[string]map[string]*float64
	if err := json.Unmarshal(trimmed, &tagged); err != nil {
		return dpiPair{}, false, fmt.Errorf("value must be {\"Logical\"|\"Physical\": {%s, %s}}: %v", a, b, err)
	}
	if len(tagged) != 1 {
		return dpiPair{}, false, fmt.Errorf("value must have exactly one of \"Logical\" or \"Physical\"")
	}
	for unit, fields := range tagged {
		switch unit {
		case "Logical":
			pair.Logical = true
		case "Physical":
		default:
			return dpiPair{}, false, fmt.Errorf("unknown pixel unit %q (want \"Logical\" or \"Physical\")", unit)
		}
		av, bv := fields[a], fields[b]
		if av == nil || bv == nil {
			return dpiPair{}, false, fmt.Errorf("%s value requires %q and %q", unit, a, b)
		}
		pair.A, pair.B = *av, *bv
	}
	return pair, true, nil
}

// legacyDPIObject decodes the pre-enum Gouri shapes ({size|position: {a, b,
// type?}}): a "Physical" type is physical, anything else is logical, which is
// what @tauri-apps/api's LogicalSize/LogicalPosition default to.
func legacyDPIObject(raw json.RawMessage, a, b string) (pair dpiPair, ok bool, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return dpiPair{}, false, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return dpiPair{}, false, err
	}
	var typ string
	if t, has := obj["type"]; has {
		if err := json.Unmarshal(t, &typ); err != nil {
			return dpiPair{}, false, fmt.Errorf("type: %v", err)
		}
	}
	var av, bv float64
	if err := json.Unmarshal(obj[a], &av); err != nil {
		return dpiPair{}, false, fmt.Errorf("%s: %v", a, err)
	}
	if err := json.Unmarshal(obj[b], &bv); err != nil {
		return dpiPair{}, false, fmt.Errorf("%s: %v", b, err)
	}
	return dpiPair{A: av, B: bv, Logical: typ != "Physical"}, true, nil
}

// windowDPIArgs is the argument shape shared by Size/Position commands:
// Tauri's {label, value: {Logical|Physical: {...}}}, plus the older Gouri
// forms {size|position: {...}} and flat {width, height} / {x, y} (logical).
type windowDPIArgs struct {
	Label    string          `json:"label"`
	Value    json.RawMessage `json:"value"`
	Size     json.RawMessage `json:"size"`
	Position json.RawMessage `json:"position"`
	Width    *float64        `json:"width"`
	Height   *float64        `json:"height"`
	X        *float64        `json:"x"`
	Y        *float64        `json:"y"`
}

// pair returns the requested size (a/b = width/height) or position (x/y).
func (w windowDPIArgs) pair(position bool) (dpiPair, bool, error) {
	a, b, legacy, fa, fb := "width", "height", w.Size, w.Width, w.Height
	if position {
		a, b, legacy, fa, fb = "x", "y", w.Position, w.X, w.Y
	}
	if len(bytes.TrimSpace(w.Value)) > 0 {
		return decodeDPIValue(w.Value, a, b)
	}
	if len(bytes.TrimSpace(legacy)) > 0 {
		return legacyDPIObject(legacy, a, b)
	}
	if fa != nil || fb != nil {
		if fa == nil || fb == nil {
			return dpiPair{}, false, fmt.Errorf("requires both %q and %q", a, b)
		}
		return dpiPair{A: *fa, B: *fb, Logical: true}, true, nil
	}
	return dpiPair{}, false, nil
}

// toPhysical converts pair to physical pixels for window label, querying the
// scale factor only for logical values.
func (p *WindowPlugin) toPhysical(op, label string, pair dpiPair) (int, int, error) {
	if !pair.Logical {
		a, b := pair.physical(1)
		return a, b, nil
	}
	scale, err := p.scaleFactor(op, label)
	if err != nil {
		return 0, 0, err
	}
	a, b := pair.physical(scale)
	return a, b, nil
}

// scaleFactor returns the window's scale factor for converting logical pixels.
func (p *WindowPlugin) scaleFactor(op, label string) (float64, error) {
	metrics, ok := p.controller.(WindowMetricsController)
	if !ok {
		return 0, codedErr(ErrCodeUnsupported, "window controller cannot convert logical pixels for "+op+" (no scale factor)")
	}
	scale, err := metrics.WindowScaleFactor(label)
	if err != nil {
		return 0, codedErrf(ErrCodeNotFound, "window %s %q scale factor: %v", op, label, err)
	}
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		return 0, codedErrf(ErrCodeInternal, "window %s %q: invalid scale factor %v", op, label, scale)
	}
	return scale, nil
}
