package plugin

import (
	"context"
	"encoding/json"
	"math"
	"strings"
)

// CmdWindowSetFullscreenOnMonitor is Window.setFullscreenOnMonitor:
// {label, value: {x, y}}, a physical position inside the target monitor.
const CmdWindowSetFullscreenOnMonitor = "plugin:window|set_fullscreen_on_monitor"

// WindowFullscreenOnMonitorController makes a window fullscreen on the
// monitor containing the physical point (x, y). It does nothing when no
// monitor contains the point, as Tauri does.
type WindowFullscreenOnMonitorController interface {
	SetWindowFullscreenOnMonitor(label string, x, y float64) error
}

func (p *WindowPlugin) handleSetFullscreenOnMonitor(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "set_fullscreen_on_monitor"
	var args struct {
		Label string `json:"label"`
		Value *struct {
			X *float64 `json:"x"`
			Y *float64 `json:"y"`
		} `json:"value"`
	}
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s options: %v", op, err)
	}
	if args.Value == nil || args.Value.X == nil || args.Value.Y == nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s requires \"value\": {x, y} (a physical position)", op)
	}
	x, y := *args.Value.X, *args.Value.Y
	if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s: position must be finite", op)
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowFullscreenOnMonitorController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	if err := ctrl.SetWindowFullscreenOnMonitor(label, x, y); err != nil {
		return nil, p.windowFlagErr(op, label, err)
	}
	return nil, nil
}
