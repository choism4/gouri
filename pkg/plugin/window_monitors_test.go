package plugin_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type monitorsMock struct {
	extendedWindowMock
	monitors []core.Monitor
	current  map[string]int
}

func (m *monitorsMock) CurrentMonitor(label string) (*core.Monitor, error) {
	if err := m.check(label); err != nil {
		return nil, err
	}
	i, ok := m.current[label]
	if !ok {
		return nil, nil
	}
	return &m.monitors[i], nil
}
func (m *monitorsMock) PrimaryMonitor() (*core.Monitor, error) { return &m.monitors[0], nil }
func (m *monitorsMock) AvailableMonitors() ([]core.Monitor, error) {
	return m.monitors, nil
}
func (m *monitorsMock) MonitorFromPoint(x, y float64) (*core.Monitor, error) {
	for i, mon := range m.monitors {
		if x >= float64(mon.Position.X) && x < float64(mon.Position.X)+float64(mon.Size.Width) &&
			y >= float64(mon.Position.Y) && y < float64(mon.Position.Y)+float64(mon.Size.Height) {
			return &m.monitors[i], nil
		}
	}
	return nil, nil
}

func TestMonitorCommandsMatchTauri(t *testing.T) {
	name := "Monitor #1"
	ctrl := &monitorsMock{
		extendedWindowMock: *newExtendedWindowMock("main", "second"),
		monitors: []core.Monitor{
			{Name: &name, Size: core.MonitorSize{Width: 2880, Height: 1800}, WorkArea: core.MonitorRect{Position: core.MonitorPos{Y: 50}, Size: core.MonitorSize{Width: 2880, Height: 1610}}, ScaleFactor: 2},
			{Position: core.MonitorPos{X: 2880}, Size: core.MonitorSize{Width: 1920, Height: 1080}, ScaleFactor: 1},
		},
		current: map[string]int{"main": 0, "second": 1},
	}
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(ctx context.Context, cmd, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(ctx, core.InvokeRequest{ID: "req", Cmd: cmd, Args: json.RawMessage(args)})
	}
	asJSON := func(v any) string {
		b, _ := json.Marshal(v)
		return string(b)
	}
	bg := context.Background()

	resp := call(bg, plugin.CmdWindowPrimaryMonitor, ``)
	want := `{"name":"Monitor #1","size":{"width":2880,"height":1800},"position":{"x":0,"y":0},"workArea":{"position":{"x":0,"y":50},"size":{"width":2880,"height":1610}},"scaleFactor":2}`
	if !resp.OK || asJSON(resp.Data) != want {
		t.Fatalf("primary_monitor = %+v\n got %s\nwant %s", resp, asJSON(resp.Data), want)
	}
	if resp := call(bg, plugin.CmdWindowAvailableMonitors, ``); !resp.OK || !strings.Contains(asJSON(resp.Data), `"name":null`) {
		t.Fatalf("available_monitors = %s, want two monitors, the second with name null", asJSON(resp.Data))
	}
	// Upstream calls current_monitor without a label: the calling window's.
	fromSecond := ipc.WithNativeWindowLabel(bg, "second")
	if resp := call(fromSecond, plugin.CmdWindowCurrentMonitor, ``); !resp.OK || !strings.Contains(asJSON(resp.Data), `"x":2880`) {
		t.Fatalf("current_monitor from second = %s, want the second monitor", asJSON(resp.Data))
	}
	if resp := call(bg, plugin.CmdWindowMonitorFromPoint, `{"x":3000,"y":10}`); !resp.OK || !strings.Contains(asJSON(resp.Data), `"x":2880`) {
		t.Fatalf("monitor_from_point(3000,10) = %s", asJSON(resp.Data))
	}
	if resp := call(bg, plugin.CmdWindowMonitorFromPoint, `{"x":-50000,"y":10}`); !resp.OK || resp.Data != nil {
		t.Fatalf("monitor_from_point off every display = %+v, want null", resp)
	}
	if resp := call(bg, plugin.CmdWindowMonitorFromPoint, `{"x":1}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("monitor_from_point without y = %+v, want ERR_INVALID_ARGS", resp)
	}
}
