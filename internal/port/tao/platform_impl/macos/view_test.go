package macos

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type viewFixture struct {
	noAppState
	fakeNSEvent
	w                      *Window
	v                      *ViewState
	pos                    NSPoint
	phase, buttons         uint
	button                 int
	precise, repeat, first bool
	selectBack             []bool
	events                 []any
	script                 string
	trace                  strings.Builder
	after                  func()
}

func setupView(t *testing.T) *viewFixture {
	t.Helper()
	f := newFake(t)
	w := f.window()
	f.drain()
	f.event = 10
	id := f.native(w).content
	f.objects[id].frame.Size = NSSize{100, 60}
	a := &viewFixture{w: w, v: views[id]}
	old := input
	input = a
	appState = a
	t.Cleanup(func() { w.Close(); f.drain(); input = old })
	installFakeMacKeySys(t, &fakeMacKeySys{translate: []uint16{'a'}})
	return a
}
func (a *viewFixture) Key(ID) KeyEventSource                 { return a.fakeNSEvent }
func (a *viewFixture) IsRepeat(ID) bool                      { return a.repeat }
func (a *viewFixture) Window(ID) ID                          { return a.v.nsWindow.load() }
func (a *viewFixture) IsFirstResponder(ID, ID) bool          { return a.first }
func (a *viewFixture) SelectKeyView(_, _ ID, back bool)      { a.selectBack = append(a.selectBack, back) }
func (a *viewFixture) Location(ID, ID) NSPoint               { return a.pos }
func (a *viewFixture) ButtonNumber(ID) int                   { return a.button }
func (a *viewFixture) PressedButtons() uint                  { return a.buttons }
func (a *viewFixture) Scrolling(ID) (float64, float64, bool) { return 1.5, -2, a.precise }
func (a *viewFixture) Phase(ID) uint                         { return a.phase }
func (a *viewFixture) Pressure(ID) (float32, int64)          { return .75, 2 }
func (a *viewFixture) DiscardMarkedText(ID)                  { a.trace.WriteString(" discard") }
func (a *viewFixture) Interpret(self, _ ID) {
	a.trace.WriteString(" interpret")
	for _, c := range strings.Split(a.script, ",") {
		kind, s, _ := strings.Cut(c, "=")
		enterView(self, kind, func(v *ViewState) {
			switch kind {
			case "m":
				v.setMarkedText(s)
			case "i":
				v.insertText(s)
			case "cmd":
				v.doCommandBySelector()
			case "u":
				v.unmarkText()
			case "-", "":
			default:
				panic(kind)
			}
		})
	}
}
func (a *viewFixture) QueueEvent(w EventWrapper) {
	defer w.Close()
	s, ok := w.(StaticEvent)
	if !ok {
		return
	}
	var ev any
	switch e := s.Event.(type) {
	case tao.EventWindow:
		ev = e.Event
	case tao.EventDevice:
		ev = e.Event
	default:
		panic(s.Event)
	}
	a.events = append(a.events, ev)
	switch e := ev.(type) {
	case tao.WindowEventReceivedImeText:
		fmt.Fprintf(&a.trace, " ime=%s", e.Text)
	case tao.WindowEventKeyboardInput:
		k := e.Event
		_, dead := k.LogicalKey.(tao.KeyDead)
		state := "Pressed"
		if k.State == tao.ElementStateReleased {
			state = "Released"
		}
		text := "-"
		if k.Text != nil {
			text = *k.Text
		}
		fmt.Fprintf(&a.trace, " %s/%t/%t/%s", state, k.Repeat, dead, text)
	case tao.WindowEventModifiersChanged:
		fmt.Fprintf(&a.trace, " mods=%d", e.Modifiers)
	}
	if a.after != nil {
		a.after()
	}
}
func (a *viewFixture) send(name string) { viewEvent(a.v.self, name, 1) }

func TestViewScripts(t *testing.T) {
	read := func(path string) []string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}
	in := read("testdata/view/input.tsv")
	path := "testdata/view/answers.tsv"
	if dir := os.Getenv("M5_COMPARE_DIR"); dir != "" {
		path = filepath.Join(dir, "view.tsv")
	}
	out := read(path)
	if len(in) != len(out) || len(in) == 0 {
		t.Fatal("incomplete view recording")
	}
	for start := 0; start < len(in); {
		end := start + 1
		for end < len(in) && !strings.HasPrefix(in[end], "#") {
			end++
		}
		if in[start] != out[start] || end == start+1 {
			t.Fatal("missing scenario", in[start])
		}
		t.Run(in[start], func(t *testing.T) {
			a := setupView(t)
			for i := start + 1; i < end; i++ {
				c := strings.Split(in[i], "\t")
				sc, err := strconv.ParseUint(c[1], 10, 16)
				if err != nil {
					t.Fatal(err)
				}
				a.fakeNSEvent = fakeNSEvent{keyCode: uint16(sc), chars: c[2], charsIg: c[2]}
				a.script = c[3]
				a.repeat = c[0] == "repeat"
				a.trace.Reset()
				switch c[0] {
				case "up":
					a.send("keyUp:")
				case "down", "repeat":
					a.send("keyDown:")
				case "shift", "release":
					if c[0] == "shift" {
						a.flags = NSEventModifierFlagShift
					}
					a.send("flagsChanged:")
				default:
					t.Fatal(c)
				}
				r := a.v.markedRange()
				got := fmt.Sprintf("%s\t%s | %t %d %d %t", in[i], a.trace.String(), a.v.hasMarkedText(), r.Location, r.Length, a.v.inIMEPreedit)
				if got != out[i] {
					t.Errorf("line %d got %q want %q", i+1, got, out[i])
				}
			}
		})
		start = end
	}
}

func TestViewPointer(t *testing.T) {
	a := setupView(t)
	a.flags = NSEventModifierFlagOption
	a.pos = NSPoint{3, 4}
	a.button = 2
	a.send("otherMouseDown:")
	mods := tao.ModifiersStateAlt
	move := tao.WindowEventCursorMoved{DeviceId: viewDevice, Position: dpi.PhysicalPositionF64{X: 6, Y: 112}, Modifiers: mods}
	want := []any{tao.WindowEventModifiersChanged{Modifiers: mods}, move, tao.WindowEventMouseInput{DeviceId: viewDevice, State: tao.ElementStatePressed, Button: tao.MouseButtonMiddle{}, Modifiers: mods}}
	if !reflect.DeepEqual(a.events, want) {
		t.Fatal(a.events)
	}
	a.events = nil
	a.pos.X = math.Copysign(0, -1)
	a.send("mouseMoved:")
	a.pos.X = 101
	a.send("mouseMoved:")
	if len(a.events) != 0 {
		t.Fatal(a.events)
	}
	a.buttons = 1
	for _, sel := range []string{"mouseDragged:", "rightMouseDragged:", "otherMouseDragged:"} {
		a.events = nil
		a.send(sel)
		if len(a.events) != 1 || a.events[0].(tao.WindowEventCursorMoved).Position.X != 202 {
			t.Fatal(sel, a.events)
		}
	}
	a.pos.X = 3
	a.button = 4
	for i, sel := range []string{"mouseDown:", "mouseUp:", "rightMouseDown:", "rightMouseUp:", "otherMouseDown:", "otherMouseUp:"} {
		a.events = nil
		a.send(sel)
		if len(a.events) != 2 {
			t.Fatal(sel, a.events)
		}
		b := a.events[1].(tao.WindowEventMouseInput)
		if a.events[0] != move || b.Button != []tao.MouseButton{tao.MouseButtonLeft{}, tao.MouseButtonRight{}, tao.MouseButtonOther{Button: 4}}[i/2] || (b.State == tao.ElementStatePressed) != (i%2 == 0) {
			t.Fatal(sel, a.events)
		}
	}
	a.events = nil
	a.send("mouseEntered:")
	a.send("mouseExited:")
	a.send("pressureChangeWithEvent:")
	if !reflect.DeepEqual(a.events, []any{tao.WindowEventCursorEntered{DeviceId: viewDevice}, tao.WindowEventCursorLeft{DeviceId: viewDevice}, move, tao.WindowEventTouchpadPressure{DeviceId: viewDevice, Pressure: .75, Stage: 2}}) {
		t.Fatal(a.events)
	}
	for phase, want := range map[uint]tao.TouchPhase{1: tao.TouchPhaseStarted, 32: tao.TouchPhaseStarted, 8: tao.TouchPhaseEnded, 16: tao.TouchPhaseMoved, 0: tao.TouchPhaseMoved, 4: tao.TouchPhaseMoved} {
		a.phase = phase
		a.precise = phase != 0
		a.events = nil
		a.send("scrollWheel:")
		var delta tao.MouseScrollDelta = tao.MouseScrollDeltaLineDelta{X: -1.5, Y: -2}
		if a.precise {
			delta = tao.MouseScrollDeltaPixelDelta{Position: dpi.PhysicalPositionF64{X: -3, Y: -4}}
		}
		if !reflect.DeepEqual(a.events, []any{move, tao.DeviceEventMouseWheel{Delta: delta}, tao.WindowEventMouseWheel{DeviceId: viewDevice, Delta: delta, Phase: want, Modifiers: mods}}) {
			t.Fatal(phase, a.events)
		}
	}
}

func TestViewResponder(t *testing.T) {
	a := setupView(t)
	a.send("insertTab:")
	a.first = true
	a.send("insertTab:")
	a.send("insertBackTab:")
	if !reflect.DeepEqual(a.selectBack, []bool{false, true}) || viewTouchBar() != 0 || viewAttributedSubstring() != 0 || !viewAcceptsFirstMouse() || !viewWantsKeyDownForEvent() {
		t.Fatal(a.selectBack)
	}
	a.send("cancelOperation:")
	if a.events[0].(tao.WindowEventKeyboardInput).Event.PhysicalKey.Kind() != tao.KeyCodeKindPeriod {
		t.Fatal(a.events)
	}
	a.v.insertText("a\x00\uf700\uf747\uf748\uf802\uf850\uf85b\uf85c\uf85d\uf85e\uf85f\uf86b\uf86c\uf870\uf8ff한")
	if got := a.events[1].(tao.WindowEventReceivedImeText).Text; got != "a\x00\uf748\uf85b\uf85e\uf86c한" {
		t.Fatalf("%q", got)
	}
	a.keyCode = 0
	a.flags = NSEventModifierFlagShift | NSEventModifierFlagCommand
	a.events = nil
	a.send("flagsChanged:")
	if len(a.events) != 5 {
		t.Fatal(a.events)
	}
	for i, k := range []tao.KeyCodeKind{tao.KeyCodeKindShiftLeft, tao.KeyCodeKindShiftRight, tao.KeyCodeKindSuperLeft, tao.KeyCodeKindSuperRight} {
		e := a.events[i].(tao.WindowEventKeyboardInput).Event
		if e.PhysicalKey.Kind() != k || e.Location != tao.KeyLocationLeft {
			t.Fatal(e)
		}
	}
}

func TestViewCloseBetweenEvents(t *testing.T) {
	for sel, count := range map[string]int{"keyDown:": 4, "keyUp:": 2, "flagsChanged:": 3, "mouseDown:": 3, "scrollWheel:": 4, "pressureChangeWithEvent:": 3, "cancelOperation:": 2} {
		for n := 1; n <= count; n++ {
			t.Run(fmt.Sprint(sel, n), func(t *testing.T) {
				a := setupView(t)
				a.script = "i=한,i=글"
				a.flags = NSEventModifierFlagShift
				a.after = func() {
					if len(a.events) == n {
						a.after = nil
						a.w.Close()
					}
				}
				a.send(sel)
				if len(a.events) < n {
					t.Fatalf("only %d events, expected close on %d", len(a.events), n)
				}
				if a.v.live() {
					t.Fatal("still open")
				}
				a.send(sel)
				if _, ok := a.events[len(a.events)-1].(tao.WindowEventDestroyed); !ok {
					t.Fatal(a.events)
				}
			})
		}
	}
}

func TestViewNestedInput(t *testing.T) {
	a := setupView(t)
	a.script = "i=한"
	a.after = func() {
		a.after = nil
		// A commit handler can start another key before interpretKeyEvents returns.
		a.script = "m=글"
		a.send("keyDown:")
	}
	a.send("keyDown:")
	if a.trace.String() != " interpret ime=한 interpret Pressed/false/true/- Pressed/false/true/-" || !a.v.hasMarkedText() {
		t.Fatal(a.trace.String())
	}
}

func TestViewCallbackPanic(t *testing.T) {
	a := setupView(t)
	f := sys.(*fake)
	a.after = func() { panic("test event handler") }
	a.send("mouseDown:")
	if len(f.errs) != 1 || !strings.Contains(f.errs[0], "test event handler") || len(f.pools) != 0 {
		t.Fatal(f.errs)
	}
	f.errs = nil
	a.after = nil
	a.send("mouseExited:")
	if len(a.events) != 2 {
		t.Fatal(a.events)
	}
}
