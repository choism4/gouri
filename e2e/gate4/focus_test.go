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

// Drag performs osinput.DragAndDrop toward window label and returns the mark
// taken just before the attempt that reached the target; callers wait for
// the drop and check it from that mark. entered(since) reports whether the
// target saw the drag after since, and must hold once a drop arrived, so a
// drop never counts as unreached. Only when the drag never entered the target
// (the input did not reach it) is the gesture logged and retried once, after
// prepare re-raises whatever the drag starts from. Anything the target does
// wrong after the drag entered is left to the caller's checks.
func (a *App) Drag(label, what string, x0, y0, x1, y1 float64, entered func(since int) bool, prepare func()) int {
	a.t.Helper()
	since, err := dragWithRetry(a.Mark,
		func(ready func() bool) error { return osinput.DragAndDrop(a.In, x0, y0, x1, y1, ready) },
		entered,
		func(reason string) {
			a.retryLog(label, what, reason)
			if prepare != nil {
				prepare()
			}
			time.Sleep(300 * time.Millisecond)
		})
	if err != nil {
		a.t.Fatalf("%s: %v; %s", what, err, a.InputState(label))
	}
	return since
}

// dragWithRetry runs drag up to twice. Each attempt takes its own mark, and
// its ready predicate only looks after that mark, so an observation the
// first attempt caused can never make the second one count as reached. Only
// osinput.ErrDragNotEntered on the first attempt leads to retry(reason) and
// a second attempt; it returns the mark of the attempt that entered.
func dragWithRetry(mark func() int, drag func(ready func() bool) error, entered func(since int) bool, retry func(reason string)) (int, error) {
	for attempt := 1; ; attempt++ {
		since := mark()
		err := drag(func() bool { return entered(since) })
		if err == nil {
			return since, nil
		}
		if !errors.Is(err, osinput.ErrDragNotEntered) {
			return 0, err
		}
		if attempt == 2 {
			return 0, fmt.Errorf("the drag never entered the target in 2 attempts")
		}
		retry("the drag never entered the target")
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
// event, the observation the element's click handler sends. When event does
// not arrive, the page's document-level page.pointerdown observation decides:
// if any press reached the page, the input arrived and the missing event is a
// failure, never retried. Only when no press reached the page is the click
// logged and retried once after Foreground(label). What the handler does
// afterwards is left to the caller's checks.
func (a *App) ClickFor(label, selector, event string) Msg {
	a.t.Helper()
	what := "click " + selector
	m, err := clickWithRetry(a.Mark,
		func() { a.Click(label, selector, osinput.Left, 1) },
		func(since int) (Msg, bool) { return a.ObsSeen(since, label, event, 5*time.Second) },
		func(since int) bool {
			_, ok := a.ObsSeen(since, label, "page.pointerdown", 0)
			return ok
		},
		func(reason string) {
			a.retryLog(label, what, reason)
			a.Foreground(label)
		})
	if err != nil {
		a.t.Fatalf("%s: %v; %s", what, err, a.InputState(label))
	}
	return m
}

// clickWithRetry runs click up to twice, each attempt with its own mark.
// seen(since) waits for the expected observation after since; pressed(since)
// reports whether any press reached the page after since. A press without the
// observation fails at once; only a click that never reached the page leads to
// retry(reason) and a second attempt.
func clickWithRetry(mark func() int, click func(), seen func(since int) (Msg, bool), pressed func(since int) bool, retry func(reason string)) (Msg, error) {
	for attempt := 1; ; attempt++ {
		since := mark()
		click()
		if m, ok := seen(since); ok {
			return m, nil
		}
		if pressed(since) {
			return Msg{}, fmt.Errorf("the press reached the page but its click was never reported")
		}
		if attempt == 2 {
			return Msg{}, fmt.Errorf("no press reached the page in 2 attempts")
		}
		retry("no press reached the page")
	}
}
