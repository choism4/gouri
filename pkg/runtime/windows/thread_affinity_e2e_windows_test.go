//go:build windows

package windows

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

// Regression: nothing pinned the main goroutine to an OS thread, so an app that
// created its window in main() and then called Run could run the message loop on
// a different thread from the window. Win32 delivers a window's messages only to
// its creating thread, so the app froze (no input, Quit never returned). Run now
// refuses to start on the wrong thread instead of hanging.
func TestE2ERunOnWrongThreadReturnsError(t *testing.T) {
	guitest.Require(t)
	// Not t.TempDir: the WebView2 browser process can still hold files in the
	// profile when the test returns, and TempDir fails the test on cleanup.
	dir, err := os.MkdirTemp("", "gouri-wv2-affinity-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() {
		go func() {
			time.Sleep(3 * time.Second)
			_ = os.RemoveAll(dir)
		}()
	})
	app, err := NewApp(WithUserDataFolder(dir))
	if err != nil {
		t.Fatal(err)
	}

	created := make(chan error, 1)
	release := make(chan struct{})
	ownerDone := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		_, cErr := app.CreateWindow(core.WindowOptions{Label: "affinity", Width: 320, Height: 200})
		created <- cErr
		if cErr != nil {
			return
		}
		<-release
		ownerDone <- app.Run() // the owning thread runs the loop and is quit below
	}()
	if err := <-created; err != nil {
		t.Fatalf("CreateWindow: %v", err)
	}

	wrong := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		wrong <- app.Run()
	}()
	select {
	case err := <-wrong:
		if err == nil || !strings.Contains(err.Error(), "Run must be called on the OS thread") {
			t.Fatalf("Run on another thread = %v, want the thread-affinity error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run on a thread that does not own the window hung instead of returning an error")
	}

	close(release)
	deadline := time.Now().Add(10 * time.Second)
	for !app.running.Load() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	app.Quit()
	select {
	case err := <-ownerDone:
		if err != nil {
			t.Fatalf("Run on the owning thread: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Run on the owning thread did not return after Quit")
	}
}
