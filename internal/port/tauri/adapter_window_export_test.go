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

// RefuseScripts makes every Eval of w fail, until the function it gives is called.
func RefuseScripts(w *Webview, err error) (stop func()) {
	before := w.detached.Dispatcher
	w.detached.Dispatcher = refusingViewDispatch{before, err}
	return func() { w.detached.Dispatcher = before }
}

type refusingViewDispatch struct {
	rt.WebviewDispatch
	err error
}

func (d refusingViewDispatch) EvalScript(string) error { return d.err }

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

// BlockAndRefuseDestroy makes the next Destroy of w close entered, wait for gate, and return err.
func BlockAndRefuseDestroy(w *Window, entered chan<- struct{}, gate <-chan struct{}, err error) {
	w.detached.Dispatcher = blockingRefuseDispatch{w.detached.Dispatcher, entered, gate, err}
}

type blockingRefuseDispatch struct {
	rt.WindowDispatch
	entered chan<- struct{}
	gate    <-chan struct{}
	err     error
}

func (d blockingRefuseDispatch) Destroy() error {
	close(d.entered)
	<-d.gate
	return d.err
}

// CloseWindowForTest removes w from its manager, simulating WindowEventDestroyed before adopt runs.
func CloseWindowForTest(w *Window) {
	w.app.manager().OnWindowClose(w.Label())
}

// CountDestroy wraps w's dispatcher so every Destroy increments *count and runs fail if non-nil.
func CountDestroy(w *Window, count *int, fail func(n int) error) {
	w.detached.Dispatcher = countingDispatch{w.detached.Dispatcher, count, fail}
}

type countingDispatch struct {
	rt.WindowDispatch
	count *int
	fail  func(n int) error
}

func (d countingDispatch) Destroy() error {
	*d.count++
	if d.fail != nil {
		if err := d.fail(*d.count); err != nil {
			return err
		}
	}
	return d.WindowDispatch.Destroy()
}

// FailAttachWebview replaces attachWebviewFn for the duration of a test and returns a restore func.
func FailAttachWebview(fn func(w *Window) error) func() {
	old := attachWebviewFn
	attachWebviewFn = func(m *AppManager, w *Window, d rt.DetachedWebview, https bool) (*Webview, error) {
		if err := fn(w); err != nil {
			return nil, err
		}
		return old(m, w, d, https)
	}
	return func() { attachWebviewFn = old }
}
