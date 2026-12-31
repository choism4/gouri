package runtime

import (
	"fmt"

	"github.com/choism4/gouri/pkg/core"
)

// WindowByLabel looks up an open desktop window, for example in WithSetup.
// It returns nil and false for a window that has not been created or has closed.
func WindowByLabel(app core.App, label string) (core.Window, bool) {
	w := windowByLabel(app, label)
	return w, w != nil
}

// WindowEval returns a function that runs JavaScript in the window with a label, for the plugins that send to the window
// which has called them: upload.WithWindowEval and websocket.WithWindowEval.
func WindowEval(app core.App) func(label, js string) error {
	return func(label, js string) error {
		w := windowByLabel(app, label)
		if w == nil {
			return fmt.Errorf("window %q not found", label)
		}
		return w.Eval(js)
	}
}
