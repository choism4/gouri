// Package desktopcontract contains checks shared by desktop integration tests.
package desktopcontract

import (
	"fmt"

	"github.com/choism4/gouri/pkg/core"
)

// CheckWindowDefaults runs only inside the guarded native test processes.
// The caller supplies a live application with the main label still free.
func CheckWindowDefaults(app interface {
	core.App
	WindowTitle(string) (string, error)
	WindowInnerSize(string) (int, int, error)
	WindowOuterSize(string) (int, int, error)
	WindowScaleFactor(string) (float64, error)
	CurrentMonitor(string) (*core.MonitorInfo, error)
}) error {
	hidden := false
	opts := core.WindowOptions{Visible: &hidden}
	w, err := app.CreateWindow(opts)
	if err != nil {
		return err
	}
	defer w.Close()
	if w.ID() != "main" {
		return fmt.Errorf("default label %q", w.ID())
	}
	if _, err := app.CreateWindow(opts); err == nil || err.Error() != `window "main" already exists` {
		return fmt.Errorf("duplicate label: %v", err)
	}
	title, err := app.WindowTitle(w.ID())
	if err != nil || title != "Gouri" {
		return fmt.Errorf("default title %q: %v", title, err)
	}
	width, height, err := app.WindowInnerSize(w.ID())
	if err != nil {
		return err
	}
	scale, err := app.WindowScaleFactor(w.ID())
	if err != nil || scale <= 0 {
		return fmt.Errorf("default size %dx%d at %g: %v", width, height, scale, err)
	}
	wantW := int(1024*scale + 0.5)
	wantH := int(768*scale + 0.5)
	wantW, wantH = clampDefaultWindowSize(w, wantW, wantH)
	if width != wantW || height != wantH {
		return fmt.Errorf("default size %dx%d at %g, want %dx%d", width, height, scale, wantW, wantH)
	}
	return nil
}
