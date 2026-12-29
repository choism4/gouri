package tauricmd

import (
	"context"
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/desktopmonitor"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestMonitorAndRectResults(t *testing.T) {
	m := tauri.Monitor{ScaleFactor: 1.25}
	m.Position.X = -1920
	m.Size.Width, m.Size.Height = 1920, 1080
	m.WorkArea.Position.X, m.WorkArea.Position.Y = -1920, 24
	m.WorkArea.Size.Width, m.WorkArea.Size.Height = 1920, 1056
	for _, tc := range []struct {
		value any
		want  string
	}{
		{desktopmonitor.Snapshot(m, false), `{"name":null,"size":{"width":1920,"height":1080},"position":{"x":-1920,"y":0},"scaleFactor":1.25}`},
		{desktopmonitor.Snapshot(m, true), `{"name":null,"size":{"width":1920,"height":1080},"position":{"x":-1920,"y":0},"workArea":{"position":{"x":-1920,"y":24},"size":{"width":1920,"height":1056}},"scaleFactor":1.25}`},
		{DefaultRect(), `{"position":{"Logical":{"x":0,"y":0}},"size":{"Logical":{"width":0,"height":0}}}`},
		{Rect{Position: Position{Physical: &PhysicalPosition[int32]{X: -9}}, Size: Size{Logical: &LogicalSize[float64]{Height: .25}}}, `{"position":{"Physical":{"x":-9,"y":0}},"size":{"Logical":{"width":0,"height":0.25}}}`},
		{LogicalRect[float64, float32]{Position: LogicalPosition[float64]{Y: 3.75}, Size: LogicalSize[float32]{Width: .1}}, `{"position":{"x":0,"y":3.75},"size":{"width":0.1,"height":0}}`},
	} {
		if out, err := ipc.MarshalTauriJSON(tc.value); err != nil || string(out) != tc.want {
			t.Errorf("%T: %s (%v), want %s", tc.value, out, err, tc.want)
		}
	}
	name := "Secondary"
	m.Name = &name
	out := desktopmonitor.Snapshot(m, true)
	*out.Name = "Changed"
	if name != "Secondary" {
		t.Fatal("result retained the native name pointer")
	}
}

func TestMonitorRequiresCallingWindow(t *testing.T) {
	if _, err := CurrentMonitor(t.Context()); err == nil {
		t.Fatal("standalone command had a window")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, lookup := range []func(context.Context) (*Monitor, error){CurrentMonitor, PrimaryMonitor, func(ctx context.Context) (*Monitor, error) { return MonitorFromPoint(ctx, 0, 0) }} {
		if m, err := lookup(ctx); m != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("%v, %v", m, err)
		}
	}
	if ms, err := AvailableMonitors(ctx); ms != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("%v, %v", ms, err)
	}
}
