//go:build windows

package plugin

import (
	"context"
	"fmt"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
)

// writeSecret places the ExcludeClipboardContentFromMonitorProcessing format
// next to the text, like arboard's exclude_from_monitoring, and clear
// empties the clipboard.
func TestWindowsClipboardWriteSecretAndClear(t *testing.T) {
	guitest.Require(t)
	b := &windowsClipboardBackend{}
	ctx := context.Background()
	if err := b.WriteSecret(ctx, "secret probe"); err != nil {
		t.Fatalf("WriteSecret: %v", err)
	}
	if got, err := b.ReadText(ctx); err != nil || got != "secret probe" {
		t.Fatalf("ReadText after WriteSecret = %q, %v", got, err)
	}
	name, _ := syscall.UTF16PtrFromString("ExcludeClipboardContentFromMonitorProcessing")
	format, _, _ := procRegisterClipboardFmtW.Call(uintptr(unsafe.Pointer(name)))
	if ok, _, _ := procIsClipboardFormatAvl.Call(format); ok == 0 {
		t.Fatal("WriteSecret did not add the monitoring exclusion format")
	}
	if err := b.WriteText(ctx, "plain"); err != nil {
		t.Fatal(err)
	}
	if ok, _, _ := procIsClipboardFormatAvl.Call(format); ok != 0 {
		t.Fatal("WriteText kept the monitoring exclusion format")
	}
	if err := b.Clear(ctx); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if ok, _, _ := procIsClipboardFormatAvl.Call(cfUnicodeText); ok != 0 {
		t.Fatal("text is still on the clipboard after Clear")
	}
}

// Regression: the clipboard was opened, filled and closed without keeping the goroutine on
// its thread. When Go moved it in between, the write failed with "Thread does not have a
// clipboard open", and the clipboard stayed open for every program.
func TestWindowsClipboardStaysOnItsThread(t *testing.T) {
	guitest.Require(t)
	// Other goroutines that want to run make Go move the one that comes back from a call.
	stop := make(chan struct{})
	defer close(stop)
	for range 4 * runtime.GOMAXPROCS(0) {
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
					_ = syscall.Getpid()
					runtime.Gosched()
				}
			}
		}()
	}
	b := &windowsClipboardBackend{}
	ctx := context.Background()
	failed := 0
	var first error
	for i := range 500 {
		want := fmt.Sprintf("text %d", i)
		err := b.WriteText(ctx, want)
		if err == nil {
			var got string
			if got, err = b.ReadText(ctx); err == nil && got != want {
				err = fmt.Errorf("read %q, want %q", got, want)
			}
		}
		if err != nil {
			if failed++; first == nil {
				first = err
			}
		}
	}
	if failed != 0 {
		t.Fatalf("%d of 500 rounds failed, the first with: %v", failed, first)
	}
}
