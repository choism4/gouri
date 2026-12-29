//go:build (darwin && !ios) || windows

package desktopadapter_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopcontract"
	"github.com/choism4/gouri/internal/guitest"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/pkg/core"
)

// The checks of desktopcontract on the port with real windows. The desktop jobs run them, as those
// of the current backends. On Linux tauriruntimewry has windows but no webview yet, so that one is not
// here.

const realEnv = "GOURI_PORT_WINDOWS"

var mainThread uint64

func init() {
	if os.Getenv(realEnv) != "" {
		runtime.LockOSThread() // init runs on the main thread
		mainThread = wryrt.NativeSystem().CurrentThread()
	}
}

// The desktop systems want the main thread, so the application is a process of its own.
func TestMain(m *testing.M) {
	if os.Getenv(realEnv) != "" {
		if err := playRealWindows(os.Getenv(realEnv)); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Println("\nport windows: ok")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestPortRealWindows(t *testing.T) {
	guitest.Require(t)
	runRealApp(t, "windows")
}

func TestConfiguredTrayStartup(t *testing.T) {
	guitest.Require(t)
	runRealApp(t, "tray")
}

func runRealApp(t *testing.T, mode string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	dir, err := os.MkdirTemp("", "gouri-port") // WebView2 may hold its profile for a moment longer
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	cmd.Env = append(os.Environ(), realEnv+"="+dir, "GOURI_PORT_MODE="+mode)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "\nport windows: ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// realApp is the application with the methods of its system.
type realApp interface {
	desktopcontract.WindowControls
	core.NativeChildHost
	SetAppIcon([]byte) error
	SetWindowBackgroundColor(label string, red, green, blue, alpha float64) error
}

func playRealWindows(dir string) error {
	app, err := desktopadapter.New(func() (desktopadapter.Options, error) {
		return desktopadapter.Options{
			Settings: desktopadapter.Settings{GOOS: runtime.GOOS, SmokeTest: true},
			Logger:   slog.New(slog.NewTextHandler(os.Stdout, nil)),
			Runtime:  wryrt.Type{System: wryrt.NativeSystem()},
			Thread: func() (uint64, bool) {
				id := wryrt.NativeSystem().CurrentThread()
				return id, id == mainThread
			},
			SmokeTimeout: time.Minute,
			Windows:      desktopadapter.Factory{DataDirectory: dir}.Build,
			Native:       desktopadapter.SystemNative(),
		}, nil
	})
	if err != nil {
		return err
	}
	if os.Getenv("GOURI_PORT_MODE") == "tray" {
		return checkTrayStartup(app, dir)
	}
	public := system(app)
	if _, err := app.CreateWindow(core.WindowOptions{Label: "first", URL: "about:blank"}); err != nil {
		return err
	}
	check := func(where string) error {
		err := errors.Join(
			desktopcontract.CheckWindowControls(public, runtime.GOOS),
			desktopcontract.CheckChildView(public, runtime.GOOS),
			checkChildren(app, public),
			public.SetWindowBackgroundColor("first", 0.2, 0.4, 0.6, 1),
			public.SetAppIcon(nil),
		)
		if err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		return nil
	}
	// Before the loop, where every system lets the application prepare its windows, and in it.
	early := check("before Run")
	late := make(chan error, 1)
	go func() {
		app.DispatchMainSync(func() {}) // the loop turns
		late <- check("in the loop")
		app.Quit()
	}()
	err = app.Run()
	select {
	case e := <-late:
		return errors.Join(early, e, err)
	case <-time.After(5 * time.Second):
		return errors.Join(early, err, errors.New("the check in the loop did not end"))
	}
}

// checkChildren puts a view over and below the webview and looks at the order the system has.
func checkChildren(app *desktopadapter.App, public realApp) (err error) {
	app.DispatchMainSync(func() {
		child, release := newChild()
		defer release()
		if child == 0 {
			err = errors.New("the system made no view")
			return
		}
		for _, order := range []core.NativeZOrder{core.NativeZOrderAbove, core.NativeZOrderBelow, core.NativeZOrderAbove} {
			if err = public.AttachNativeChildView("first", child, order); err != nil {
				return
			}
			above, e := over(child, public.WindowNativeHandle("first"), public.WindowWebViewHandle("first"))
			if e != nil || above != (order == core.NativeZOrderAbove) {
				err = fmt.Errorf("child view with order %d is above the webview: %t, %w", order, above, e)
				return
			}
		}
		if err = public.DetachNativeChildView("first", child); err != nil {
			return
		}
		if _, e := over(child, public.WindowNativeHandle("first"), public.WindowWebViewHandle("first")); e == nil {
			err = errors.New("the child view is still in the window")
		}
	})
	return err
}

// window makes a core.App of the adapter as far as the checks go. The rest comes with later steps.
type window struct {
	core.App
	port *desktopadapter.App
}

func (w window) CreateWindow(o core.WindowOptions) (core.Window, error) {
	made, err := w.port.CreateWindow(o)
	if err != nil {
		return nil, err
	}
	return made, nil
}
