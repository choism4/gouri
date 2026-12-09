//go:build gate4

package gate4

import (
	"fmt"
	"strings"
	"testing"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

// fakeLog stands in for the app's message log: marks are offsets into msgs.
type fakeLog struct{ msgs []string }

func (l *fakeLog) mark() int { return len(l.msgs) }

func (l *fakeLog) seen(since int, ev string) bool {
	for _, m := range l.msgs[since:] {
		if m == ev {
			return true
		}
	}
	return false
}

// fakeDrag drives dragWithRetry like osinput.DragAndDrop: it asks ready and
// reports ErrDragNotEntered when ready never held. events[n] is what the
// target logs during attempt n; late[n] is what it logs after attempt n
// returned.
func fakeDrag(l *fakeLog, events, late [][]string) (func(func() bool) error, *int) {
	n := 0
	return func(ready func() bool) error {
		attempt := n
		n++
		if attempt < len(events) {
			l.msgs = append(l.msgs, events[attempt]...)
		}
		ok := ready()
		if attempt < len(late) {
			l.msgs = append(l.msgs, late[attempt]...)
		}
		if !ok {
			return osinput.ErrDragNotEntered
		}
		return nil
	}, &n
}

func entered(l *fakeLog) func(int) bool {
	return func(since int) bool { return l.seen(since, "dragenter") || l.seen(since, "drop") }
}

// The first attempt's enter arrives only after it gave up and the second
// attempt never reaches the target. The late enter belongs to the first
// attempt, so the second must not count as reached and the drag fails.
func TestRetryDragIgnoresTheFirstAttemptsLateEnter(t *testing.T) {
	l := &fakeLog{}
	drag, n := fakeDrag(l, nil, [][]string{{"dragenter"}})
	retries := 0
	_, err := dragWithRetry(l.mark, drag, entered(l), func(string) { retries++ })
	if err == nil {
		t.Fatal("dragWithRetry succeeded on an enter the first attempt caused")
	}
	if *n != 2 || retries != 1 {
		t.Fatalf("attempts = %d, retries = %d; want 2 and 1", *n, retries)
	}
}

// The target sees the drag enter but no drop arrives. The input reached the
// target, so there is no retry, and the caller's drop wait from the returned
// mark fails.
func TestRetryDragSkipsAnEnteredDragWithoutDrop(t *testing.T) {
	l := &fakeLog{msgs: []string{"drop"}} // a drop from before the drag
	drag, n := fakeDrag(l, [][]string{{"dragenter"}}, nil)
	retries := 0
	since, err := dragWithRetry(l.mark, drag, entered(l), func(string) { retries++ })
	if err != nil {
		t.Fatalf("dragWithRetry = %v, want the entered attempt", err)
	}
	if *n != 1 || retries != 0 {
		t.Fatalf("attempts = %d, retries = %d; want 1 and 0", *n, retries)
	}
	if l.seen(since, "drop") {
		t.Fatal("the drop wait from the returned mark counts a drop from before the drag")
	}
}

// Only an unreached first attempt is retried, and a reached retry returns its
// own mark.
func TestRetryDragRepeatsAnUnreachedTargetOnce(t *testing.T) {
	l := &fakeLog{}
	drag, n := fakeDrag(l, [][]string{nil, {"dragenter", "drop"}}, nil)
	var reasons []string
	since, err := dragWithRetry(l.mark, drag, entered(l), func(r string) { reasons = append(reasons, r) })
	if err != nil {
		t.Fatalf("dragWithRetry = %v", err)
	}
	if *n != 2 || len(reasons) != 1 || !strings.Contains(reasons[0], "never entered") {
		t.Fatalf("attempts = %d, retry reasons = %q", *n, reasons)
	}
	if since != 0 || !l.seen(since, "drop") {
		t.Fatalf("returned mark %d does not cover the second attempt's drop", since)
	}
}

// Errors other than an unreached target are returned without a retry.
func TestRetryDragSkipsInjectionErrors(t *testing.T) {
	l := &fakeLog{}
	calls := 0
	_, err := dragWithRetry(l.mark, func(func() bool) error { calls++; return fmt.Errorf("inject failed") }, entered(l), func(string) {
		t.Fatal("retried an injection error")
	})
	if err == nil || calls != 1 {
		t.Fatalf("err = %v after %d attempts; want an error after 1", err, calls)
	}
}

// fakeClick logs events[n] on attempt n.
func fakeClick(l *fakeLog, events [][]string) (func(), *int) {
	n := 0
	return func() {
		if n < len(events) {
			l.msgs = append(l.msgs, events[n]...)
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
	click, n := fakeClick(l, [][]string{{"page.pointerdown", "mouse.mousedown", "mouse.mouseup"}, {"page.pointerdown", "mouse.click"}})
	seen, pressed := clickFns(l, "mouse.click")
	_, err := clickWithRetry(l.mark, click, seen, pressed, func(string) {
		t.Fatal("retried a click whose press reached the page")
	})
	if err == nil {
		t.Fatal("clickWithRetry succeeded although the page never reported the click")
	}
	if *n != 1 {
		t.Fatalf("clicked %d times, want 1", *n)
	}
}

// A click that never reached the page is retried once, and a press from the
// first attempt cannot stand in for the second one.
func TestRetryClickRepeatsOnlyAnUnreachedPage(t *testing.T) {
	l := &fakeLog{}
	click, n := fakeClick(l, [][]string{nil, {"page.pointerdown", "mouse.click"}})
	seen, pressed := clickFns(l, "mouse.click")
	retries := 0
	if _, err := clickWithRetry(l.mark, click, seen, pressed, func(string) { retries++ }); err != nil {
		t.Fatalf("clickWithRetry = %v", err)
	}
	if *n != 2 || retries != 1 {
		t.Fatalf("clicks = %d, retries = %d; want 2 and 1", *n, retries)
	}

	l = &fakeLog{}
	click, n = fakeClick(l, nil)
	seen, pressed = clickFns(l, "mouse.click")
	if _, err := clickWithRetry(l.mark, click, seen, pressed, func(string) {}); err == nil || *n != 2 {
		t.Fatalf("err = %v after %d clicks; want an error after 2", err, *n)
	}
}
