//go:build windows

package plugin

import (
	"context"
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
