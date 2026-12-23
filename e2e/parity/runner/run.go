package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/e2e/parity/oracle"
)

// run records one scenario against one app.
type run struct {
	app     *app
	in      osinput.Injector
	trace   *oracle.Trace
	dir     string
	windows map[string]*nativeWindow // as of the last step
	// failed stops the scenario after a gesture could not be performed: every
	// later step would only repeat the same finding.
	failed error
}

const quietPolls = 3

// step performs do, waits until the app is quiet and records what happened.
func (r *run) step(name string, do func() error) {
	if r.failed != nil {
		return
	}
	fromMessage, fromNative := r.app.marks()
	if name == "launch" {
		fromMessage, fromNative = 0, 0
	}
	action := "ok"
	if err := do(); err != nil {
		action = err.Error()
		r.failed = err
	}
	state := r.settle()
	s := oracle.Step{Name: name, Facts: map[string]any{"action": action}}
	s.Streams = r.app.streams(fromMessage, fromNative)
	r.collect(&s, state)
	r.trace.Steps = append(r.trace.Steps, s)
}

// settle polls until neither events nor native state change any more.
func (r *run) settle() *nativeState {
	deadline := time.Now().Add(10 * time.Second)
	last, quiet := "", 0
	var state *nativeState
	for quiet < quietPolls && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		m, n := r.app.marks()
		var facts any
		state = nil
		if r.app.alive() {
			if st, err := r.app.nativeState(); err == nil {
				state = st
				facts = st.Facts
			} else {
				facts = err.Error()
			}
		}
		data, _ := json.Marshal(facts)
		now := fmt.Sprintf("%d %d %s", m, n, data)
		// Windows shows the "app starting" or "wait" cursor for a few seconds
		// after a process starts; it belongs to the shell, not to the app.
		starting := state != nil && (state.Facts["cursor"] == "appstarting" || state.Facts["cursor"] == "wait")
		if now == last && !starting {
			quiet++
		} else {
			last, quiet = now, 0
		}
	}
	return state
}

func (r *run) collect(s *oracle.Step, state *nativeState) {
	s.Facts["process.alive"] = r.app.alive()
	if !r.app.alive() {
		s.Facts["process.exitCode"] = float64(r.app.cmd.ProcessState.ExitCode())
		s.Facts["process.crash"] = r.app.crashText()
		r.windows = nil
		return
	}
	if state == nil {
		s.Facts["native.read"] = "failed"
		return
	}
	s.Facts["native.read"] = "ok"
	oracle.Flatten("native", state.Facts, s.Facts)
	r.windows = state.Windows

	labels := make([]string, 0, len(state.Windows))
	for label := range state.Windows {
		if label != "status-item" {
			labels = append(labels, label)
		}
	}
	sort.Strings(labels)
	for _, label := range labels {
		for _, op := range []string{"dom", "api"} {
			v, err := r.app.ask(label, op, nil, 4*time.Second)
			if err != nil {
				v = err.Error()
			}
			oracle.Flatten("page."+label+"."+op, v, s.Facts)
		}
	}
	r.screenshot(s, state)
}

// screenshot stores the screen and reduces the front window to a coarse
// brightness grid: enough to catch a missing title bar, a blank page or a wrong
// backdrop, too coarse to depend on text rendering.
func (r *run) screenshot(s *oracle.Step, state *nativeState) {
	name := fmt.Sprintf("%s.%s.%d.%02d-%s.png", r.trace.Scenario, r.trace.Runtime, r.trace.Run, len(r.trace.Steps), s.Name)
	img, err := captureScreen(filepath.Join(r.dir, name))
	if err != nil {
		s.Facts["screenshot"] = "failed: " + err.Error()
		return
	}
	s.Screenshot = name
	w := state.Windows["main"]
	if w == nil || !w.Visible || w.Minimized {
		return
	}
	const cols, rows = 6, 4
	b := img.Bounds()
	scale := 1.0
	if runtime.GOOS == "darwin" { // pixels per point
		if screens, ok := state.Facts["screens"].([]any); ok && len(screens) > 0 {
			frame, _ := screens[0].(map[string]any)["frame"].([]any)
			if len(frame) == 4 && num(frame[2]) > 0 {
				scale = float64(b.Dx()) / num(frame[2])
			}
		}
	}
	for row := 0; row < rows; row++ {
		for col := 0; col < cols; col++ {
			x0, y0 := w.Frame.X+w.Frame.W*float64(col)/cols, w.Frame.Y+w.Frame.H*float64(row)/rows
			cell := image.Rect(int(x0*scale), int(y0*scale), int((x0+w.Frame.W/cols)*scale), int((y0+w.Frame.H/rows)*scale)).Intersect(b)
			if cell.Empty() {
				continue
			}
			var sum, n uint64
			for y := cell.Min.Y; y < cell.Max.Y; y += 2 {
				for x := cell.Min.X; x < cell.Max.X; x += 2 {
					cr, cg, cb, _ := img.At(x, y).RGBA()
					sum += uint64((299*cr + 587*cg + 114*cb) / 1000 >> 8)
					n++
				}
			}
			s.Facts[fmt.Sprintf("screen.main.r%dc%d.brightness", row, col)] = float64(sum / n)
		}
	}
}

func num(v any) float64 { f, _ := v.(float64); return f }

// ---- gestures ----------------------------------------------------------------

func (r *run) window(label string) (*nativeWindow, error) {
	if st, err := r.app.nativeState(); err == nil {
		r.windows = st.Windows
	}
	w := r.windows[label]
	if w == nil {
		return nil, fmt.Errorf("window %q does not exist", label)
	}
	return w, nil
}

// at returns the screen point of a page position given in CSS pixels.
func (r *run) at(label string, css point) (point, error) {
	w, err := r.window(label)
	if err != nil {
		return point{}, err
	}
	v, err := r.app.ask(label, "rect", map[string]any{"selector": "body"}, 5*time.Second)
	if err != nil {
		return point{}, err
	}
	m, _ := v.(map[string]any)
	inner := num(m["innerW"])
	if inner <= 0 {
		return point{}, errors.New("degenerate viewport")
	}
	f := w.Content.W / inner
	// A web view that extends under the title bar has a shorter viewport; the
	// inset is at the top.
	inset := max(0, w.Content.H-num(m["innerH"])*f)
	return point{w.Content.X + css.X*f, w.Content.Y + inset + css.Y*f}, nil
}

// element returns the screen point of an element's centre.
func (r *run) element(label, selector string) (point, error) {
	v, err := r.app.ask(label, "rect", map[string]any{"selector": selector}, 5*time.Second)
	if err != nil {
		return point{}, err
	}
	m, _ := v.(map[string]any)
	return r.at(label, point{num(m["x"]) + num(m["w"])/2, num(m["y"]) + num(m["h"])/2})
}

func (r *run) clickAt(p point, count int) error {
	if err := r.in.Move(p.X, p.Y); err != nil {
		return err
	}
	time.Sleep(120 * time.Millisecond)
	return r.in.Click(osinput.Left, p.X, p.Y, count)
}

func (r *run) click(label, selector string) func() error {
	return func() error {
		p, err := r.element(label, selector)
		if err != nil {
			return err
		}
		return r.clickAt(p, 1)
	}
}

// button clicks a caption button (traffic light) through its native position.
func (r *run) button(label string, pick func(*nativeWindow) point) func() error {
	return func() error {
		w, err := r.window(label)
		if err != nil {
			return err
		}
		p := pick(w)
		if p == (point{}) {
			return fmt.Errorf("window %q has no such caption button", label)
		}
		return r.clickAt(p, 1)
	}
}

func closeButton(w *nativeWindow) point    { return w.Close }
func minimizeButton(w *nativeWindow) point { return w.Minimize }
func zoomButton(w *nativeWindow) point     { return w.Zoom }

// press moves to p and holds the left button; travel drags on to the target.
func (r *run) press(p point) error {
	if err := r.in.Move(p.X, p.Y); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	if err := r.in.Down(osinput.Left, p.X, p.Y); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	return nil
}

func (r *run) travel(from, to point) error {
	return osinput.Path(r.in, osinput.Left, from.X, from.Y, to.X, to.Y, 20, 25*time.Millisecond)
}

// dragSteps records a drag as two steps: the state while the button is still
// held, when the OS is inside its move or resize loop, and after the release.
func (r *run) dragSteps(name string, from func() (point, error), dx, dy float64) {
	var end point
	r.step(name+"-held", func() error {
		p, err := from()
		if err != nil {
			return err
		}
		end = point{p.X + dx, p.Y + dy}
		if err := r.press(p); err != nil {
			return err
		}
		return r.travel(p, end)
	})
	held := r.failed
	if err := r.in.Up(osinput.Left, end.X, end.Y); err != nil && held == nil {
		r.failed = err
		return
	}
	r.step(name+"-released", func() error { return nil })
}

func (r *run) page(label, op string, args any) func() error {
	return func() error {
		_, err := r.app.ask(label, op, args, 10*time.Second)
		return err
	}
}

// windowCall calls a window method through the runtime's JS API.
func (r *run) windowCall(label, method string, args ...any) func() error {
	return r.page("main", "win", map[string]any{"window": label, "method": method, "args": args})
}

func (r *run) press1(k osinput.Key, m osinput.Mod) func() error {
	return func() error { return r.in.Press(k, m) }
}

func (r *run) chord(ch rune, m osinput.Mod) func() error {
	return func() error { return r.in.Chord(ch, m) }
}
