package main

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/parity/oracle"
)

func TestTheCandidateWindowIsFound(t *testing.T) {
	fill := func(img *image.Gray, r image.Rectangle, y uint8) {
		draw.Draw(img, r, image.NewUniform(color.Gray{Y: y}), image.Point{}, draw.Src)
	}
	window, field := image.Rect(100, 50, 700, 500), image.Rect(110, 200, 380, 230)
	screen := func(changes ...image.Rectangle) *image.Gray {
		img := image.NewGray(image.Rect(0, 0, 800, 600))
		fill(img, img.Bounds(), 200)
		for _, r := range changes {
			fill(img, r, 90)
		}
		return img
	}
	text, clock := image.Rect(112, 202, 140, 228), image.Rect(720, 560, 790, 600)
	for name, c := range map[string]struct {
		now  image.Image
		want image.Rectangle
	}{
		"nothing":                {screen(), image.Rectangle{}},
		"text and a clock":       {screen(text, clock), image.Rectangle{}},
		"a button":               {screen(image.Rect(300, 300, 340, 320)), image.Rectangle{}},
		"a wide button":          {screen(image.Rect(300, 300, 420, 332)), image.Rectangle{}},
		"a narrow bar":           {screen(image.Rect(300, 260, 339, 480)), image.Rectangle{}},
		"a low bar":              {screen(image.Rect(300, 300, 600, 319)), image.Rectangle{}},
		"a window":               {screen(text, image.Rect(120, 240, 280, 420)), image.Rect(120, 240, 280, 420)},
		"a window of one row":    {screen(text, image.Rect(120, 240, 263, 272)), image.Rect(120, 240, 263, 272)},
		"a narrow window":        {screen(text, image.Rect(120, 235, 172, 490)), image.Rect(120, 235, 172, 490)},
		"reaching out of it":     {screen(image.Rect(600, 240, 780, 420)), image.Rect(600, 240, 780, 420)},
		"starting left of it":    {screen(text, clock, image.Rect(72, 226, 215, 258)), image.Rect(72, 226, 215, 258)},
		"beside the app window":  {screen(image.Rect(10, 240, 90, 420)), image.Rectangle{}},
		"a barely visible shade": {func() image.Image { i := screen(); fill(i, image.Rect(200, 300, 400, 400), 190); return i }(), image.Rectangle{}},
	} {
		if got := covering(screen(), c.now, window, field); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestAViewIsKnownByItsColour(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for want, c := range map[string]color.NRGBA{
		"above": {0x20, 0x60, 0xe0, 255}, "through": {0xd0, 0x8a, 0x35, 255}, // through another colour profile
		"below": {0x20, 0xa0, 0x40, 255}, "beside": {0xa0, 0x30, 0xc0, 255}, "other #fff": {0xfa, 0xfa, 0xfa, 255}, "other #fdd": {0xff, 0xdd, 0xdd, 255},
	} {
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		if got := viewColor(img, point{10, 10}, 2); got != want {
			t.Errorf("%v is %q, want %q", c, got, want)
		}
	}
	if got := viewColor(img, point{30, 10}, 2); got != "outside the screen" {
		t.Errorf("a point beside the screen is %q", got)
	}
}

// TestAFailedStartPutsTheSetupBack covers both ways to fail before a run exists.
func TestAFailedStartPutsTheSetupBack(t *testing.T) {
	for _, failing := range []bool{true, false} {
		var restored int
		s := scenario{name: "x", setup: func(_ *hands, u *undo) error {
			u.push("the input method", func() error { restored++; return nil })
			if failing {
				return constraint{"no input method"}
			}
			return nil
		}, blocked: func(*run) error { t.Error("asked without an app"); return nil }}
		in := &hands{Injector: &fakeHands{}}
		err := checkBlocked(options{tauri: "/nonexistent/app", scratch: t.TempDir()}, in, s)
		if errors.As(err, new(constraint)) != failing || err == nil {
			t.Errorf("setup fails %t: %v", failing, err)
		}
		if restored != 1 {
			t.Errorf("setup fails %t: put back %d times", failing, restored)
		}
	}
}

// TestKoreanIsNeverTakenForGranted: a machine without the input method must
// block every scenario that needs it.
func TestKoreanIsNeverTakenForGranted(t *testing.T) {
	n := 0
	onEveryOS(func(string) {
		for _, s := range imeScenarios() {
			n++
			if s.setup == nil || s.blocked == nil {
				t.Errorf("%s does not ask whether the machine can type Korean", s.name)
			}
		}
	})
	if n != 8 {
		t.Errorf("%d scenarios, want 4 on each system", n)
	}
}

// TestAnAppWithoutTheInputMethodIsAFinding: Tauri has shown that the machine can
// do it, so what the input method says about the app under test is its doing. A
// key that the OS refuses is not.
func TestAnAppWithoutTheInputMethodIsAFinding(t *testing.T) {
	latin := func() (bool, error) { return false, nil }
	pressed := 0
	press := func() error { pressed++; return nil }
	for name, c := range map[string]struct {
		hangul  func() (bool, error)
		press   func() error
		finding bool
	}{
		"no focus":        {func() (bool, error) { return false, errors.New("no window has the keyboard focus") }, press, true},
		"stays Latin":     {latin, press, true},
		"key not pressed": {latin, func() error { return errors.New("the OS refused the input") }, false},
	} {
		if err := leaveLatin(c.hangul, c.press); err == nil || errors.As(err, new(finding)) != c.finding {
			t.Errorf("%s: %v is a finding: %t, want %t", name, err, !c.finding, c.finding)
		}
	}
	pressed = 0
	if err := leaveLatin(func() (bool, error) { return pressed == 1, nil }, press); err != nil || pressed != 1 {
		t.Errorf("one press is enough: %v after %d", err, pressed)
	}
}

// TestACrashAtTheCandidateWindowIsAFinding: the probe goes with the app, a
// moment before the runner knows that the process has ended.
func TestACrashAtTheCandidateWindowIsAFinding(t *testing.T) {
	r := fakeRun(&fakeHands{})
	r.app.state = func() (*nativeState, error) {
		time.AfterFunc(20*time.Millisecond, func() { close(r.app.exited) })
		return nil, errors.New("EOF")
	}
	if err := r.findCandidates(nil, true); !errors.As(err, new(finding)) {
		t.Errorf("%v is no finding", err)
	}
	r = fakeRun(&fakeHands{})
	r.app.state = func() (*nativeState, error) { return nil, errors.New("no access") }
	if err := r.findCandidates(nil, true); err == nil || errors.As(err, new(finding)) {
		t.Errorf("the app lives, but %v is a finding", err)
	}
}

// TestWhatComposedNothingIsNotSame removes from both sides what shows that the
// step did what the scenario is about.
func TestWhatComposedNothingIsNotSame(t *testing.T) {
	without := func(event string) func(*oracle.Step) {
		return func(s *oracle.Step) {
			s.Streams["dom:main"] = slices.DeleteFunc(s.Streams["dom:main"], func(e oracle.Event) bool { return e.Name == event })
		}
	}
	type change struct {
		name, goos, scenario, step string
		do                         func(*oracle.Step)
	}
	var changes []change
	for _, scenario := range []string{"ime-compose", "ime-focus", "ime-shortcut", "ime-candidate"} {
		changes = append(changes,
			change{"no beforeinput", "darwin", scenario, "compose", without("beforeinput")},
			change{"no beforeinput", "windows", scenario, "compose", without("beforeinput")},
			change{"no composition", "windows", scenario, "compose", without("compositionstart")})
	}
	for _, goos := range []string{"darwin", "windows"} {
		changes = append(changes,
			change{"nothing selected", goos, "ime-shortcut", "select-all", func(s *oracle.Step) {
				s.Facts["page.main.dom.caret.start"], s.Facts["page.main.dom.caret.end"] = 1, 1
			}},
			change{"nothing undone", goos, "ime-shortcut", "undo", without("input")})
	}
	for _, step := range []string{"click-away", "other-app"} {
		changes = append(changes, change{"committed before the focus went", "windows", "ime-focus", step, without("compositionend")})
	}
	for _, c := range changes {
		t.Run(strings.Join([]string{c.goos, c.scenario, c.step, c.name}, "/"), func(t *testing.T) {
			rec := recorded(t, c.goos, c.scenario, 1)
			for _, x := range rec.traces {
				c.do(&x.Steps[slices.IndexFunc(x.Steps, func(s oracle.Step) bool { return s.Name == c.step })])
			}
			if code, why := rec.report("-only", "^"+c.scenario+"$", "-runs", "1"); code != exitInconclusive {
				t.Errorf("exit code %d: %.300s", code, why)
			}
		})
	}
}

// TestARepeatedGestureHasTheSameAllowances: what varies between runs of Tauri at
// a gesture also varies where another scenario repeats it.
func TestARepeatedGestureHasTheSameAllowances(t *testing.T) {
	up := func(code string) oracle.Event {
		return oracle.Event{Name: "keyup", Data: map[string]any{"code": code}}
	}
	letterFirst, cmdFirst := []oracle.Event{up("KeyA"), up("MetaLeft")}, []oracle.Event{up("MetaLeft"), up("KeyA")}
	created, blur := oracle.Event{Name: "tauri://window-created"}, oracle.Event{Name: "tauri://blur"}
	helper := []oracle.Event{{Name: "NSWindowWillClose@TUINSWindow", Data: map[string]any{}}}
	for _, c := range []struct {
		stream       string
		tauri, gouri []oracle.Event
		places       string // the first is where it was measured
	}{
		{"dom:main", letterFirst, cmdFirst, "accel-edit/select-all ime-shortcut/select-all ime-shortcut/undo"},
		{"runtime:main", []oracle.Event{created, blur}, []oracle.Event{blur, created}, "second-window/open native-view-close/open"},
		{"native", helper, nil, "accel-edit/focus-field ime-compose/focus-field ime-focus/focus-field ime-shortcut/focus-field ime-candidate/focus-field native-view/focus-field"},
		{"native", nil, helper, "accel-edit/type ime-compose/compose ime-focus/compose ime-shortcut/compose ime-candidate/compose native-view/click-own-again"},
	} {
		for _, place := range strings.Fields(c.places) {
			scenario, step, _ := strings.Cut(place, "/")
			rec := recorded(t, "darwin", scenario, 1)
			for _, x := range rec.traces {
				s := &x.Steps[slices.IndexFunc(x.Steps, func(s oracle.Step) bool { return s.Name == step })]
				add := c.tauri
				if x.Runtime == "gouri" {
					add = c.gouri
				}
				s.Streams[c.stream] = append(s.Streams[c.stream], add...)
			}
			if code, why := rec.report("-only", "^"+scenario+"$", "-runs", "1"); code != 0 {
				t.Errorf("%s: exit code %d: %.300s", place, code, why)
			}
		}
	}
}

func TestHangulModeReadRetriesWithoutToggling(t *testing.T) {
	for _, tc := range []struct {
		name    string
		modes   string
		presses int
		fail    bool
	}{
		{"already composing", "??H", 0, false},
		{"unavailable after switch", "L?H", 1, false},
		{"never ready", "???", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads, presses := 0, 0
			err := leaveLatin(func() (bool, error) {
				mode := tc.modes[reads]
				reads++
				if mode == '?' {
					return false, errModeUnavailable
				}
				return mode == 'H', nil
			}, func() error { presses++; return nil })
			if (err != nil) != tc.fail || reads != len(tc.modes) || presses != tc.presses {
				t.Fatalf("reads %d, presses %d, error %v", reads, presses, err)
			}
		})
	}
}

func TestCandidatePanelAfterChoice(t *testing.T) {
	for name, panel := range map[string]string{"same": "", "hidden": "NSPanel", "visible": "NSPanel (visible)"} {
		t.Run(name, func(t *testing.T) {
			rec := recorded(t, "darwin", "ime-candidate", 3)
			for i, tr := range rec.traces {
				s := &tr.Steps[slices.IndexFunc(tr.Steps, func(s oracle.Step) bool { return s.Name == "choose" })]
				s.OtherWindows = []map[string]any{{"systemClass": "TUINSWindow", "owner": map[string]any{"pid": 100 + i}}}
				s.Facts["native.otherWindows"] = "TUINSWindow"
				if tr.Runtime == "gouri" && panel != "" {
					s.Facts["native.otherWindows"] = panel + ", TUINSWindow"
					s.OtherWindows = append(s.OtherWindows, map[string]any{"systemClass": "NSPanel", "visible": panel != "NSPanel"})
				}
			}
			want := 0
			if panel != "" {
				want = exitFindings
			}
			if code, why := rec.report("-only", "^ime-candidate$"); code != want {
				t.Fatalf("exit %d, want %d: %s", code, want, why)
			}
		})
	}
}
