// Package desktopcontract contains checks shared by desktop integration tests.
package desktopcontract

import (
	"errors"
	"fmt"
	"slices"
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

// WindowControls is what an application offers on every system beside core.App, for one window or
// for the monitors. The names are those of the optional interfaces in pkg/core and pkg/plugin.
type WindowControls interface {
	core.App
	core.NativeWindowController
	core.MonitorProvider
	WindowExists(string) bool
	ListWindows() []string
	IsWindowVisible(string) (bool, error)
	FocusWindow(string) error
	SetWindowTitle(label, title string) error
	WindowTitle(string) (string, error)
	SetWindowMinSize(label string, width, height int) error
	SetWindowTheme(label, theme string) error
	WindowFlag(label, flag string) (bool, error)
	SetWindowFlag(label, flag string, on bool) error
	WindowOuterSize(string) (int, int, error)
	CursorPosition() (float64, float64, error)
}

// CheckWindowControls asks for things whose answer is the same everywhere: errors, handles, flags,
// monitors. goos is the system that app stands for. The window stays hidden.
func CheckWindowControls(app WindowControls, goos string) error {
	const label, gone = "contract-controls", "contract-gone"
	hidden := false
	w, err := app.CreateWindow(core.WindowOptions{Label: label, URL: "about:blank", Resizable: true, Visible: &hidden})
	if err != nil {
		return err
	}
	defer w.Close()
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	// Nobody has a window with the other label.
	for name, err := range map[string]error{
		"FocusWindow":      app.FocusWindow(gone),
		"SetWindowTitle":   app.SetWindowTitle(gone, "x"),
		"SetWindowMinSize": app.SetWindowMinSize(gone, 1, 1),
		"SetWindowFlag":    app.SetWindowFlag(gone, "closable", true),
	} {
		if err == nil || err.Error() != `window "`+gone+`" not found` {
			fail("%s without a window: %v", name, err)
		}
	}
	if m, err := app.CurrentMonitor(gone); m != nil || err == nil || err.Error() != `window "`+gone+`" not found` {
		fail("CurrentMonitor without a window: %v %v", m, err)
	}
	if app.WindowExists(gone) || !app.WindowExists(label) || !slices.Contains(app.ListWindows(), label) {
		fail("WindowExists or ListWindows: %q", app.ListWindows())
	}
	if app.WindowNativeHandle(gone) != 0 || app.WindowToplevelHandle(gone) != 0 || app.WindowWebViewHandle(gone) != 0 || app.WindowBackingScale(gone) != 0 || app.WindowIsVisible(gone) {
		fail("a window that does not exist has a handle, a scale or is visible")
	}

	native, ok := w.(core.NativeWindowProvider)
	if !ok || native.NativeHandle() == 0 {
		fail("the window has no NativeHandle: %t", ok)
	}
	if app.WindowNativeHandle(label) == 0 || app.WindowToplevelHandle(label) == 0 || app.WindowWebViewHandle(label) == 0 {
		fail("handles %#x %#x %#x", app.WindowNativeHandle(label), app.WindowToplevelHandle(label), app.WindowWebViewHandle(label))
	}
	if goos == "darwin" && (app.WindowNativeHandle(label) == app.WindowToplevelHandle(label) || app.WindowWebViewHandle(label) == app.WindowToplevelHandle(label)) {
		fail("NSView, NSWindow and WKWebView must differ")
	}
	if app.WindowBackingScale(label) <= 0 {
		fail("scale %g", app.WindowBackingScale(label))
	}
	if visible, err := app.IsWindowVisible(label); err != nil || visible || app.WindowIsVisible(label) {
		fail("the hidden window is visible: %t %v", visible, err)
	}
	if r, ok := w.(core.WindowReloader); !ok || r.Reload() != nil {
		fail("Reload: %t", ok)
	}
	if err := app.SetWindowTitle(label, "Controls"); err != nil {
		fail("SetWindowTitle: %w", err)
	}
	if title, err := app.WindowTitle(label); title != "Controls" || err != nil {
		fail("title %q %v", title, err)
	}
	if width, height, err := app.WindowOuterSize(label); err != nil || width <= 0 || height <= 0 {
		fail("outer size %dx%d %v", width, height, err)
	}
	if err := app.SetWindowMinSize(label, -1, 0); err == nil || err.Error() != goos+": min size must be non-negative (-1, 0)" {
		fail("negative minimum: %v", err)
	}
	if err := errors.Join(app.SetWindowMinSize(label, 300, 200), app.SetWindowMinSize(label, 0, 0), app.SetWindowTheme(label, " Dark "), app.SetWindowTheme(label, "")); err != nil {
		fail("minimum or theme: %w", err)
	}
	if err := app.SetWindowTheme(label, "pink"); (err == nil) != (goos == "darwin") {
		fail("unknown theme: %v", err)
	}

	for _, flag := range []string{"resizable", "decorated", "alwaysOnTop", "maximizable", "minimizable", "closable", "enabled"} {
		if on, err := app.WindowFlag(label, flag); err != nil || on != (flag != "alwaysOnTop") {
			fail("flag %s at the start: %t %v", flag, on, err)
		}
	}
	for _, flag := range []string{"closable", "minimizable", "maximizable"} {
		for _, on := range []bool{false, true} {
			err := app.SetWindowFlag(label, flag, on)
			if goos == "linux" && !on && errors.Is(err, errors.ErrUnsupported) {
				continue // Wayland
			}
			if got, e := app.WindowFlag(label, flag); err != nil || e != nil || got != on {
				fail("flag %s set to %t: %t %v %v", flag, on, got, err, e)
			}
		}
	}
	for flag, system := range map[string]string{"visibleOnAllWorkspaces": "windows", "contentProtected": "linux"} {
		if err := app.SetWindowFlag(label, flag, false); err != nil {
			fail("flag %s off: %w", flag, err)
		}
		if system != goos {
			continue
		}
		if err := app.SetWindowFlag(label, flag, true); !errors.Is(err, errors.ErrUnsupported) {
			fail("flag %s, which %s does not have: %v", flag, goos, err)
		}
	}
	if _, err := app.WindowFlag(label, "focusable"); err == nil || err.Error() != goos+`: unknown window flag "focusable"` {
		fail("flag without a getter: %v", err)
	}
	if err := app.SetWindowFlag(label, "resizable", true); err == nil || err.Error() != goos+`: window flag "resizable" has no setter` {
		fail("flag without a setter: %v", err)
	}

	if _, _, err := app.CursorPosition(); err != nil {
		fail("CursorPosition: %w", err)
	}
	all, err := app.AvailableMonitors()
	primary, e := app.PrimaryMonitor()
	if err != nil || e != nil || len(all) == 0 || primary == nil {
		fail("monitors %v, primary %v: %v %v", all, primary, err, e)
		return errors.Join(errs...)
	}
	if primary.Size.Width <= 0 || primary.Size.Height <= 0 || primary.ScaleFactor <= 0 || primary.WorkArea.Size.Width <= 0 {
		fail("primary monitor %+v", *primary)
	}
	at, err := app.MonitorFromPoint(float64(primary.Position.X), float64(primary.Position.Y))
	if err != nil || at == nil || at.Position != primary.Position || at.Size != primary.Size {
		fail("monitor at the corner of the primary one: %+v %v", at, err)
	}
	if far, err := app.MonitorFromPoint(1e6, 1e6); far != nil || err != nil {
		fail("monitor far away: %+v %v", far, err)
	}
	if m, err := app.CurrentMonitor(label); m == nil || err != nil {
		fail("CurrentMonitor: %v %v", m, err)
	}
	return errors.Join(errs...)
}

// CheckChildView tries core.NativeChildHost, which macOS and Windows have.
func CheckChildView(app interface {
	core.App
	core.NativeChildHost
}, goos string) error {
	const label = "contract-child"
	hidden := false
	w, err := app.CreateWindow(core.WindowOptions{Label: label, URL: "about:blank", Visible: &hidden})
	if err != nil {
		return err
	}
	defer w.Close()
	zero := map[string]string{"darwin": "darwin: child NSView handle must not be zero", "windows": "windows: child HWND must not be zero"}[goos]
	for name, err := range map[string]error{
		"attach": app.AttachNativeChildView(label, 0, core.NativeZOrderAbove), "detach": app.DetachNativeChildView(label, 0)} {
		if err == nil || err.Error() != zero {
			return fmt.Errorf("%s without a child: %v", name, err)
		}
	}
	missing := `window "contract-gone" not found`
	if err := app.AttachNativeChildView("contract-gone", 1, core.NativeZOrderAbove); err == nil || err.Error() != missing {
		return fmt.Errorf("attach without a window: %v", err)
	}
	return nil
}
