package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/internal/guitest"
)

// driveEnv opts in to running on a machine that is not a hosted CI runner.
const driveEnv = "PARITY_DRIVE_THIS_DESKTOP"

// mayDrive refuses to touch the display, the pointer, the keyboard, the
// clipboard or the defaults of a machine someone may be using. GOURI_GUI_TESTS
// alone is not enough: a shell can inherit it.
func mayDrive(getenv func(string) string) error {
	if getenv(guitest.Env) != "1" {
		return fmt.Errorf("refusing to run: %s", guitest.SkipReason("the parity runner"))
	}
	hosted := getenv("GITHUB_ACTIONS") == "true" && getenv("RUNNER_ENVIRONMENT") == "github-hosted"
	if !hosted && getenv(driveEnv) != "yes" {
		return fmt.Errorf("refusing to run: this is no GitHub-hosted runner. The parity runner takes over the pointer, the keyboard, the clipboard and the display scale; %s=yes allows that on this machine", driveEnv)
	}
	return nil
}

// undo holds what has to be put back whatever happens to a run: the display
// scale, a held button, a helper process.
type undo struct {
	mu   sync.Mutex
	list []undoStep
}

type undoStep struct {
	what string
	do   func() error
}

func (u *undo) push(what string, do func() error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.list = append(u.list, undoStep{what, do})
}

// pop puts back the latest change; it stays on the list if that fails, so the
// end of the run tries again.
func (u *undo) pop() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.list) == 0 {
		return nil
	}
	last := u.list[len(u.list)-1]
	if err := last.do(); err != nil {
		return fmt.Errorf("%s was not restored: %w", last.what, err)
	}
	u.list = u.list[:len(u.list)-1]
	return nil
}

// all puts everything back, latest first, and goes on after a failure.
func (u *undo) all() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	var errs []error
	for i := len(u.list) - 1; i >= 0; i-- {
		if err := u.list[i].do(); err != nil {
			errs = append(errs, fmt.Errorf("%s was not restored: %w", u.list[i].what, err))
		}
	}
	u.list = nil
	return errors.Join(errs...)
}

// onInterrupt restores the machine when the runner is told to stop.
func (u *undo) onInterrupt() (stop func()) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)
	go func() {
		if _, ok := <-c; ok {
			fmt.Fprintln(os.Stderr, "parity: interrupted", u.all())
			os.Exit(130)
		}
	}()
	return func() { signal.Stop(c); close(c) }
}

// hands injects input, writes down what it did and when, and knows which
// buttons are down.
type hands struct {
	osinput.Injector
	start time.Time
	log   []string
	held  map[osinput.Button]point
}

// begin starts the input record of a step.
func (h *hands) begin() { h.start, h.log = time.Now(), nil }

func (h *hands) did(err error, format string, args ...any) error {
	line := fmt.Sprintf("%d %s", time.Since(h.start).Milliseconds(), fmt.Sprintf(format, args...))
	if err != nil {
		line += " failed: " + err.Error()
	}
	h.log = append(h.log, line)
	return err
}

func (h *hands) Move(x, y float64) error {
	return h.did(h.Injector.Move(x, y), "move %g,%g", x, y)
}

func (h *hands) Down(b osinput.Button, x, y float64) error {
	if h.held == nil {
		h.held = map[osinput.Button]point{}
	}
	h.held[b] = point{x, y} // also when it fails: a release too many does no harm
	return h.did(h.Injector.Down(b, x, y), "down %d %g,%g", b, x, y)
}

func (h *hands) Drag(b osinput.Button, x, y float64) error {
	if _, down := h.held[b]; down {
		h.held[b] = point{x, y}
	}
	return h.did(h.Injector.Drag(b, x, y), "drag %d %g,%g", b, x, y)
}

func (h *hands) Up(b osinput.Button, x, y float64) error {
	err := h.Injector.Up(b, x, y)
	if err == nil {
		delete(h.held, b)
	}
	return h.did(err, "up %d %g,%g", b, x, y)
}

func (h *hands) Click(b osinput.Button, x, y float64, count int) error {
	return h.did(h.Injector.Click(b, x, y, count), "click %d %g,%g x%d", b, x, y, count)
}

func (h *hands) Press(k osinput.Key, m osinput.Mod) error {
	return h.did(h.Injector.Press(k, m), "press %s mod %d", k, m)
}

func (h *hands) Chord(ch rune, m osinput.Mod) error {
	return h.did(h.Injector.Chord(ch, m), "chord %c mod %d", ch, m)
}

func (h *hands) Type(text string) error { return h.did(h.Injector.Type(text), "type %q", text) }

// letGo releases every button that is still down.
func (h *hands) letGo() error {
	var errs []error
	for b, p := range h.held {
		if err := h.Up(b, p.X, p.Y); err != nil {
			errs = append(errs, fmt.Errorf("mouse button %d was not released: %w", b, err))
		}
	}
	return errors.Join(errs...)
}
