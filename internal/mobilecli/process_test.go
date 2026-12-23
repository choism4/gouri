// SPDX-License-Identifier: Apache-2.0 OR MIT

package mobilecli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
)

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

func TestDefaultHookProcessWithProctreeHost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test script uses /bin/sh")
	}
	var out, errBuf bytes.Buffer
	cmd := helpers.HookCommand("linux", "echo hello && echo warn >&2", t.TempDir(), "aarch64-linux-android", "1.0", true)
	stop, err := defaultHookProcess(context.Background(), util.Host{}, cmd, true, &out, &errBuf)
	if err != nil || stop != nil {
		t.Fatalf("proctree wait=true: stop=%v err=%v", stop != nil, err)
	}
	if !strings.Contains(out.String(), "hello") || !strings.Contains(errBuf.String(), "warn") {
		t.Fatalf("output mismatch: stdout=%q stderr=%q", out.String(), errBuf.String())
	}

	// Non-zero exit maps to *util.ExitError.
	failCmd := helpers.HookCommand("linux", "exit 9", t.TempDir(), "aarch64-linux-android", "1.0", true)
	_, err = defaultHookProcess(context.Background(), util.Host{}, failCmd, true, &out, &errBuf)
	var exitErr *util.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode != 9 {
		t.Fatalf("expected ExitError(9), got %v", err)
	}

	// Background hook starts with proctree.Start and keeps stdin pipe open
	// (child exits immediately on EOF, so staying alive proves stdin is open).
	var bgOut, bgErr syncBuffer
	bgCmd := helpers.HookCommand("linux", "cat; echo EOF_SEEN", t.TempDir(), "aarch64-linux-android", "1.0", true)
	start := time.Now()
	stop, err = defaultHookProcess(context.Background(), util.Host{}, bgCmd, false, &bgOut, &bgErr)
	if err != nil || stop == nil {
		t.Fatalf("proctree wait=false: stopNil=%v err=%v", stop == nil, err)
	}
	time.Sleep(150 * time.Millisecond)
	if strings.Contains(bgOut.String(), "EOF_SEEN") {
		stop()
		t.Fatalf("background hook saw immediate EOF on stdin (output=%q)", bgOut.String())
	}
	stop()
	stop() // idempotent
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("stop took too long: %s", elapsed)
	}
}

func TestDefaultHookProcessWaitInheritsStdin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test script uses /bin/sh")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	origStdin := os.Stdin
	os.Stdin = r
	defer func() {
		os.Stdin = origStdin
		_ = r.Close()
	}()
	if _, err := w.WriteString("from-parent-stdin\n"); err != nil {
		_ = w.Close()
		t.Fatal(err)
	}
	_ = w.Close()

	var out, errBuf bytes.Buffer
	cmd := helpers.HookCommand("linux", "cat", t.TempDir(), "aarch64-linux-android", "1.0", true)
	stop, err := defaultHookProcess(context.Background(), util.Host{}, cmd, true, &out, &errBuf)
	if err != nil || stop != nil {
		t.Fatalf("proctree RunForeground wait=true: stopNil=%v err=%v", stop == nil, err)
	}
	if strings.TrimSpace(out.String()) != "from-parent-stdin" {
		t.Fatalf("wait=true hook stdout = %q, want %q", out.String(), "from-parent-stdin")
	}
}

func TestAcquireAndroidLockReleasesOnClose(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "sub", "lock.android")
	var diag bytes.Buffer
	acq := acquireAndroidLock(&diag)
	release, err := acq(lockPath)
	if err != nil {
		t.Fatalf("acquireAndroidLock: %v", err)
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("lock file not created: %v", err)
	}
	release()
	// Immediately re-acquirable without contention log.
	release2, err := acq(lockPath)
	if err != nil {
		t.Fatalf("re-acquireAndroidLock: %v", err)
	}
	release2()
	if diag.Len() != 0 {
		t.Fatalf("unexpected contention log after release: %q", diag.String())
	}
}
