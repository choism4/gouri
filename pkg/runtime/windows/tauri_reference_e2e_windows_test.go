//go:build windows

package windows

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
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
	scenarios, err := parseReference(referenceLines(t, "scenarios.txt"), referenceLines(t, "tauri.txt"))
	if err != nil {
		t.Fatal(err)
	}
	h := startE2EApp(t)
	// Closing the last window ends the app. Hidden, so that Windows does not activate
	// it when the window under test goes away; the Tauri app has no such window.
	hidden := false
	h.openWindow(t, "keep-alive", "<p>keep</p>", core.WindowOptions{Visible: &hidden})
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			restart := slices.Index(sc.steps, "restart-explorer")
			sc := sc.without(func(i int, step string) bool {
				// placement-length-0 is about Windows, not about the window. Restarting
				// Explorer would disturb whatever else runs on the desktop.
				return step == "placement-length-0" ||
					restart >= 0 && i >= restart && os.Getenv("GOURI_RESTART_EXPLORER") != "1"
			})
			for _, d := range referenceDiff(h.runScenario(t, sc.name, sc.options, sc.steps), sc.want) {
				t.Error(d)
			}
		})
	}
}

func (h *e2eApp) runScenario(t *testing.T, name, options string, steps []string) (out []string) {
	has := func(o string) bool { return strings.Contains(" "+options+" ", " "+o+" ") }
	label := "probe-" + name
	const page = "<body style='background:rgb(10,200,30)'>"
	var other *Window
	if !has("alone") {
		other = h.openWindow(t, "other-"+name, page, core.WindowOptions{Resizable: true})
		defer func() { _ = other.Close() }()
		must(t, "SetPosition", other.SetPosition(0, 0))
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
	w := h.openWindow(t, label, page, opts)
	defer func() { _ = w.Close() }()
	time.Sleep(700 * time.Millisecond)

	var first *RECT
	out = append(out, fmt.Sprintf("%s | created | %s", name, h.referenceState(w, &first)))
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
			err = w.SetFlag(windowFlagMaximizable, on)
		case "closable":
			err = w.SetFlag(windowFlagClosable, on)
		case "decorations":
			err = w.SetDecorations(on)
		case "top":
			err = w.SetAlwaysOnTop(on)
		case "bottom":
			err = w.SetFlag(windowFlagAlwaysOnBottom, on)
		case "ignore-cursor":
			err = w.SetFlag(windowFlagIgnoreCursorEvents, on)
		case "focusable":
			err = w.SetFlag(windowFlagFocusable, on)
		case "enabled":
			err = w.SetFlag(windowFlagEnabled, on)
		case "skip-taskbar":
			err = w.SetFlag(windowFlagSkipTaskbar, on)
		case "size-small":
			w.SetSize(100, 100)
		case "native-minimize":
			_, _, _ = syswin32.ProcPostMessageW.Call(w.HWND(), wmSysCommand, 0xF020, 0)
		case "native-restore":
			_, _, _ = syswin32.ProcPostMessageW.Call(w.HWND(), wmSysCommand, 0xF120, 0)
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
			note = taskbarNote(t)
		default:
			t.Fatalf("unknown step %q", step)
		}
		if err != nil {
			t.Errorf("%s: %v", step, err)
		}
		time.Sleep(250 * time.Millisecond)
		if note == "" {
			note = h.referenceState(w, &first)
		}
		out = append(out, fmt.Sprintf("%s | %s | %s", name, step, note))
	}
	return out
}

func b01(b bool) int {
	if b {
		return 1
	}
	return 0
}

// referenceState formats the window state as the probe does.
func (h *e2eApp) referenceState(w *Window, first **RECT) string {
	s := h.nativeState(w)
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
	resizable, _ := w.Flag(windowFlagResizable)
	enabled, _ := w.enabled(hwnd)
	exStyle, _, _ := syswin32.ProcGetWindowLongPtrW.Call(hwnd, ^uintptr(19)) // GWL_EXSTYLE, -20
	return fmt.Sprintf("visible=%d zoomed=%d iconic=%d enabled=%d foreground=%d rect=%s style=%08x ex=%08x api: visible=%d maximized=%d minimized=%d fullscreen=%d resizable=%d enabled=%d",
		b01(s.visible), b01(s.zoomed), b01(iconic), b01(enabled), b01(fg == hwnd), place,
		s.style&^WS_CLIPCHILDREN, // see createWindowOnMain
		exStyle,
		b01(w.IsVisible()), b01(w.IsMaximized()), b01(w.IsMinimized()), b01(w.IsFullscreen()), b01(resizable), b01(enabled))
}

func pageNote(hwnd uintptr) string {
	var c RECT
	_, _, _ = syswin32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&c)))
	p := POINT{X: c.Right / 2, Y: c.Bottom / 2}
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
func taskbarNote(t *testing.T) string {
	program := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	script := filepath.Join(referenceDir, "taskbar.ps1")
	o, err := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script).Output()
	if err != nil {
		t.Errorf("taskbar.ps1: %v", err)
	}
	if strings.TrimSpace(string(o)) == "NO TASKBAR" {
		return "no taskbar"
	}
	return fmt.Sprintf("taskbar button=%d", b01(strings.Contains(string(o), program)))
}
