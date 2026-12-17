package plugin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type mockMonitorWindowController struct {
	monitors map[string]*core.MonitorInfo
	primary  *core.MonitorInfo
	all      []core.MonitorInfo
	byPoint  func(x, y float64) (*core.MonitorInfo, error)
}

func (m *mockMonitorWindowController) WindowExists(label string) bool {
	_, ok := m.monitors[label]
	return ok
}
func (m *mockMonitorWindowController) SetWindowTitle(string, string) error { return nil }
func (m *mockMonitorWindowController) ShowWindow(string) error             { return nil }
func (m *mockMonitorWindowController) HideWindow(string) error             { return nil }
func (m *mockMonitorWindowController) CloseWindow(string) error            { return nil }

func (m *mockMonitorWindowController) CurrentMonitor(label string) (*core.MonitorInfo, error) {
	mon, ok := m.monitors[label]
	if !ok {
		return nil, fmt.Errorf("window %q not found", label)
	}
	return mon, nil
}

func (m *mockMonitorWindowController) PrimaryMonitor() (*core.MonitorInfo, error) {
	return m.primary, nil
}

func (m *mockMonitorWindowController) AvailableMonitors() ([]core.MonitorInfo, error) {
	return m.all, nil
}

func (m *mockMonitorWindowController) MonitorFromPoint(x, y float64) (*core.MonitorInfo, error) {
	if m.byPoint != nil {
		return m.byPoint(x, y)
	}
	return nil, nil
}

type minimalWindowController struct{}

func (minimalWindowController) WindowExists(string) bool          { return true }
func (minimalWindowController) SetWindowTitle(string, string) error { return nil }
func (minimalWindowController) ShowWindow(string) error           { return nil }
func (minimalWindowController) HideWindow(string) error           { return nil }
func (minimalWindowController) CloseWindow(string) error          { return nil }

func TestWindowPluginMonitorCommands(t *testing.T) {
	t.Parallel()

	primaryName := "Primary Display"
	secondaryName := "Secondary Display"
	primary := &core.MonitorInfo{
		Name:        &primaryName,
		Size:        core.MonitorSize{Width: 2560, Height: 1440},
		Position:    core.MonitorPosition{X: 0, Y: 0},
		WorkArea:    core.MonitorWorkArea{Position: core.MonitorPosition{X: 0, Y: 38}, Size: core.MonitorSize{Width: 2560, Height: 1402}},
		ScaleFactor: 2.0,
	}
	secondary := &core.MonitorInfo{
		Name:        &secondaryName,
		Size:        core.MonitorSize{Width: 1920, Height: 1080},
		Position:    core.MonitorPosition{X: 2560, Y: 0},
		WorkArea:    core.MonitorWorkArea{Position: core.MonitorPosition{X: 2560, Y: 0}, Size: core.MonitorSize{Width: 1920, Height: 1080}},
		ScaleFactor: 1.0,
	}

	ctrl := &mockMonitorWindowController{
		monitors: map[string]*core.MonitorInfo{
			"main":      primary,
			"inspector": secondary,
			"floating":  nil,
		},
		primary: primary,
		all:     []core.MonitorInfo{*primary, *secondary},
		byPoint: func(x, y float64) (*core.MonitorInfo, error) {
			if x >= 2560 && x < 4480 && y >= 0 && y < 1080 {
				return secondary, nil
			}
			if x >= 0 && x < 2560 && y >= 0 && y < 1440 {
				return primary, nil
			}
			return nil, nil
		},
	}

	router := ipc.NewRouter()
	wp := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl))
	if err := wp.RegisterOnRouter(router); err != nil {
		t.Fatalf("RegisterOnRouter: %v", err)
	}

	dispatch := func(ctx context.Context, cmd, rawArgs string) core.InvokeResponse {
		req := core.InvokeRequest{ID: "1", Cmd: cmd, Args: json.RawMessage(rawArgs)}
		return router.Handle(ctx, req)
	}

	// 1. current_monitor resolves caller window label from context.
	resp := dispatch(ipc.WithWindowLabel(context.Background(), "inspector"), plugin.CmdWindowCurrentMonitor, `{}`)
	if !resp.OK {
		t.Fatalf("current_monitor failed: %+v", resp)
	}
	b, _ := json.Marshal(resp.Data)
	var gotMon core.MonitorInfo
	if err := json.Unmarshal(b, &gotMon); err != nil {
		t.Fatalf("unmarshal monitor: %v", err)
	}
	if gotMon.Name == nil || *gotMon.Name != "Secondary Display" || gotMon.Size.Width != 1920 || gotMon.ScaleFactor != 1.0 {
		t.Fatalf("unexpected current_monitor: %+v", gotMon)
	}

	// 2. current_monitor returns nil for floating window with no screen.
	resp = dispatch(context.Background(), plugin.CmdWindowCurrentMonitor, `{"label":"floating"}`)
	if !resp.OK {
		t.Fatalf("floating current_monitor failed: %+v", resp)
	}
	if got, _ := json.Marshal(resp.Data); string(got) != "null" {
		t.Fatalf("expected null for nil monitor, got %s", string(got))
	}

	// 3. current_monitor returns ERR_NOT_FOUND for unknown label.
	resp = dispatch(context.Background(), plugin.CmdWindowCurrentMonitor, `{"label":"unknown"}`)
	if resp.OK {
		t.Fatalf("expected error for unknown window, got %+v", resp)
	}

	// 4. primary_monitor returns primary display.
	resp = dispatch(context.Background(), plugin.CmdWindowPrimaryMonitor, `{}`)
	if !resp.OK {
		t.Fatalf("primary_monitor failed: %+v", resp)
	}
	b, _ = json.Marshal(resp.Data)
	var gotPrimary core.MonitorInfo
	if err := json.Unmarshal(b, &gotPrimary); err != nil || gotPrimary.Name == nil || *gotPrimary.Name != "Primary Display" || gotPrimary.ScaleFactor != 2.0 {
		t.Fatalf("unexpected primary_monitor: %s (%v)", string(b), err)
	}

	// 5. available_monitors returns full slice.
	resp = dispatch(context.Background(), plugin.CmdWindowAvailableMonitors, `{}`)
	if !resp.OK {
		t.Fatalf("available_monitors failed: %+v", resp)
	}
	b, _ = json.Marshal(resp.Data)
	var gotAll []core.MonitorInfo
	if err := json.Unmarshal(b, &gotAll); err != nil || len(gotAll) != 2 {
		t.Fatalf("unexpected available_monitors: %s (%v)", string(b), err)
	}

	// 6. monitor_from_point resolves matching display, nil outside bounds, and rejects missing coords.
	resp = dispatch(context.Background(), plugin.CmdWindowMonitorFromPoint, `{"x":3000,"y":200}`)
	if !resp.OK {
		t.Fatalf("monitor_from_point failed: %+v", resp)
	}
	b, _ = json.Marshal(resp.Data)
	var gotPt core.MonitorInfo
	if err := json.Unmarshal(b, &gotPt); err != nil || gotPt.Name == nil || *gotPt.Name != "Secondary Display" {
		t.Fatalf("unexpected monitor_from_point: %s", string(b))
	}

	resp = dispatch(context.Background(), plugin.CmdWindowMonitorFromPoint, `{"x":9999,"y":9999}`)
	if !resp.OK {
		t.Fatalf("out-of-bounds monitor_from_point failed: %+v", resp)
	}
	if got, _ := json.Marshal(resp.Data); string(got) != "null" {
		t.Fatalf("expected null for out-of-bounds point, got %s", string(got))
	}

	resp = dispatch(context.Background(), plugin.CmdWindowMonitorFromPoint, `{"x":10}`)
	if resp.OK {
		t.Fatalf("expected ERR_INVALID_ARGS when y is missing, got %+v", resp)
	}

	// 7. Unsupported controller returns ERR_UNSUPPORTED.
	router2 := ipc.NewRouter()
	wp2 := plugin.NewWindowPlugin(plugin.WithWindowPluginController(minimalWindowController{}))
	if err := wp2.RegisterOnRouter(router2); err != nil {
		t.Fatal(err)
	}
	resp = router2.Handle(context.Background(), core.InvokeRequest{ID: "2", Cmd: plugin.CmdWindowCurrentMonitor})
	if resp.OK {
		t.Fatalf("expected unsupported error, got %+v", resp)
	}
}
