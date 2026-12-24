package desktopadapter

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
)

func TestReportsCancelledDefaultsToRuntimeGOOS(t *testing.T) {
	v := &browser{app: &App{}}
	want := runtime.GOOS != "darwin" && runtime.GOOS != "ios"
	if got := v.reportsCancelled(); got != want {
		t.Fatalf("reportsCancelled() with empty Settings.GOOS = %v, want %v (runtime.GOOS=%s)", got, want, runtime.GOOS)
	}
	v.app.opts.Settings.GOOS = "darwin"
	if v.reportsCancelled() {
		t.Fatal("darwin must return false")
	}
	v.app.opts.Settings.GOOS = "ios"
	if v.reportsCancelled() {
		t.Fatal("ios must return false")
	}
	v.app.opts.Settings.GOOS = "windows"
	if !v.reportsCancelled() {
		t.Fatal("windows must return true")
	}
	v.app.opts.Settings.GOOS = "linux"
	if !v.reportsCancelled() {
		t.Fatal("linux must return true")
	}
}

func TestCancelledDownloadsBounded(t *testing.T) {
	app := &App{opts: Options{
		Settings: Settings{GOOS: "linux"},
		Hooks: NewHooks(Callbacks{OnDownload: func(core.DownloadEvent) core.DownloadDecision {
			return core.DownloadDecision{Cancel: true}
		}}),
	}}
	v := &browser{
		app:    app,
		view:   func() *tauri.Webview { return nil },
		making: &NativeWindow{label: "main"},
	}
	for i := range maxPendingCancelledDownloads + 50 {
		u, err := url.Parse(fmt.Sprintf("https://example.org/file-%d.zip", i))
		if err != nil {
			t.Fatal(err)
		}
		if v.requested(tauriruntime.DownloadEventRequested{URL: u}) {
			t.Fatalf("download %d should have been cancelled", i)
		}
	}
	if v.cancelledCount != maxPendingCancelledDownloads || len(v.cancelled) != maxPendingCancelledDownloads {
		t.Fatalf("cancelled map grew past cap: count=%d len=%d cap=%d", v.cancelledCount, len(v.cancelled), maxPendingCancelledDownloads)
	}
	// Completing one tracked cancelled download frees its slot.
	first, _ := url.Parse("https://example.org/file-0.zip")
	v.finished(tauriruntime.DownloadEventFinished{URL: first, Success: false})
	if v.cancelledCount != maxPendingCancelledDownloads-1 {
		t.Fatalf("cancelledCount after finish = %d, want %d", v.cancelledCount, maxPendingCancelledDownloads-1)
	}
	if _, exists := v.cancelled[first.String()]; exists {
		t.Fatal("zero-count cancelled entry was not deleted")
	}
}
