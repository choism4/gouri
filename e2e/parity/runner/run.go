package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/e2e/parity/oracle"
)

// run records one scenario against one app.
type run struct {
	opts           options
	readerBin      string
	sentinel       string
	storageToken   string
	storage        *storageDirs
	updater        *updaterFixture
	address        string // of the server of networkPlugins, whose port is another one in each run
	relaunchMarker string
	extraFacts     map[string]any
	stepProblems   []string

	app     *app
	in      *hands
	trace   *oracle.Trace
	dir     string
	windows map[string]*nativeWindow // as of the last step
	undo    *undo
	// halted skips the rest after a step that could not be performed: every
	// later step would only repeat the same finding.
	halted bool
	// planning collects the step names instead of performing the steps.
	planning bool
	plan     []oracle.Planned
	expected []string // windows, see expect
	exitCode *int     // see ends
}

// finding is something the app under test did not do. In Gouri it is a
// difference; every other error is a failure of the harness and proves nothing.
type finding struct{ text string }

func (f finding) Error() string { return f.text }

func findingf(format string, args ...any) error { return finding{fmt.Sprintf(format, args...)} }

const quietPolls = 3

// Shortened by the unit tests, which have no app to wait for.
var (
	settlePoll  = 200 * time.Millisecond
	settleLimit = 15 * time.Second
	gapLimit    = 2 * time.Second // for page messages that were overtaken
	exitLimit   = 2 * time.Second // for a process that is ending
)

// plan lists the steps of a scenario on the OS that mac and win select. The
// report requires exactly these, so do must not decide on steps by what it
// sees, and must do nothing outside a step.
func plan(s scenario) []oracle.Planned {
	r := &run{planning: true, undo: &undo{}}
	for _, w := range s.configured() {
		r.expected = append(r.expected, fmt.Sprint(w["label"]))
	}
	r.step(oracle.LaunchStep, nil)
	s.do(r)
	r.step(oracle.EndStep, nil)
	return r.plan
}

// step performs do, waits until the app is quiet and records everything that
// happened since the end of the step before.
func (r *run) step(name string, do func() error) { r.record(name, false, do) }

// expect says which windows Tauri has from the next step on. Like ends it only
// matters to the plan: the recorder takes what it finds.
func (r *run) expect(windows ...string) { r.expected = windows }

// ends says that the next step ends the app, and with which exit code.
func (r *run) ends(code int) { r.expected, r.exitCode = nil, &code }

// silentStep is a step after which a native loop keeps the page from answering.
func (r *run) silentStep(name string, do func() error) { r.record(name, true, do) }

func (r *run) record(name string, silent bool, do func() error) {
	if r.planning {
		r.plan = append(r.plan, oracle.Planned{Name: name, Silent: silent, Windows: r.expected, ExitCode: r.exitCode})
		return
	}
	if r.halted {
		return
	}
	start := time.Now()
	r.in.begin()
	s := oracle.Step{Name: name, Silent: silent, Facts: map[string]any{"action": "ok"}}
	var problems []string
	if do != nil {
		if err := do(); err != nil {
			s.Facts["action"] = err.Error()
			r.halted = true
			if errors.As(err, new(finding)) {
				r.trace.Stopped = err.Error()
			} else {
				problems = append(problems, "the harness could not perform the step: "+err.Error())
			}
		}
	}
	state, quiet := r.settle(settleLimit)
	if !quiet {
		problems = append(problems, fmt.Sprintf("the app did not come to rest within %s", settleLimit))
	}
	last := name == oracle.EndStep
	if problem := r.collect(&s, state, last); problem != "" {
		problems = append(problems, problem)
	}
	var problem string
	if s.Streams, s.Order, problem = r.app.cut(last); problem != "" {
		problems = append(problems, problem)
	}
	if len(r.stepProblems) > 0 {
		problems = append(problems, r.stepProblems...)
		r.stepProblems = nil
	}
	s.Problem = strings.Join(problems, "; ")
	for k, v := range r.extraFacts {
		s.Facts[k] = v
	}
	r.extraFacts = nil
	s.Inputs = r.in.log
	s.Millis = time.Since(start).Milliseconds()
	r.trace.Steps = append(r.trace.Steps, s)
	r.trace.Complete = last && !r.halted
}

// settle polls until neither events nor native state change any more, and says
// whether that happened in time.
func (r *run) settle(limit time.Duration) (*nativeState, bool) {
	deadline := time.Now().Add(limit)
	last, quiet := "", 0
	var state *nativeState
	for quiet < quietPolls {
		if time.Now().After(deadline) {
			return state, false
		}
		time.Sleep(settlePoll)
		m, n := r.app.activity()
		var facts any
		state = nil
		if r.app.alive() {
			if st, err := r.app.state(); err == nil {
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
	return state, true
}

// collect reads the state after a step and returns why it could not.
func (r *run) collect(s *oracle.Step, state *nativeState, last bool) string {
	s.Facts["process.alive"] = r.app.alive()
	if !r.app.alive() {
		s.Facts["process.exitCode"] = float64(r.app.cmd.ProcessState.ExitCode())
		s.Facts["process.crash"] = r.app.crashText()
		r.windows = nil
		return ""
	}
	if last {
		return "" // queries would themselves cause events that nothing records
	}
	if state == nil {
		return "the native state could not be read"
	}
	s.OtherWindows = state.OtherWindows
	s.Facts["native.read"] = "ok"
	oracle.Flatten("native", r.app.tidy(decoded(state.Facts)), s.Facts)
	previous := r.windows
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
			query := "page." + label + "." + op
			const timeout = 4 * time.Second
			var v any
			var err error
			if _, existed := previous[label]; !existed && label != "main" {
				v, err = r.app.askNewWindow(label, op, timeout)
			} else {
				v, err = r.app.ask(label, op, nil, timeout)
			}
			if err != nil {
				s.Facts[oracle.Unanswered(query)] = err.Error()
				continue
			}
			if op == "api" {
				if err := r.app.promise(label, v); err != nil {
					return err.Error()
				}
			}
			oracle.Flatten(query, r.app.tidy(v), s.Facts)
		}
	}
	return r.screenshot(s, state)
}

// decoded gives a Go value the types it would have after a trip through JSON.
func decoded(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		return "unencodable: " + err.Error()
	}
	var out any
	_ = oracle.Decode(data, &out)
	return out
}

// screenshot stores the screen and reduces the front window to a coarse
// brightness grid: enough to catch a missing title bar, a blank page or a wrong
// backdrop, too coarse to depend on text rendering.
func (r *run) screenshot(s *oracle.Step, state *nativeState) string {
	name := r.trace.ScreenshotName(len(r.trace.Steps), s.Name)
	img, err := r.app.capture(filepath.Join(r.dir, name))
	if err != nil {
		return "the screen could not be captured: " + err.Error()
	}
	s.Screenshot = name
	w := state.Windows["main"]
	if w == nil || !w.Visible || w.Minimized {
		return ""
	}
	const cols, rows = 6, 4
	b := img.Bounds()
	scale := pixelScale(img, state)
	for name, at := range w.Views {
		s.Facts["screen.main.view."+name] = viewColor(img, at.center(), scale)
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
	return ""
}

// pixelScale is the number of screenshot pixels in a unit of OS input.
func pixelScale(img image.Image, state *nativeState) float64 {
	if runtime.GOOS == "darwin" { // pixels per point
		if screens, ok := state.Facts["screens"].([]any); ok && len(screens) > 0 {
			frame, _ := screens[0].(map[string]any)["frame"].([]any)
			if len(frame) == 4 && num(frame[2]) > 0 {
				return float64(img.Bounds().Dx()) / num(frame[2])
			}
		}
	}
	return 1
}

func num(v any) float64 { f, _ := v.(float64); return f }

// ---- gestures ----------------------------------------------------------------

// state reads the native state for a gesture. A dying app takes the macOS probe
// with it a moment before its process has ended, so a failure waits for that.
func (r *run) state() (*nativeState, error) {
	st, err := r.app.state()
	if err == nil {
		return st, nil
	}
	select {
	case <-r.app.exited:
		return nil, findingf("the app has exited")
	case <-time.After(exitLimit):
		return nil, err
	}
}

func (r *run) window(label string) (*nativeWindow, error) {
	st, err := r.state()
	if err != nil {
		return nil, err
	}
	r.windows = st.Windows
	w := r.windows[label]
	if w == nil {
		return nil, findingf("window %q does not exist", label)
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
		return point{}, findingf("degenerate viewport")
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
			return findingf("window %q has no such caption button", label)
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
	r.step(name+"-released", func() error { return r.in.Up(osinput.Left, end.X, end.Y) })
}

func (r *run) page(label, op string, args any) func() error {
	return func() error {
		_, err := r.app.ask(label, op, args, 10*time.Second)
		return err
	}
}

// tell sends a call that ends the page or the app, so no answer can come back.
func (r *run) tell(label, op string, args any) func() error {
	return func() error {
		_, err := r.app.send(label, op, args)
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
