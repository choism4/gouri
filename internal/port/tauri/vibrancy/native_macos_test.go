// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build darwin && !ios

package vibrancy

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"testing"

	o "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/windowvibrancy"
	"github.com/choism4/gouri/internal/port/wry/wkwebview"
)

const childVariable = "GOURI_VIBRANCY_CHILD"

func init() {
	if os.Getenv(childVariable) != "" {
		runtime.LockOSThread() // the main goroutine is on the main thread here, and stays
	}
}

func TestMain(m *testing.M) {
	if os.Getenv(childVariable) == "" {
		os.Exit(m.Run())
	}
	if err := effectsOfAView(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	os.Exit(0)
}

// TestNativeEffects gives a view, without a window, an effect and takes it away, the way that Window.SetEffects does.
// AppKit wants the main thread, so it is a process of its own.
func TestNativeEffects(t *testing.T) {
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), childVariable+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func effectsOfAView() error {
	// It also loads AppKit.
	windowvibrancy.NativeVibrancy()
	view := o.ID(objc.Class("NSView")).Send(objc.Sel("new"))
	if view == 0 {
		return fmt.Errorf("no view")
	}
	defer objc.Release(view)
	handle := wkwebview.AppKitWindowHandle{NSView: wkwebview.ID(view)}
	for _, step := range []struct {
		effects  *tauriutils.WindowEffectsConfig
		subviews uint
	}{
		{&tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{tauriutils.WindowEffectHudWindow}}, 1},
		{&tauriutils.WindowEffectsConfig{Effects: []tauriutils.WindowEffect{tauriutils.WindowEffectSidebar}}, 1},
		{nil, 0},
	} {
		if err := SetWindowEffects(handle, step.effects); err != nil {
			return err
		}
		var n uint
		effect := true
		objc.AutoreleasePool(func() {
			subviews := view.Send(objc.Sel("subviews"))
			if n = o.Send[uint](subviews, objc.Sel("count")); n > 0 {
				first := subviews.Send(objc.Sel("objectAtIndex:"), uint(0))
				effect = o.Send[bool](first, objc.Sel("isKindOfClass:"), objc.Class("NSVisualEffectView"))
			}
		})
		if n != step.subviews || !effect {
			return fmt.Errorf("%+v: %d subviews, not %d, an effect view: %v", step.effects, n, step.subviews, effect)
		}
	}
	return nil
}
