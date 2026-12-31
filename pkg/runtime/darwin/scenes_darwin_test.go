//go:build !ios

package darwin_test

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/desktopapp/scenes"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin"
)

func TestMain(m *testing.M) {
	scenes.Main(m, map[string]func() error{"Terminate": terminate, "ReservedScheme": reservedScheme, "MediaPrompt": mediaPrompt, "IsolatedChild": isolatedChild})
}

// The workflows look for the next two by name.

// Checks in a real webview which pages may call the application.
func TestDarwinOwnPagesInAWebView(t *testing.T) { scenes.Run(t, scenes.Pages) }

func TestDesktopWireAndDefaults(t *testing.T) { scenes.Run(t, scenes.Contract) }

func TestScenes(t *testing.T) {
	for _, name := range append(scenes.Everywhere, scenes.LiveResize, scenes.Stores) {
		t.Run(name, func(t *testing.T) { scenes.Run(t, name) })
	}
}

// Command-Q, the Quit entries of the menu and the Dock, and a logout all send terminate:.
func TestDarwinTerminateHonoursExitRequested(t *testing.T) { scenes.Run(t, "Terminate") }

// terminate refuses the first request and agrees to the second one, after which AppKit ends the process with 0.
func terminate() error {
	var asked atomic.Int32
	var app *darwin.App
	app, err := darwin.NewApp(darwin.WithSmokeTest(30*time.Second), darwin.WithOnExitRequested(func() bool { return asked.Add(1) > 1 }))
	if err != nil {
		return err
	}
	app.SetWindowLifecycleHooks(core.WindowLifecycleHooks{OnDestroyed: func(label string) {
		if asked.Load() == 2 {
			fmt.Println("\nscene: ok") // Main does not get to say it
		}
	}})
	if _, err := app.CreateWindow(core.WindowOptions{Label: "main", URL: "about:blank", Width: 200, Height: 120, Visible: scenes.Hidden()}); err != nil {
		return err
	}
	quit := func() {
		objc.DispatchMainAsync(func() {
			pureobjc.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication")).Send(objc.Sel("terminate:"), pureobjc.ID(0))
		})
	}
	failed := make(chan error, 1)
	go func() {
		defer app.Quit()
		app.DispatchMainSync(func() {})
		quit()
		if err := scenes.Until("the first question", func() bool { return asked.Load() == 1 }); err != nil {
			failed <- err
			return
		}
		time.Sleep(300 * time.Millisecond)
		if n := len(app.Windows()); n != 1 {
			failed <- fmt.Errorf("%d windows after a refused exit", n)
			return
		}
		quit()
		time.Sleep(10 * time.Second)
		failed <- errors.New("terminate: did not end the process")
	}()
	err = app.Run()
	select {
	case e := <-failed:
		return errors.Join(e, err)
	default:
		return errors.Join(errors.New("Run has returned"), err)
	}
}

func TestCancelLoad(t *testing.T) { scenes.Run(t, "CancelLoad") }

func TestReservedScheme(t *testing.T) { scenes.Run(t, "ReservedScheme") }

func reservedScheme() error {
	if err := objc.LoadFrameworks(); err != nil {
		return err
	}
	noop := func(pureobjc.ID, pureobjc.SEL, pureobjc.ID, pureobjc.ID) {}
	cls, err := pureobjc.RegisterClass("GouriReservedTest", objc.Class("NSObject"), []*pureobjc.Protocol{pureobjc.GetProtocol("WKURLSchemeHandler")}, nil, []pureobjc.MethodDef{
		{Cmd: objc.Sel("webView:startURLSchemeTask:"), Fn: noop},
		{Cmd: objc.Sel("webView:stopURLSchemeTask:"), Fn: noop},
	})
	if err != nil {
		return err
	}
	h := pureobjc.ID(cls).Send(objc.Sel("new"))
	defer objc.Release(h)
	a, err := darwin.NewApp(darwin.WithObjCSchemeHandler("https", h))
	if err != nil {
		return err
	}
	_, err = a.CreateWindow(core.WindowOptions{Label: "bad", URL: "about:blank", Width: 300, Height: 200})
	if err == nil || !strings.Contains(err.Error(), "https") {
		return fmt.Errorf("expected an error naming https, got %v", err)
	}
	return nil
}

func TestMediaPrompt(t *testing.T) { scenes.Run(t, "MediaPrompt") }

func mediaPrompt() error {
	return scenes.Play(nil, func(a *darwin.App) error {
		got := [3]int{-1, -1, -1}
		a.DispatchMainSync(func() {
			v := pureobjc.ID(a.WindowWKWebView("keep"))
			d := v.Send(objc.Sel("UIDelegate"))
			sel := objc.Sel("webView:requestMediaCapturePermissionForOrigin:initiatedByFrame:type:decisionHandler:")
			for i := range got {
				b := pureobjc.NewBlock(func(_ pureobjc.Block, decision uintptr) {
					got[i] = int(decision)
				})
				d.Send(sel, v, pureobjc.ID(0), pureobjc.ID(0), i, b)
				b.Release()
			}
		})
		if got != [3]int{} {
			return fmt.Errorf("capture decisions %v, want WebKit Prompt for all", got)
		}
		return nil
	})
}

func TestIsolatedChild(t *testing.T) { scenes.Run(t, "IsolatedChild") }
