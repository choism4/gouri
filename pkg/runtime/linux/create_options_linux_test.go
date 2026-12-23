//go:build linux

package linux

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

// RunCreateOptionsChild is a child-process scenario for the external TestMain: a
// window that cannot be kept out of screen captures is not created, and the other
// options hold from the start.
func RunCreateOptionsChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var destroyed []string
	app, err := NewApp(WithSmokeTest(30*time.Second), WithOnWindowDestroyed(func(label string) { destroyed = append(destroyed, label) }))
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	failures := 0
	fail := func(format string, args ...any) {
		failures++
		fmt.Printf("CREATE_FAIL: "+format+"\n", args...)
	}

	if _, err := app.CreateWindow(core.WindowOptions{Label: "secret", Width: 300, Height: 200, ContentProtected: true}); !errors.Is(err, errors.ErrUnsupported) {
		fail("contentProtected: err = %v, want unsupported", err)
	}
	if app.WindowExists("secret") || len(destroyed) != 0 {
		fail("the failed window exists or was announced: %v", destroyed)
	}

	x, y := 30.0, 60.0
	if _, err := app.CreateWindow(core.WindowOptions{Label: "secret", X: &x, Y: &y, Width: 300, Height: 200}); err != nil {
		fail("the label is not free: %v", err)
	}
	go func() {
		defer app.Quit()
		var gotX, gotY int
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if gotX, gotY, err = app.WindowOuterPosition("secret"); err == nil && gotX == 30 && gotY == 60 {
				return
			}
		}
		fail("position = %d,%d (%v), want 30,60", gotX, gotY, err)
	}()
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 2
	}
	if failures > 0 {
		return 1
	}
	fmt.Println("CREATE_OPTIONS_OK")
	return 0
}
