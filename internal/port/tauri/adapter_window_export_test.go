package tauri

import (
	"github.com/choism4/gouri/internal/port/dpi"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// RefuseDestroy makes every later Destroy of w fail.
func RefuseDestroy(w *Window, err error) {
	w.detached.Dispatcher = refusingDispatch{w.detached.Dispatcher, err}
}

type refusingDispatch struct {
	rt.WindowDispatch
	err error
}

func (d refusingDispatch) Destroy() error { return d.err }

// RecordWindow puts a recorder in the place of the native window of w. It says no and has the numbers
// below, and only the flag named yes is on. The function it gives returns the calls since the last time.
func RecordWindow(w *Window, yes string) func() []string {
	d := &fakeRTDispatcher{scale: 2, title: "recorded",
		innerPos: dpi.PhysicalPosition{X: 1, Y: 2}, outerPos: dpi.PhysicalPosition{X: 3, Y: 4},
		innerSize: dpi.PhysicalSize{Width: 5, Height: 6}, outerSize: dpi.PhysicalSize{Width: 7, Height: 8},
		maximized: yes == "maximized", minimized: yes == "minimized", fullscreen: yes == "fullscreen",
		focused: yes == "focused", visible: yes == "visible", decorated: yes == "decorated",
		resizable: yes == "resizable", enabled: yes == "enabled", alwaysOnTop: yes == "always_on_top",
		maximizable: yes == "maximizable", minimizable: yes == "minimizable", closable: yes == "closable",
		monitor: &rt.Monitor{Position: dpi.PhysicalPosition{X: -9, Y: 10}, Size: dpi.PhysicalSize{Width: 11, Height: 12}, ScaleFactor: 1.5,
			WorkArea: rt.PhysicalRect{Position: dpi.PhysicalPosition{X: 13, Y: 14}, Size: dpi.PhysicalSize{Width: 15, Height: 16}}}}
	w.detached.Dispatcher = d
	return func() []string {
		d.mu.Lock()
		defer d.mu.Unlock()
		calls := d.calls
		d.calls = nil
		return calls
	}
}
