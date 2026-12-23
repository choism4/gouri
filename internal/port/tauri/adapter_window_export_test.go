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
