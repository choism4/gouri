package desktopcontract

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

func TestBrowserWaitWaitsForEvent(t *testing.T) {
	b, err := NewBrowser(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.server.Close()

	// Record everything up to "ask main /gone", then a second "ask main /gone"
	// before "failed main /gone" arrives.
	n := slices.Index(BrowserTrace, "failed main /gone")
	b.trace = slices.Clone(BrowserTrace[:n])
	b.note("ask main /gone")

	done := make(chan error, 1)
	go func() {
		done <- b.wait("failed main /gone")
	}()

	select {
	case err := <-done:
		t.Fatalf("wait returned early before failed main /gone (err=%v, trace=%q)", err, b.trace)
	case <-time.After(60 * time.Millisecond):
	}

	b.note("failed main /gone")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("wait returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("wait did not return after failed main /gone")
	}
}

func TestBrowserPlayAutoReload(t *testing.T) {
	cases := []struct {
		name         string
		sendFinished bool
	}{
		// Recorded in CI job 163647620119: ask, started, ask, finished, (+ failed later)
		{name: "ask_started_ask_finished_failed", sendFinished: true},
		// Recorded in CI job 163158753367: ask, started, ask, (+ failed later)
		{name: "ask_started_ask_failed", sendFinished: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			b, err := NewBrowser(dir)
			if err != nil {
				t.Fatal(err)
			}

			actions := make(chan func(), 16)
			quit := make(chan struct{})
			closeOnce := func(f func()) {
				select {
				case actions <- f:
				case <-quit:
				}
			}

			send := func(f func()) {
				done := make(chan struct{})
				closeOnce(func() {
					f()
					close(done)
				})
				<-done
			}

			var closes int
			app := BrowserApp{
				Create: func(o core.WindowOptions) (func(string) error, error) {
					go func() {
						send(func() {
							b.Navigation(core.NavigationRequest{WindowLabel: "main", URL: o.URL, IsMainFrame: true})
							b.PageLoad(core.PageLoadEvent{WindowLabel: "main", URL: o.URL, Event: core.PageLoadStarted})
							b.PageLoad(core.PageLoadEvent{WindowLabel: "main", URL: o.URL, Event: core.PageLoadFinished})
						})
					}()
					return func(raw string) error {
						go func() {
							path := b.path(raw)
							switch path {
							case "/refused":
								send(func() {
									b.Navigation(core.NavigationRequest{WindowLabel: "main", URL: raw, IsMainFrame: true})
								})
							case "/file":
								send(func() {
									b.Navigation(core.NavigationRequest{WindowLabel: "main", URL: raw, IsMainFrame: true})
									b.Download(core.DownloadEvent{Kind: core.DownloadRequested, WindowLabel: "main", URL: raw, SuggestedFilename: "file.txt"})
									if err := os.MkdirAll(filepath.Dir(b.saved()), 0o755); err != nil {
										t.Errorf("mkdir: %v", err)
									}
									if err := os.WriteFile(b.saved(), []byte(browserFile), 0o644); err != nil {
										t.Errorf("write saved file: %v", err)
									}
									b.Download(core.DownloadEvent{Kind: core.DownloadFinished, WindowLabel: "main", URL: raw, DestinationPath: b.saved(), Success: true})
								})
							case "/unwanted":
								send(func() {
									b.Navigation(core.NavigationRequest{WindowLabel: "main", URL: raw, IsMainFrame: true})
									b.Download(core.DownloadEvent{Kind: core.DownloadRequested, WindowLabel: "main", URL: raw, SuggestedFilename: "unwanted.txt"})
								})
							case "/gone":
								send(func() {
									b.Navigation(core.NavigationRequest{WindowLabel: "main", URL: raw, IsMainFrame: true})
									b.PageLoad(core.PageLoadEvent{WindowLabel: "main", URL: raw, Event: core.PageLoadStarted})
									b.Navigation(core.NavigationRequest{WindowLabel: "main", URL: raw, IsMainFrame: true})
								})
								select {
								case <-time.After(60 * time.Millisecond):
									send(func() {
										if tc.sendFinished {
											b.PageLoad(core.PageLoadEvent{WindowLabel: "main", URL: raw, Event: core.PageLoadFinished})
										}
										b.PageLoad(core.PageLoadEvent{WindowLabel: "main", URL: raw, Event: core.PageLoadFailed, Error: "webview2 error status 0"})
									})
								case <-quit:
								}
							default:
								t.Errorf("unexpected url %q (method=%s)", raw, http.MethodGet)
							}
						}()
						return nil
					}, nil
				},
				Ask: func(label string) error {
					closes++
					if b.CloseRequested(label) {
						b.Destroyed(label)
						close(quit)
					}
					return nil
				},
				Sync: func(f func()) { send(f) },
				Quit: func() {
					select {
					case <-quit:
					default:
						close(quit)
					}
				},
				Run: func() error {
					for {
						select {
						case f := <-actions:
							f()
						case <-quit:
							return nil
						}
					}
				},
			}

			if err := b.Play(app); err != nil {
				t.Fatalf("Play failed: %v", err)
			}
			if closes != 2 {
				t.Fatalf("expected 2 close requests, got %d", closes)
			}
		})
	}
}

func TestMatchesBrowserTrace(t *testing.T) {
	failIdx := slices.Index(BrowserTrace, "failed main /gone")
	withExtra := func(at int, extra ...string) []string {
		out := slices.Clone(BrowserTrace[:at])
		out = append(out, extra...)
		out = append(out, BrowserTrace[at:]...)
		return out
	}
	withoutFailed := func(extra ...string) []string {
		out := slices.Clone(BrowserTrace[:failIdx])
		out = append(out, extra...)
		out = append(out, BrowserTrace[failIdx+1:]...)
		return out
	}

	cases := []struct {
		name string
		got  []string
		want bool
	}{
		{name: "exact", got: BrowserTrace, want: true},
		{name: "repeated_gone_ask_with_failed", got: withExtra(failIdx, "ask main /gone"), want: true},
		{name: "two_repeated_gone_asks_with_failed", got: withExtra(failIdx, "ask main /gone", "ask main /gone"), want: true},
		{name: "missing_failed", got: withoutFailed(), want: false},
		{name: "repeated_gone_ask_without_failed", got: withoutFailed("ask main /gone"), want: false},
		{name: "repeated_gone_ask_after_failed", got: withExtra(failIdx+1, "ask main /gone"), want: false},
		{name: "repeated_first_ask", got: withExtra(1, "ask main /first"), want: false},
		{name: "other_ask_before_failed", got: withExtra(failIdx, "ask main /refused"), want: false},
		{name: "extra_failed", got: withExtra(failIdx+1, "failed main /gone"), want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesBrowserTrace(tc.got); got != tc.want {
				t.Fatalf("matchesBrowserTrace(%q) = %v, want %v", tc.got, got, tc.want)
			}
		})
	}
}
