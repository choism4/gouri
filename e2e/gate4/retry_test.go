//go:build gate4

package gate4

import (
	"fmt"
	"strings"
	"testing"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

// fakeLog stands in for the app's message log: marks are offsets into msgs.
// pending holds observations still in flight; they land when the harness
// waits for quiet or, failing that, when the next attempt starts.
type fakeLog struct {
	msgs    []string
	pending []string
}

func (l *fakeLog) mark() int { return len(l.msgs) }

func (l *fakeLog) deliver() {
	l.msgs = append(l.msgs, l.pending...)
	l.pending = nil
}

func (l *fakeLog) seen(since int, evs ...string) bool {
	for _, m := range l.msgs[since:] {
		for _, ev := range evs {
			if m == ev {
				return true
			}
		}
	}
	return false
}

// fakeDrag drives dragWithRetry like osinput.DragAndDrop: it asks ready and
// reports ErrDragNotEntered when ready never held. events[n] is what the page
// logs during attempt n; late[n] is still in flight when attempt n returns.
func fakeDrag(l *fakeLog, events, late [][]string) (func(func() bool) error, *int) {
	n := 0
	return func(ready func() bool) error {
		l.deliver()
		attempt := n
		n++
		if attempt < len(events) {
			l.msgs = append(l.msgs, events[attempt]...)
		}
		ok := ready()
		if attempt < len(late) {
			l.pending = append(l.pending, late[attempt]...)
		}
		if !ok {
			return osinput.ErrDragNotEntered
		}
		return nil
	}, &n
}

func entered(l *fakeLog) func(int) bool {
	return func(since int) bool { return l.seen(since, "dragover", "drop") }
}

func started(l *fakeLog) func(int) bool {
	return func(since int) bool { return l.seen(since, "page.pointerdown", "dragstart") }
}

// The first attempt's dragover arrives only after it gave up. It belongs to
// the first attempt: the drag reached the target, so there is no second
// attempt for the late event to land in, and the first attempt's mark is
// returned for the drop checks.
func TestRetryDragLateEnterCountsForTheFirstAttempt(t *testing.T) {
	l := &fakeLog{msgs: []string{"ready"}}
	drag, n := fakeDrag(l, [][]string{{"window.blur"}, nil}, [][]string{{"dragover"}})
	since, err := dragWithRetry(l.mark, drag, entered(l), nil, l.deliver, func(string) {
		t.Fatal("retried a drag whose enter arrived late")
	})
	if err != nil || *n != 1 || since != 1 {
		t.Fatalf("since = %d, err = %v after %d attempts; want the first attempt's mark 1 after 1", since, err, *n)
	}
}

// The page saw the press and dragstart but no dragover: the input reached the
// page, so the drag fails without a retry.
func TestRetryDragStartedWithoutEnterFails(t *testing.T) {
	l := &fakeLog{}
	drag, n := fakeDrag(l, [][]string{{"page.pointerdown", "dragstart"}, {"dragover", "drop"}}, nil)
	_, err := dragWithRetry(l.mark, drag, entered(l), started(l), l.deliver, func(string) {
		t.Fatal("retried a drag the page saw start")
	})
	if err == nil || !strings.Contains(err.Error(), "saw the drag start") || *n != 1 {
		t.Fatalf("err = %v after %d attempts; want a drag-start failure after 1", err, *n)
	}
}

// The target sees the drag enter but no drop arrives. The input reached the
// target, so there is no retry, and the caller's drop wait from the returned
// mark fails.
func TestRetryDragSkipsAnEnteredDragWithoutDrop(t *testing.T) {
	l := &fakeLog{msgs: []string{"drop"}} // a drop from before the drag
	drag, n := fakeDrag(l, [][]string{{"dragover"}}, nil)
	since, err := dragWithRetry(l.mark, drag, entered(l), started(l), l.deliver, func(string) {
		t.Fatal("retried an entered drag")
	})
	if err != nil || *n != 1 {
		t.Fatalf("err = %v after %d attempts; want the entered attempt", err, *n)
	}
	if l.seen(since, "drop") {
		t.Fatal("the drop wait from the returned mark counts a drop from before the drag")
	}
}

// Only a first attempt that reached nothing is retried, a reached retry
// returns its own mark, and two unreached attempts fail.
func TestRetryDragRepeatsAnUnreachedTargetOnce(t *testing.T) {
	l := &fakeLog{}
	drag, n := fakeDrag(l, [][]string{{"window.blur"}, {"dragover", "drop"}}, nil)
	var reasons []string
	since, err := dragWithRetry(l.mark, drag, entered(l), started(l), l.deliver, func(r string) { reasons = append(reasons, r) })
	if err != nil {
		t.Fatalf("dragWithRetry = %v", err)
	}
	if *n != 2 || len(reasons) != 1 || !strings.Contains(reasons[0], "never entered") {
		t.Fatalf("attempts = %d, retry reasons = %q", *n, reasons)
	}
	if since != 1 || !l.seen(since, "drop") {
		t.Fatalf("returned mark %d is not the second attempt's", since)
	}

	l = &fakeLog{}
	drag, n = fakeDrag(l, nil, nil)
	if _, err := dragWithRetry(l.mark, drag, entered(l), started(l), l.deliver, func(string) {}); err == nil || *n != 2 {
		t.Fatalf("err = %v after %d attempts; want an error after 2", err, *n)
	}
}

// Errors other than an unreached target are returned without a retry.
func TestRetryDragSkipsInjectionErrors(t *testing.T) {
	l := &fakeLog{}
	calls := 0
	_, err := dragWithRetry(l.mark, func(func() bool) error { calls++; return fmt.Errorf("inject failed") }, entered(l), nil, l.deliver, func(string) {
		t.Fatal("retried an injection error")
	})
	if err == nil || calls != 1 {
		t.Fatalf("err = %v after %d attempts; want an error after 1", err, calls)
	}
}

// fakeClick logs events[n] on attempt n and leaves late[n] in flight.
func fakeClick(l *fakeLog, events, late [][]string) (func(), *int) {
	n := 0
	return func() {
		l.deliver()
		if n < len(events) {
			l.msgs = append(l.msgs, events[n]...)
		}
		if n < len(late) {
			l.pending = append(l.pending, late[n]...)
		}
		n++
	}, &n
}

func clickFns(l *fakeLog, event string) (func(int) (Msg, bool), func(int) bool) {
	return func(since int) (Msg, bool) {
			if l.seen(since, event) {
				return Msg{Kind: "obs", Event: event}, true
			}
			return Msg{}, false
		}, func(since int) bool {
			return l.seen(since, "page.pointerdown")
		}
}

// The press and release reach the page but the click handler never reports.
// The input arrived, so the click must fail instead of being retried.
func TestRetryClickSkipsAPressWithoutClick(t *testing.T) {
	l := &fakeLog{}
	click, n := fakeClick(l, [][]string{{"page.pointerdown", "mouse.mousedown", "mouse.mouseup"}, {"page.pointerdown", "mouse.click"}}, nil)
	seen, pressed := clickFns(l, "mouse.click")
	_, err := clickWithRetry(l.mark, click, seen, pressed, l.deliver, func(string) {
		t.Fatal("retried a click whose press reached the page")
	})
	if err == nil || *n != 1 {
		t.Fatalf("err = %v after %d clicks; want a failure after 1", err, *n)
	}
}

// The first click's press reaches the page only after the wait for its click
// event ended. It is that click's press, so the click fails as a press
// without a click event; it must not be retried and counted for the second.
func TestRetryClickLatePressCountsForTheFirstClick(t *testing.T) {
	l := &fakeLog{}
	click, n := fakeClick(l, [][]string{nil, {"page.pointerdown", "mouse.click"}}, [][]string{{"page.pointerdown"}})
	seen, pressed := clickFns(l, "mouse.click")
	_, err := clickWithRetry(l.mark, click, seen, pressed, l.deliver, func(string) {
		t.Fatal("retried a click whose press arrived late")
	})
	if err == nil || !strings.Contains(err.Error(), "press reached the page") || *n != 1 {
		t.Fatalf("err = %v after %d clicks; want a press-without-click failure after 1", err, *n)
	}
}

// A click that never reached the page is retried once, and two unreached
// clicks fail.
func TestRetryClickRepeatsOnlyAnUnreachedPage(t *testing.T) {
	l := &fakeLog{}
	click, n := fakeClick(l, [][]string{nil, {"page.pointerdown", "mouse.click"}}, nil)
	seen, pressed := clickFns(l, "mouse.click")
	retries := 0
	if _, err := clickWithRetry(l.mark, click, seen, pressed, l.deliver, func(string) { retries++ }); err != nil {
		t.Fatalf("clickWithRetry = %v", err)
	}
	if *n != 2 || retries != 1 {
		t.Fatalf("clicks = %d, retries = %d; want 2 and 1", *n, retries)
	}

	l = &fakeLog{}
	click, n = fakeClick(l, nil, nil)
	seen, pressed = clickFns(l, "mouse.click")
	if _, err := clickWithRetry(l.mark, click, seen, pressed, l.deliver, func(string) {}); err == nil || *n != 2 {
		t.Fatalf("err = %v after %d clicks; want an error after 2", err, *n)
	}
}
