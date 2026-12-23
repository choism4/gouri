//go:build windows && !gouri_port

package menu

import (
	"io"
	"log/slog"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

var procSendMessageW = user32DLL.NewProc("SendMessageW")

const wmCommand = 0x0111

func startRuntimeWindow(t *testing.T, label string) (*winrt.App, uintptr) {
	t.Helper()
	app, win := startRuntimeWindowFull(t, label)
	return app, win.HWND()
}

func startRuntimeWindowFull(t *testing.T, label string, opts ...winrt.Option) (*winrt.App, *winrt.Window) {
	t.Helper()
	guitest.Require(t)
	dir, err := os.MkdirTemp("", "gouri-menu-e2e-*")
	if err != nil {
		t.Fatal(err)
	}
	app, err := winrt.NewApp(append(opts, winrt.WithLogger(slog.New(slog.NewJSONHandler(io.Discard, nil))), winrt.WithUserDataFolder(dir))...)
	if err != nil {
		t.Fatal(err)
	}
	// As in an app's main(): one OS thread creates the window and then runs the
	// message loop. (Creating it from another goroutine before Run has claimed the
	// thread leaves the window on a thread that never pumps messages.)
	runErr := make(chan error, 1)
	created := make(chan error, 1)
	var win core.Window
	go func() {
		runtime.LockOSThread()
		var cErr error
		win, cErr = app.CreateWindow(core.WindowOptions{Label: label, Width: 400, Height: 300})
		created <- cErr
		if cErr != nil {
			return
		}
		runErr <- app.Run()
	}()
	if err := <-created; err != nil {
		t.Fatalf("CreateWindow: %v", err)
	}
	t.Cleanup(func() {
		app.Quit()
		select {
		case <-runErr:
		case <-time.After(15 * time.Second):
			buf := make([]byte, 1<<20)
			t.Errorf("App.Run did not return; goroutines:\n%s", buf[:runtime.Stack(buf, true)])
		}
		go func() { time.Sleep(3 * time.Second); _ = os.RemoveAll(dir) }()
	})
	return app, win.(*winrt.Window)
}

// Regression: SetAsWindowMenu used GetActiveWindow() on the IPC goroutine's thread
// (always 0 there), so the bar was never attached, and WM_COMMAND from a menu bar
// was not routed anywhere, so clicks were lost.
func TestWindowsWindowMenuAttachesAndDispatchesCommands(t *testing.T) {
	guitest.Require(t)
	_, hwnd := startRuntimeWindow(t, "menu-e2e")

	item := NewMenuItem(MenuItemOptions{ID: "save", Text: "Save", Accelerator: "Ctrl+S"})
	file := NewSubmenu(SubmenuOptions{Text: "File", Items: []Item{item}})
	m := New(MenuOptions{Items: []Item{file}})
	clicks := make(chan string, 4)
	m.OnEvent(func(ev Event) { clicks <- ev.ID })

	if err := m.SetAsWindowMenu("menu-e2e"); err != nil {
		t.Fatalf("SetAsWindowMenu: %v", err)
	}
	bar := winrt.AttachedMenuBar(hwnd)
	if bar == 0 {
		t.Fatal("no menu bar attached to the window")
	}
	b := sharedWindowsBackend()
	b.mu.RLock()
	st := b.byHWND[hwnd]
	b.mu.RUnlock()
	if st == nil || st.hMenu != bar {
		t.Fatalf("backend does not track the attached bar (state=%v bar=%#x)", st, bar)
	}
	cmd, ok := st.ridToCmd[item.RID()]
	if !ok {
		t.Fatal("menu item has no command ID")
	}

	// What the system sends when the user picks the item from the bar.
	_ = winrt.RunOnWindowThread(hwnd, func() {
		_, _, _ = procSendMessageW.Call(hwnd, wmCommand, cmd, 0)
	})
	select {
	case id := <-clicks:
		if id != "save" {
			t.Fatalf("clicked id = %q, want save", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("menu bar command was not dispatched to the menu")
	}

	// Live updates reach the attached bar.
	if err := item.SetEnabled(false); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if err := m.SetAsWindowMenu("missing-window"); err == nil {
		t.Fatal("SetAsWindowMenu on an unknown window reported success")
	}
}

// Regression: App.SetMenu stored the declarative menu and returned nil without ever
// building a menu bar on Windows.
func TestWindowsCoreSetMenuBuildsBarAndRoutesHandler(t *testing.T) {
	guitest.Require(t)
	app, hwnd := startRuntimeWindow(t, "core-menu-e2e")
	ids := make(chan string, 2)
	winrt.WithMenuHandler(func(id string) { ids <- id })(app)
	if err := app.SetMenu([]core.MenuItem{{Label: "App", Submenu: []core.MenuItem{{ID: "about", Label: "About"}}}}); err != nil {
		t.Fatalf("SetMenu: %v", err)
	}
	if winrt.AttachedMenuBar(hwnd) == 0 {
		t.Fatal("App.SetMenu attached no menu bar")
	}
	const firstCoreCmd = 0x8000
	_ = winrt.RunOnWindowThread(hwnd, func() {
		_, _, _ = procSendMessageW.Call(hwnd, wmCommand, firstCoreCmd, 0)
	})
	select {
	case id := <-ids:
		if id != "about" {
			t.Fatalf("menu handler id = %q, want about", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("core menu command did not reach the menu handler")
	}
}
