package plugin

import (
	"context"
	"encoding/json"
	"strings"
)

// CmdWindowStartResizeDragging is Window.startResizeDragging.
const CmdWindowStartResizeDragging = "plugin:window|start_resize_dragging"

// ResizeDirections lists Tauri's ResizeDirection values.
var ResizeDirections = []string{"East", "North", "NorthEast", "NorthWest", "South", "SouthEast", "SouthWest", "West"}

// WindowResizeDragController is an optional extension that starts a native
// resize from the given edge or corner while the primary button is held.
// Directions are ResizeDirections names.
type WindowResizeDragController interface {
	StartResizeDragging(label, direction string) error
}

func (p *WindowPlugin) registerResizeDragCommands(b CommandBinder) {
	b.Bind(CmdWindowStartResizeDragging, p.handleStartResizeDragging)
}

func (p *WindowPlugin) handleStartResizeDragging(ctx context.Context, payload json.RawMessage) (any, error) {
	const op = "start_resize_dragging"
	var args struct {
		Label string  `json:"label"`
		Value *string `json:"value"`
	}
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s options: %v", op, err)
	}
	valid := false
	if args.Value != nil {
		for _, d := range ResizeDirections {
			valid = valid || d == *args.Value
		}
	}
	if !valid {
		return nil, codedErrf(ErrCodeInvalidArgs, "window %s requires a ResizeDirection \"value\" (one of %s)", op, strings.Join(ResizeDirections, ", "))
	}
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(WindowResizeDragController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = callerWindowLabel(ctx)
	}
	if err := ctrl.StartResizeDragging(label, *args.Value); err != nil {
		return nil, p.windowFlagErr(op, label, err)
	}
	return nil, nil
}
