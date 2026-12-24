package tauripluginshell

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// childEnv makes a copy of the test program a plain helper process that writes to its
// standard streams and ends. Its value says what it does.
const childEnv = "GOURI_SHELL_TEST_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) != "" {
		os.Exit(runChild(os.Getenv(childEnv)))
	}
	os.Exit(m.Run())
}

func runChild(mode string) int {
	name, arg, _ := strings.Cut(mode, ":")
	switch name {
	case "write": // the bytes of arg, in pieces separated by |, with a pause between them
		for i, piece := range strings.Split(arg, "|") {
			if i > 0 {
				time.Sleep(300 * time.Millisecond)
			}
			text, err := strconv.Unquote(`"` + piece + `"`)
			if err != nil {
				panic(err)
			}
			_, _ = os.Stdout.WriteString(text)
		}
	case "both":
		_, _ = os.Stdout.WriteString("out\n")
		_, _ = os.Stderr.WriteString("err\n")
		return 7
	case "lines": // arg numbered lines on each stream
		n, _ := strconv.Atoi(arg)
		done := make(chan struct{})
		go func() {
			_, _ = os.Stderr.Write(numbered("err", n))
			close(done)
		}()
		_, _ = os.Stdout.Write(numbered("out", n))
		<-done
	case "progress": // one line at a time; the file arg gets the number written so far
		for i := 1; ; i++ {
			_, _ = os.Stdout.Write(append(bytes.Repeat([]byte{'x'}, 1023), '\n'))
			_ = os.WriteFile(arg, []byte(strconv.Itoa(i)), 0o600)
		}
	case "echo":
		_, _ = io.Copy(os.Stdout, os.Stdin)
	case "sleep":
		time.Sleep(time.Minute)
	case "late": // a grandchild that writes when its parent is long gone
		time.Sleep(700 * time.Millisecond)
		_, _ = os.Stdout.WriteString("from the grandchild\n")
	case "launch", "launch-and-wait": // a grandchild with the mode arg and the same streams
		exe, err := os.Executable()
		if err != nil {
			panic(err)
		}
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(), childEnv+"="+arg)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Start(); err != nil {
			panic(err)
		}
		fmt.Printf("CHILD_PID=%d\n", cmd.Process.Pid)
		if name == "launch-and-wait" {
			_ = cmd.Wait()
		}
	case "exit":
		n, _ := strconv.Atoi(arg)
		return n
	default:
		panic("unknown mode " + mode)
	}
	return 0
}

func numbered(prefix string, n int) []byte {
	var b bytes.Buffer
	for i := range n {
		fmt.Fprintf(&b, "%s %06d %s\n", prefix, i, strings.Repeat("·", 20))
	}
	return b.Bytes()
}

// helper is the command that runs mode in a copy of the test program.
func helper(t *testing.T, mode string) *Command {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return NewCommand(exe).Envs(map[string]string{childEnv: mode})
}

// drain collects every event until the channel is closed.
func drain(t *testing.T, rx <-chan CommandEvent) []CommandEvent {
	t.Helper()
	var out []CommandEvent
	limit := time.After(40 * time.Second)
	for {
		select {
		case ev, ok := <-rx:
			if !ok {
				return out
			}
			out = append(out, ev)
		case <-limit:
			t.Fatalf("the events did not end; so far %s", show(out))
		}
	}
}

func show(events []CommandEvent) string {
	var out []string
	for _, ev := range events {
		switch ev.Kind {
		case EventStdout:
			out = append(out, fmt.Sprintf("stdout %.60q", ev.Data))
		case EventStderr:
			out = append(out, fmt.Sprintf("stderr %.60q", ev.Data))
		case EventError:
			out = append(out, "error "+ev.Error)
		case EventTerminated:
			out = append(out, "terminated")
		}
	}
	if len(out) > 12 {
		out = append(out[:12], fmt.Sprintf("and %d more", len(out)-12))
	}
	return strings.Join(out, ", ")
}

// payloads returns what one stream delivered, and fails unless Terminated came
// last, once, and no error was reported.
func payloads(t *testing.T, events []CommandEvent, kind CommandEventKind) []string {
	t.Helper()
	if len(events) == 0 || events[len(events)-1].Kind != EventTerminated {
		t.Fatalf("Terminated is not the last event: %s", show(events))
	}
	out := []string{}
	for i, ev := range events {
		switch {
		case ev.Kind == EventError:
			t.Fatalf("an error was reported: %s", show(events))
		case ev.Kind == EventTerminated && i != len(events)-1:
			t.Fatalf("Terminated came early: %s", show(events))
		case ev.Kind == kind:
			out = append(out, string(ev.Data))
		}
	}
	return out
}
