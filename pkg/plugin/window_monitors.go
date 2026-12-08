package plugin

import (
	"context"
	"encoding/json"
	"math"

	"github.com/choism4/gouri/pkg/core"
)

// Monitor commands, matching Tauri's window plugin.
const (
	CmdWindowCurrentMonitor    = "plugin:window|current_monitor"
	CmdWindowPrimaryMonitor    = "plugin:window|primary_monitor"
	CmdWindowAvailableMonitors = "plugin:window|available_monitors"
	CmdWindowMonitorFromPoint  = "plugin:window|monitor_from_point"
)

// MonitorController is an optional extension that describes the displays.
// A nil *core.Monitor means "no such monitor" and is returned to the page as
// null, as Tauri's Option<Monitor> is.
type MonitorController interface {
	CurrentMonitor(label string) (*core.Monitor, error)
	PrimaryMonitor() (*core.Monitor, error)
	AvailableMonitors() ([]core.Monitor, error)
	MonitorFromPoint(x, y float64) (*core.Monitor, error)
}

func (p *WindowPlugin) registerMonitorCommands(b CommandBinder) {
	b.Bind(CmdWindowCurrentMonitor, p.handleCurrentMonitor)
	b.Bind(CmdWindowPrimaryMonitor, p.handlePrimaryMonitor)
	b.Bind(CmdWindowAvailableMonitors, p.handleAvailableMonitors)
	b.Bind(CmdWindowMonitorFromPoint, p.handleMonitorFromPoint)
	b.Bind(CmdWindowSetFullscreenOnMonitor, p.handleSetFullscreenOnMonitor)
}

func (p *WindowPlugin) requireMonitorController(op string) (MonitorController, error) {
	if p.controller == nil {
		return nil, codedErr(ErrCodeUnsupported, "window controller is not configured")
	}
	ctrl, ok := p.controller.(MonitorController)
	if !ok {
		return nil, codedErr(ErrCodeUnsupported, "window controller does not support "+op)
	}
	return ctrl, nil
}

// monitorResult keeps a missing monitor as JSON null.
func monitorResult(m *core.Monitor) any {
	if m == nil {
		return nil
	}
	return m
}

// handleCurrentMonitor is currentMonitor(): the monitor of the calling window
// (or of "label" when given).
func (p *WindowPlugin) handleCurrentMonitor(ctx context.Context, payload json.RawMessage) (any, error) {
	label, err := decodeWindowLabel(ctx, payload)
	if err != nil {
		return nil, err
	}
	ctrl, err := p.requireMonitorController("current_monitor")
	if err != nil {
		return nil, err
	}
	m, err := ctrl.CurrentMonitor(label)
	if err != nil {
		return nil, codedErrf(ErrCodeNotFound, "window current_monitor %q: %v", label, err)
	}
	return monitorResult(m), nil
}

func (p *WindowPlugin) handlePrimaryMonitor(_ context.Context, _ json.RawMessage) (any, error) {
	ctrl, err := p.requireMonitorController("primary_monitor")
	if err != nil {
		return nil, err
	}
	m, err := ctrl.PrimaryMonitor()
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "window primary_monitor: %v", err)
	}
	return monitorResult(m), nil
}

func (p *WindowPlugin) handleAvailableMonitors(_ context.Context, _ json.RawMessage) (any, error) {
	ctrl, err := p.requireMonitorController("available_monitors")
	if err != nil {
		return nil, err
	}
	ms, err := ctrl.AvailableMonitors()
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "window available_monitors: %v", err)
	}
	if ms == nil {
		ms = []core.Monitor{}
	}
	return ms, nil
}

type monitorFromPointArgs struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
}

func (p *WindowPlugin) handleMonitorFromPoint(_ context.Context, payload json.RawMessage) (any, error) {
	var args monitorFromPointArgs
	if err := unmarshalOptionalJSON(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "window monitor_from_point options: %v", err)
	}
	if args.X == nil || args.Y == nil || math.IsNaN(*args.X) || math.IsNaN(*args.Y) || math.IsInf(*args.X, 0) || math.IsInf(*args.Y, 0) {
		return nil, codedErr(ErrCodeInvalidArgs, "window monitor_from_point requires finite numeric \"x\" and \"y\"")
	}
	ctrl, err := p.requireMonitorController("monitor_from_point")
	if err != nil {
		return nil, err
	}
	m, err := ctrl.MonitorFromPoint(*args.X, *args.Y)
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "window monitor_from_point: %v", err)
	}
	return monitorResult(m), nil
}
