//go:build linux && !android

package plugin

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// xclip 0.13 and xsel fork a child that serves the selection, and the parent
// exits without waiting until the X server knows the new owner. A read right
// after the write then gets the text before it, or nothing. arboard sets the
// owner on its own connection and checks it before set_text returns. Here the
// X server itself reports the change through XFixes.

type x11Lib struct {
	open         func(string) uintptr
	close        func(uintptr) int32
	root         func(uintptr) uintptr
	atom         func(uintptr, string, int32) uintptr
	sync         func(uintptr, int32) int32
	pending      func(uintptr) int32
	next         func(uintptr, *x11Event) int32
	fixes        func(uintptr, *int32, *int32) int32
	fixesVersion func(uintptr, *int32, *int32) int32
	fixesSelect  func(uintptr, uintptr, uintptr, uintptr)
}

// x11Event is an XEvent, seen as XFixesSelectionNotifyEvent.
type x11Event struct {
	kind      int32
	serial    uintptr
	sendEvent int32
	display   uintptr
	window    uintptr
	subtype   int32
	owner     uintptr
	selection uintptr
	_         [16]uintptr // XEvent is 24 longs
}

var loadX11 = sync.OnceValues(func() (*x11Lib, error) {
	l := new(x11Lib)
	for _, lib := range []struct {
		name  string
		funcs map[string]any
	}{
		{"libX11.so.6", map[string]any{
			"XOpenDisplay": &l.open, "XCloseDisplay": &l.close, "XDefaultRootWindow": &l.root,
			"XInternAtom": &l.atom, "XSync": &l.sync, "XPending": &l.pending, "XNextEvent": &l.next,
		}},
		{"libXfixes.so.3", map[string]any{
			"XFixesQueryExtension": &l.fixes, "XFixesQueryVersion": &l.fixesVersion, "XFixesSelectSelectionInput": &l.fixesSelect,
		}},
	} {
		h, err := purego.Dlopen(lib.name, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return nil, err
		}
		for name, fn := range lib.funcs {
			p, err := purego.Dlsym(h, name)
			if err != nil {
				return nil, err
			}
			purego.RegisterFunc(fn, p)
		}
	}
	return l, nil
})

// x11SelectionWatch waits for a new owner of the clipboard selection.
type x11SelectionWatch struct {
	lib       *x11Lib
	display   uintptr
	selection uintptr
	event     int32
}

// watchX11Clipboard starts to watch the clipboard of $DISPLAY. Without libX11,
// libXfixes or the extension it returns an error, and a writer can only be
// trusted.
func watchX11Clipboard() (*x11SelectionWatch, error) {
	l, err := loadX11()
	if err != nil {
		return nil, err
	}
	// The name is passed on, because os.Setenv does not reach the C library.
	d := l.open(os.Getenv("DISPLAY"))
	if d == 0 {
		return nil, errors.New("cannot open the X display")
	}
	var base, errBase, major, minor int32 = 0, 0, 1, 0
	if l.fixes(d, &base, &errBase) == 0 || l.fixesVersion(d, &major, &minor) == 0 {
		l.close(d)
		return nil, errors.New("the X server has no XFixes extension")
	}
	w := &x11SelectionWatch{lib: l, display: d, selection: l.atom(d, "CLIPBOARD", 0), event: base}
	const setSelectionOwnerNotifyMask = 1
	l.fixesSelect(d, l.root(d), w.selection, setSelectionOwnerNotifyMask)
	l.sync(d, 0)
	return w, nil
}

// wait returns when the selection has got a new owner, or, if noOwner is true, when it was given
// up: that is what xsel does with empty text.
func (w *x11SelectionWatch) wait(ctx context.Context, noOwner bool) error {
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		for w.lib.pending(w.display) > 0 {
			var e x11Event
			w.lib.next(w.display, &e)
			if e.kind == w.event && e.selection == w.selection && (e.owner != 0 || noOwner) {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func (w *x11SelectionWatch) close() { w.lib.close(w.display) }

var _ [24*unsafe.Sizeof(uintptr(0)) - unsafe.Sizeof(x11Event{})]byte
var _ [unsafe.Sizeof(x11Event{}) - 24*unsafe.Sizeof(uintptr(0))]byte
