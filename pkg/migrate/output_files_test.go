package migrate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// runOutputFiles runs cmd with regular temp files for stdout and stderr so
// grandchildren that inherit the output descriptors cannot block cmd.Wait
// behind a pipe and trigger WaitDelay expired before I/O complete.
//
// What the application has left running is ended before the output is read and before the caller
// removes the directories that it used. If that takes longer than the limit, the error names it.
func runOutputFiles(t *testing.T, cmd *exec.Cmd) (stdout, stderr []byte, err error) {
	t.Helper()
	dir := t.TempDir()
	outFile, err := os.CreateTemp(dir, "stdout-*")
	if err != nil {
		return nil, nil, err
	}
	errFile, err := os.CreateTemp(dir, "stderr-*")
	if err != nil {
		_ = outFile.Close()
		return nil, nil, err
	}
	cmd.Stdout = outFile
	cmd.Stderr = errFile
	end := trackStarted(cmd)
	runErr := cmd.Run()
	endErr := end(10 * time.Second)
	_ = outFile.Close()
	_ = errFile.Close()
	stdout, readOutErr := os.ReadFile(outFile.Name())
	stderr, readErrErr := os.ReadFile(errFile.Name())
	if runErr != nil || endErr != nil {
		return stdout, stderr, errors.Join(runErr, endErr)
	}
	if readOutErr != nil {
		return stdout, stderr, readOutErr
	}
	return stdout, stderr, readErrErr
}

// TestOutputFilesHelperProcess is re-executed by TestRunOutputFilesWithLeakedChild.
func TestOutputFilesHelperProcess(t *testing.T) {
	mode := os.Getenv("GOURI_TEST_OUTPUT_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "parent":
		child := exec.Command(os.Args[0], "-test.run=^TestOutputFilesHelperProcess$")
		child.Env = append(os.Environ(), "GOURI_TEST_OUTPUT_HELPER=child")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Println("PARENT_OK")
		fmt.Fprintln(os.Stderr, "PARENT_ERR")
		code, _ := strconv.Atoi(os.Getenv("GOURI_TEST_OUTPUT_EXIT"))
		os.Exit(code)
	case "child":
		time.Sleep(600 * time.Millisecond)
		os.Exit(0)
	}
}

func TestRunOutputFilesWithLeakedChild(t *testing.T) {
	newCmd := func(ctx context.Context, exitCode int) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOutputFilesHelperProcess$")
		cmd.Env = append(os.Environ(),
			"GOURI_TEST_OUTPUT_HELPER=parent",
			"GOURI_TEST_OUTPUT_EXIT="+strconv.Itoa(exitCode),
		)
		cmd.WaitDelay = 150 * time.Millisecond
		return cmd
	}

	// Prove the pipe pattern fails with WaitDelay expired before I/O complete
	// when a grandchild holds stdout/stderr open longer than WaitDelay.
	ctx1, cancel1 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel1()
	_, pipeErr := newCmd(ctx1, 0).Output()
	if !errors.Is(pipeErr, exec.ErrWaitDelay) {
		t.Fatalf("expected pipe Output() to fail with exec.ErrWaitDelay, got %v", pipeErr)
	}

	// The same helper with file-backed output succeeds promptly and captures both streams.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	stdout, stderr, err := runOutputFiles(t, newCmd(ctx2, 0))
	if err != nil {
		t.Fatalf("runOutputFiles failed: %v\nstdout=%s\nstderr=%s", err, stdout, stderr)
	}
	if !strings.Contains(string(stdout), "PARENT_OK") || !strings.Contains(string(stderr), "PARENT_ERR") {
		t.Fatalf("unexpected output: stdout=%q stderr=%q", stdout, stderr)
	}

	// Non-zero exit codes must remain strict.
	ctx3, cancel3 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel3()
	_, _, err = runOutputFiles(t, newCmd(ctx3, 7))
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 7 {
		t.Fatalf("expected exit code 7, got %v", err)
	}

	// Let the short-lived helper grandchildren exit before TempDir cleanup on Windows.
	time.Sleep(700 * time.Millisecond)
}
