package tauri

import rt "github.com/choism4/gouri/internal/port/tauriruntime"

// RefuseDestroy makes every later Destroy of w fail.
func RefuseDestroy(w *Window, err error) {
	w.detached.Dispatcher = refusingDispatch{w.detached.Dispatcher, err}
}

type refusingDispatch struct {
	rt.WindowDispatch
	err error
}

func (d refusingDispatch) Destroy() error { return d.err }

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
