//go:build gate4

package gate4

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/internal/guitest"
)

var (
	appBin     string
	dragSrcBin string
	injectOnce sync.Once
	injector   osinput.Injector
	injectErr  error
)

func TestMain(m *testing.M) {
	os.Exit(runMain(m))
}

func runMain(m *testing.M) int {
	if !guitest.Enabled() {
		// Every scenario skips through guitest.Require; build nothing.
		fmt.Println("gate4: " + guitest.SkipReason("Gate 4"))
		return m.Run()
	}
	buildDir, err := os.MkdirTemp("", "gate4-build-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gate4: mkdtemp:", err)
		return 1
	}
	defer os.RemoveAll(buildDir)

	appBin = os.Getenv("GATE4_APP_BIN")
	if appBin == "" {
		appBin = filepath.Join(buildDir, "gate4-app")
		if runtime.GOOS == "windows" {
			appBin += ".exe"
		}
		build := exec.Command("go", "build", "-o", appBin, "./app")
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		build.Stdout, build.Stderr = os.Stdout, os.Stderr
		if err := build.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "gate4: building the harness app failed:", err)
			return 1
		}
	}

	dragSrcBin = filepath.Join(buildDir, "gate4-dragsource")
	if runtime.GOOS == "windows" {
		dragSrcBin += ".exe"
	}
	build := exec.Command("go", "build", "-o", dragSrcBin, "./dragsource")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "gate4: building the drag source helper failed:", err)
		return 1
	}

	code := m.Run()
	if injector != nil {
		_ = injector.Close()
	}
	return code
}

// requireInput skips only when the OS forbids synthetic input outright and the
// caller opted in with GATE4_ALLOW_SKIP=1; otherwise missing input is a failure.
func requireInput(t *testing.T) osinput.Injector {
	t.Helper()
	guitest.Require(t)
	injectOnce.Do(func() {
		injector, injectErr = osinput.New()
		t.Logf("osinput: %s", osinput.Diagnose())
	})
	if injectErr == nil {
		return injector
	}
	if errors.Is(injectErr, osinput.ErrNotPermitted) && os.Getenv("GATE4_ALLOW_SKIP") == "1" {
		t.Skipf("SKIP (runner forbids synthetic OS input): %v", injectErr)
	}
	t.Fatalf("OS input injector unavailable: %v", injectErr)
	return nil
}

// Msg is one stdout line from the harness app.
type Msg struct {
	TS    string          `json:"ts"`
	Kind  string          `json:"kind"`
	Label string          `json:"label"`
	Event string          `json:"event"`
	ID    int64           `json:"id"`
	OK    bool            `json:"ok"`
	Error string          `json:"error"`
	Data  json.RawMessage `json:"data"`
}

func (m Msg) String() string {
	if m.TS != "" {
		return fmt.Sprintf("[%s] %s %s %s %s", m.TS, m.Kind, m.Label, m.Event, string(m.Data))
	}
	return fmt.Sprintf("%s %s %s %s", m.Kind, m.Label, m.Event, string(m.Data))
}

// Decode unmarshals the message data into v.
func (m Msg) Decode(v any) error { return json.Unmarshal(m.Data, v) }

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// App is a running harness app process.
type App struct {
	t       *testing.T
	In      osinput.Injector
	WorkDir string

	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr *lockedBuffer

	mu     sync.Mutex
	msgs   []Msg
	notify chan struct{}
	nextID int64
	calib  map[string]calibration

	exited  chan struct{}
	exitErr error
}

// Launch starts the harness app, waits for the main page, and brings the main
// window to the foreground. The scenario needs genuine OS input.
func Launch(t *testing.T) *App {
	t.Helper()
	return launch(t, requireInput(t))
}

// LaunchWithArgs is Launch with extra harness app flags (see app/main.go).
func LaunchWithArgs(t *testing.T, args ...string) *App {
	t.Helper()
	return launch(t, requireInput(t), args...)
}

// LaunchWithoutInput starts the harness app for scenarios that only inspect it.
func LaunchWithoutInput(t *testing.T) *App {
	t.Helper()
	return launch(t, nil)
}

func launch(t *testing.T, in osinput.Injector, args ...string) *App {
	t.Helper()
	guitest.Require(t)
	work := t.TempDir()
	a := &App{t: t, In: in, WorkDir: work, stderr: &lockedBuffer{}, notify: make(chan struct{}), exited: make(chan struct{})}
	a.cmd = exec.Command(appBin, append([]string{"-workdir", work}, args...)...)
	a.cmd.Stderr = a.stderr
	stdout, err := a.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if a.stdin, err = a.cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := a.cmd.Start(); err != nil {
		t.Fatalf("start harness app: %v", err)
	}
	go a.readLoop(stdout)
	go func() {
		a.exitErr = a.cmd.Wait()
		close(a.exited)
		a.wake()
	}()
	t.Cleanup(a.shutdown)

	a.WaitObs("main", "ready", nil, 30*time.Second)
	a.Foreground("main")
	return a
}

func (a *App) readLoop(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		var m Msg
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			m = Msg{Kind: "raw", Data: json.RawMessage(fmt.Sprintf("%q", sc.Text()))}
		}
		a.mu.Lock()
		a.msgs = append(a.msgs, m)
		a.mu.Unlock()
		a.wake()
	}
}

func (a *App) wake() {
	a.mu.Lock()
	close(a.notify)
	a.notify = make(chan struct{})
	a.mu.Unlock()
}

func (a *App) shutdown() {
	select {
	case <-a.exited:
	default:
		_, _ = a.stdin.Write([]byte(`{"id":0,"op":"quit"}` + "\n"))
		_ = a.stdin.Close()
		select {
		case <-a.exited:
		case <-time.After(8 * time.Second):
			_ = a.cmd.Process.Kill()
			<-a.exited
		}
	}
	if a.t.Failed() || os.Getenv("GATE4_DUMP_PASS") == "1" {
		if a.t.Failed() {
			if head := crashHead(a.stderr.String()); head != "" {
				a.t.Logf("---- harness app crash ----\n%s", head)
			}
			a.t.Logf("---- harness app stderr (tail) ----\n%s", tail(a.stderr.String(), 6000))
		}
		a.mu.Lock()
		var b strings.Builder
		start := 0
		if len(a.msgs) > 120 {
			start = len(a.msgs) - 120
		}
		for _, m := range a.msgs[start:] {
			b.WriteString(m.String())
			b.WriteByte('\n')
		}
		a.mu.Unlock()
		a.t.Logf("---- harness app messages (last 120) ----\n%s", b.String())
	}
}

// crashHead returns the start of a Go runtime crash report in stderr (the
// signal line and the first frames), which the tail alone would cut off.
func crashHead(s string) string {
	for _, marker := range []string{"SIGSEGV", "SIGBUS", "SIGILL", "SIGABRT", "fatal error:", "panic:", "unexpected signal"} {
		if i := strings.Index(s, marker); i >= 0 {
			start := strings.LastIndex(s[:i], "\n") + 1
			end := start + 4000
			if end > len(s) {
				end = len(s)
			}
			return s[start:end]
		}
	}
	return ""
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "..." + s[len(s)-n:]
}

// Dead reports a description of the exit if the process has terminated.
func (a *App) Dead() (string, bool) {
	select {
	case <-a.exited:
		state := "exited"
		if a.cmd.ProcessState != nil {
			state = a.cmd.ProcessState.String()
		}
		return fmt.Sprintf("harness app process terminated (%s, err=%v)", state, a.exitErr), true
	default:
		return "", false
	}
}

// AssertAlive fails the test if the app process has died.
func (a *App) AssertAlive() {
	a.t.Helper()
	if msg, dead := a.Dead(); dead {
		a.t.Fatalf("%s\ncrash report:\n%s", msg, crashHead(a.stderr.String()))
	}
}

// StayAlive asserts the process survives for d (catches deferred crashes).
func (a *App) StayAlive(d time.Duration) {
	a.t.Helper()
	select {
	case <-a.exited:
		a.AssertAlive()
	case <-time.After(d):
	}
	a.AssertAlive()
}

// Mark returns a cursor; Wait* calls only consider messages after it.
func (a *App) Mark() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.msgs)
}

// waitMsg waits for a message matching pred after cursor since.
func (a *App) waitMsg(since int, pred func(Msg) bool, timeout time.Duration) (Msg, bool) {
	deadline := time.After(timeout)
	idx := since
	for {
		a.mu.Lock()
		for ; idx < len(a.msgs); idx++ {
			if pred(a.msgs[idx]) {
				m := a.msgs[idx]
				a.mu.Unlock()
				return m, true
			}
		}
		ch := a.notify
		a.mu.Unlock()
		if _, dead := a.Dead(); dead {
			// Drain anything printed before exit, then report.
			a.mu.Lock()
			for ; idx < len(a.msgs); idx++ {
				if pred(a.msgs[idx]) {
					m := a.msgs[idx]
					a.mu.Unlock()
					return m, true
				}
			}
			a.mu.Unlock()
			return Msg{}, false
		}
		select {
		case <-ch:
		case <-deadline:
			return Msg{}, false
		}
	}
}

// WaitObsSince waits for a page observation event from window label after cursor since.
func (a *App) WaitObsSince(since int, label, event string, pred func(Msg) bool, timeout time.Duration) Msg {
	a.t.Helper()
	m, ok := a.waitMsg(since, func(m Msg) bool {
		return m.Kind == "obs" && m.Event == event && (label == "" || m.Label == label) && (pred == nil || pred(m))
	}, timeout)
	if !ok {
		a.AssertAlive()
		a.t.Fatalf("timed out after %s waiting for page event %q in window %q", timeout, event, label)
	}
	return m
}

// WaitObs waits for a page observation from the start of the run.
func (a *App) WaitObs(label, event string, pred func(Msg) bool, timeout time.Duration) Msg {
	a.t.Helper()
	return a.WaitObsSince(0, label, event, pred, timeout)
}

// WaitNative waits for a runtime hook observation after cursor since.
func (a *App) WaitNative(since int, event string, pred func(Msg) bool, timeout time.Duration) Msg {
	a.t.Helper()
	m, ok := a.waitMsg(since, func(m Msg) bool {
		return m.Kind == "native" && m.Event == event && (pred == nil || pred(m))
	}, timeout)
	if !ok {
		a.AssertAlive()
		a.t.Fatalf("timed out after %s waiting for runtime event %q", timeout, event)
	}
	return m
}

// ObsSeen reports whether a matching page observation arrived after since within timeout.
func (a *App) ObsSeen(since int, label, event string, timeout time.Duration) (Msg, bool) {
	return a.waitMsg(since, func(m Msg) bool {
		return m.Kind == "obs" && m.Event == event && (label == "" || m.Label == label)
	}, timeout)
}

// Call sends a control command and returns its reply data.
func (a *App) Call(label, op string, args any) (json.RawMessage, error) {
	a.mu.Lock()
	a.nextID++
	id := a.nextID
	a.mu.Unlock()
	since := a.Mark()
	rawArgs, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	line, _ := json.Marshal(map[string]any{"id": id, "op": op, "label": label, "args": json.RawMessage(rawArgs)})
	if _, err := a.stdin.Write(append(line, '\n')); err != nil {
		return nil, fmt.Errorf("write command: %w", err)
	}
	m, ok := a.waitMsg(since, func(m Msg) bool { return m.Kind == "reply" && m.ID == id }, 15*time.Second)
	if !ok {
		if msg, dead := a.Dead(); dead {
			return nil, errors.New(msg)
		}
		return nil, fmt.Errorf("no reply to %q within 15s", op)
	}
	if !m.OK {
		return nil, fmt.Errorf("%s: %s", op, m.Error)
	}
	return m.Data, nil
}

// MustCall is Call that fails the test on error.
func (a *App) MustCall(label, op string, args any) json.RawMessage {
	a.t.Helper()
	data, err := a.Call(label, op, args)
	if err != nil {
		a.AssertAlive()
		a.t.Fatalf("command %s(%s): %v", op, label, err)
	}
	return data
}

// Page runs a page-side command handler op in window label.
func (a *App) Page(label, op string, args any, out any) {
	a.t.Helper()
	data := a.MustCall(label, "page", map[string]any{"op": op, "args": args})
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			a.t.Fatalf("decode page %s reply %s: %v", op, string(data), err)
		}
	}
}

// PageState is the page's state snapshot.
type PageState struct {
	ListA       []string `json:"listA"`
	ListB       []string `json:"listB"`
	Text        string   `json:"text"`
	Paste       string   `json:"paste"`
	ScrollTop   float64  `json:"scrollTop"`
	InnerWidth  float64  `json:"innerWidth"`
	InnerHeight float64  `json:"innerHeight"`
	HasFocus    bool     `json:"hasFocus"`
	Visibility  string   `json:"visibility"`
	Href        string   `json:"href"`
	Active      string   `json:"active"`
}

// State returns the main page state.
func (a *App) State() PageState {
	a.t.Helper()
	var s PageState
	a.Page("main", "state", nil, &s)
	return s
}

// Geometry is the runtime's native window metrics (Tauri units: physical px).
type Geometry struct {
	InnerX, InnerY, InnerW, InnerH int
	OuterX, OuterY, OuterW, OuterH int
	Scale                          float64
	Minimized, Fullscreen, Focused bool
	Maximized                      bool
}

// Geometry returns window label's native metrics.
func (a *App) Geometry(label string) Geometry {
	a.t.Helper()
	var g Geometry
	if err := json.Unmarshal(a.MustCall(label, "geometry", nil), &g); err != nil {
		a.t.Fatal(err)
	}
	return g
}

// Point is an on-screen box in OS input coordinates (macOS: Quartz points;
// Windows and X11: physical pixels), top-left origin of the primary display.
type Point struct {
	X, Y                     float64
	Left, Top, Right, Bottom float64
	Factor                   float64 // input units per CSS pixel
	CSS                      struct{ X, Y, W, H float64 }
}

// calibration maps a window's CSS viewport origin to input coordinates,
// measured with a genuine pointer move.
type calibration struct {
	content Rect    // content rect when measured; a change invalidates it
	ox, oy  float64 // input coordinates of CSS (0,0)
}

// Locate returns the on-screen box of selector in window label.
//
// On macOS the app measures the WKWebView frame directly through AppKit. On
// Windows and X11 the viewport origin is calibrated by moving the real pointer
// into the window and reading the trusted mousemove's clientX/clientY back from
// the page, so menu bars and window chrome never skew the result.
func (a *App) Locate(label, selector string) Point {
	a.t.Helper()
	var p Point
	if err := json.Unmarshal(a.MustCall(label, "locate", map[string]any{"selector": selector}), &p); err != nil {
		a.t.Fatal(err)
	}
	if runtime.GOOS == "darwin" || a.In == nil {
		return p
	}
	c := a.calibrate(label)
	f := p.Factor
	p.Left, p.Top = c.ox+p.CSS.X*f, c.oy+p.CSS.Y*f
	p.Right, p.Bottom = p.Left+p.CSS.W*f, p.Top+p.CSS.H*f
	p.X, p.Y = (p.Left+p.Right)/2, (p.Top+p.Bottom)/2
	return p
}

func (a *App) calibrate(label string) calibration {
	a.t.Helper()
	r := a.ContentRect(label)
	a.mu.Lock()
	if a.calib == nil {
		a.calib = map[string]calibration{}
	}
	c, ok := a.calib[label]
	a.mu.Unlock()
	if ok && c.content == r {
		return c
	}
	var probe Point
	if err := json.Unmarshal(a.MustCall(label, "locate", map[string]any{"selector": "body"}), &probe); err != nil {
		a.t.Fatal(err)
	}
	f := probe.Factor
	// Aim well inside the content area, below any menu bar or toolbar.
	sx, sy := r.X+r.W*0.53, r.Y+r.H*0.61
	for attempt := 0; attempt < 3; attempt++ {
		_ = a.In.Move(sx-7, sy-5)
		time.Sleep(80 * time.Millisecond)
		if err := a.In.Move(sx, sy); err != nil {
			a.t.Fatalf("calibration move: %v", err)
		}
		time.Sleep(250 * time.Millisecond)
		var mv struct {
			None             bool
			ClientX, ClientY float64
			Trusted          bool
		}
		a.Page(label, "lastMove", nil, &mv)
		if mv.None || !mv.Trusted {
			continue
		}
		c = calibration{content: r, ox: sx - mv.ClientX*f, oy: sy - mv.ClientY*f}
		a.mu.Lock()
		a.calib[label] = c
		a.mu.Unlock()
		a.t.Logf("calibrated %s viewport origin at (%.0f,%.0f); runtime content origin (%.0f,%.0f)", label, c.ox, c.oy, r.X, r.Y)
		return c
	}
	a.t.Fatalf("pointer calibration for %q failed: the page never saw a trusted mousemove", label)
	return calibration{}
}

// Rect is a window content area in OS input coordinates.
type Rect struct{ X, Y, W, H float64 }

// ContentRect measures window label's content area independently of the
// runtime's window-metric getters.
func (a *App) ContentRect(label string) Rect {
	a.t.Helper()
	return a.rect(label, "content-rect")
}

// ViewRect is ContentRect for the content view, which on macOS reaches under the title bar.
func (a *App) ViewRect(label string) Rect {
	a.t.Helper()
	return a.rect(label, "view-rect")
}

func (a *App) rect(label, op string) Rect {
	a.t.Helper()
	var r Rect
	if err := json.Unmarshal(a.MustCall(label, op, nil), &r); err != nil {
		a.t.Fatal(err)
	}
	return r
}

// Foreground focuses window label through the runtime and waits until both
// the OS and the page (document.hasFocus) report it focused; keystrokes are
// never sent to an unfocused window.
func (a *App) Foreground(label string) {
	a.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		a.MustCall(label, "focus", nil)
		if a.focused(label) {
			time.Sleep(200 * time.Millisecond)
			return
		}
		if time.Now().After(deadline) {
			a.t.Fatalf("window %q never became focused; refusing to inject keyboard input into another application; %s", label, a.InputState(label))
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// RequireFocused makes sure window label has OS and page focus before input
// is injected. Focus lost since the scenario began (another window came up
// on the runner) is logged as a retry and restored once with Foreground.
func (a *App) RequireFocused(label string) {
	a.t.Helper()
	if a.focused(label) {
		return
	}
	a.retryLog(label, "input to window "+label, "focus was lost before the input")
	a.Foreground(label)
}

// Click clicks selector in window label with genuine OS input.
func (a *App) Click(label, selector string, b osinput.Button, count int) Point {
	a.t.Helper()
	p := a.Locate(label, selector)
	if err := a.In.Click(b, p.X, p.Y, count); err != nil {
		a.t.Fatalf("OS click on %s: %v", selector, err)
	}
	return p
}

// Eventually polls cond until true or timeout.
func Eventually(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", timeout, what)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

// boolField decodes a single boolean field from an observation.
func boolField(m Msg, name string) bool {
	var v map[string]any
	_ = json.Unmarshal(m.Data, &v)
	b, _ := v[name].(bool)
	return b
}

func strField(m Msg, name string) string {
	var v map[string]any
	_ = json.Unmarshal(m.Data, &v)
	s, _ := v[name].(string)
	return s
}

func numField(m Msg, name string) float64 {
	var v map[string]any
	_ = json.Unmarshal(m.Data, &v)
	f, _ := v[name].(float64)
	return f
}

func jsonInto(data json.RawMessage, v any) error { return json.Unmarshal(data, v) }

// DragSource is a running native file-drag source window (see ./dragsource).
type DragSource struct {
	X, Y  float64
	lines chan map[string]any
	cmd   *exec.Cmd
	err   *lockedBuffer
}

// StartDragSource opens the helper window offering path as a file drag and
// returns the point to press on, in OS input coordinates.
func StartDragSource(t *testing.T, path string) *DragSource {
	t.Helper()
	guitest.Require(t)
	d := &DragSource{lines: make(chan map[string]any, 32), err: &lockedBuffer{}}
	d.cmd = exec.Command(dragSrcBin, "-file", path)
	d.cmd.Stderr = d.err
	out, err := d.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.cmd.Start(); err != nil {
		t.Fatalf("start drag source: %v", err)
	}
	t.Cleanup(func() {
		_ = d.cmd.Process.Kill()
		_ = d.cmd.Wait()
		if t.Failed() {
			t.Logf("---- drag source stderr ----\n%s", d.err.String())
		}
	})
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				d.lines <- m
			}
		}
		close(d.lines)
	}()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case m, ok := <-d.lines:
			if !ok {
				t.Fatalf("drag source exited before showing its window: %s", d.err.String())
			}
			x, okx := m["x"].(float64)
			y, oky := m["y"].(float64)
			if okx && oky {
				d.X, d.Y = x, y
				time.Sleep(500 * time.Millisecond)
				return d
			}
		case <-deadline:
			t.Fatalf("drag source window did not appear: %s", d.err.String())
		}
	}
}

// Events drains the helper's reported events seen so far.
func (d *DragSource) Events() []map[string]any {
	var out []map[string]any
	for {
		select {
		case m, ok := <-d.lines:
			if !ok {
				return out
			}
			out = append(out, m)
		default:
			return out
		}
	}
}
