package proctree

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// TestMain is also the program that the tests run: PROCTREE_TEST says what it does.
func TestMain(m *testing.M) {
	child := func(out bool) {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "PROCTREE_TEST=sleep")
		if out {
			cmd.Stdout = os.Stdout
			leave(cmd)
		}
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(9)
		}
	}
	switch os.Getenv("PROCTREE_TEST") {
	case "":
		os.Exit(m.Run())
	case "sleep":
		file := os.Getenv("PROCTREE_PID")
		if os.WriteFile(file+".new", []byte(strconv.Itoa(os.Getpid())), 0o600) != nil || os.Rename(file+".new", file) != nil {
			os.Exit(9)
		}
		time.Sleep(30 * time.Second)
	case "parent": // waits beside its child
		child(false)
		time.Sleep(30 * time.Second)
	case "left": // ends before its child
		child(false)
	case "outside": // the child leaves the tree and holds the output
		child(true)
		time.Sleep(30 * time.Second)
	case "left holding the output":
		child(true)
	case "line":
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		fmt.Print(line)
	case "all input":
		_, _ = io.Copy(os.Stdout, os.Stdin)
		fmt.Print("end")
	case "leave on input":
		_, _ = io.Copy(io.Discard, os.Stdin)
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "PROCTREE_TEST=nothing")
		leave(cmd)
		if err := cmd.Run(); err != nil {
			fmt.Print(err)
			os.Exit(9)
		}
	case "output":
		fmt.Print("one\r\ntwo\x00")
		fmt.Fprint(os.Stderr, "three")
		os.Exit(3)
	case "gouri": // ends without stopping anything
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "PROCTREE_TEST=parent")
		if _, err := Start(context.Background(), cmd); err != nil {
			os.Exit(9)
		}
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(os.Getenv("PROCTREE_PID")); err == nil {
				break
			}
		}
	}
	os.Exit(0)
}

// command has the test program do what is asked. childPID waits for the process it starts, and
// the end of the test ends that.
func command(t *testing.T, what string) (cmd *exec.Cmd, childPID func() int) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pid")
	cmd = exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "PROCTREE_TEST="+what, "PROCTREE_PID="+file)
	return cmd, func() int {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if text, err := os.ReadFile(file); err == nil {
				pid, err := strconv.Atoi(string(text))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if p, err := os.FindProcess(pid); err == nil {
						_ = p.Kill()
					}
					ended(pid)
				})
				return pid
			}
		}
		t.Fatal("the command started no process")
		return 0
	}
}

// modes are the two ways to start a command.
var modes = map[string]func(context.Context, *exec.Cmd) (*Process, error){"background": Start, "foreground": StartForeground}

func start(t *testing.T, ctx context.Context, cmd *exec.Cmd) *Process {
	t.Helper()
	return startAs(t, "background", ctx, cmd)
}

func startAs(t *testing.T, mode string, ctx context.Context, cmd *exec.Cmd) *Process {
	t.Helper()
	p, err := modes[mode](ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Stop)
	if p.NoJob != nil {
		t.Fatal(p.NoJob)
	}
	return p
}

// ended waits up to two seconds for the end of a process.
func ended(pid int) bool {
	for range 200 {
		if !alive(pid) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func TestStopEndsTheTree(t *testing.T) {
	for mode := range modes {
		t.Run(mode, func(t *testing.T) { testStopEndsTheTree(t, mode) })
	}
}

func testStopEndsTheTree(t *testing.T, mode string) {
	t.Parallel()
	cmd, childPID := command(t, "parent")
	p := startAs(t, mode, context.Background(), cmd)
	pid := childPID()
	begin := time.Now()
	p.Stop()
	if took := time.Since(begin); took > 2*time.Second {
		t.Errorf("Stop took %s", took)
	}
	if !ended(pid) {
		t.Error("the child lives on")
	}
	if p.Wait() == nil {
		t.Error("a stopped command ended without an error")
	}
	p.Stop() // again
}

func TestContextEndsTheTree(t *testing.T) {
	t.Run("background", func(t *testing.T) { testContextEndsTheTree(t, Run) })
	t.Run("foreground", func(t *testing.T) { testContextEndsTheTree(t, RunForeground) })
}

func testContextEndsTheTree(t *testing.T, run func(context.Context, *exec.Cmd) error) {
	t.Parallel()
	cmd, childPID := command(t, "parent")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- run(ctx, cmd) }()
	pid := childPID()
	cancel()
	select {
	case err := <-result:
		if err == nil {
			t.Error("a stopped command ended without an error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return")
	}
	if !ended(pid) {
		t.Error("the child lives on")
	}
	if _, err := Start(ctx, exec.Command(os.Args[0])); !errors.Is(err, context.Canceled) {
		t.Errorf("Start after the end of the context: %v", err)
	}
}

// A hook with "wait" may start a server and end.
func TestRunKeepsWhatIsLeft(t *testing.T) {
	t.Parallel()
	cmd, childPID := command(t, "left")
	if err := Run(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	pid := childPID()
	time.Sleep(300 * time.Millisecond)
	if !alive(pid) {
		t.Error("the process that the command left has ended")
	}
}

func TestStopAfterTheEnd(t *testing.T) {
	t.Parallel()
	cmd, childPID := command(t, "left")
	p := start(t, context.Background(), cmd)
	pid := childPID()
	<-p.Done()
	if err := p.Wait(); err != nil {
		t.Fatal(err)
	}
	p.Stop()
	if runtime.GOOS == "windows" {
		if !ended(pid) {
			t.Error("the job did not end what the command left")
		}
	} else if time.Sleep(300 * time.Millisecond); !alive(pid) {
		t.Error("Stop used the number of a group whose leader has ended")
	}
}

// A process outside the tree holds the pipe of the output.
func TestStopDoesNotWaitForOutputForEver(t *testing.T) {
	t.Parallel()
	cmd, childPID := command(t, "outside")
	var out bytes.Buffer
	cmd.Stdout = &out
	p := start(t, context.Background(), cmd)
	pid := childPID()
	begin := time.Now()
	p.Stop()
	if took := time.Since(begin); took > grace+afterGrace+2*time.Second {
		t.Errorf("Stop took %s", took)
	}
	if err := p.Wait(); !errors.Is(err, exec.ErrWaitDelay) {
		t.Errorf("Wait: %v", err)
	}
	if !alive(pid) {
		t.Error("the process did not leave the tree")
	}
}

func TestWaitDelayLimitsTheOutput(t *testing.T) {
	t.Parallel()
	cmd, childPID := command(t, "left holding the output")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.WaitDelay = 200 * time.Millisecond
	if err := Run(context.Background(), cmd); !errors.Is(err, exec.ErrWaitDelay) {
		t.Errorf("Run: %v", err)
	}
	if !alive(childPID()) {
		t.Error("the process that the command left has ended")
	}
}

func TestOutputAndExitCode(t *testing.T) {
	t.Parallel()
	cmd, _ := command(t, "output")
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := Run(context.Background(), cmd)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("Run: %v", err)
	}
	if out.String() != "one\r\ntwo\x00" || errs.String() != "three" {
		t.Errorf("output %q and %q", out.String(), errs.String())
	}
}

func TestNothingEndsAfterRelease(t *testing.T) {
	t.Parallel()
	cmd, childPID := command(t, "parent")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := start(t, ctx, cmd)
	pid := childPID()
	p.Release()
	cancel()
	begin := time.Now()
	p.Stop()
	if took := time.Since(begin); took > time.Second {
		t.Errorf("Stop took %s", took)
	}
	time.Sleep(300 * time.Millisecond)
	if !alive(pid) || !alive(cmd.Process.Pid) {
		t.Error("the tree has ended")
	}
	_ = cmd.Process.Kill()
	<-p.Done()
	if err := p.Wait(); errors.Is(err, context.Canceled) {
		t.Errorf("Wait: %v", err)
	}
}

func TestInput(t *testing.T) {
	t.Parallel()
	for mode := range modes {
		// The input stays open: the command must not need its end.
		cmd, _ := command(t, "line")
		var out bytes.Buffer
		cmd.Stdout = &out
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		p := startAs(t, mode, context.Background(), cmd)
		if _, err := io.WriteString(in, "yes\nno\n"); err != nil {
			t.Error(err)
		}
		if err := p.Wait(); err != nil || out.String() != "yes\n" {
			t.Errorf("%s, a line: %q, %v", mode, out.String(), err)
		}

		cmd, _ = command(t, "all input")
		out.Reset()
		cmd.Stdout = &out
		if in, err = cmd.StdinPipe(); err != nil {
			t.Fatal(err)
		}
		p = startAs(t, mode, context.Background(), cmd)
		select {
		case <-p.Done():
			t.Errorf("%s: it ended before its input", mode)
		case <-time.After(300 * time.Millisecond):
		}
		_ = in.Close()
		if err := p.Wait(); err != nil || out.String() != "end" {
			t.Errorf("%s, the end of the input: %q, %v", mode, out.String(), err)
		}

		// Without an input, as when gouri was started with it closed.
		cmd, _ = command(t, "all input")
		out.Reset()
		cmd.Stdout = &out
		closed, err := os.Open(os.Args[0])
		if err != nil {
			t.Fatal(err)
		}
		_ = closed.Close()
		cmd.Stdin = closed
		if err := startAs(t, mode, context.Background(), cmd).Wait(); err != nil || out.String() != "end" {
			t.Errorf("%s, a closed input: %q, %v", mode, out.String(), err)
		}
	}
}

func TestStartReportsAnError(t *testing.T) {
	t.Parallel()
	cmd := exec.Command(os.Args[0])
	cmd.Dir = filepath.Join(t.TempDir(), "missing")
	if _, err := Start(context.Background(), cmd); err == nil {
		t.Error("Start reported no error")
	}
}
