//go:build darwin

// Command repeat performs one short gesture again and again, to count faults
// that are too rare for the few runs of e2e/parity:
//
//	compose  start the app, click the text field, press g k s on the two-set
//	         layout and read what the page has got, which should be 한
//	close    open a second window, click its close button and write down what
//	         its page still reports
//
// The apps are the two of e2e/parity/app, which speak the same protocol. Both
// take turns, in an order that changes, so that a busy machine hits both.
//
// Both faults it was written for are in Tauri too, and it can make them happen
// every time:
//
//	repeat -tauri T -gouri G -stall-web 300ms -stall-app 300ms compose
//	REPEAT_SLOW_CLOSE=15 repeat -tauri T -gouri G -trace trace.dylib close
//
// It presses keys and moves the pointer of the machine it runs on, where the
// two-set Korean layout has to be the input source.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

type message struct {
	at    time.Time
	Kind  string          `json:"kind"`
	Label string          `json:"label"`
	Event string          `json:"event"`
	Seq   int             `json:"seq"`
	ID    int             `json:"id"`
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
}

type app struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr strings.Builder // read only after the app has exited
	mu     sync.Mutex
	seen   []message
	next   int
	exited chan struct{}
}

type options struct {
	trace      string
	out        string
	settle     time.Duration
	stallApp   time.Duration
	stallWeb   time.Duration
	keys, want string
	nudge      bool
	last       bool
	closes     int
}

func start(bin, trace string) (*app, error) {
	a := &app{cmd: exec.Command(bin), exited: make(chan struct{})}
	windows := `[{"label":"main","title":"Parity App","width":900,"height":640,"resizable":true,"center":true}]`
	a.cmd.Env = append(os.Environ(), "PARITY_WINDOWS="+windows)
	if trace != "" {
		a.cmd.Env = append(a.cmd.Env, "DYLD_INSERT_LIBRARIES="+os.Getenv("REPEAT_DYLIB"), "REPEAT_TRACE="+trace)
	}
	a.cmd.Stderr = &a.stderr
	var err error
	if a.stdin, err = a.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	stdout, err := a.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := a.cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(nil, 8<<20)
		for sc.Scan() {
			var m message
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				m.at = time.Now()
				a.mu.Lock()
				a.seen = append(a.seen, m)
				a.mu.Unlock()
			}
		}
		_ = a.cmd.Wait()
		close(a.exited)
	}()
	return a, nil
}

func (a *app) stop() {
	_ = a.cmd.Process.Kill()
	select {
	case <-a.exited:
	case <-time.After(10 * time.Second):
	}
}

func (a *app) wait(limit time.Duration, is func(message) bool) (message, error) {
	from := 0
	for until := time.Now().Add(limit); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		a.mu.Lock()
		for ; from < len(a.seen); from++ {
			if is(a.seen[from]) {
				m := a.seen[from]
				a.mu.Unlock()
				return m, nil
			}
		}
		a.mu.Unlock()
		select {
		case <-a.exited:
			return message{}, fmt.Errorf("the app has exited: %s: %.600s", a.cmd.ProcessState, a.stderr.String())
		default:
		}
	}
	return message{}, errors.New("nothing came in time")
}

func (a *app) ask(op string, args any) (map[string]any, error) { return a.askPage("main", op, args) }

func (a *app) askPage(label, op string, args any) (map[string]any, error) {
	a.next++
	id := a.next
	line, err := json.Marshal(map[string]any{"id": id, "label": label, "op": op, "args": args})
	if err != nil {
		return nil, err
	}
	if _, err := a.stdin.Write(append(line, '\n')); err != nil {
		return nil, err
	}
	m, err := a.wait(15*time.Second, func(m message) bool { return m.Kind == "reply" && m.ID == id })
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	if !m.OK {
		return nil, fmt.Errorf("%s rejected: %s", op, m.Data)
	}
	out := map[string]any{}
	_ = json.Unmarshal(m.Data, &out)
	return out, nil
}

// click clicks the middle of an element of the main window.
func (a *app) click(in osinput.Injector, selector string, stallWeb time.Duration) error {
	x, y, height, err := a.corner("main")
	if err != nil {
		return err
	}
	box, err := a.ask("rect", map[string]any{"selector": selector})
	if err != nil {
		return err
	}
	if stallWeb > 0 {
		const page = "com.apple.WebKit.WebContent"
		signal(page, syscall.SIGSTOP)
		time.AfterFunc(stallWeb, func() { signal(page, syscall.SIGCONT) })
	}
	return in.Click(osinput.Left, x+num(box, "x")+num(box, "w")/2, y+height-num(box, "innerH")+num(box, "y")+num(box, "h")/2, 1)
}

// corner is the upper left corner of a window and its height, in points.
func (a *app) corner(label string) (x, y, height float64, err error) {
	api, err := a.askPage(label, "api", nil)
	if err != nil {
		return 0, 0, 0, err
	}
	scale := num(api, "window", "scaleFactor")
	if scale == 0 {
		return 0, 0, 0, errors.New("no scale factor")
	}
	return num(api, "window", "outerPosition", "x") / scale, num(api, "window", "outerPosition", "y") / scale, num(api, "window", "outerSize", "height") / scale, nil
}

func num(v any, path ...string) float64 {
	for _, p := range path {
		m, _ := v.(map[string]any)
		v = m[p]
	}
	f, _ := v.(float64)
	return f
}

type result struct {
	N       int      `json:"n"`
	Side    string   `json:"side"`
	Text    string   `json:"text"`
	Good    bool     `json:"good"`
	Error   string   `json:"error,omitempty"`
	Load    float64  `json:"load"`
	Started int64    `json:"startedMs"` // from the launch to the page being ready
	First   int64    `json:"firstMs"`   // from the first key to the first input event
	Last    int64    `json:"lastMs"`    // from the first key to the last event
	Order   string   `json:"order"`
	Closes  int      `json:"closes,omitempty"`
	Late    []string `json:"late,omitempty"` // what closed windows still reported
}

func compose(side, bin string, n int, in osinput.Injector, o options) (r result) {
	r = result{N: n, Side: side, Load: load()}
	fail := func(err error) result { r.Error = err.Error(); return r }
	trace := ""
	if o.trace != "" {
		trace = filepath.Join(o.out, fmt.Sprintf("%04d.%s.trace", n, side))
	}
	begin := time.Now()
	a, err := start(bin, trace)
	if err != nil {
		return fail(err)
	}
	defer a.stop()
	if _, err := a.wait(30*time.Second, func(m message) bool { return m.Kind == "page" && m.Event == "ready" }); err != nil {
		return fail(fmt.Errorf("the page was not ready: %w", err))
	}
	r.Started = time.Since(begin).Milliseconds()
	if _, err := a.ask("watchIME", nil); err != nil {
		return fail(err)
	}
	if err := a.click(in, "#text", o.stallWeb); err != nil {
		return fail(err)
	}
	if o.nudge {
		time.Sleep(o.settle - 200*time.Millisecond)
		x, y, _, err := a.corner("main")
		if err != nil {
			return fail(err)
		}
		for i := range 4 {
			if err := in.Move(x+300+3*float64(i), y+300); err != nil {
				return fail(err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	} else {
		time.Sleep(o.settle)
	}
	if o.stallApp > 0 {
		pid := a.cmd.Process.Pid
		_ = syscall.Kill(pid, syscall.SIGSTOP)
		time.AfterFunc(o.stallApp, func() { _ = syscall.Kill(pid, syscall.SIGCONT) })
	}
	typed := time.Now()
	if err := in.Type(o.keys); err != nil {
		return fail(err)
	}
	time.Sleep(o.stallApp)
	// Quiet is one second without an event.
	for {
		a.mu.Lock()
		last := typed
		for _, m := range a.seen {
			if m.Kind == "page" && m.at.After(last) {
				last = m.at
			}
		}
		a.mu.Unlock()
		if time.Since(last) > time.Second {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	dom, err := a.ask("dom", nil)
	if err != nil {
		return fail(err)
	}
	r.Text, _ = dom["text"].(string)
	r.Good = r.Text == o.want
	a.mu.Lock()
	defer a.mu.Unlock()
	var events []message
	for _, m := range a.seen {
		if m.Kind == "page" && m.at.After(typed) {
			events = append(events, m)
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Seq < events[j].Seq })
	var order []string
	for _, m := range events {
		order = append(order, describe(m))
		if r.First == 0 && m.Event == "dom:input" {
			r.First = m.at.Sub(typed).Milliseconds()
		}
		r.Last = max(r.Last, m.at.Sub(typed).Milliseconds())
	}
	r.Order = strings.Join(order, " ")
	return r
}

// closeSecond opens a window with a native view, as native-view-close of
// e2e/parity does, and clicks its close button.
func closeSecond(side, bin string, n int, in osinput.Injector, o options) (r result) {
	r = result{N: n, Side: side, Load: load()}
	fail := func(err error) result { r.Error = err.Error(); return r }
	trace := ""
	if o.trace != "" {
		trace = filepath.Join(o.out, fmt.Sprintf("%04d.%s.trace", n, side))
	}
	begin := time.Now()
	a, err := start(bin, trace)
	if err != nil {
		return fail(err)
	}
	defer a.stop()
	if _, err := a.wait(30*time.Second, func(m message) bool { return m.Kind == "page" && m.Event == "ready" }); err != nil {
		return fail(fmt.Errorf("the page was not ready: %w", err))
	}
	r.Started = time.Since(begin).Milliseconds()
	closes := o.closes
	if o.last {
		closes = 1
	}
	for i := range closes {
		label := fmt.Sprintf("second%d", i)
		if o.last {
			label = "main"
		} else if _, err := a.ask("open", map[string]any{"label": label, "x": 200, "y": 160, "width": 640, "height": 480}); err != nil && !strings.Contains(err.Error(), "nothing came") {
			return fail(err)
		}
		if _, err := a.wait(15*time.Second, func(m message) bool { return m.Label == label && m.Event == "ready" }); err != nil {
			return fail(fmt.Errorf("%s was not ready: %w", label, err))
		}
		if _, err := a.askPage(label, "nativeView", map[string]any{"name": "own", "mode": "above", "slot": "corner"}); err != nil {
			return fail(err)
		}
		x, y, _, err := a.corner(label)
		if err != nil {
			return fail(err)
		}
		time.Sleep(o.settle)
		clicked := time.Now()
		if err := in.Click(osinput.Left, x+14, y+14, 1); err != nil {
			return fail(err)
		}
		gone, err := a.wait(10*time.Second, func(m message) bool {
			var d struct{ Label string }
			_ = json.Unmarshal(m.Data, &d)
			return m.Kind == "host" && m.Event == "destroyed" && d.Label == label
		})
		if err != nil {
			return fail(fmt.Errorf("%s was not destroyed: %w", label, err))
		}
		time.Sleep(500 * time.Millisecond)
		a.mu.Lock()
		var late []string
		for _, m := range a.seen {
			if m.Kind == "page" && m.Label == label && m.at.After(clicked) {
				late = append(late, fmt.Sprintf("%s@%+d", strings.TrimPrefix(m.Event, "dom:"), m.at.Sub(gone.at).Milliseconds()))
			}
		}
		a.mu.Unlock()
		if len(late) > 0 {
			r.Late = append(r.Late, fmt.Sprintf("%d: %s (destroyed %d ms after the click)", i, strings.Join(late, " "), gone.at.Sub(clicked).Milliseconds()))
		}
		r.Closes++
	}
	r.Good = len(r.Late) == 0
	r.Order = strings.Join(r.Late, "; ")
	return r
}

func describe(m message) string {
	var d map[string]any
	_ = json.Unmarshal(m.Data, &d)
	name := strings.TrimPrefix(m.Event, "dom:")
	switch name {
	case "keydown", "keyup":
		return fmt.Sprintf("%s:%v/%v", strings.TrimPrefix(name, "key"), d["key"], d["keyCode"])
	case "beforeinput", "input":
		return fmt.Sprintf("%s:%v[%v]", name, d["data"], d["value"])
	}
	return name
}

// signal sends s to the processes whose command matches.
func signal(command string, s syscall.Signal) {
	out, _ := exec.Command("/usr/bin/pgrep", "-f", command).Output()
	for _, f := range strings.Fields(string(out)) {
		if pid, err := strconv.Atoi(f); err == nil && pid != os.Getpid() {
			_ = syscall.Kill(pid, s)
		}
	}
}

func load() float64 {
	out, _ := exec.Command("/usr/sbin/sysctl", "-n", "vm.loadavg").Output()
	f := strings.Fields(string(out))
	if len(f) < 2 {
		return -1
	}
	v, _ := strconv.ParseFloat(f[1], 64)
	return v
}

func main() {
	var o options
	tauri := flag.String("tauri", "", "the Tauri app's executable")
	gouri := flag.String("gouri", "", "the Gouri app's executable")
	runs := flag.Int("runs", 10, "runs per app")
	burn := flag.Int("burn", 0, "processes that keep a core busy meanwhile")
	flag.StringVar(&o.out, "out", "repeat-out", "directory of the results")
	flag.StringVar(&o.trace, "trace", "", "dylib built from trace/trace.m, writes a trace of each run")
	flag.DurationVar(&o.settle, "settle", 1200*time.Millisecond, "wait between the click and the first key")
	flag.DurationVar(&o.stallApp, "stall-app", 0, "stop the app for this long from just before the first key")
	flag.DurationVar(&o.stallWeb, "stall-web", 0, "stop the page's process for this long from just before the click")
	flag.StringVar(&o.keys, "keys", "gks", "keys to press")
	flag.StringVar(&o.want, "want", "한", "text they compose")
	flag.IntVar(&o.closes, "closes", 10, "windows that one app opens and closes")
	flag.BoolVar(&o.nudge, "nudge", false, "move the pointer a little, 200 ms before the first key")
	flag.BoolVar(&o.last, "last", false, "close the main window, the last one, instead of others")
	flag.Parse()
	if os.Getenv("GOURI_GUI_TESTS") != "1" || os.Getenv("PARITY_DRIVE_THIS_DESKTOP") != "yes" {
		fmt.Fprintln(os.Stderr, "repeat presses keys and moves the pointer: it needs GOURI_GUI_TESTS=1 and PARITY_DRIVE_THIS_DESKTOP=yes")
		os.Exit(2)
	}
	if err := os.MkdirAll(o.out, 0o755); err != nil {
		panic(err)
	}
	_ = os.Setenv("REPEAT_DYLIB", o.trace)
	in, err := osinput.New()
	if err != nil {
		panic(err)
	}
	defer in.Close()
	for range *burn {
		c := exec.Command("/usr/bin/yes")
		if err := c.Start(); err != nil {
			panic(err)
		}
		defer func() { _ = c.Process.Kill() }()
	}
	f, err := os.OpenFile(filepath.Join(o.out, "results.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	bins := map[string]string{"tauri": *tauri, "gouri": *gouri}
	perform := map[string]func(string, string, int, osinput.Injector, options) result{"compose": compose, "close": closeSecond}[flag.Arg(0)]
	if perform == nil {
		fmt.Fprintln(os.Stderr, "usage: repeat [flags] compose|close")
		os.Exit(2)
	}
	good, bad, broken := map[string]int{}, map[string]int{}, map[string]int{}
	closes, late := map[string]int{}, map[string]int{}
	for i := range *runs {
		order := []string{"tauri", "gouri"}
		if i%2 == 1 {
			order = []string{"gouri", "tauri"}
		}
		for _, side := range order {
			if bins[side] == "" {
				continue
			}
			r := perform(side, bins[side], i, in, o)
			line, _ := json.Marshal(r)
			closes[side] += r.Closes
			late[side] += len(r.Late)
			_, _ = f.Write(append(line, '\n'))
			switch {
			case r.Error != "":
				broken[side]++
				fmt.Printf("%d %s BROKEN %s\n", i, side, r.Error)
			case r.Good:
				good[side]++
			default:
				bad[side]++
				fmt.Printf("%d %s BAD %q load %.1f first %d last %d: %s\n", i, side, r.Text, r.Load, r.First, r.Last, r.Order)
			}
		}
	}
	for _, side := range []string{"tauri", "gouri"} {
		fmt.Printf("RATE %s good %d bad %d broken %d (settle %s stall-web %s stall-app %s burn %d nudge %v last %v)\n",
			side, good[side], bad[side], broken[side], o.settle, o.stallWeb, o.stallApp, *burn, o.nudge, o.last)
		if closes[side] > 0 {
			fmt.Printf("RATE %s closed %d windows, %d reported something late\n", side, closes[side], late[side])
		}
	}
}
