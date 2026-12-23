package proctree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

func start(t *testing.T, ctx context.Context, cmd *exec.Cmd) *Process {
	t.Helper()
	p, err := Start(ctx, cmd)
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
	t.Parallel()
	cmd, childPID := command(t, "parent")
	p := start(t, context.Background(), cmd)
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
	t.Parallel()
	cmd, childPID := command(t, "parent")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- Run(ctx, cmd) }()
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

func TestStartReportsAnError(t *testing.T) {
	t.Parallel()
	cmd := exec.Command(os.Args[0])
	cmd.Dir = filepath.Join(t.TempDir(), "missing")
	if _, err := Start(context.Background(), cmd); err == nil {
		t.Error("Start reported no error")
	}
}
