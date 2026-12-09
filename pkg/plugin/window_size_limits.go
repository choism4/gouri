package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// Window size limit commands, matching Tauri's window plugin.
const (
	CmdWindowSetMaxSize         = "plugin:window|set_max_size"
	CmdWindowSetSizeConstraints = "plugin:window|set_size_constraints"
)

// WindowMaxSizeController is an optional extension that limits a window's
// inner size. Sizes are physical pixels; 0 on an axis removes that axis's
// limit, as WindowStateController.SetWindowMinSize does for minimums.
type WindowMaxSizeController interface {
	SetWindowMaxSize(label string, width, height int) error
}

func (p *WindowPlugin) registerSizeLimitCommands(b CommandBinder) {
	b.Bind(CmdWindowSetMaxSize, p.handleSetMaxSize)
	b.Bind(CmdWindowSetSizeConstraints, p.handleSetSizeConstraints)
}

func (p *WindowPlugin) requireMaxSizeController(op string) (WindowMaxSizeController, error) {
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowMaxSizeController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	return ctrl, nil
}

// handleSetMaxSize is Window.setMaxSize: {label, value: Size | null}. A null
// value (Tauri: Option::None) removes the limit.
func (p *WindowPlugin) handleSetMaxSize(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowDPIArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_max_size options: %v", err)
	}
	size, ok, err := args.pair(false)
	if err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_max_size: %v", err)
	}
	ctrl, err := p.requireMaxSizeController("set_max_size")
	if err != nil {
		return nil, err
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	w, h := 0, 0
	if ok {
		if w, h, err = p.toPhysical("set_max_size", label, size); err != nil {
			return nil, err
		}
		if w <= 0 || h <= 0 {
			return nil, codedErr(ErrCodeInvalidArgs, "window set_max_size requires positive width and height")
		}
	}
	if err := ctrl.SetWindowMaxSize(label, w, h); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_max_size %q: %v", label, err)
	}
	return nil, nil
}

// pixelUnit is one axis of Tauri's WindowSizeConstraints: null, a bare number
// (logical), {"Logical": n} or {"Physical": n}.
type pixelUnit struct {
	set     bool
	value   float64
	logical bool
}

func (u *pixelUnit) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if bytes.Equal(b, []byte("null")) {
		*u = pixelUnit{}
		return nil
	}
	var n float64
	if err := json.Unmarshal(b, &n); err == nil {
		*u = pixelUnit{set: true, value: n, logical: true}
		return u.validate()
	}
	var tagged struct {
		Logical  *float64 `json:"Logical"`
		Physical *float64 `json:"Physical"`
	}
	if err := json.Unmarshal(b, &tagged); err != nil {
		return fmt.Errorf("pixel unit must be a number, {\"Logical\": n} or {\"Physical\": n}: %v", err)
	}
	switch {
	case tagged.Logical != nil && tagged.Physical == nil:
		*u = pixelUnit{set: true, value: *tagged.Logical, logical: true}
	case tagged.Physical != nil && tagged.Logical == nil:
		*u = pixelUnit{set: true, value: *tagged.Physical}
	default:
		return fmt.Errorf("pixel unit needs exactly one of \"Logical\" or \"Physical\"")
	}
	return u.validate()
}

func (u *pixelUnit) validate() error {
	if math.IsNaN(u.value) || math.IsInf(u.value, 0) || u.value < 0 {
		return fmt.Errorf("pixel unit must be a non-negative finite number")
	}
	return nil
}

type windowSizeConstraints struct {
	MinWidth  pixelUnit `json:"minWidth"`
	MinHeight pixelUnit `json:"minHeight"`
	MaxWidth  pixelUnit `json:"maxWidth"`
	MaxHeight pixelUnit `json:"maxHeight"`
}

type windowSizeConstraintsArgs struct {
	Label string                 `json:"label"`
	Value *windowSizeConstraints `json:"value"`
}

// handleSetSizeConstraints is Window.setSizeConstraints: each axis of the
// minimum and maximum inner size is set or removed independently.
func (p *WindowPlugin) handleSetSizeConstraints(ctx context.Context, payload json.RawMessage) (any, error) {
	var args windowSizeConstraintsArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_size_constraints options: %v", err)
	}
	minCtrl, err := p.requireStateController("set_size_constraints")
	if err != nil {
		return nil, err
	}
	maxCtrl, err := p.requireMaxSizeController("set_size_constraints")
	if err != nil {
		return nil, err
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	var c windowSizeConstraints
	if args.Value != nil {
		c = *args.Value
	}
	scale := 1.0
	for _, u := range []pixelUnit{c.MinWidth, c.MinHeight, c.MaxWidth, c.MaxHeight} {
		if u.set && u.logical {
			if scale, err = p.scaleFactor("set_size_constraints", label); err != nil {
				return nil, err
			}
			break
		}
	}
	phys := func(u pixelUnit) int {
		if !u.set {
			return 0
		}
		if u.logical {
			return int(math.Round(u.value * scale))
		}
		return int(math.Round(u.value))
	}
	minW, minH, maxW, maxH := phys(c.MinWidth), phys(c.MinHeight), phys(c.MaxWidth), phys(c.MaxHeight)
	if (maxW > 0 && minW > maxW) || (maxH > 0 && minH > maxH) {
		return nil, codedErrf(ErrCodeInvalidArgs, "window set_size_constraints: minimum (%d, %d) exceeds maximum (%d, %d)", minW, minH, maxW, maxH)
	}
	if err := minCtrl.SetWindowMinSize(label, minW, minH); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_size_constraints %q: %v", label, err)
	}
	if err := maxCtrl.SetWindowMaxSize(label, maxW, maxH); err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window set_size_constraints %q: %v", label, err)
	}
	return nil, nil
}
