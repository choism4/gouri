//go:build gate4 && darwin

package gate4

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/ebitengine/purego"
)

// The open panel runs in a separate process. The app's local event monitor
// often sees neither key even on success. Observe just our own Escape at
// the annotated session tap, where Quartz has assigned a destination.
func (a *App) traceChooser() {
	// shutdown only dumps stderr on failure. Preserve the comparison on
	// successful runs even when there is no permission to observe Quartz.
	a.t.Cleanup(func() {
		if a.t.Failed() {
			return
		}
		for _, line := range strings.Split(a.stderr.String(), "\n") {
			if strings.Contains(line, " chooser ") {
				a.t.Log(line)
			}
		}
	})

	var createTap func(uint32, uint32, uint32, uint64, uintptr, uintptr) uintptr
	var field func(uintptr, uint32) int64
	var name func(int32, *byte, uint32) int32
	var source func(uintptr, uintptr, int) uintptr
	var current func() uintptr
	var add, remove func(uintptr, uintptr, uintptr)
	var run func(uintptr, float64, bool) int32
	var newString func(uintptr, string, uint32) uintptr
	var invalidate, release func(uintptr)
	// osinput.New has already loaded CoreGraphics and CoreFoundation.
	for symbol, fn := range map[string]any{
		"CGEventTapCreate": &createTap, "CGEventGetIntegerValueField": &field, "proc_name": &name,
		"CFMachPortCreateRunLoopSource": &source, "CFMachPortInvalidate": &invalidate,
		"CFRunLoopGetCurrent": &current, "CFRunLoopAddSource": &add, "CFRunLoopRemoveSource": &remove,
		"CFRunLoopRunInMode": &run, "CFStringCreateWithCString": &newString, "CFRelease": &release,
	} {
		addr, err := purego.Dlsym(purego.RTLD_DEFAULT, symbol)
		if err != nil {
			a.t.Logf("chooser trace unavailable: %v", err)
			return
		}
		purego.RegisterFunc(fn, addr)
	}
	const (
		annotatedSession, tail, listenOnly = 2, 1, 1
		down, up, escape                   = 10, 11, 53
		keyCode, targetPID, sourcePID      = 9, 40, 41
	)
	pid := int64(os.Getpid())
	var lines []string
	callback := purego.NewCallback(func(_ uintptr, kind uint32, event, _ uintptr) uintptr {
		if (kind == down || kind == up) && field(event, sourcePID) == pid && field(event, keyCode) == escape {
			dest := int32(field(event, targetPID))
			var buf [256]byte
			name(dest, &buf[0], uint32(len(buf)))
			// proc_name can leave nonzero bytes after the first NUL.
			process, _, _ := bytes.Cut(buf[:], []byte{0})
			action := "down"
			if kind == up {
				action = "up"
			}
			lines = append(lines, fmt.Sprintf("%s Escape %s to %s (%d)", time.Now().Format("15:04:05.000"), action, process, dest))
		}
		return event
	})
	tap := createTap(annotatedSession, tail, listenOnly, 1<<down|1<<up, callback, 0)
	if tap == 0 {
		a.t.Log("chooser trace: Quartz event tap unavailable")
		return
	}
	src := source(0, tap, 0)
	if src == 0 {
		invalidate(tap)
		release(tap)
		a.t.Log("chooser trace: no run loop source")
		return
	}
	ready, stop, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		const utf8 = 0x08000100
		mode := newString(0, "Gate4Chooser", utf8)
		loop := current()
		add(loop, src, mode)
		close(ready)
		for {
			select {
			case <-stop:
				remove(loop, src, mode)
				invalidate(tap)
				release(src)
				release(tap)
				release(mode)
				return
			default:
				run(mode, 0.05, false)
			}
		}
	}()
	<-ready
	a.t.Cleanup(func() {
		close(stop)
		<-done
		a.t.Logf("chooser app pid=%d, Quartz events: %v", a.cmd.Process.Pid, lines)
	})
}
