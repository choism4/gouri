package windows_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/desktopapp/scenes"
	"github.com/choism4/gouri/internal/guitest"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/pkg/core"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

var (
	procGetPixel  = syswin32.Gdi32DLL.NewProc("GetPixel")
	procGetDCRef  = syswin32.User32DLL.NewProc("GetDC")
	procReleaseDC = syswin32.User32DLL.NewProc("ReleaseDC")
)

// TestE2EMatchesTauri drives Gouri through port/reference/windows-window/scenarios.txt
// and compares the native window state after every step with the state a real Tauri
// app was in after the same step (tauri.txt, recorded by the probe next to it).
func TestE2EMatchesTauri(t *testing.T) {
	guitest.Require(t)
	if os.Getenv("GOURI_TAURI_REFERENCE") != "1" {
		// It compares which window is in front, so nothing else may open windows
		// meanwhile. CI gives it a step of its own.
		t.Skip("needs the desktop for itself; set GOURI_TAURI_REFERENCE=1")
	}
	scenes.RunFor(t, 10*time.Minute, "tauri reference")
}

func tauriReference() error {
	var lines [2][]string
	for i, file := range []string{"scenarios.txt", "tauri.txt"} {
		var err error
		if lines[i], err = readReference(file); err != nil {
			return err
		}
	}
	scenarios, err := parseReference(lines[0], lines[1])
	if err != nil {
		return err
	}
	return scenes.Play(nil, func(app *winrt.App) error {
		var errs []error
		for _, sc := range scenarios {
			restart := slices.Index(sc.steps, "restart-explorer")
			sc := sc.without(func(i int, step string) bool {
				// placement-length-0 is about Windows, not about the window. Restarting
				// Explorer would disturb whatever else runs on the desktop.
				return step == "placement-length-0" ||
					restart >= 0 && i >= restart && os.Getenv("GOURI_RESTART_EXPLORER") != "1"
			})
			got, err := runScenario(app, sc.name, sc.options, sc.steps)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", sc.name, err))
			}
			for _, d := range referenceDiff(got, sc.want) {
				errs = append(errs, errors.New(d))
			}
		}
		return errors.Join(errs...)
	}, winrt.WithSmokeTest(9*time.Minute))
}

func runScenario(app *winrt.App, name, options string, steps []string) (out []string, err error) {
	has := func(o string) bool { return strings.Contains(" "+options+" ", " "+o+" ") }
	label := "probe-" + name
	const page = "<body style='background:rgb(10,200,30)'>"
	var other *winrt.Window
	if !has("alone") {
		if other, err = openWindow(app, "other-"+name, page, core.WindowOptions{Resizable: true}); err != nil {
			return nil, err
		}
		defer func() { _ = other.Close() }()
		if err := other.SetPosition(0, 0); err != nil {
			return nil, err
		}
		other.SetSize(200, 150)
	}
	yes, no := true, false
	opts := core.WindowOptions{Title: label, Resizable: true, Fullscreen: has("fullscreen"), SkipTaskbar: has("skip-taskbar"), Visible: &yes, Decorations: &yes}
	if has("hidden") {
		opts.Visible = &no
	}
	if has("undecorated") {
		opts.Decorations = &no
	}
	if has("min") {
		opts.MinWidth, opts.MinHeight = 300, 200
	}
	w, err := openWindow(app, label, page, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = w.Close() }()
	time.Sleep(700 * time.Millisecond)

	var first *winrt.RECT
	out = append(out, fmt.Sprintf("%s | created | %s", name, referenceState(app, w, &first)))
	for _, step := range steps {
		verb, arg, _ := strings.Cut(step, " ")
		on := arg == "on"
		note := ""
		var err error
		switch verb {
		case "show":
			err = w.Show()
		case "hide":
			err = w.Hide()
		case "minimize":
			err = w.Minimize()
		case "unminimize":
			err = w.Unminimize()
		case "maximize":
			err = w.Maximize()
		case "unmaximize":
			err = w.Unmaximize()
		case "focus":
			err = w.Focus()
		case "other-focus":
			err = other.Focus()
		case "fullscreen":
			err = w.SetFullscreen(on)
		case "resizable":
			err = w.SetResizable(on)
		case "maximizable":
			err = w.SetFlag("maximizable", on)
		case "closable":
			err = w.SetFlag("closable", on)
		case "decorations":
			err = w.SetDecorations(on)
		case "top":
			err = w.SetAlwaysOnTop(on)
		case "bottom":
			err = w.SetFlag("alwaysOnBottom", on)
		case "ignore-cursor":
			err = w.SetFlag("ignoreCursorEvents", on)
		case "focusable":
			err = w.SetFlag("focusable", on)
		case "enabled":
			err = w.SetFlag("enabled", on)
		case "skip-taskbar":
			err = w.SetFlag("skipTaskbar", on)
		case "size-small":
			w.SetSize(100, 100)
		case "native-minimize":
			_, _, _ = syswin32.ProcPostMessageW.Call(w.HWND(), 0x0112 /* WM_SYSCOMMAND */, 0xF020, 0)
		case "native-restore":
			_, _, _ = syswin32.ProcPostMessageW.Call(w.HWND(), 0x0112 /* WM_SYSCOMMAND */, 0xF120, 0)
		case "restart-explorer":
			_ = exec.Command("taskkill", "/f", "/im", "explorer.exe").Run()
			time.Sleep(3 * time.Second)
			if o, _ := exec.Command("tasklist", "/fi", "imagename eq explorer.exe").Output(); !strings.Contains(string(o), "explorer.exe") {
				err = exec.Command("explorer.exe").Start()
			}
			time.Sleep(8 * time.Second)
		case "pixel":
			note = pageNote(w.HWND())
		case "watch":
			err = w.Eval("document.addEventListener('visibilitychange', () => { if (document.hidden) document.body.style.background = 'rgb(30,10,200)' })")
		case "taskbar":
			note, err = taskbarNote()
		default:
			return nil, fmt.Errorf("unknown step %q", step)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", step, err)
		}
		time.Sleep(250 * time.Millisecond)
		if note == "" {
			note = referenceState(app, w, &first)
		}
		out = append(out, fmt.Sprintf("%s | %s | %s", name, step, note))
	}
	return out, nil
}

func b01(b bool) int {
	if b {
		return 1
	}
	return 0
}

// referenceState formats the window state as the probe does.
func referenceState(app *winrt.App, w *winrt.Window, first **winrt.RECT) string {
	s := look(app, w)
	hwnd := w.HWND()
	r, _, _ := syswin32.ProcIsIconic.Call(hwnd)
	iconic := r != 0
	fg, _, _ := syswin32.ProcGetForegroundWindow.Call()
	place := ""
	switch {
	case s.rect == s.monitor:
		place = "monitor"
	case iconic:
		place = "iconic"
	case s.zoomed:
		place = "zoomed"
	default:
		if *first == nil {
			rect := s.rect
			*first = &rect
		}
		place = "first"
		if s.rect != **first {
			iw, ih := w.InnerSize()
			place = fmt.Sprintf("client %dx%d", iw, ih)
		}
	}
	resizable, _ := w.Flag("resizable")
	enabled, _ := w.Flag("enabled")
	exStyle, _, _ := syswin32.ProcGetWindowLongPtrW.Call(hwnd, ^uintptr(19)) // GWL_EXSTYLE, -20
	return fmt.Sprintf("visible=%d zoomed=%d iconic=%d enabled=%d foreground=%d rect=%s style=%08x ex=%08x api: visible=%d maximized=%d minimized=%d fullscreen=%d resizable=%d enabled=%d",
		b01(s.visible), b01(s.zoomed), b01(iconic), b01(enabled), b01(fg == hwnd), place,
		s.style,
		exStyle,
		b01(w.IsVisible()), b01(w.IsMaximized()), b01(w.IsMinimized()), b01(w.IsFullscreen()), b01(resizable), b01(enabled))
}

func pageNote(hwnd uintptr) string {
	var c winrt.RECT
	_, _, _ = syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&c)))
	p := winrt.POINT{X: c.Right / 2, Y: c.Bottom / 2}
	_, _, _ = syswin32.ProcClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	dc, _, _ := procGetDCRef.Call(0)
	defer procReleaseDC.Call(0, dc)
	color, _, _ := procGetPixel.Call(dc, uintptr(p.X), uintptr(p.Y))
	switch uint32(color) {
	case 10 | 200<<8 | 30<<16:
		return "page drawn, never hidden"
	case 30 | 10<<8 | 200<<16:
		return "page drawn, was hidden"
	}
	return "page not drawn"
}

// taskbarNote looks for this program's button; Windows names it after the program.
func taskbarNote() (string, error) {
	program := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	script := filepath.Join(referenceDir, "taskbar.ps1")
	o, err := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script).Output()
	if err != nil {
		return "", fmt.Errorf("taskbar.ps1: %w", err)
	}
	if strings.TrimSpace(string(o)) == "NO TASKBAR" {
		return "no taskbar", nil
	}
	return fmt.Sprintf("taskbar button=%d", b01(strings.Contains(string(o), program))), nil
}
