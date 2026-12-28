package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/e2e/parity/oracle"
)

// message is one stdout line of the app under test (see app/main.go and
// app/src-tauri/src/main.rs, which speak the same protocol).
type message struct {
	Kind  string          `json:"kind"`
	Label string          `json:"label"`
	Doc   string          `json:"doc"` // the document that observed it; a reload starts a new one
	Seq   int             `json:"seq"` // 1, 2, 3, … within that document
	Event string          `json:"event"`
	ID    int             `json:"id"`
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// trimNewline takes a newline off the end.
func (b *syncBuffer) trimNewline() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if data := b.buf.Bytes(); len(data) > 0 && data[len(data)-1] == '\n' {
		b.buf.Truncate(len(data) - 1)
	}
}

// app is a running parity app, Tauri or Gouri: nothing below knows which.
type app struct {
	opts    options
	scratch string
	// aliases replaces what differs from run to run by construction, such as the
	// clipboard sentinel, by a name.
	aliases *strings.Replacer
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stderr  syncBuffer
	probe   probe
	// state and capture are nativeState and captureScreen outside tests.
	state   func() (*nativeState, error)
	capture func(path string) (image.Image, error)

	mu       sync.Mutex
	messages []message
	native   []nativeEvent
	nextID   int
	// promised is how many observations each page said it had made; damaged says
	// what of the app's output could not be read. Both only grow.
	promised map[document]int
	damaged  []string
	// Everything below these marks already belongs to a recorded step.
	cutMessages, cutNative int
	closed                 bool // after the last cut; what follows is the runner's doing

	// exited is closed when the process has ended and all it wrote is read.
	exited     chan struct{}
	stopNative func()
}

func startApp(opts options, bin, windows, sentinel string) (*app, error) {
	scratch, err := os.MkdirTemp(opts.scratch, "p")
	if err != nil {
		return nil, err
	}
	a := &app{opts: opts, scratch: scratch, aliases: aliases(opts, scratch, sentinel), exited: make(chan struct{})}
	a.state, a.capture = a.nativeState, captureScreen
	a.cmd = exec.Command(bin, opts.args...)
	env := append(append(os.Environ(), "PARITY_WINDOWS="+windows), a.prepareLaunch()...)
	a.cmd.Env = append(env, opts.extraEnv...)
	if err := a.launch(); err != nil {
		return nil, fmt.Errorf("start %s: %w", bin, err)
	}
	a.stopNative, err = a.watchNative(func(e nativeEvent) {
		a.mu.Lock()
		if !a.closed {
			a.native = append(a.native, e)
		}
		a.mu.Unlock()
	})
	if err != nil {
		a.stop()
		return nil, err
	}
	return a, nil
}

// aliases names what is another string in every run. The folder of the app comes before
// the folder it is in: the replacer takes the first name that fits.
func aliases(opts options, scratch, sentinel string) *strings.Replacer {
	names := []string{scratch, "<app scratch>", opts.scratch, "<scratch>"}
	if sentinel != "" {
		names = append(names, sentinel, "<clipboard sentinel>")
	}
	if opts.storageToken != "" {
		names = append(names, opts.storageToken, "<storage token>")
	}
	if long, err := filepath.EvalSymlinks(opts.scratch); err == nil && !strings.Contains(long, opts.scratch) {
		names = append(names, filepath.Join(long, filepath.Base(scratch)), "<resolved app scratch>", long, "<resolved scratch>")
	}
	return strings.NewReplacer(names...)
}

// endOfApp is the line that launch puts into the output of an app that has ended.
const endOfApp = "(parity: the app has ended)"

// launch starts a.cmd and reads what it writes.
//
// The end of the process and the end of its output are two things: on Windows a
// relaunched app inherits both pipes and keeps them open. So exited does not wait for
// the pipes to end. The runner keeps a write end of each and, when the process is gone,
// puts a mark behind everything it wrote. exited is closed when both readers are there,
// so nothing the app said is lost. What comes after the mark is not from this app.
func (a *app) launch() error {
	var read, write [2]*os.File
	closeAll := func(files ...*os.File) {
		for _, f := range files {
			if f != nil {
				_ = f.Close()
			}
		}
	}
	for i := range read {
		var err error
		if read[i], write[i], err = os.Pipe(); err != nil {
			closeAll(read[0], write[0])
			return err
		}
	}
	var err error
	if a.stdin, err = a.cmd.StdinPipe(); err != nil {
		closeAll(read[0], write[0], read[1], write[1])
		return err
	}
	// Files, so that Wait has nothing to copy and waits for the process alone.
	a.cmd.Stdout, a.cmd.Stderr = write[0], write[1]
	if err := a.cmd.Start(); err != nil {
		_ = a.stdin.Close()
		closeAll(read[0], write[0], read[1], write[1])
		return err
	}
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer closeAll(read[0])
		a.readOutput(read[0], readers.Done)
	}()
	go func() {
		defer closeAll(read[1])
		a.readErrors(read[1], readers.Done)
	}()
	go func() {
		_ = a.cmd.Wait()
		for _, w := range write {
			// The app may have died in the middle of a line.
			_, _ = w.WriteString("\n" + endOfApp + "\n")
			_ = w.Close()
		}
		readers.Wait()
		close(a.exited)
	}()
	return nil
}

// readOutput takes the messages of the app and calls ended after the last one.
func (a *app) readOutput(r io.Reader, ended func()) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		if sc.Text() == endOfApp {
			break
		}
		a.receive(sc.Bytes())
	}
	if err := sc.Err(); err != nil {
		a.damage("the output of the app could not be read to its end: " + err.Error())
	}
	ended()
	_, _ = io.Copy(io.Discard, r) // or whoever still has the pipe would block on it
}

// readErrors keeps what the app writes to stderr and calls ended after the last of it.
func (a *app) readErrors(r io.Reader, ended func()) {
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		if string(line) == endOfApp+"\n" {
			a.stderr.trimNewline() // it came with the mark
			break
		}
		_, _ = a.stderr.Write(line)
		if err != nil {
			break
		}
	}
	ended()
	_, _ = io.Copy(io.Discard, br)
}

// receive takes one line of the app's output. Libraries may print lines of their
// own; one that begins like a message and is none was cut off or mixed up.
func (a *app) receive(line []byte) {
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		if bytes.HasPrefix(bytes.TrimSpace(line), []byte("{")) {
			a.damage(fmt.Sprintf("a message of the app is unreadable: %.80q", line))
		}
		return
	}
	if m.Kind == "host" && m.Event == "started" && a.fromSuccessor(m) {
		return
	}
	if m.Kind == "host" && m.Event == "single-instance" {
		m.Data = normalizeSingleInstanceData(m.Data)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.closed {
		a.messages = append(a.messages, m)
	}
}

// relaunchMarker is the variable that tells an app where to note its process ID. Only
// runs in which the app relaunches itself have it.
const relaunchMarker = "PARITY_RELAUNCH_MARKER="

// fromSuccessor says whether m is from an app that this one has started in its place,
// with its own output, before it ended itself. In a run without a relaunch a second
// process is a finding and stays in the record.
func (a *app) fromSuccessor(m message) bool {
	if !slices.ContainsFunc(a.opts.extraEnv, func(v string) bool { return strings.HasPrefix(v, relaunchMarker) }) {
		return false
	}
	var p struct {
		PID int `json:"pid"`
	}
	return a.cmd != nil && a.cmd.Process != nil && json.Unmarshal(m.Data, &p) == nil && p.PID != 0 && p.PID != a.pid()
}

func (a *app) damage(what string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.closed {
		a.damaged = append(a.damaged, what)
	}
}

func (a *app) pid() int { return a.cmd.Process.Pid }

func (a *app) alive() bool {
	select {
	case <-a.exited:
		return false
	default:
		return true
	}
}

// stop ends the process without going through the app's own exit path; the
// scenarios about exiting do that themselves and record it.
func (a *app) stop() {
	if a.alive() && a.cmd != nil && a.cmd.Process != nil {
		_ = a.cmd.Process.Kill()
	}
	if a.cmd != nil {
		select {
		case <-a.exited:
		case <-time.After(10 * time.Second):
		}
	}
	if a.stopNative != nil {
		a.stopNative()
		a.stopNative = nil
	}
	a.closeNative()
	_ = os.RemoveAll(a.scratch)
}

// activity counts what happened, to see when nothing does any more. A drag that
// rests over a window repeats the same drag-over for as long as it rests; that
// is quiet.
func (a *app) activity() (messages, native int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	last := map[string]string{}
	for _, m := range a.messages {
		if m.Kind == "page" {
			now := m.Event + string(m.Data)
			if m.Event == "tauri://drag-over" && last[m.Label] == now {
				continue
			}
			last[m.Label] = now
		}
		messages++
	}
	return messages, len(a.native)
}

var errNoAnswer = finding{"the page did not answer"}

// send passes op to the page of window label without waiting for a reply.
func (a *app) send(label, op string, args any) (id int, err error) {
	a.mu.Lock()
	a.nextID++
	id = a.nextID
	a.mu.Unlock()
	line, err := json.Marshal(map[string]any{"id": id, "label": label, "op": op, "args": args})
	if err != nil {
		return 0, err
	}
	if _, err := a.stdin.Write(append(line, '\n')); err != nil {
		if !a.alive() {
			return 0, errNoAnswer
		}
		return 0, fmt.Errorf("write command: %w", err)
	}
	return id, nil
}

// The page installs parity:cmd before it reports ready. A new native
// window can look quiet while its page is still loading. Emitting to
// that page early drops the request in both runtimes. Share the usual
// query deadline between subscribing and answering, without retrying.
func (a *app) askNewWindow(label, op string, timeout time.Duration) (any, error) {
	start := time.Now()
	a.mu.Lock()
	from := a.cutMessages
	a.mu.Unlock()
	if err := a.waitPageFrom(label, "ready", from, timeout); err != nil {
		return nil, err
	}
	left := timeout - time.Since(start)
	if left <= 0 {
		return nil, errNoAnswer
	}
	return a.ask(label, op, nil, left)
}

// ask runs op in the page of window label and returns its decoded reply.
func (a *app) ask(label, op string, args any, timeout time.Duration) (any, error) {
	a.mu.Lock()
	from := len(a.messages)
	a.mu.Unlock()
	id, err := a.send(label, op, args)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		a.mu.Lock()
		for ; from < len(a.messages); from++ {
			if m := a.messages[from]; m.Kind == "reply" && m.ID == id {
				a.mu.Unlock()
				if !m.OK {
					return nil, findingf("%s rejected: %s", op, m.Data)
				}
				var v any
				if err := oracle.Decode(m.Data, &v); err != nil {
					return nil, findingf("%s answered with invalid JSON: %v", op, err)
				}
				return v, nil
			}
		}
		a.mu.Unlock()
		if time.Now().After(deadline) || !a.alive() {
			return nil, errNoAnswer
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (a *app) waitPage(label, event string, timeout time.Duration) error {
	return a.waitPageFrom(label, event, 0, timeout)
}

func (a *app) waitPageFrom(label, event string, from int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		a.mu.Lock()
		for _, m := range a.messages[from:] {
			if m.Kind == "page" && m.Label == label && m.Event == event {
				a.mu.Unlock()
				return nil
			}
		}
		a.mu.Unlock()
		if !a.alive() {
			return findingf("the app exited before page event %q in window %q", event, label)
		}
		if time.Now().After(deadline) {
			return findingf("no page event %q in window %q within %s", event, label, timeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// cut ends a step: it returns what every observer reported since the cut
// before, so no event falls between two steps. Page messages may overtake each
// other; the cut waits until the numbering has no gap up to what the page said
// it observed, and otherwise says so.
// The last cut also closes the record, before the runner ends the app.
func (a *app) cut(last bool) (streams map[string][]oracle.Event, order map[string][]string, problem string) {
	deadline := time.Now().Add(gapLimit)
	for {
		a.mu.Lock()
		problem = pageGaps(a.messages, a.promised)
		if problem == "" || time.Now().After(deadline) {
			break
		}
		a.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
	defer a.mu.Unlock()
	var clash string
	streams, order, clash = a.streams(a.messages[:a.cutMessages], a.messages[a.cutMessages:], a.native[a.cutNative:])
	list := slices.DeleteFunc(append([]string{problem, clash}, a.damaged...), func(s string) bool { return s == "" })
	problem = strings.Join(list, "; ")
	a.damaged = nil
	a.cutMessages, a.cutNative, a.closed = len(a.messages), len(a.native), last
	return streams, order, problem
}

// document is one page load in the window label.
type document struct{ label, doc string }

// promise takes the count out of an answer of the page: an observation that was
// sent last and got lost leaves no gap in the numbering.
func (a *app) promise(label string, answer any) error {
	m, _ := answer.(map[string]any)
	o, _ := m["observed"].(map[string]any)
	doc, _ := o["doc"].(string)
	n, ok := o["seq"].(float64)
	if !ok || doc == "" {
		return fmt.Errorf("page %q did not say what it had observed", label)
	}
	delete(m, "observed")
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.promised == nil {
		a.promised = map[document]int{}
	}
	a.promised[document{label, doc}] = int(n)
	return nil
}

// pageGaps reports page observations that were numbered or promised but never
// arrived.
func pageGaps(messages []message, promised map[document]int) string {
	seen := map[document]map[int]bool{}
	most := maps.Clone(promised)
	if most == nil {
		most = map[document]int{}
	}
	for _, m := range messages {
		if m.Kind != "page" {
			continue
		}
		d := document{m.Label, m.Doc}
		if seen[d] == nil {
			seen[d] = map[int]bool{}
		}
		seen[d][m.Seq] = true
		most[d] = max(most[d], m.Seq)
	}
	var out []string
	for d, n := range most {
		if lost := n - len(seen[d]); lost != 0 {
			out = append(out, fmt.Sprintf("%d observation(s) of page %q were lost on the way", lost, d.label))
		}
	}
	sort.Strings(out)
	return strings.Join(out, "; ")
}

// streams sorts the messages of one step by observer. A page is an observer
// with its own numbering, which starts again in every document it loads.
func (a *app) streams(before, messages []message, native []nativeEvent) (out map[string][]oracle.Event, order map[string][]string, problem string) {
	out, order = map[string][]oracle.Event{}, map[string][]string{}
	event := func(name string, data json.RawMessage) oracle.Event {
		flat := map[string]any{}
		var v any
		if len(data) > 0 {
			if err := oracle.Decode(data, &v); err != nil {
				v = "invalid JSON: " + string(data)
			}
			v = a.tidy(v)
			if m, ok := v.(map[string]any); ok && len(m) > 0 {
				oracle.Flatten("", m, flat)
			} else {
				oracle.Flatten("$", v, flat)
			}
		}
		return oracle.Event{Name: name, Data: flat}
	}
	type page struct {
		doc      string
		messages []message
	}
	pages := map[string][]*page{} // by label, documents in the order they appeared
	type number struct {
		document
		seq int
	}
	seen := map[number]message{}
	// repeated says whether m was here before. A page that is going away sends an
	// invoke again over its fallback channel when the first one is cut off: one
	// observation, two messages, perhaps in two steps. Anything else with the
	// same number is no repetition.
	repeated := func(m message, now bool) bool {
		n := number{document{m.Label, m.Doc}, m.Seq}
		first, ok := seen[n]
		if !ok {
			seen[n] = m
		} else if now && (m.Event != first.Event || !bytes.Equal(m.Data, first.Data)) {
			problem = fmt.Sprintf("page %q numbered two observations %d", m.Label, m.Seq)
		}
		return ok
	}
	add := func(m message, now bool) {
		var p *page
		for _, q := range pages[m.Label] {
			if q.doc == m.Doc {
				p = q
			}
		}
		if p == nil {
			p = &page{doc: m.Doc}
			pages[m.Label] = append(pages[m.Label], p)
		}
		if !repeated(m, now) && now {
			p.messages = append(p.messages, m)
		}
	}
	for _, m := range before {
		if m.Kind == "page" {
			add(m, false)
		}
	}
	for _, m := range messages {
		switch m.Kind {
		case "page":
			add(m, true)
		case "host":
			data := m.Data
			if m.Event == "started" {
				data = nil // the process ID
			}
			out["host"] = append(out["host"], event(m.Event, data))
		}
	}
	isNew := func(label, doc string) bool {
		for _, m := range before {
			if m.Kind == "page" && m.Label == label && m.Doc == doc {
				return false
			}
		}
		return true
	}
	for label, docs := range pages {
		for i, p := range docs {
			if i > 0 && len(p.messages) > 0 && isNew(label, p.doc) {
				// What a page saw before and after a reload are two things.
				mark := oracle.Event{Name: "(new document)", Data: map[string]any{}}
				out["dom:"+label] = append(out["dom:"+label], mark)
				out["runtime:"+label] = append(out["runtime:"+label], mark)
				order[label] = append(order[label], mark.Name)
			}
			ms := p.messages
			sort.SliceStable(ms, func(i, j int) bool { return ms[i].Seq < ms[j].Seq })
			for _, m := range ms {
				order[label] = append(order[label], m.Event)
				// DOM events come from the web engine, runtime events are pushed and
				// replies resolve a promise. Their relative order varies between runs of
				// Tauri itself; order keeps it for a reader.
				stream, name := "runtime:"+label, m.Event
				if dom, ok := strings.CutPrefix(m.Event, "dom:"); ok {
					stream, name = "dom:"+label, dom
				} else if reply, ok := strings.CutPrefix(m.Event, "api:"); ok {
					stream, name = "reply:"+label, reply
				}
				out[stream] = append(out[stream], event(name, m.Data))
			}
		}
	}
	for _, n := range native {
		var data json.RawMessage
		if n.Data != nil {
			data, _ = json.Marshal(n.Data)
		}
		out["native"] = append(out["native"], event(n.Name, data))
	}
	return out, order, problem
}

// tidy applies the aliases to every string in a decoded JSON value.
func (a *app) tidy(v any) any {
	switch t := v.(type) {
	case string:
		if a.aliases != nil {
			return a.aliases.Replace(t)
		}
	case []any:
		for i := range t {
			t[i] = a.tidy(t[i])
		}
	case map[string]any:
		for k := range t {
			t[k] = a.tidy(t[k])
		}
	}
	return v
}

// crashText is the part of stderr that explains a dead process.
func (a *app) crashText() string {
	s := a.stderr.String()
	for _, marker := range []string{"panicked at", "SIGSEGV", "SIGBUS", "SIGILL", "SIGABRT", "fatal error:", "panic:", "NSException", "Exception 0x"} {
		if i := strings.Index(s, marker); i >= 0 {
			return s[i:min(len(s), i+1500)]
		}
	}
	return ""
}
