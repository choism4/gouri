//go:build gate4

package gate4

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

// InputState describes what the harness knows about window label's focus and
// placement. Failure messages and retry logs carry it, so a focus or
// placement problem on a runner reads differently from a runtime defect.
func (a *App) InputState(label string) string {
	var b strings.Builder
	var g Geometry
	if data, err := a.Call(label, "geometry", nil); err != nil {
		fmt.Fprintf(&b, "native: %v", err)
	} else if err := json.Unmarshal(data, &g); err != nil {
		fmt.Fprintf(&b, "native: %v", err)
	} else {
		fmt.Fprintf(&b, "native focused=%v minimized=%v fullscreen=%v maximized=%v outer=%dx%d@(%d,%d) inner=%dx%d@(%d,%d)",
			g.Focused, g.Minimized, g.Fullscreen, g.Maximized, g.OuterW, g.OuterH, g.OuterX, g.OuterY, g.InnerW, g.InnerH, g.InnerX, g.InnerY)
	}
	if st, err := a.pageFocus(label); err != nil {
		fmt.Fprintf(&b, "; page: %v", err)
	} else {
		fmt.Fprintf(&b, "; page hasFocus=%v visibility=%q", st.HasFocus, st.Visibility)
	}
	return b.String()
}

type pageFocusState struct {
	HasFocus   bool   `json:"hasFocus"`
	Visibility string `json:"visibility"`
}

// pageFocus reads document.hasFocus() and visibilityState in window label.
func (a *App) pageFocus(label string) (pageFocusState, error) {
	var st pageFocusState
	data, err := a.Call(label, "page", map[string]any{"op": "state"})
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(data, &st)
}

// focused reports whether window label is focused both natively and in its
// page, which is where keyboard input lands.
func (a *App) focused(label string) bool {
	g, err := a.Call(label, "geometry", nil)
	if err != nil {
		return false
	}
	var geo Geometry
	if json.Unmarshal(g, &geo) != nil || !geo.Focused {
		return false
	}
	st, err := a.pageFocus(label)
	return err == nil && st.HasFocus
}

// retryLog records a retry in the test log with its reason and the window
// state, so a rising retry rate shows up instead of being hidden.
func (a *App) retryLog(label, what, reason string) {
	a.t.Helper()
	a.t.Logf("gate4 retry: %s: %s; %s", what, reason, a.InputState(label))
}

// Drag performs osinput.DragAndDrop toward window label, whose page reports
// entered once it sees the drag. Only when the drag never entered the target
// (the input did not reach it) is the gesture logged and retried once, after
// prepare re-raises whatever the drag starts from. entered must also hold
// once a drop arrived, so a drop never counts as unreached. Anything the
// target does wrong after the drag entered is left to the caller's checks.
func (a *App) Drag(label, what string, x0, y0, x1, y1 float64, entered func() bool, prepare func()) {
	a.t.Helper()
	for attempt := 1; ; attempt++ {
		err := osinput.DragAndDrop(a.In, x0, y0, x1, y1, entered)
		if err == nil {
			return
		}
		if !errors.Is(err, osinput.ErrDragNotEntered) {
			a.t.Fatalf("%s: %v", what, err)
		}
		if attempt == 2 {
			a.t.Fatalf("%s: the drag never entered window %q in 2 attempts; %s", what, label, a.InputState(label))
		}
		a.retryLog(label, what, "the drag never entered the target")
		if prepare != nil {
			prepare()
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// settle prepares a retried file drag: the pointer rests on the source
// until any drag session the first attempt left behind has ended. The
// retried press activates the helper again, which is all the source needs;
// raising the app here could cover the source point.
func (d *DragSource) settle(a *App) func() {
	return func() {
		if err := a.In.Move(d.X, d.Y); err != nil {
			a.t.Fatalf("move to the drag source: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// ClickFor clicks selector in window label with genuine OS input and waits for
// event, the observation the element's click handler sends. Only when event
// never arrives, meaning the click did not reach the page, is it logged and
// retried once after Foreground(label). What the handler does afterwards is
// left to the caller's checks.
func (a *App) ClickFor(label, selector, event string) Msg {
	a.t.Helper()
	for attempt := 1; ; attempt++ {
		since := a.Mark()
		a.Click(label, selector, osinput.Left, 1)
		if m, ok := a.ObsSeen(since, label, event, 5*time.Second); ok {
			return m
		}
		what := "click " + selector
		if attempt == 2 {
			a.t.Fatalf("%s: the page never reported %q in 2 attempts; %s", what, event, a.InputState(label))
		}
		a.retryLog(label, what, "the page never reported "+event)
		a.Foreground(label)
	}
}
