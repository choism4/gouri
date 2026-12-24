package desktopadapter

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
)

func TestFinishedForwardsRefusedWithoutBookkeeping(t *testing.T) {
	var events []core.DownloadEvent
	var answer core.DownloadDecision
	app := &App{opts: Options{
		Hooks: NewHooks(Callbacks{OnDownload: func(e core.DownloadEvent) core.DownloadDecision {
			events = append(events, e)
			return answer
		}}),
	}}
	v := &browser{
		app:    app,
		view:   func() *tauri.Webview { return nil },
		making: &NativeWindow{label: "main"},
	}
	u, err := url.Parse("https://example.org/file.zip")
	if err != nil {
		t.Fatal(err)
	}
	answer = core.DownloadDecision{Cancel: true}
	if v.requested(tauriruntime.DownloadEventRequested{URL: u}) {
		t.Fatal("refused download allowed")
	}
	if len(v.downloads) != 0 {
		t.Fatalf("refused download entered bookkeeping: %d", len(v.downloads))
	}
	v.finished(tauriruntime.DownloadEventFinished{URL: u, Success: false})
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2: %+v", len(events), events)
	}
	got := events[1]
	if got.Kind != core.DownloadFinished || got.Success || got.DestinationPath != "" || got.URL != u.String() || got.Error != "download failed" {
		t.Fatalf("unexpected finished event: %+v", got)
	}
}

func TestTakeDownloadMatchesPathOrFIFO(t *testing.T) {
	v := &browser{}
	const u = "https://example.org/same.zip"
	d1 := &download{url: u, suggested: "one.zip", path: "/tmp/one.zip"}
	d2 := &download{url: u, suggested: "two.zip", path: "/tmp/two.zip"}
	d3 := &download{url: u, suggested: "one-again.zip", path: "/tmp/one.zip"}
	d4 := &download{url: u, suggested: "", path: ""}
	v.downloads = []*download{d1, d2, d3, d4}

	// An end for a different non-empty path leaves all entries untouched.
	if got := v.takeDownload(u, "/tmp/other.zip"); got != nil {
		// d4 has empty path, so it is the only one that can match when no exact path matches.
		if got != d4 {
			t.Fatalf("matched %+v for /tmp/other.zip, want empty-path entry", got)
		}
	} else {
		t.Fatal("expected empty-path entry to match")
	}
	// Now every remaining entry has a non-empty path; an unknown path leaves all of them untouched.
	if got := v.takeDownload(u, "/tmp/other.zip"); got != nil {
		t.Fatalf("unexpected match for non-matching path: %+v", got)
	}
	if len(v.downloads) != 3 {
		t.Fatalf("got %d pending downloads, want 3", len(v.downloads))
	}
	// Exact path matches d2 even though d1 is older.
	if got := v.takeDownload(u, "/tmp/two.zip"); got != d2 {
		t.Fatalf("got %+v, want d2", got)
	}
	// Two entries share /tmp/one.zip: taken in the order in which they started (FIFO).
	if got := v.takeDownload(u, "/tmp/one.zip"); got != d1 {
		t.Fatalf("got %+v, want d1 first", got)
	}
	if got := v.takeDownload(u, "/tmp/one.zip"); got != d3 {
		t.Fatalf("got %+v, want d3 second", got)
	}
	if len(v.downloads) != 0 {
		t.Fatalf("expected empty downloads slice, got %d", len(v.downloads))
	}
	// With no path from the engine, two entries for the same URL are taken FIFO.
	a := &download{url: u, path: "/tmp/a.zip"}
	b := &download{url: u, path: "/tmp/b.zip"}
	v.downloads = []*download{a, b}
	if got := v.takeDownload(u, ""); got != a {
		t.Fatalf("got %+v, want a first", got)
	}
	if got := v.takeDownload(u, ""); got != b {
		t.Fatalf("got %+v, want b second", got)
	}
}
