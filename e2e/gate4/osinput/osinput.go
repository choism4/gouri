// Package osinput injects genuine operating-system input events for the Gate 4
// harness: CGEventPost on macOS, SendInput on Windows and XTest on X11. Events
// travel through the window server exactly like hardware input, so they reach
// native views, drag sessions, menus and modal dialogs, unlike JS-dispatched
// DOM events.
//
// Coordinates use each backend's native global space with a top-left origin on
// the primary display: Quartz points on macOS, physical pixels on Windows
// (the process is made per-monitor DPI aware) and root-window pixels on X11.
package osinput

import (
	"errors"
	"fmt"
	"time"
)

// Button identifies a mouse button.
type Button int

const (
	Left Button = iota
	Right
)

// Mod is a keyboard modifier bit set.
type Mod uint8

const (
	Shift Mod = 1 << iota
	Ctrl
	Alt
	Meta // Command on macOS, Windows key elsewhere.
)

// Primary is the platform shortcut modifier: Command on macOS, Control elsewhere.
func Primary() Mod { return primaryMod }

// Key names a non-character key.
type Key string

const (
	KeyReturn    Key = "Return"
	KeyEscape    Key = "Escape"
	KeyBackspace Key = "Backspace"
	KeyTab       Key = "Tab"
	KeySpace     Key = "Space"
	KeyLeft      Key = "Left"
	KeyRight     Key = "Right"
	KeyF11       Key = "F11"
	KeyF4        Key = "F4"
	KeyUp        Key = "Up"
	KeyDown      Key = "Down"
	KeyF12       Key = "F12"
	KeyF13       Key = "F13"
	KeyNumpad7   Key = "Numpad7"
)

// ErrNotPermitted reports that the OS refuses synthetic input for this process
// (for example missing macOS Accessibility / PostEvent consent).
var ErrNotPermitted = errors.New("osinput: the OS does not permit this process to post input events")

// Injector posts OS-level input events.
type Injector interface {
	// Move moves the pointer to (x, y) without buttons pressed.
	Move(x, y float64) error
	// Down presses a mouse button at (x, y).
	Down(b Button, x, y float64) error
	// Up releases a mouse button at (x, y).
	Up(b Button, x, y float64) error
	// Drag moves the pointer to (x, y) while button b is held.
	Drag(b Button, x, y float64) error
	// Click clicks button b at (x, y); count 2 produces a double-click.
	Click(b Button, x, y float64, count int) error
	// Scroll scrolls the wheel at (x, y); positive dy scrolls content down.
	Scroll(x, y float64, dy int) error
	// Press taps a named key with modifiers held.
	Press(k Key, m Mod) error
	// Chord taps the character key ch (ASCII letter/digit) with modifiers held.
	Chord(ch rune, m Mod) error
	// Type types text; ASCII uses real key codes (with Shift where needed), other
	// runes go through the platform's Unicode text-input path.
	Type(text string) error
	// Close releases native resources.
	Close() error
}

// New returns the injector for this OS. It returns ErrNotPermitted (wrapped
// with the platform reason) when the OS forbids synthetic input.
func New() (Injector, error) { return newPlatform() }

// Path drags b from (x0, y0) to (x1, y1) in steps with a short pause between
// moves, which is what drag-session trackers need to recognise a drag.
func Path(in Injector, b Button, x0, y0, x1, y1 float64, steps int, pause time.Duration) error {
	if steps < 1 {
		steps = 1
	}
	for i := 1; i <= steps; i++ {
		f := float64(i) / float64(steps)
		if err := in.Drag(b, x0+(x1-x0)*f, y0+(y1-y0)*f); err != nil {
			return fmt.Errorf("drag step %d: %w", i, err)
		}
		time.Sleep(pause)
	}
	return nil
}

// ErrDragNotEntered reports that DragAndDrop's ready condition never held: the
// target never saw the drag, so the input did not reach it.
var ErrDragNotEntered = errors.New("osinput: the drag never reached the target")

// DragAndDrop performs a full press-move-release gesture with pauses tuned for
// HTML5 drag-and-drop recognition. If ready is non-nil the pointer keeps
// hovering over the target until ready reports true (or 5s pass) before the
// button is released, so the drop lands after the page accepted the dragover.
// The gesture always completes; ready is checked once more after the release,
// and ErrDragNotEntered is returned only if it still does not hold.
func DragAndDrop(in Injector, x0, y0, x1, y1 float64, ready func() bool) error {
	if err := in.Move(x0, y0); err != nil {
		return err
	}
	time.Sleep(150 * time.Millisecond)
	if err := in.Down(Left, x0, y0); err != nil {
		return err
	}
	time.Sleep(250 * time.Millisecond)
	// Nudge past the drag threshold first, then travel, then hover on target.
	if err := Path(in, Left, x0, y0, x0+12, y0+6, 4, 30*time.Millisecond); err != nil {
		return err
	}
	if err := Path(in, Left, x0+12, y0+6, x1, y1, 25, 30*time.Millisecond); err != nil {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	entered := ready == nil
	for i := 0; ; i++ {
		dx := float64(i%2) * 2
		if err := in.Drag(Left, x1+dx, y1); err != nil {
			return err
		}
		time.Sleep(60 * time.Millisecond)
		if i >= 6 && !entered {
			entered = ready()
		}
		if i >= 6 && (entered || time.Now().After(deadline)) {
			break
		}
	}
	// One more settle period so the engine processes the last dragover reply.
	if err := in.Drag(Left, x1, y1); err != nil {
		return err
	}
	time.Sleep(150 * time.Millisecond)
	if err := in.Up(Left, x1, y1); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	// The enter can land while the button is released; a drag that reached the
	// target then must not be reported as unreached.
	if !entered {
		entered = ready()
	}
	if !entered {
		return ErrDragNotEntered
	}
	return nil
}
