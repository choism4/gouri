package desktopcontract

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

// Browser plays what happens to one window and its page: it starts, refuses an address, saves a file,
// refuses another, fails to load, refuses to close and closes. Like Lifecycle, it leaves out what the
// engines tell differently, which is the loading of what turns out to be a file or was refused.
type Browser struct {
	Lifecycle
	server      *httptest.Server
	gone        string // nobody listens there
	dir         string
	closing     atomic.Bool
	unexpected  atomic.Bool  // the server was asked for what the application refused
	seen        []string     // all navigations and page loads with their time, for a trace that is not as wanted
	refusedHits atomic.Int32 // Windows WebView2 sends one speculative GET before NavigationStarting cancel applies
}

// BrowserApp is an application that has Navigation, PageLoad, Download, CloseRequested and Destroyed as
// its hooks. Load and Ask are called on the main thread. Ask does what the close button does.
type BrowserApp struct {
	Create func(core.WindowOptions) (load func(url string) error, err error)
	Ask    func(label string) error
	Sync   func(func())
	Quit   func()
	Run    func() error
}

const browserFile = "the contents"

// BrowserTrace is what Play wants to see.
var BrowserTrace = []string{
	"ask main /first", "started main /first", "finished main /first",
	"ask main /refused",
	"ask main /file", "download main /file as file.txt", "saved main /file: " + browserFile,
	"ask main /unwanted", "download main /unwanted as unwanted.txt",
	"ask main /gone", "failed main /gone",
	"close main?", "close main?", "destroyed main", "returned",
}

// NewBrowser starts a server for the pages. dir is for the saved file.
func NewBrowser(dir string) (*Browser, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	b := &Browser{dir: dir, gone: "http://" + l.Addr().String()}
	// The server gets its own port before this one is free again.
	b.server = httptest.NewServer(http.HandlerFunc(b.serve))
	return b, l.Close()
}

func (b *Browser) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/first":
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<!doctype html><title>first</title>")
	case "/file", "/unwanted":
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+r.URL.Path[1:]+`.txt"`)
		fmt.Fprint(w, browserFile)
	case "/refused":
		// Unmodified wry 0.57.4 on Windows (windows-latest run 51518353111) shows
		// WebView2 sends one speculative GET /refused ~18ms after NavigationStarting
		// calls SetCancel(true); macOS and Linux must still send none.
		if runtime.GOOS == "windows" && r.Method == http.MethodGet && b.refusedHits.Add(1) == 1 {
			return
		}
		b.unexpected.Store(true)
	default:
		http.NotFound(w, r)
	}
}

func (b *Browser) path(url string) string {
	for _, base := range []string{b.server.URL, b.gone} {
		if path, ok := strings.CutPrefix(url, base); ok {
			return path
		}
	}
	return url
}

func (b *Browser) see(format string, args ...any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seen = append(b.seen, time.Now().Format("05.000 ")+fmt.Sprintf(format, args...))
}

// Navigation is the hook OnNavigation.
func (b *Browser) Navigation(r core.NavigationRequest) bool {
	path := b.path(r.URL)
	b.see("ask %s", path)
	b.note("ask %s %s", r.WindowLabel, path)
	return path != "/refused"
}

// PageLoad is the hook OnPageLoad.
func (b *Browser) PageLoad(e core.PageLoadEvent) {
	path := b.path(e.URL)
	b.see("%s %s %q", e.Event, path, e.Error)
	if path == "/first" || path == "/gone" && e.Event == core.PageLoadFailed {
		b.note("%s %s %s", e.Event, e.WindowLabel, path)
		if e.Event == core.PageLoadFailed && e.Error == "" {
			b.note("without a reason")
		}
	}
}

// Download is the hook OnDownload.
func (b *Browser) Download(e core.DownloadEvent) core.DownloadDecision {
	path := b.path(e.URL)
	if e.Kind == core.DownloadRequested {
		b.note("download %s %s as %s", e.WindowLabel, path, e.SuggestedFilename)
		return core.DownloadDecision{Cancel: path == "/unwanted", DestinationPath: b.saved()}
	}
	if path == "/unwanted" && !e.Success {
		return core.DownloadDecision{} // the engines of Windows and Linux end a refused one too, as in Tauri
	}
	contents, err := os.ReadFile(b.saved())
	if err != nil || !e.Success {
		contents = fmt.Appendf(nil, "%t %q %v", e.Success, e.Error, err)
	}
	b.note("saved %s %s: %s", e.WindowLabel, path, contents)
	return core.DownloadDecision{}
}

func (b *Browser) saved() string { return filepath.Join(b.dir, "new", "saved.txt") }

// CloseRequested is the hook OnWindowCloseRequested. It refuses once.
func (b *Browser) CloseRequested(label string) bool {
	b.note("close %s?", label)
	return b.closing.Swap(true)
}

// wait waits for event itself to appear in b.trace.
func (b *Browser) wait(event string) error {
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		b.mu.Lock()
		found := slices.Contains(b.trace, event)
		b.mu.Unlock()
		if found {
			return nil // Play compares the full trace
		}
		if time.Now().After(end) {
			return fmt.Errorf("no %q", event)
		}
	}
}

// matchesBrowserTrace reports whether got equals BrowserTrace, except that
// repeated "ask main /gone" entries between "ask main /gone" and "failed main /gone"
// are accepted. Chromium's NetErrorAutoReloader reloads an HTTP error page 1 s
// after it commits, so on Windows WebView2 a second NavigationStarting for /gone
// can arrive before the first load reports its failure.
func matchesBrowserTrace(got []string) bool {
	j := 0
	for _, entry := range got {
		if j < len(BrowserTrace) && BrowserTrace[j] == "failed main /gone" && entry == "ask main /gone" {
			continue
		}
		if j >= len(BrowserTrace) || entry != BrowserTrace[j] {
			return false
		}
		j++
	}
	return j == len(BrowserTrace)
}

// Play runs on the main thread and compares the trace.
func (b *Browser) Play(a BrowserApp) error {
	defer b.server.Close()
	o := window("main")
	o.URL = b.server.URL + "/first"
	load, err := a.Create(o)
	if err != nil {
		return err
	}
	var failed error
	done := make(chan struct{})
	go func() {
		defer close(done)
		do := func(f func() error, event string) {
			if failed == nil {
				a.Sync(func() { failed = f() })
			}
			if failed == nil {
				failed = b.wait(event)
			}
		}
		to := func(url string) func() error { return func() error { return load(url) } }
		do(func() error { return nil }, "finished main /first")
		do(to(b.server.URL+"/refused"), "ask main /refused")
		do(to(b.server.URL+"/file"), "saved main /file: "+browserFile)
		do(to(b.server.URL+"/unwanted"), "download main /unwanted as unwanted.txt")
		do(to(b.gone+"/gone"), "failed main /gone")
		do(func() error { return a.Ask("main") }, "close main?")
		if failed == nil {
			a.Sync(func() { failed = a.Ask("main") })
		}
		if failed == nil {
			failed = b.wait("destroyed main")
		}
		if failed != nil {
			a.Sync(a.Quit)
		}
	}()
	err = a.Run()
	b.note("returned")
	<-done
	b.mu.Lock()
	defer b.mu.Unlock()
	if err = errors.Join(err, failed); err != nil || !matchesBrowserTrace(b.trace) {
		return fmt.Errorf("%v\ngot  %q\nwant %q\nall navigations and page loads %q", err, b.trace, BrowserTrace, b.seen)
	}
	if b.unexpected.Load() {
		return errors.New("the server was asked for a refused page")
	}
	return nil
}
