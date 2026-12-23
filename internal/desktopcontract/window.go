// Package desktopcontract contains checks shared by desktop integration tests.
package desktopcontract

import (
	"errors"
	"fmt"
	"strings"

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

// CheckConfiguredDisableIPC makes a window whose configuration has DisableIPC, with that option left
// out of the call. The backends of today go by the call alone. The port keeps the restriction of the
// configuration: sticks is true for it. blocked says whether a window has no IPC. The caller supplies
// an application that may still be configured.
func CheckConfiguredDisableIPC(app core.App, blocked func(core.Window) bool, sticks bool) error {
	hidden := false
	configured := core.WindowOptions{Label: "contract-quiet", DisableIPC: true}
	if err := app.Configure(core.Config{App: core.AppConfig{Windows: []core.WindowOptions{configured}}}); err != nil {
		return err
	}
	for _, c := range []struct {
		label         string
		disable, want bool
	}{
		{configured.Label, false, sticks},
		{"contract-open", false, false},
		{"contract-option", true, true},
	} {
		w, err := app.CreateWindow(core.WindowOptions{Label: c.label, URL: "about:blank", Visible: &hidden, DisableIPC: c.disable})
		if err != nil {
			return err
		}
		got := blocked(w)
		if err := w.Close(); err != nil {
			return err
		}
		if got != c.want {
			return fmt.Errorf("window %q with DisableIPC %t in the call: blocked %t, want %t", c.label, c.disable, got, c.want)
		}
	}
	return nil
}

// CheckLabelReuse destroys a window and makes one with the same label at once, on the main thread.
// The backends of today give the label free in DestroyWindow. The port keeps it, as Tauri does, until
// the event loop has handled the end of the window: kept is true for it. Its error must still start
// like the one for a label in use, because applications know that one only by its text.
func CheckLabelReuse(app interface {
	core.App
	core.MainThreadDispatcher
	DestroyWindow(string) error
}, kept bool) error {
	const label = "contract-reuse"
	hidden := false
	opts := core.WindowOptions{Label: label, URL: "about:blank", Visible: &hidden}
	err := errors.New("the main thread did not run the check")
	app.DispatchMainSync(func() {
		if _, err = app.CreateWindow(opts); err != nil {
			return
		}
		if err = app.DestroyWindow(label); err != nil {
			return
		}
		again, e := app.CreateWindow(opts)
		switch {
		case kept && (e == nil || !strings.HasPrefix(e.Error(), `window "`+label+`" already exists`)):
			err = fmt.Errorf("label right after DestroyWindow: %v", e)
		case !kept && e != nil:
			err = fmt.Errorf("label right after DestroyWindow: %w", e)
		}
		if e == nil {
			err = errors.Join(err, again.Close())
		}
	})
	return err
}
