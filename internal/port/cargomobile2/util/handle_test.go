// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package util

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestNewHandleWaitsOnRequest(t *testing.T) {
	var waits, kills atomic.Int32
	end := make(chan struct{})
	h := NewHandle(func() error { kills.Add(1); return nil }, func() (CommandOutput, error) {
		waits.Add(1)
		<-end
		return CommandOutput{ExitCode: 3}, nil
	})
	if err := h.Kill(); err != nil || kills.Load() != 1 {
		t.Fatalf("kill: %v, %d calls", err, kills.Load())
	}
	time.Sleep(10 * time.Millisecond)
	if waits.Load() != 0 {
		t.Fatal("reaped the child before anyone waited for it")
	}
	if out, err := h.WaitTimeout(time.Millisecond); out != nil || err != nil {
		t.Fatalf("WaitTimeout: %v, %v", out, err)
	}
	close(end)
	<-h.Done()
	for range 2 {
		if out, err := h.Wait(); err != nil || out.ExitCode != 3 {
			t.Fatalf("Wait: %+v, %v", out, err)
		}
	}
	if waits.Load() != 1 {
		t.Fatalf("%d calls of wait", waits.Load())
	}
}
