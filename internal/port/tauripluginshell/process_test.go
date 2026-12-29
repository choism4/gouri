package tauripluginshell

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func TestSpawnLineEndings(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which writes to its streams")
	// tauri-utils 2.10.4 src/io.rs looks for LF in everything that one read gave and
	// only then for CR, and keeps the ending. A piece is written on its own.
	for _, c := range []struct {
		name, writes string
		want         []string
	}{
		{"LF", `a\nb\n`, []string{"a\n", "b\n"}},
		{"CR LF", `a\r\nb\r\n`, []string{"a\r\n", "b\r\n"}},
		{"CR", `a\rb\r`, []string{"a\r", "b\r"}},
		{"CR before an LF in the same chunk", `10%\r20%\rdone\n`, []string{"10%\r20%\rdone\n"}},
		{"CR and LF in two chunks", `a\r|\nb\n`, []string{"a\r", "\n", "b\n"}},
		{"empty lines", `\n\na\n\n`, []string{"\n", "\n", "a\n", "\n"}},
		{"no final newline", `a\nb`, []string{"a\n", "b"}},
		{"a line in two chunks", `ab|cd\n`, []string{"abcd\n"}},
		{"nothing", ``, []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			rx, _, err := helper(t, "write:"+c.writes).Spawn()
			if err != nil {
				t.Fatal(err)
			}
			if got := payloads(t, drain(t, rx), EventStdout); !slices.Equal(got, c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestSpawnDeliversEverythingBeforeTheEnd(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which writes to its streams")
	const n = 4000 // about 200 KiB on each stream, more than any pipe holds
	for _, raw := range []bool{false, true} {
		rx, _, err := helper(t, "lines:"+strconv.Itoa(n)).SetRawOut(raw).Spawn()
		if err != nil {
			t.Fatal(err)
		}
		events := drain(t, rx)
		for kind, prefix := range map[CommandEventKind]string{EventStdout: "out", EventStderr: "err"} {
			parts := payloads(t, events, kind)
			if got := strings.Join(parts, ""); got != string(numbered(prefix, n)) {
				t.Fatalf("raw %v: %s has %d bytes, want %d", raw, prefix, len(got), len(numbered(prefix, n)))
			}
			if !raw && len(parts) != n {
				t.Fatalf("%s came in %d lines, want %d", prefix, len(parts), n)
			}
		}
	}
}

// A child that ends at once must not lose what it wrote, however late it is read.
func TestSpawnShortLivedChild(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which writes to its streams")
	for range 10 {
		rx, _, err := helper(t, "both").Spawn()
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
		events := drain(t, rx)
		out, errs := payloads(t, events, EventStdout), payloads(t, events, EventStderr)
		if !slices.Equal(out, []string{"out\n"}) || !slices.Equal(errs, []string{"err\n"}) {
			t.Fatalf("got %s", show(events))
		}
		if code := events[len(events)-1].Terminated.Code; code == nil || *code != 7 {
			t.Fatalf("exit code %v, want 7", code)
		}
	}
}

// The channel holds one event, as upstream, so a child whose reader has stopped waits
// in its write, and killing it then does not hang.
func TestSpawnSlowReaderBlocksTheChildAndKillReturns(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which writes to its streams")
	file := filepath.Join(t.TempDir(), "progress")
	rx, child, err := helper(t, "progress:"+file).Spawn()
	if err != nil {
		t.Fatal(err)
	}
	if cap(rx) != 1 {
		t.Errorf("the channel holds %d events, upstream holds 1", cap(rx))
	}
	count := func() int {
		data, _ := os.ReadFile(file)
		n, _ := strconv.Atoi(string(data))
		return n
	}
	deadline := time.Now().Add(20 * time.Second)
	last, quiet := -1, 0
	for quiet < 5 {
		if time.Now().After(deadline) {
			t.Fatalf("the child is still writing after %d KiB that nobody read", count())
		}
		time.Sleep(100 * time.Millisecond)
		if n := count(); n == last && n > 0 {
			quiet++
		} else {
			last, quiet = n, 0
		}
	}
	// Pipe (at most 64 KiB), reader's buffer (8 KiB), one event on its way and one in the channel.
	if last > 90 {
		t.Errorf("the child wrote %d KiB before it had to wait", last)
	}
	killed := make(chan error, 1)
	go func() { killed <- child.Kill() }()
	select {
	case err := <-killed:
		if err != nil {
			t.Fatalf("Kill: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Kill waits for a reader")
	}
	if n := len(payloads(t, drain(t, rx), EventStdout)); n < last {
		t.Fatalf("got %d lines, the child had written %d", n, last)
	}
}

func TestKillAfterExit(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which ends at once")
	for _, group := range []bool{false, true} {
		rx, child, err := helper(t, "exit:0").SetProcessGroup(group).Spawn()
		if err != nil {
			t.Fatal(err)
		}
		payloads(t, drain(t, rx), EventStdout)
		if err := child.Kill(); err != nil {
			t.Fatalf("group %v: %v", group, err)
		}
	}
}

// nextStdout is the next event, which must be a line of standard output.
func nextStdout(t *testing.T, rx <-chan CommandEvent) string {
	t.Helper()
	select {
	case ev := <-rx:
		if ev.Kind != EventStdout {
			t.Fatalf("got %s, want a line", show([]CommandEvent{ev}))
		}
		return string(ev.Data)
	case <-time.After(20 * time.Second):
		t.Fatal("no output")
		return ""
	}
}

func grandchildPID(t *testing.T, rx <-chan CommandEvent) int {
	t.Helper()
	rest, ok := strings.CutPrefix(nextStdout(t, rx), "CHILD_PID=")
	pid, err := strconv.Atoi(strings.TrimSpace(rest))
	if !ok || err != nil {
		t.Fatalf("no process ID in %q", rest)
	}
	t.Cleanup(func() { killPID(pid) })
	return pid
}

func killPID(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
		_ = p.Release()
	}
}

// A grandchild has the write end of the pipe as well: what it says belongs to the
// output, and Terminated waits for it, although the child is gone.
func TestGrandchildHoldsThePipe(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which writes to its streams")
	rx, child, err := helper(t, "launch:late").Spawn()
	if err != nil {
		t.Fatal(err)
	}
	grandchildPID(t, rx)
	if _, err := child.inner.wait(); err != nil {
		t.Fatal(err)
	}
	if got := payloads(t, drain(t, rx), EventStdout); !slices.Equal(got, []string{"from the grandchild\n"}) {
		t.Fatalf("got %q", got)
	}
}

// Upstream test_pyinstaller_simulation_without_process_group.
func TestKillWithoutProcessGroupLeavesTheGrandchild(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which sleeps")
	rx, child, err := helper(t, "launch-and-wait:sleep").Spawn()
	if err != nil {
		t.Fatal(err)
	}
	pid := grandchildPID(t, rx)
	if err := child.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-rx:
		t.Fatalf("%s although the grandchild holds the pipe", show([]CommandEvent{ev}))
	case <-time.After(500 * time.Millisecond):
	}
	killPID(pid)
	payloads(t, drain(t, rx), EventStdout)
}

// Upstream test_pyinstaller_simulation_with_process_group and
// test_process_group_kill_after_leader_exit. Terminated comes only when the
// grandchild has let go of the pipe, long before it would end by itself.
func TestKillProcessGroup(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which sleeps")
	for _, mode := range []string{"launch-and-wait:sleep", "launch:sleep"} {
		rx, child, err := helper(t, mode).SetProcessGroup(true).Spawn()
		if err != nil {
			t.Fatal(err)
		}
		grandchildPID(t, rx)
		if mode == "launch:sleep" {
			if _, err := child.inner.wait(); err != nil {
				t.Fatal(err)
			}
		}
		if err := child.Kill(); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		select {
		case ev := <-rx:
			if ev.Kind != EventTerminated {
				t.Fatalf("%s: got %s", mode, show([]CommandEvent{ev}))
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: the grandchild is still there", mode)
		}
	}
}

func TestDropKillsOnlyIfAsked(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which sleeps")
	rx, child, err := helper(t, "sleep").KillOnDrop(true).Spawn()
	if err != nil {
		t.Fatal(err)
	}
	child.Drop()
	payloads(t, drain(t, rx), EventStdout)

	rx, child, err = helper(t, "sleep").Spawn()
	if err != nil {
		t.Fatal(err)
	}
	child.Drop()
	select {
	case ev := <-rx:
		t.Fatalf("a dropped child ended: %s", show([]CommandEvent{ev}))
	case <-time.After(300 * time.Millisecond):
	}
	killPID(int(child.PID()))
	payloads(t, drain(t, rx), EventStdout)
}

// Dropping the child is what ends its standard input, as upstream.
func TestWriteAndDrop(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which copies its input")
	rx, child, err := helper(t, "echo").Spawn()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Write([]byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	if got := nextStdout(t, rx); got != "hello\n" {
		t.Fatalf("got %q", got)
	}
	child.Drop()
	payloads(t, drain(t, rx), EventStdout)
}

// CommandChild::kill takes the child by value, so its standard input is closed after it.
func TestKillClosesTheInput(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which sleeps")
	rx, child, err := helper(t, "sleep").Spawn()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := child.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Write after Kill: %v", err)
	}
	payloads(t, drain(t, rx), EventStdout)
}

// commands::spawn removes the child from its list when it has ended, which drops it, and
// sends an event again that the page did not take.
func TestTheEndOfAChildDropsIt(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which writes to its streams")
	rx, child, err := helper(t, "write:a\\n").Spawn()
	if err != nil {
		t.Fatal(err)
	}
	s := &Shell{children: map[uint32]*CommandChild{child.PID(): child}}
	var events []CommandEvent
	refused := false
	s.forward(rx, child.PID(), func(ev CommandEvent) error {
		if !refused {
			refused = true
			return errors.New("the page is busy")
		}
		if held := len(s.children) == 1; held != (ev.Kind != EventTerminated) {
			t.Errorf("child in the list: %v at %s", held, show([]CommandEvent{ev}))
		}
		events = append(events, ev)
		return nil
	})
	if got := payloads(t, events, EventStdout); !slices.Equal(got, []string{"a\n"}) {
		t.Errorf("got %q", got)
	}
	if err := child.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Write after the end: %v", err)
	}
}

// The end of the application kills the children that the pages have left, and only that.
func TestTheEndOfTheApplicationKillsTheChildren(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which sleeps")
	rx, child, err := helper(t, "sleep").Spawn()
	if err != nil {
		t.Fatal(err)
	}
	s := &Shell{children: map[uint32]*CommandChild{child.PID(): child}}
	on := s.plugin().OnEvent
	on(nil, tauri.RunEvent{Runtime: rt.RunEventMainEventsCleared{}})
	if len(s.children) != 1 {
		t.Error("the child is gone before the end")
	}
	on(nil, tauri.RunEvent{Runtime: rt.RunEventExit{}})
	if len(s.children) != 0 {
		t.Error("the child is still in the list")
	}
	select {
	case ev := <-rx:
		if ev.Kind != EventTerminated {
			t.Errorf("got %s", show([]CommandEvent{ev}))
		}
	case <-time.After(20 * time.Second):
		_ = child.Kill()
		t.Error("the child is still running")
	}
}

// Kill returns when the child has ended and not before, here because nobody has waited for it yet.
func TestKillWaitsForTheChild(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which sleeps")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), childEnv+"=sleep")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	child := &CommandChild{inner: &sharedChild{process: cmd.Process}}
	waiting, end := make(chan struct{}), make(chan struct{})
	go child.inner.waitOnce.Do(func() {
		close(waiting)
		<-end
		child.inner.state, child.inner.err = child.inner.process.Wait()
	})
	<-waiting
	killed := make(chan error, 1)
	go func() { killed <- child.Kill() }()
	select {
	case err := <-killed:
		close(end)
		t.Fatalf("Kill did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(end)
	if err := <-killed; err != nil || child.inner.state == nil {
		t.Errorf("Kill: %v, state %v", err, child.inner.state)
	}
}

// Vec<u8> is an array of numbers in JSON, not base64.
func TestRawOutputIsAnArrayOfNumbers(t *testing.T) {
	ev := newJSCommandEvent(CommandEvent{Kind: EventStdout, Data: []byte{0, 13, 10, 255}}, encodingWrapper{raw: true})
	data, err := ev.Payload.(Buffer).MarshalJSON()
	if err != nil || !bytes.Equal(data, []byte("[0,13,10,255]")) {
		t.Fatalf("got %s, %v", data, err)
	}
	data, err = Buffer{IsRaw: true}.MarshalJSON()
	if err != nil || !bytes.Equal(data, []byte("[]")) {
		t.Fatalf("got %s, %v", data, err)
	}
}

func TestBackendSidecarPath(t *testing.T) {
	guitest.Headless(t, "only resolves a path relative to the test executable")
	s := &Shell{}
	exe, pathErr := tauriutils.CurrentExe()
	if runtime.GOOS == "darwin" && errors.Is(pathErr, os.ErrInvalid) {
		// The runner may invoke a test via /var, a symlink to /private/var.
		// Propagate that startup error without falling back to the working directory.
		cmd, err := s.Sidecar("helper")
		if cmd != nil || !errors.Is(err, os.ErrInvalid) || err.Error() != pathErr.Error() {
			t.Fatalf("Sidecar returned %v, %v, want nil, %v", cmd, err, pathErr)
		}
		return
	}
	if pathErr != nil {
		t.Fatal(pathErr)
	}
	dir := filepath.Dir(exe)
	if filepath.Base(dir) == "deps" {
		dir = filepath.Dir(dir)
	}
	want := filepath.Join(dir, "helper")
	if runtime.GOOS == "windows" {
		want += ".exe"
	}
	for _, name := range []string{"helper", "helper.exe"} {
		cmd, err := s.Sidecar(name)
		if err != nil {
			t.Fatal(err)
		}
		if cmd == nil || cmd.program != want {
			t.Fatalf("Sidecar(%q) returned %#v, want program %q", name, cmd, want)
		}
	}
}

func TestBackendOutputAndStatus(t *testing.T) {
	guitest.Headless(t, "only the test executable writes to private pipes")
	s := &Shell{}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Invoke the test helper directly. The test binary can live under
	// /var on macOS, where Tauri correctly refuses to resolve sidecars.
	cmd := s.Command(exe)
	// Keep coverage diagnostics out of the helper's stderr even after EnvClear.
	dir := t.TempDir()
	cmd.Arg("first").Args("another", "two words").CurrentDir(dir)
	out, err := cmd.Env(childEnv, "exit:0").EnvClear().Env("GOCOVERDIR", dir).Env(childEnv, "both").Output()
	if err != nil || string(out.Stdout) != "out\n\n" || string(out.Stderr) != "err\n\n" || out.Status.Code() == nil || *out.Status.Code() != 7 || out.Status.Success() {
		t.Fatal(out, err)
	}
	// The frontend uses std::process::Command::output instead.
	stdout, stderr, code, signal, err := s.Command(exe).Env("GOCOVERDIR", dir).Env(childEnv, "both").execute()
	if err != nil || string(stdout) != "out\n" || string(stderr) != "err\n" || code == nil || *code != 7 || signal != nil {
		t.Fatal(stdout, stderr, code, signal, err)
	}
	for _, tc := range []struct {
		mode string
		raw  bool
		want string
	}{
		{"write:a\\r\\nb\\nlast", false, "a\r\n\nb\n\nlast\n"},
		{"write:\\x00\\xff", true, "\x00\xff\n"},
		{"write:", false, ""},
	} {
		out, err := helper(t, tc.mode).Env("GOCOVERDIR", dir).SetRawOut(tc.raw).Output()
		if err != nil || !out.Status.Success() || string(out.Stdout) != tc.want || len(out.Stderr) != 0 {
			t.Fatal(tc, out, err)
		}
	}
	status, err := helper(t, "lines:4096").Status()
	if err != nil || !status.Success() || status.Code() == nil || *status.Code() != 0 {
		t.Fatal(status, err)
	}
	check := status.Code()
	*check = 1
	if !status.Success() {
		t.Fatal("Code exposed internal state")
	}
	if _, err := s.Command(filepath.Join(t.TempDir(), "absent")).Status(); err == nil {
		t.Fatal("missing program")
	}
	if code := (ExitStatus{}).Code(); code != nil {
		t.Fatal(code)
	}
}

func TestConcurrentKillAndDrop(t *testing.T) {
	guitest.Headless(t, "only the sleeping test helper may be terminated")
	rx, child, err := helper(t, "sleep").KillOnDrop(true).Spawn()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- child.Kill() }()
	child.Drop()
	if err := <-done; err != nil && !errors.Is(err, os.ErrClosed) {
		t.Fatal(err)
	}
	drain(t, rx)
	if err := child.Kill(); !errors.Is(err, os.ErrClosed) {
		t.Fatal(err)
	}
}
