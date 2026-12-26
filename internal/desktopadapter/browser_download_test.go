package desktopadapter

import (
	"io"
	"log/slog"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
)

// OnDownload decides what may reach the disk. Without its answer nothing does.
func TestADownloadHookThatPanicsRefuses(t *testing.T) {
	address, err := url.Parse("https://example.org/program.exe")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		hook func(core.DownloadEvent) core.DownloadDecision
		want bool
	}{
		"panics":       {func(core.DownloadEvent) core.DownloadDecision { panic("a fault") }, false},
		"allows":       {func(core.DownloadEvent) core.DownloadDecision { return core.DownloadDecision{} }, true},
		"refuses":      {func(core.DownloadEvent) core.DownloadDecision { return core.DownloadDecision{Cancel: true} }, false},
		"is not there": {nil, true},
	} {
		app := &App{opts: Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Hooks: NewHooks(Callbacks{OnDownload: c.hook})}}
		v := &browser{app: app, view: func() *tauri.Webview { return nil }, making: &NativeWindow{label: "main"}}
		if got := v.requested(tauriruntime.DownloadEventRequested{URL: address}); got != c.want {
			t.Errorf("a hook that %s: allowed = %v", name, got)
		}
	}
}
