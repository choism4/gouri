package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

// The keys of the two-set layout, by what they compose: 한 is g k s, 하나 is
// g k s k, 글 is r m f, 가 is r k and 다 is e k.
//
// The input method is the one of the system. ime_darwin.go and ime_windows.go
// switch to it before the app starts, and noKoreanIME asks Tauri whether typing
// really composes: a machine without it blocks these scenarios.

// inputSourceCommand is the hidden command that changes the macOS input source.
const inputSourceCommand = "input-source"

func imeScenarios() []scenario {
	list := []scenario{
		{name: "ime-compose", title: "Composing 한글, committing with space and enter, backspace in a syllable", do: imeCompose},
		{name: "ime-focus", title: "Losing focus in the middle of a composition", do: imeFocus},
		{name: "ime-shortcut", title: "A shortcut pressed during a composition", do: imeShortcut},
		{name: "ime-candidate", title: "Where the candidate window of the input method opens", do: imeCandidate},
	}
	for i := range list {
		list[i].setup, list[i].blocked = koreanIME, noKoreanIME
	}
	return list
}

// noKoreanIME types on Tauri what composes 한. The first keys after a change of
// the input source can get lost while the input method starts, so it tries again.
func noKoreanIME(r *run) error {
	if err := r.click("main", "#text")(); err != nil {
		return err
	}
	time.Sleep(500 * time.Millisecond)
	if err := hangulOn(r.in); err != nil {
		return constraint{"the Korean input method cannot be used on this machine: " + err.Error()}
	}
	var seen []string
	for try := 0; try < 4; try++ {
		if err := r.in.Type("gks"); err != nil {
			return err
		}
		var text string
		for until := time.Now().Add(3 * time.Second); time.Now().Before(until); time.Sleep(200 * time.Millisecond) {
			v, err := r.app.ask("main", "dom", nil, 5*time.Second)
			if err != nil {
				return err
			}
			m, _ := v.(map[string]any)
			if text, _ = m["text"].(string); text == "한" {
				return nil
			}
		}
		seen = append(seen, fmt.Sprintf("%q", text))
		if err := errors.Join(r.in.Press(osinput.KeyEscape, 0), r.in.Chord('a', osinput.Primary()), r.in.Press(osinput.KeyBackspace, 0)); err != nil {
			return err
		}
		time.Sleep(500 * time.Millisecond)
	}
	return constraint{"the Korean two-set input method does not compose on this machine: g k s gave " + strings.Join(seen, ", ") + ", want 한"}
}

// startTyping puts the caret into the empty field with the input method ready.
func (r *run) startTyping() {
	r.activate()
	r.step("watch", r.page("main", "watchIME", nil))
	r.step("focus-field", r.click("main", "#text"))
	if win {
		// macOS has an input source that always composes; the Windows one has a
		// Latin mode of its own.
		r.step("hangul-on", func() error { return hangulOn(r.in) })
	}
}

var errModeUnavailable = errors.New("the input method does not tell its mode")

// leaveLatin presses the key that changes the mode, only if needed, as a second
// press would switch back. What is wrong with the input method is a finding: the
// app under test gives it the focused window, and noKoreanIME has seen it work
// with Tauri.
func leaveLatin(hangul func() (bool, error), press func() error) error {
	for try := 0; try < 3; try++ {
		on, err := hangul()
		// The IME window may not yet answer after focus or a mode change.
		// Recheck the focused window without pressing the toggle again.
		for retry := 0; retry < 2 && errors.Is(err, errModeUnavailable); retry++ {
			time.Sleep(200 * time.Millisecond)
			on, err = hangul()
		}
		if err != nil {
			return findingf("%v", err)
		}
		if on {
			return nil
		}
		if err := press(); err != nil {
			return err
		}
	}
	return findingf("the input method stays in its Latin mode")
}

func (r *run) types(keys string) func() error {
	return func() error { return r.in.Type(keys) }
}

func imeCompose(r *run) {
	r.startTyping()
	r.step("compose", r.types("gks"))    // 한
	r.step("split", r.types("k"))        // 하나: the last consonant moves on
	r.step("commit-space", r.types(" ")) // 하나 and a space
	r.step("compose-again", r.types("rmf"))
	r.step("commit-enter", r.press1(osinput.KeyReturn, 0))
	r.step("compose-third", r.types("gks"))
	r.step("backspace-1", r.press1(osinput.KeyBackspace, 0)) // 하
	r.step("backspace-2", r.press1(osinput.KeyBackspace, 0)) // ㅎ
	r.step("backspace-3", r.press1(osinput.KeyBackspace, 0)) // nothing left to compose
	r.step("backspace-committed", r.press1(osinput.KeyBackspace, 0))
}

func imeFocus(r *run) {
	r.startTyping()
	r.step("compose", r.types("rk"))
	r.step("click-away", r.click("main", "#btn-noop"))
	r.step("click-back", r.click("main", "#text"))
	r.step("compose-again", r.types("sk"))
	r.step("other-app", func() error {
		_, err := r.otherApp()
		return err
	})
	r.step("back-to-field", r.click("main", "#text"))
	r.step("compose-after", r.types("ek"))
}

func imeShortcut(r *run) {
	r.startTyping()
	r.step("compose", r.types("gks"))
	r.step("select-all", r.chord('a', osinput.Primary()))
	r.step("replace", r.types("rmf"))
	r.step("undo", r.chord('z', osinput.Primary()))
}

func imeCandidate(r *run) {
	var before image.Image // the screen without the candidate window
	// candidates presses a key and records what then covers the window.
	candidates := func(press func() error, fresh bool) func() error {
		return func() error {
			if fresh {
				var err error
				if before, err = r.look(); err != nil {
					return err
				}
			}
			if err := press(); err != nil {
				return err
			}
			return r.findCandidates(before, fresh)
		}
	}
	open := func() error { return candidateKey(r.in) }
	r.startTyping()
	r.step("compose", r.types("gks"))
	r.step("open", candidates(open, true))
	r.step("close", candidates(r.press1(osinput.KeyEscape, 0), false))
	r.step("type-on", r.types("rmf"))
	r.step("open-again", candidates(open, true)) // further right, as the caret is
	choose := candidates(r.types("1"), false)
	r.step("choose", func() error {
		if err := choose(); err != nil || !mac {
			return err
		}
		// After checking the screen, give AppKit another event in the field.
		// Its hidden ViewBridge panel can survive idle polling until then.
		if os.Getenv("PANEL_CONTROL") == "1" && r.trace.Runtime == "gouri" {
			if err := os.WriteFile(filepath.Join(r.app.scratch, "p.sock.panel"), nil, 0600); err != nil {
				return err
			}
		}
		if state, err := r.state(); err == nil {
			fmt.Printf("before move: %s %d %+v\n", r.trace.Runtime, r.trace.Run, state.OtherWindows)
		}
		return r.hover("#text")()
	})
}

func (r *run) look() (image.Image, error) {
	return r.app.capture(filepath.Join(r.app.scratch, "look.png"))
}

// findCandidates records the place of what covers the window since before was
// taken. Its size and place come from the input method, which asks the app where
// the caret is.
func (r *run) findCandidates(before image.Image, opening bool) error {
	state, err := r.state()
	if err != nil {
		return err
	}
	w := state.Windows["main"]
	if w == nil {
		return findingf("window %q does not exist", "main")
	}
	v, err := r.app.ask("main", "rect", map[string]any{"selector": "#text"}, 5*time.Second)
	if err != nil {
		return err
	}
	m, _ := v.(map[string]any)
	from, err := r.at("main", point{num(m["x"]), num(m["y"])})
	if err != nil {
		return err
	}
	to, err := r.at("main", point{num(m["x"]) + num(m["w"]), num(m["y"]) + num(m["h"])})
	if err != nil {
		return err
	}
	scale := pixelScale(before, state)
	px := func(x, y float64) image.Point { return image.Pt(int(x*scale), int(y*scale)) }
	window := image.Rectangle{Min: px(w.Frame.X, w.Frame.Y), Max: px(w.Frame.X+w.Frame.W, w.Frame.Y+w.Frame.H)}
	field := image.Rectangle{Min: px(from.X, from.Y), Max: px(to.X, to.Y)}
	// It opens and closes with an animation: wait until two looks agree.
	var found, last image.Rectangle
	for until := time.Now().Add(5 * time.Second); ; {
		time.Sleep(400 * time.Millisecond)
		now, err := r.look()
		if err != nil {
			return err
		}
		found = covering(before, now, window, field)
		if found == last && found.Empty() != opening || time.Now().After(until) {
			break
		}
		last = found
	}
	r.putFact("ime.candidate.shown", !found.Empty())
	if !found.Empty() {
		r.putFactMap("ime.candidate", map[string]any{
			"left": float64(found.Min.X - field.Min.X), "top": float64(found.Min.Y - field.Max.Y),
			"width": float64(found.Dx()), "height": float64(found.Dy()),
		})
	}
	return nil
}

// covering is the box around what differs between two screens within the window,
// and as far as it reaches out of it. The row of the field is left out: the text
// in it changes as well. The smallest candidate window has a single row, 143 by 32
// pixels on Windows; the narrowest is 52 wide and 270 high, on macOS.
func covering(before, now image.Image, window, field image.Rectangle) image.Rectangle {
	const threshold, narrowest, lowest, smallest = 24, 40, 20, 4000
	screen := before.Bounds().Intersect(now.Bounds())
	field = field.Inset(-4)
	changed := func(area image.Rectangle) (box image.Rectangle) {
		area = area.Intersect(screen)
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				p := image.Pt(x, y)
				if !p.In(field) && colorDistance(rgb8(before, p), rgb8(now, p)) > threshold {
					box = box.Union(image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))})
				}
			}
		}
		return box
	}
	box := changed(window)
	if box.Dx() < narrowest || box.Dy() < lowest {
		return image.Rectangle{}
	}
	for {
		wider := box
		for _, edge := range []image.Rectangle{
			image.Rect(box.Min.X-1, box.Min.Y, box.Min.X, box.Max.Y), image.Rect(box.Max.X, box.Min.Y, box.Max.X+1, box.Max.Y),
			image.Rect(box.Min.X, box.Min.Y-1, box.Max.X, box.Min.Y), image.Rect(box.Min.X, box.Max.Y, box.Max.X, box.Max.Y+1),
		} {
			if !changed(edge).Empty() {
				wider = wider.Union(edge)
			}
		}
		if wider == box {
			break
		}
		box = wider
	}
	if box.Dx()*box.Dy() < smallest {
		return image.Rectangle{}
	}
	return box
}

func rgb8(img image.Image, p image.Point) [3]int {
	r, g, b, _ := img.At(p.X, p.Y).RGBA()
	return [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
}

// colorDistance is the largest difference in one channel.
func colorDistance(a, b [3]int) int {
	d := 0
	for i := range a {
		d = max(d, a[i]-b[i], b[i]-a[i])
	}
	return d
}
