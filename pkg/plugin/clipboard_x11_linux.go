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

// x11Watcher waits for the X server to report a clipboard selection owner change.
type x11Watcher interface {
	wait(ctx context.Context, noOwner bool) error
	close()
}

// watchX11ClipboardFn is replaced by unit tests to inject a deterministic fake X server.
var watchX11ClipboardFn = watchX11Clipboard

// x11Mu serializes Xlib calls on this package's display connections so concurrent
// WriteText/Clear calls do not race inside libX11 without calling XInitThreads.
// It is never held while waiting on the poll timer.
var x11Mu sync.Mutex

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

// x11Event is an XEvent, seen as XFixesSelectionNotifyEvent (<X11/extensions/Xfixes.h>).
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
// libXfixes, XFixes 2.0+, or a reachable X server it returns an error, and the
// writer proceeds without waiting.
func watchX11Clipboard() (x11Watcher, error) {
	l, err := loadX11()
	if err != nil {
		return nil, err
	}
	// The name is passed on, because os.Setenv does not reach the C library.
	dispName := os.Getenv("DISPLAY")

	x11Mu.Lock()
	defer x11Mu.Unlock()

	d := l.open(dispName)
	if d == 0 {
		return nil, errors.New("cannot open the X display")
	}
	// XFixes had selection notifications in version 1.0 already; 2.0 is not
	// required for them.
	var base, errBase, major, minor int32 = 0, 0, 2, 0
	if l.fixes(d, &base, &errBase) == 0 || l.fixesVersion(d, &major, &minor) == 0 || major < 2 {
		l.close(d)
		return nil, errors.New("the X server has no XFixes 2.0+ extension")
	}
	root := l.root(d)
	sel := l.atom(d, "CLIPBOARD", 0)
	if root == 0 || sel == 0 {
		l.close(d)
		return nil, errors.New("cannot resolve X11 CLIPBOARD atom")
	}
	const setSelectionOwnerNotifyMask = 1
	l.fixesSelect(d, root, sel, setSelectionOwnerNotifyMask)
	l.sync(d, 0)
	return &x11SelectionWatch{lib: l, display: d, selection: sel, event: base}, nil
}

func (w *x11SelectionWatch) drain(noOwner bool) bool {
	x11Mu.Lock()
	defer x11Mu.Unlock()
	if w.display == 0 {
		return false
	}
	const setSelectionOwnerNotifySubtype = 0
	for w.lib.pending(w.display) > 0 {
		var e x11Event
		w.lib.next(w.display, &e)
		if e.kind == w.event && e.subtype == setSelectionOwnerNotifySubtype && e.selection == w.selection && (e.owner != 0 || noOwner) {
			return true
		}
	}
	return false
}

// wait returns when the selection has got a new owner, or, if noOwner is true, when it was given
// up: that is what xsel does with empty text.
func (w *x11SelectionWatch) wait(ctx context.Context, noOwner bool) error {
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		if w.drain(noOwner) {
			return nil
		}
		select {
		case <-ctx.Done():
			if w.drain(noOwner) {
				return nil
			}
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func (w *x11SelectionWatch) close() {
	x11Mu.Lock()
	defer x11Mu.Unlock()
	if w.display == 0 {
		return
	}
	w.lib.close(w.display)
	w.display = 0
}

var _ [24*unsafe.Sizeof(uintptr(0)) - unsafe.Sizeof(x11Event{})]byte
var _ [unsafe.Sizeof(x11Event{}) - 24*unsafe.Sizeof(uintptr(0))]byte
