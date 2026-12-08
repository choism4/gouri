//go:build darwin

package darwin

import (
	"log/slog"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

func init() {
	registerNativeScenario("drag_drop_enabled", scenarioDragDropEnabled)
}

func registeredDragTypes(view pureobjc.ID) []string {
	return onMain(func() []string {
		return objc.GoStringArray(view.Send(objc.Sel("registeredDraggedTypes")))
	})
}

func hasString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// dragDropEnabled: false (Tauri) leaves drags to WKWebView: the window is not a
// drag target for the overrides (they fall through to super) and the runtime
// registers no extra file drag types. Real drops are covered by Gate 4's
// TestFileDropDragDropDisabled.
func scenarioDragDropEnabled(app *App, _ *slog.Logger) error {
	open := func(label string, enabled *bool) (*Window, pureobjc.ID, error) {
		wc, err := app.CreateWindow(core.WindowOptions{Label: label, Width: 240, Height: 160, DragDropEnabled: enabled})
		if err != nil {
			return nil, 0, err
		}
		w := wc.(*Window)
		_, wv := nativeHandles(w)
		return w, wv, nil
	}
	on, onView, err := open("dnd-on", nil)
	if err != nil {
		return err
	}
	off, offView, err := open("dnd-off", boolPtr(false))
	if err != nil {
		return err
	}
	if got := lookupDragTarget(onView); got != on {
		return scenarioErrorf("default window is not the drag target (got %v)", got)
	}
	if got := lookupDragTarget(offView); got != nil {
		return scenarioErrorf("dragDropEnabled=false window still intercepts drags")
	}
	if lookupDragWindow(offView) != off {
		return scenarioErrorf("dragDropEnabled=false window lost its view registration (theme events need it)")
	}
	if !hasString(registeredDragTypes(onView), nsFilenamesPboardType) {
		return scenarioErrorf("default window did not register %s: %v", nsFilenamesPboardType, registeredDragTypes(onView))
	}
	if hasString(registeredDragTypes(offView), nsFilenamesPboardType) {
		return scenarioErrorf("dragDropEnabled=false window registered %s: %v", nsFilenamesPboardType, registeredDragTypes(offView))
	}
	if err := on.Close(); err != nil {
		return err
	}
	return off.Close()
}

func TestDarwinDragDropEnabledFalseLeavesDragsToWebView(t *testing.T) {
	runNativeScenario(t, "drag_drop_enabled")
}
