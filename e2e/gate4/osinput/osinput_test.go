package osinput

import "testing"

// fakeInjector records gestures without touching the OS. upHook runs when the
// button is released.
type fakeInjector struct {
	ups    int
	upHook func()
}

func (f *fakeInjector) Move(x, y float64) error                   { return nil }
func (f *fakeInjector) Down(b Button, x, y float64) error         { return nil }
func (f *fakeInjector) Drag(b Button, x, y float64) error         { return nil }
func (f *fakeInjector) Scroll(x, y float64, dy int) error         { return nil }
func (f *fakeInjector) Press(k Key, m Mod) error                  { return nil }
func (f *fakeInjector) Chord(ch rune, m Mod) error                { return nil }
func (f *fakeInjector) Type(text string) error                    { return nil }
func (f *fakeInjector) Close() error                              { return nil }
func (f *fakeInjector) Click(b Button, x, y float64, n int) error { return nil }
func (f *fakeInjector) Up(b Button, x, y float64) error {
	f.ups++
	if f.upHook != nil {
		f.upHook()
	}
	return nil
}

// A target that reports the drag only once the button is released (the
// enter or drop event is processed with the release) was reached; reporting
// ErrDragNotEntered would make the caller retry a drag that already landed.
func TestDragAndDropRechecksReadyAfterRelease(t *testing.T) {
	released := false
	in := &fakeInjector{upHook: func() { released = true }}
	if err := DragAndDrop(in, 0, 0, 10, 10, func() bool { return released }); err != nil {
		t.Fatalf("DragAndDrop = %v, want nil: the target saw the drag after the release", err)
	}
	if in.ups != 1 {
		t.Fatalf("button released %d times, want 1", in.ups)
	}
}

// A target that never sees the drag is reported as unreached, after the
// gesture completed.
func TestDragAndDropReportsUnreachedTarget(t *testing.T) {
	in := &fakeInjector{}
	if err := DragAndDrop(in, 0, 0, 10, 10, func() bool { return false }); err != ErrDragNotEntered {
		t.Fatalf("DragAndDrop = %v, want ErrDragNotEntered", err)
	}
	if in.ups != 1 {
		t.Fatalf("button released %d times, want 1", in.ups)
	}
}
