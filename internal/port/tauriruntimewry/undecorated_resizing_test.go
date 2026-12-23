// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriruntimewry

import (
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const fakeInstance = 7

type fakeWindow struct {
	parent    uintptr
	style     uint32
	at, size  [2]int32
	show, dpi uint32
	frame     [2]int32
	userData  uintptr
	region    uintptr
	subclass  uintptr // the data of it, 0 for none
	linked    bool    // false once its end has begun
}

// fakeResizeSys is the window system of testdata/undecorated_resizing/calls/fake-windows/src/sim.rs, with
// the same log. In addition it can give the number of a window that is gone to the next one, as Windows does,
// and it fails the test for a call that has no business with the window it names.
type fakeResizeSys struct {
	t          testing.TB
	log        []string
	windows    map[uintptr]*fakeWindow
	regions    map[uintptr]bool
	registered bool
	lastWindow uintptr
	lastRegion uintptr
	calls      int
	before     map[int]func()
	fail       map[int]bool
	// during runs before every call, instead of before.
	during func(n int)

	// The drag window answers a mouse message. None of the calls it makes gives the application a turn, and
	// upstream would read data that is freed if it did.
	reading bool

	reuse     bool // of the numbers of windows
	free      []uintptr
	elsewhere bool // the caller is on another thread than the windows
}

func newFakeResizeSys(t testing.TB) *fakeResizeSys {
	f := &fakeResizeSys{t: t, windows: map[uintptr]*fakeWindow{}, regions: map[uintptr]bool{}}
	t.Cleanup(func() { resizingLeftOver(t, f) })
	return f
}

// resizingLeftOver ends the windows that are still there. No box may be left then.
func resizingLeftOver(t testing.TB, f *fakeResizeSys) {
	t.Helper()
	f.before, f.fail, f.during = nil, nil, nil
	for _, id := range slices.Sorted(maps.Keys(f.windows)) {
		if w := f.windows[id]; w != nil && w.parent == 0 {
			f.end(id)
		}
	}
	resizingMu.Lock()
	defer resizingMu.Unlock()
	if len(f.windows)+len(f.regions)+len(resizingBoxes)+len(resizingParents) != 0 {
		t.Errorf("left over: %d windows, regions %v, boxes %v, parents %v", len(f.windows), f.regions, resizingBoxes, resizingParents)
		clear(resizingBoxes)
		clear(resizingParents)
	}
}

func (f *fakeResizeSys) line(format string, args ...any) {
	f.log = append(f.log, fmt.Sprintf(format, args...))
}

// call counts a call, runs what the script wants before it, and says whether it fails.
func (f *fakeResizeSys) call() (fails bool) {
	f.calls++
	n := f.calls
	if f.during != nil {
		f.during(n)
	} else if op := f.before[n]; op != nil {
		delete(f.before, n)
		if !f.reading {
			op()
		}
	}
	return f.fail[n]
}

// on is a call with one window. If that is gone, nothing is logged.
func (f *fakeResizeSys) on(id uintptr) (w *fakeWindow, fails bool) {
	w = f.windows[id]
	if w == nil {
		return nil, false
	}
	fails = f.call()
	if f.windows[id] != w {
		return nil, false
	}
	return w, fails
}

func (f *fakeResizeSys) failed(fails bool) string {
	if fails {
		return " fails"
	}
	return ""
}

func (f *fakeResizeSys) dragWindow(parent uintptr) uintptr {
	for _, id := range slices.Sorted(maps.Keys(f.windows)) {
		if w := f.windows[id]; w.parent == parent && w.linked {
			return id
		}
	}
	return 0
}

func (f *fakeResizeSys) FindWindowEx(parent uintptr, class, name string) uintptr {
	f.call()
	found := f.dragWindow(parent)
	f.line("find %d %s %s = %d", parent, class, name, found)
	return found
}

func (f *fakeResizeSys) GetModuleHandle() uintptr {
	if f.call() {
		f.line("module fails")
		return 0
	}
	f.line("module ok")
	return fakeInstance
}

func (f *fakeResizeSys) RegisterDragClass(instance uintptr, class string) {
	f.call()
	f.line("register %s %d", class, instance)
	f.registered = true
}

func (f *fakeResizeSys) rect(what string, id uintptr, get func(w *fakeWindow) ResizeRect) (ResizeRect, bool) {
	w, fails := f.on(id)
	if w == nil {
		return ResizeRect{}, false
	}
	if fails {
		f.line("%s %d fails", what, id)
		return ResizeRect{}, false
	}
	r := get(w)
	f.line("%s %d = [%d, %d, %d, %d]", what, id, r.Left, r.Top, r.Right, r.Bottom)
	return r, true
}

func (f *fakeResizeSys) GetClientRect(id uintptr) (ResizeRect, bool) {
	return f.rect("clientrect", id, func(w *fakeWindow) ResizeRect { return ResizeRect{0, 0, w.size[0], w.size[1]} })
}

func (f *fakeResizeSys) GetWindowRect(id uintptr) (ResizeRect, bool) {
	return f.rect("windowrect", id, func(w *fakeWindow) ResizeRect {
		return ResizeRect{w.at[0], w.at[1], w.at[0] + w.size[0], w.at[1] + w.size[1]}
	})
}

func (f *fakeResizeSys) number() uintptr {
	if n := len(f.free); f.reuse && n > 0 {
		id := f.free[n-1]
		f.free = f.free[:n-1]
		return id
	}
	f.lastWindow++
	return f.lastWindow
}

func (f *fakeResizeSys) CreateWindowEx(class, name string, style uint32, width, height int32, parent, instance, param uintptr) uintptr {
	fails := f.call()
	what := fmt.Sprintf("create %s %s %#x (%d, %d) %d %d", class, name, style, width, height, parent, instance)
	if fails || !f.open(parent) { // Windows refuses a parent whose end has begun
		f.line("%s fails", what)
		return 0
	}
	if !f.registered {
		f.t.Error("the class is not registered")
	}
	child := *f.windows[parent]
	child.parent, child.style, child.size, child.show = parent, style, [2]int32{width, height}, 1
	child.userData, child.region, child.subclass = 0, 0, 0
	id := f.number()
	f.windows[id] = &child
	f.line("%s = %d", what, id)
	// The number of the box stands for the address of the CREATESTRUCTW.
	DragResizeWindowProc(f, id, wmCreate, 0, param)
	f.notify(id, 1)
	return id // also when it is gone already
}

func (f *fakeResizeSys) CreateParams(lparam uintptr) uintptr { return lparam }

// notify is WM_PARENTNOTIFY, which gives the application a turn.
func (f *fakeResizeSys) notify(child, event uintptr) {
	if w := f.windows[child]; w != nil && w.parent != 0 {
		f.sendToParent(w.parent, 0x210, event, child)
	}
}

func (f *fakeResizeSys) sendToParent(id uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	w := f.windows[id]
	if w == nil {
		return 0
	}
	if w.subclass == 0 {
		return f.DefSubclassProc(id, msg, wparam, lparam)
	}
	return SubclassParent(f, id, msg, wparam, lparam, w.subclass)
}

func (f *fakeResizeSys) defaultProc(what string, id uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	reading := f.reading
	f.reading = false
	f.call()
	f.reading = reading
	if msg == wmCreate {
		lparam = 0 // an address
	}
	f.line("%s %d %#x %d %d", what, id, msg, int(wparam), int(lparam))
	return 0
}

func (f *fakeResizeSys) DefSubclassProc(id uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	return f.defaultProc("defsub", id, msg, wparam, lparam)
}

func (f *fakeResizeSys) DefWindowProc(id uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	return f.defaultProc("defwin", id, msg, wparam, lparam)
}

func (f *fakeResizeSys) DestroyWindow(id uintptr) {
	w, fails := f.on(id)
	if w == nil {
		return
	}
	f.line("destroy %d%s", id, f.failed(fails || f.elsewhere))
	if !fails && !f.elsewhere {
		f.end(id)
	}
}

// end is the end of a window, from DestroyWindow or with its parent.
func (f *fakeResizeSys) end(id uintptr) {
	f.notify(id, 2)
	w := f.windows[id]
	if w == nil || !w.linked {
		return
	}
	// An attach during another one makes a second drag window.
	for child := f.dragWindow(id); child != 0; child = f.dragWindow(id) {
		f.end(child)
	}
	// Code of the application can have ended this one meanwhile.
	if f.windows[id] != w || !w.linked {
		return
	}
	w.linked = false
	if w.parent != 0 {
		DragResizeWindowProc(f, id, wmNCDestroy, 0, 0)
	} else {
		f.sendToParent(id, wmNCDestroy, 0, 0)
	}
	if f.windows[id] == w {
		delete(f.regions, w.region)
		delete(f.windows, id)
		f.free = append(f.free, id)
	}
}

// strange fails the test for a call that means a drag window and gets another one.
func (f *fakeResizeSys) strange(call string, id uintptr) {
	if w := f.windows[id]; w != nil && w.parent == 0 {
		f.t.Errorf("%s on window %d of the application", call, id)
	}
}

func (f *fakeResizeSys) SetWindowPos(id uintptr, width, height int32, flags uint32) {
	w, fails := f.on(id)
	if w == nil {
		return
	}
	f.strange("SetWindowPos", id)
	f.line("setpos %d %d %d %#x%s", id, width, height, flags, f.failed(fails))
	if !fails && flags&swpNoSize == 0 {
		w.size = [2]int32{width, height}
	}
}

func (f *fakeResizeSys) SetParentSubclass(parent, id, data uintptr) bool {
	w, fails := f.on(parent)
	if w == nil {
		return false
	}
	fails = fails || f.elsewhere
	f.line("subclass %d %d%s", parent, id, f.failed(fails))
	if !fails {
		w.subclass = data
	}
	return !fails
}

func (f *fakeResizeSys) SetUserData(id, data uintptr) {
	if w := f.windows[id]; w != nil {
		w.userData = data
	}
}

func (f *fakeResizeSys) UserData(id uintptr) uintptr {
	if w := f.windows[id]; w != nil {
		return w.userData
	}
	return 0
}

func (f *fakeResizeSys) WindowStyle(id uintptr) uint32 {
	w, _ := f.on(id)
	if w == nil {
		return 0
	}
	f.line("style %d = %#x", id, w.style)
	return w.style
}

func (f *fakeResizeSys) GetParent(id uintptr) uintptr {
	w, fails := f.on(id)
	if w == nil {
		return 0
	}
	parent := w.parent
	if fails {
		parent = 0
	}
	f.line("parent %d = %d", id, parent)
	return parent
}

func (f *fakeResizeSys) ShowCmd(id uintptr) (uint32, bool) {
	w, fails := f.on(id)
	if w == nil {
		return 0, false
	}
	if fails {
		f.line("showcmd %d fails", id)
		return 0, false
	}
	f.line("showcmd %d = %d", id, w.show)
	return w.show, true
}

func (f *fakeResizeSys) PostMessage(id uintptr, msg uint32, wparam, lparam uintptr) {
	if w, _ := f.on(id); w != nil {
		f.line("post %d %#x %d at (%d, %d)", id, msg, int(wparam), int16(uint16(lparam)), int16(uint16(lparam>>16)))
		if lparam>>32 != 0 {
			f.t.Errorf("lparam %#x is more than two coordinates", lparam)
		}
	}
}

func (f *fakeResizeSys) SendMessage(id uintptr, msg uint32, wparam, lparam uintptr) {
	if w, _ := f.on(id); w != nil {
		f.line("send %d %#x %d %d", id, msg, int(wparam), int(lparam))
		f.deliver(id, msg, wparam, lparam)
	}
}

// deliver is what the system does with a message for a window.
func (f *fakeResizeSys) deliver(id uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	w := f.windows[id]
	if w == nil {
		return 0
	}
	if w.parent == 0 {
		return f.sendToParent(id, msg, wparam, lparam)
	}
	reading := f.reading
	f.reading = msg == wmNCHitTest || msg == wmNCLButtonDown
	defer func() { f.reading = reading }()
	return DragResizeWindowProc(f, id, msg, wparam, lparam)
}

func (f *fakeResizeSys) CreateRectRgn(x1, y1, x2, y2 int32) uintptr {
	if f.call() {
		f.line("rgn [%d, %d, %d, %d] fails", x1, y1, x2, y2)
		return 0
	}
	f.lastRegion++
	f.regions[f.lastRegion] = true
	f.line("rgn [%d, %d, %d, %d] = %d", x1, y1, x2, y2, f.lastRegion)
	return f.lastRegion
}

func (f *fakeResizeSys) CombineRgnDiff(a, b uintptr) {
	f.call()
	f.line("diff %d %d", a, b)
}

func (f *fakeResizeSys) SetWindowRgn(id, rgn uintptr) bool {
	w, fails := f.on(id)
	if w == nil {
		return false
	}
	f.strange("SetWindowRgn", id)
	f.line("setrgn %d %d%s", id, rgn, f.failed(fails))
	if !fails {
		delete(f.regions, w.region)
		w.region = rgn
	}
	return !fails
}

func (f *fakeResizeSys) DeleteObject(rgn uintptr) {
	f.call()
	f.line("delete %d", rgn)
	if !f.regions[rgn] {
		f.t.Errorf("region %d is deleted twice", rgn)
	}
	delete(f.regions, rgn)
}

func (f *fakeResizeSys) WindowDPI(id uintptr) uint32 {
	w, _ := f.on(id)
	if w == nil {
		return 96
	}
	f.line("dpi %d = %d", id, w.dpi)
	return w.dpi
}

func (f *fakeResizeSys) SystemMetricsForDPI(index int32, dpi uint32) int32 {
	f.call()
	frame := [2]int32{4, 4}
	if ids := slices.Sorted(maps.Keys(f.windows)); len(ids) > 0 {
		frame = f.windows[ids[0]].frame
	}
	v := frame[index-smCXFrame] * int32(dpi) / 96
	f.line("metrics %d %d = %d", index, dpi, v)
	return v
}

func (f *fakeResizeSys) window(at, size [2]int32, style, dpi uint32, frame [2]int32) uintptr {
	id := f.number()
	f.windows[id] = &fakeWindow{at: at, size: size, style: style, dpi: dpi, frame: frame, show: 1, linked: true}
	return id
}

func (f *fakeResizeSys) open(id uintptr) bool { return f.windows[id] != nil && f.windows[id].linked }

func (f *fakeResizeSys) resize(id uintptr, width, height int32, show, style, dpi uint32) {
	w := f.windows[id]
	if w == nil {
		return
	}
	if child := f.windows[f.dragWindow(id)]; child != nil {
		child.dpi = dpi
	}
	w.dpi, w.size, w.show, w.style = dpi, [2]int32{width, height}, show, style
	f.sendToParent(id, wmSize, 0, 0)
}

// run is the function of the same name in calls/win/src/main.rs.
func (f *fakeResizeSys) run(op string) {
	words := strings.Split(op, " ")
	n := make([]int, len(words)-1)
	for i, word := range words[1:] {
		n[i], _ = strconv.Atoi(word)
	}
	id := uintptr(n[0])
	switch what := words[0]; {
	case what == "new":
		f.line("window %d", f.window([2]int32{int32(n[0]), int32(n[1])}, [2]int32{int32(n[2]), int32(n[3])},
			uint32(n[4]), uint32(n[5]), [2]int32{int32(n[6]), int32(n[7])}))
	case !f.open(id):
		f.line("gone")
	case what == "attach":
		if err := AttachResizeHandler(f, id, n[1] != 0); err == ErrClientRect {
			f.line("panic")
		} else if err != nil {
			f.t.Errorf("error %v", err)
		}
	case what == "detach":
		DetachResizeHandler(f, id)
	case what == "update":
		UpdateDragHwndRgnForUndecorated(f, id, n[1] != 0)
	case what == "size":
		f.resize(id, int32(n[1]), int32(n[2]), uint32(n[3]), uint32(n[4]), uint32(n[5]))
	case what == "parent":
		f.line("result %d", int(f.deliver(id, uint32(n[1]), uintptr(n[2]), uintptr(n[3]))))
	case what == "child":
		if child := f.dragWindow(id); child != 0 {
			f.line("result %d", int(f.deliver(child, uint32(n[1]), uintptr(n[2]), makeLParam(int32(n[3]), int32(n[4])))))
		}
	case what == "close":
		f.end(id)
	default:
		f.t.Fatalf("unknown step %q", op)
	}
}

// step runs one line of a script and returns the log.
func (f *fakeResizeSys) step(line string) []string {
	parts := strings.Split(line, " | ")
	f.log, f.calls, f.before, f.fail = nil, 0, map[int]func(){}, map[int]bool{}
	for _, part := range parts[1:] {
		at, op, _ := strings.Cut(part[1:], " ")
		n, _ := strconv.Atoi(at)
		if part[0] == '!' {
			f.fail[n] = true
			continue
		}
		for f.before[n] != nil {
			f.t.Fatalf("two steps before call %d", n)
		}
		f.before[n] = func() {
			f.line("  before %d: %s", n, op)
			f.run(op)
			f.line("  %d goes on", n)
		}
	}
	f.run(parts[0])
	f.before, f.fail = nil, nil
	return f.log
}

// compareScripts runs the scripts of a recording and compares the calls of each step.
func compareScripts(t *testing.T, recording string) (scripts, steps int) {
	t.Helper()
	for _, script := range strings.Split(strings.TrimPrefix(recording, "\n"), "\n\n") {
		scripts++
		f := newFakeResizeSys(t)
		lines := strings.Split(strings.TrimSpace(script), "\n")
		for i := 1; i < len(lines); {
			line := lines[i]
			var want []string
			for i++; i < len(lines) && strings.HasPrefix(lines[i], "  "); i++ {
				want = append(want, lines[i][2:])
			}
			steps++
			if got := f.step(line); !slices.Equal(got, want) {
				t.Fatalf("%s\n%s\ngot:\n  %s\nupstream:\n  %s", lines[0], line, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
			}
		}
		resizingLeftOver(t, f)
	}
	return scripts, steps
}

func readRecording(t *testing.T, name string) string {
	t.Helper()
	file, err := os.Open("testdata/undecorated_resizing/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(unzipped)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// TestResizingMatchesUpstream: the same calls with the same arguments in the same order as the unmodified
// file, also when a call fails and when the application does something during it.
func TestResizingMatchesUpstream(t *testing.T) {
	scripts, steps := compareScripts(t, readRecording(t, "windows.txt.gz"))
	t.Logf("%d scripts, %d steps", scripts, steps)
	if scripts < 1000 {
		t.Error("the recording is not complete")
	}
}

var (
	resizingRecorder = flag.String("resizing-recorder", "", "path of record-windows, for TestResizingRandomScripts")
	resizingScripts  = flag.String("resizing-scripts", "", "file with scripts for it")
)

func TestResizingRandomScripts(t *testing.T) {
	if *resizingRecorder == "" {
		t.Skip("needs -resizing-recorder and -resizing-scripts")
	}
	input, err := os.Open(*resizingScripts)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	cmd := exec.Command(*resizingRecorder)
	cmd.Stdin = input
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	scripts, steps := compareScripts(t, string(out))
	t.Logf("%d scripts, %d steps", scripts, steps)
}

const resizableStyle = 0x00CF0000

func (f *fakeResizeSys) application() uintptr {
	return f.window([2]int32{100, 100}, [2]int32{320, 240}, resizableStyle, 96, [2]int32{4, 5})
}

// TestResizingInterruptedAnywhere: during every call of each operation, and twice, the application changes
// something. The numbers of dead windows go to new ones at once. No window of the application is changed,
// no region and no box is left over, and afterwards it works.
func TestResizingInterruptedAnywhere(t *testing.T) {
	type action struct {
		name string
		do   func(f *fakeResizeSys, id uintptr)
	}
	stranger := func(f *fakeResizeSys, _ uintptr) { f.application() }
	actions := []action{
		{"attach", func(f *fakeResizeSys, id uintptr) { _ = AttachResizeHandler(f, id, false) }},
		{"attach with shadows", func(f *fakeResizeSys, id uintptr) { _ = AttachResizeHandler(f, id, true) }},
		{"detach", detachTwice},
		{"detach and new window", func(f *fakeResizeSys, id uintptr) { DetachResizeHandler(f, id); stranger(f, id) }},
		{"detach and attach", func(f *fakeResizeSys, id uintptr) { DetachResizeHandler(f, id); _ = AttachResizeHandler(f, id, true) }},
		{"update", func(f *fakeResizeSys, id uintptr) { UpdateDragHwndRgnForUndecorated(f, id, true) }},
		{"size", func(f *fakeResizeSys, id uintptr) { f.resize(id, 200, 100, 1, resizableStyle, 144) }},
		{"maximise", func(f *fakeResizeSys, id uintptr) { f.resize(id, 900, 700, swMaximize, resizableStyle, 96) }},
		{"close", func(f *fakeResizeSys, id uintptr) { f.end(id) }},
		{"close and new window", func(f *fakeResizeSys, id uintptr) { f.end(id); stranger(f, id); stranger(f, id) }},
		{"hit", func(f *fakeResizeSys, id uintptr) { f.deliver(f.dragWindow(id), wmNCHitTest, 0, makeLParam(100, 100)) }},
		{"press", func(f *fakeResizeSys, id uintptr) {
			f.deliver(f.dragWindow(id), wmNCLButtonDown, 1, makeLParam(100, 100))
		}},
	}
	total := 0
	try := func(t *testing.T, attached bool, op action, first int, one *action, second int, two *action) int {
		total++
		f := newFakeResizeSys(t)
		f.reuse = true
		id := f.application()
		parent := f.windows[id]
		if attached {
			if err := AttachResizeHandler(f, id, false); err != nil {
				t.Fatal(err)
			}
		}
		f.calls = 0
		busy := false
		f.during = func(n int) {
			if busy {
				f.calls-- // only the calls of the outer operations count
				return
			}
			busy = true
			switch n {
			case first:
				if f.windows[id] == parent {
					one.do(f, id)
				}
			case second:
				if f.windows[id] == parent {
					two.do(f, id)
				}
			}
			busy = false
		}
		op.do(f, id)
		calls := f.calls
		f.during = nil
		if f.windows[id] == parent {
			for f.dragWindow(id) != 0 {
				DetachResizeHandler(f, id)
			}
			if err := AttachResizeHandler(f, id, false); err != nil {
				t.Error(err)
			}
			f.resize(id, 640, 480, 1, resizableStyle, 96)
			child := f.windows[f.dragWindow(id)]
			if child == nil || child.size != [2]int32{640, 480} || !f.regions[child.region] {
				t.Errorf("does not work afterwards: %+v", child)
			}
			if got := f.deliver(f.dragWindow(id), wmNCHitTest, 0, makeLParam(100, 100)); int32(got) != htTopLeft {
				t.Errorf("corner = %d", int32(got))
			}
		}
		resizingLeftOver(t, f)
		return calls
	}
	for _, attached := range []bool{false, true} {
		for _, op := range actions {
			t.Run(fmt.Sprintf("%s, attached %t", op.name, attached), func(t *testing.T) {
				calls := try(t, attached, op, 0, nil, 0, nil)
				for first := 1; first <= calls; first++ {
					for i := range actions {
						n := try(t, attached, op, first, &actions[i], 0, nil)
						for second := first + 1; second <= n; second++ {
							for j := range actions {
								try(t, attached, op, first, &actions[i], second, &actions[j])
							}
						}
						if t.Failed() {
							t.Fatalf("call %d of %s: %s", first, op.name, actions[i].name)
						}
					}
				}
			})
		}
	}
	t.Logf("%d cases", total)
}

// detachTwice detaches twice.
func detachTwice(f *fakeResizeSys, id uintptr) {
	DetachResizeHandler(f, id)
	DetachResizeHandler(f, id)
}

// TestResizingElsewhere: Windows refuses the subclass and the end of a window on another thread.
func TestResizingElsewhere(t *testing.T) {
	f := newFakeResizeSys(t)
	id := f.application()
	f.elsewhere = true
	if err := AttachResizeHandler(f, id, false); err != nil {
		t.Fatal(err)
	}
	if len(resizingBoxes) != 1 || len(resizingParents) != 0 {
		t.Errorf("boxes %v, parents %v", resizingBoxes, resizingParents) // upstream leaks the one of the parent
	}
	DetachResizeHandler(f, id)
	if f.dragWindow(id) == 0 {
		t.Error("the drag window is gone")
	}
	f.elsewhere = false
	DetachResizeHandler(f, id)
	if len(resizingBoxes) != 0 {
		t.Errorf("boxes %v", resizingBoxes)
	}
}

// TestResizingAnyMessage: no message makes a procedure use data that is not there, or read an address.
func TestResizingAnyMessage(t *testing.T) {
	f := newFakeResizeSys(t)
	id := f.application()
	if err := AttachResizeHandler(f, id, false); err != nil {
		t.Fatal(err)
	}
	child := f.dragWindow(id)
	bare := f.number() // a drag window whose WM_CREATE never came
	f.windows[bare] = &fakeWindow{parent: id, linked: true, dpi: 96}
	for _, window := range []uintptr{child, bare, 12345} {
		for msg := uint32(0); msg < wmUser+200; msg++ {
			if msg == wmNCDestroy {
				continue
			}
			for _, lparam := range []uintptr{0, 1 << 40, ^uintptr(0)} {
				DragResizeWindowProc(f, window, msg, 1, lparam)
			}
		}
	}
	if posts := slices.DeleteFunc(f.log, func(line string) bool { return !strings.HasPrefix(line, "post ") }); len(posts) != 3 {
		t.Errorf("posts %q, want three from the window with data", posts)
	}
	for msg := uint32(0); msg < wmUser+200; msg++ {
		for _, box := range []uintptr{0, 1 << 40} {
			SubclassParent(f, id, msg, 1, ^uintptr(0), box)
		}
	}
	if data, ok := resizingBox(f.windows[child].userData); !ok || data.child != child {
		t.Errorf("data %+v, %t", data, ok)
	}
	// The end comes twice, and messages after it.
	for range 2 {
		DragResizeWindowProc(f, child, wmNCDestroy, 0, 0)
		if got := DragResizeWindowProc(f, child, wmNCHitTest, 0, 0); got != 0 {
			t.Errorf("hit test after the end = %d", got)
		}
	}
	delete(f.windows, bare)
}

// TestHitTest has every combination of edges.
func TestHitTest(t *testing.T) {
	for _, c := range []struct {
		x, y float64
		want hitTestResult
	}{
		{0, 0, hitTestTopLeft}, {50, 0, hitTestTop}, {99, 0, hitTestTopRight},
		{0, 50, hitTestLeft}, {50, 50, hitTestClient}, {99, 50, hitTestRight},
		{0, 99, hitTestBottomLeft}, {50, 99, hitTestBottom}, {99, 99, hitTestBottomRight},
		{9, 19, hitTestTopLeft}, {10, 20, hitTestClient}, {89, 79, hitTestClient}, {90, 80, hitTestBottomRight},
	} {
		if got := hitTest(0, 0, 100, 100, c.x, c.y, 10, 20); got != c.want {
			t.Errorf("hitTest(%v, %v) = %d, want %d", c.x, c.y, got, c.want)
		}
		if got := hitTest[int32](0, 0, 100, 100, int32(c.x), int32(c.y), 10, 20); got != c.want {
			t.Errorf("hitTest(%v, %v) = %d, want %d", c.x, c.y, got, c.want)
		}
	}
	if got := hitTest[int32](0, 0, 5, 5, 2, 2, 4, 4); got != hitTestNoWhere {
		t.Errorf("both sides at once = %d", got)
	}
}

// TestGtkMatchesUpstream compares the decisions of the three GTK handlers.
func TestGtkMatchesUpstream(t *testing.T) {
	cursors := map[gdkCursorType]string{gdkLeftSide: "LeftSide", gdkRightSide: "RightSide", gdkTopSide: "TopSide",
		gdkBottomSide: "BottomSide", gdkTopLeftCorner: "TopLeftCorner", gdkTopRightCorner: "TopRightCorner",
		gdkBottomLeftCorner: "BottomLeftCorner", gdkBottomRightCorner: "BottomRightCorner"}
	edges := map[gdkWindowEdge]string{gdkEdgeNorthWest: "NorthWest", gdkEdgeNorth: "North", gdkEdgeNorthEast: "NorthEast",
		gdkEdgeWest: "West", gdkEdgeEast: "East", gdkEdgeSouthWest: "SouthWest", gdkEdgeSouth: "South", gdkEdgeSouthEast: "SouthEast"}
	lines := strings.Split(strings.TrimSpace(readRecording(t, "gtk.txt.gz")), "\n")
	if len(lines) != 1+8*81 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines[1:] {
		input, want, _ := strings.Cut(line, " | ")
		var w gtkToplevel
		var decorated, resizable, maximized int
		var x, y float64
		if _, err := fmt.Sscan(input, &decorated, &resizable, &maximized, &w.scaleFactor, &w.x, &w.y, &w.width, &w.height, &x, &y); err != nil {
			t.Fatal(err)
		}
		w.decorated, w.resizable, w.maximized = decorated != 0, resizable != 0, maximized != 0
		var got []string
		cursor := "motion: Proceed"
		if c, stop := gtkMotion(w, x, y); stop {
			cursor = fmt.Sprintf("motion: cursor of the web view Some(%s); Stop", cursors[c])
		}
		got = append(got, cursor)
		for button := uint32(1); button <= 3; button++ {
			drag := fmt.Sprintf("button %d: Proceed", button)
			if edge, stop := gtkButtonPress(w, button, x, y); stop {
				drag = fmt.Sprintf("button %d: drag the window %s 1 %d %d 77; Stop", button, edges[edge], int(x), int(y))
			}
			got = append(got, drag)
		}
		for _, begin := range []bool{true, false} {
			touch := map[bool]string{true: "TouchBegin: ", false: "TouchUpdate: "}[begin]
			if edge, drag := gtkTouch(w, begin, x, y); drag {
				touch += fmt.Sprintf("drag of the device the window %s 0 %d %d 77; ", edges[edge], int(x), int(y))
			}
			got = append(got, touch+"Proceed")
		}
		if got := strings.Join(got, " | "); got != want {
			t.Fatalf("%s\ngot:      %s\nupstream: %s", input, got, want)
		}
	}
}
