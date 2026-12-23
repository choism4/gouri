package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/e2e/parity/oracle"
)

// message is one stdout line of the app under test (see app/main.go and
// app/src-tauri/src/main.rs, which speak the same protocol).
type message struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Seq   int    `json:"seq"`
	Event string `json:"event"`
	ID    int    `json:"id"`
	OK    bool   `json:"ok"`
	Data  any    `json:"data"`
}

// app is a running parity app, Tauri or Gouri: nothing below knows which.
type app struct {
	opts    options
	scratch string
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stderr  bytes.Buffer
	probe   probe

	mu       sync.Mutex
	messages []message
	native   []nativeEvent
	nextID   int

	exited     chan struct{}
	stopNative func()
}

func startApp(opts options, bin, windows string) (*app, error) {
	scratch, err := os.MkdirTemp(opts.scratch, "p")
	if err != nil {
		return nil, err
	}
	a := &app{opts: opts, scratch: scratch, exited: make(chan struct{})}
	a.cmd = exec.Command(bin)
	a.cmd.Env = append(append(os.Environ(), "PARITY_WINDOWS="+windows), a.prepareLaunch()...)
	a.cmd.Stderr = &a.stderr
	stdout, err := a.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if a.stdin, err = a.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if err := a.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", bin, err)
	}
	read := make(chan struct{})
	go func() {
		defer close(read)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for sc.Scan() {
			var m message
			if json.Unmarshal(sc.Bytes(), &m) != nil {
				continue
			}
			a.mu.Lock()
			a.messages = append(a.messages, m)
			a.mu.Unlock()
		}
	}()
	go func() {
		<-read
		_ = a.cmd.Wait()
		close(a.exited)
	}()
	a.stopNative, err = a.watchNative(func(e nativeEvent) {
		a.mu.Lock()
		a.native = append(a.native, e)
		a.mu.Unlock()
	})
	if err != nil {
		a.stop()
		return nil, err
	}
	return a, nil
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
	if a.alive() {
		_ = a.cmd.Process.Kill()
	}
	select {
	case <-a.exited:
	case <-time.After(10 * time.Second):
	}
	if a.stopNative != nil {
		a.stopNative()
		a.stopNative = nil
	}
	a.closeNative()
	_ = os.RemoveAll(a.scratch)
}

func (a *app) marks() (messages, native int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.messages), len(a.native)
}

var errNoAnswer = errors.New("the page did not answer")

// ask runs op in the page of window label and returns its decoded reply.
func (a *app) ask(label, op string, args any, timeout time.Duration) (any, error) {
	a.mu.Lock()
	a.nextID++
	id := a.nextID
	from := len(a.messages)
	a.mu.Unlock()
	line, err := json.Marshal(map[string]any{"id": id, "label": label, "op": op, "args": args})
	if err != nil {
		return nil, err
	}
	if _, err := a.stdin.Write(append(line, '\n')); err != nil {
		return nil, fmt.Errorf("write command: %w", err)
	}
	deadline := time.Now().Add(timeout)
	for {
		a.mu.Lock()
		for ; from < len(a.messages); from++ {
			if m := a.messages[from]; m.Kind == "reply" && m.ID == id {
				a.mu.Unlock()
				if !m.OK {
					return nil, fmt.Errorf("%s rejected: %v", op, m.Data)
				}
				return m.Data, nil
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
	deadline := time.Now().Add(timeout)
	for {
		a.mu.Lock()
		for _, m := range a.messages {
			if m.Kind == "page" && m.Label == label && m.Event == event {
				a.mu.Unlock()
				return nil
			}
		}
		a.mu.Unlock()
		if !a.alive() {
			return fmt.Errorf("the app exited before page event %q in window %q", event, label)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("no page event %q in window %q within %s", event, label, timeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// streams returns what each observer saw since the marks, in its own order.
func (a *app) streams(fromMessage, fromNative int) map[string][]oracle.Event {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string][]oracle.Event{}
	event := func(name string, data any) oracle.Event {
		flat := map[string]any{}
		if m, ok := data.(map[string]any); ok && len(m) > 0 {
			oracle.Flatten("", m, flat)
		}
		return oracle.Event{Name: name, Data: flat}
	}
	pages := map[string][]message{}
	for _, m := range a.messages[fromMessage:] {
		switch m.Kind {
		case "page":
			pages[m.Label] = append(pages[m.Label], m)
		case "host":
			if m.Event == "started" {
				if d, ok := m.Data.(map[string]any); ok {
					delete(d, "pid")
				}
			}
			out["host"] = append(out["host"], event(m.Event, m.Data))
		}
	}
	for label, ms := range pages {
		sort.SliceStable(ms, func(i, j int) bool { return ms[i].Seq < ms[j].Seq })
		for i, m := range ms {
			// A page that is going away sends an invoke again over its fallback
			// channel when the first one is cut off: one observation, two messages.
			if i > 0 && m.Seq == ms[i-1].Seq && m.Event == ms[i-1].Event {
				continue
			}
			// DOM events come from the web engine, runtime events are pushed and
			// replies resolve a promise. Their relative order varies between runs of
			// Tauri itself.
			stream, name := "runtime:"+label, m.Event
			if dom, ok := strings.CutPrefix(m.Event, "dom:"); ok {
				stream, name = "dom:"+label, dom
			} else if reply, ok := strings.CutPrefix(m.Event, "api:"); ok {
				stream, name = "reply:"+label, reply
			}
			out[stream] = append(out[stream], event(name, m.Data))
		}
	}
	for _, n := range a.native[fromNative:] {
		out["native"] = append(out["native"], event(n.Name, n.Data))
	}
	return out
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
