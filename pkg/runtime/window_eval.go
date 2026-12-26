package runtime

import (
	"fmt"

	"github.com/choism4/gouri/pkg/core"
)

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
