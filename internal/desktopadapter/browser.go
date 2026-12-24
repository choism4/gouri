package desktopadapter

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/pkg/core"
)

// connectBrowser brings what happens in the pages to the callbacks, for every webview of the
// application, also one that a page makes.
func (a *App) connectBrowser(b *tauri.Builder) (*tauri.Builder, error) {
	return b.PrepareWebviews(func(p *tauriruntime.PendingWebview, view func() *tauri.Webview) {
		v := &browser{app: a, view: view, label: p.Label, making: a.entryBeingMade(p.Label)}
		v.connect(p)
	})
}

// entryBeingMade is the entry of the window that createWindow makes now with this label, or nil.
func (a *App) entryBeingMade(label string) *NativeWindow {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, w := range a.windows {
		if w.making && w.label == label {
			return w
		}
	}
	return nil
}

const maxPendingCancelledDownloads = 128

// browser is one webview. Its fields are for the owner thread, where all its events come.
type browser struct {
	app    *App
	view   func() *tauri.Webview
	label  string        // of the webview
	making *NativeWindow // nil if a page or a command makes the window

	attached       bool           // view has given a webview
	next           *wry.Navigation // what the engine says about the next question
	downloads      []*download    // allowed downloads awaiting DownloadEventFinished
	cancelled      map[string]int // bounded cancelled downloads per URL on engines that report their end
	cancelledCount int            // sum of counts in cancelled (capped at maxPendingCancelledDownloads)
}

type download struct {
	url, suggested, path string
	message              string // why it failed
	cancelled            bool
}

// window is the label for the callbacks. It is false once the window or the webview is gone. Before the
// webview is attached its first page can already ask, and nobody may take that for a webview that is
// gone.
func (v *browser) window() (label string, ok bool) {
	if view := v.view(); view != nil {
		v.attached = true
		if w := v.app.open(view.Window()); w != nil {
			return w.label, true
		}
		return "", false
	}
	if v.attached {
		return "", false
	}
	if v.making != nil {
		v.app.mu.Lock()
		defer v.app.mu.Unlock()
		return v.label, !v.making.closed
	}
	return v.label, true
}

func (v *browser) connect(p *tauriruntime.PendingWebview) {
	hooks := v.app.opts.Hooks

	navigation := p.NavigationHandler
	p.NavigationHandler = func(u *url.URL) bool {
		n := v.details()
		if n.NewWindow { // NewWindowHandler asks about it
			return navigation == nil || navigation(u)
		}
		return v.navigate(u.String(), n) && (navigation == nil || navigation(u))
	}

	// Tauri refuses every new window without a handler. Only the current backend for Windows opens one,
	// which belongs to the browser and not to the application.
	open := p.NewWindowHandler
	p.NewWindowHandler = func(u *url.URL, f tauriruntime.NewWindowFeatures) tauriruntime.NewWindowResponse {
		n := v.details()
		n.NewWindow = true
		if !v.navigate(u.String(), n) {
			return tauriruntime.NewWindowResponseDeny{}
		}
		if open != nil {
			return open(u, f)
		}
		if v.app.opts.Settings.GOOS == "windows" {
			return tauriruntime.NewWindowResponseAllow{}
		}
		return tauriruntime.NewWindowResponseDeny{}
	}

	load := p.OnPageLoadHandler
	p.OnPageLoadHandler = func(u *url.URL, e tauriruntime.PageLoadEvent) {
		if load != nil {
			load(u, e)
		}
		kind := core.PageLoadStarted
		if e == tauriruntime.PageLoadEventFinished {
			kind = core.PageLoadFinished
		}
		v.loaded(core.PageLoadEvent{URL: u.String(), Event: kind})
	}

	// With a handler WebKit of macOS saves files that it would show or drop otherwise. So there is one
	// only if the application has one when the webview is made, or has made one itself.
	if hooks.get().OnDownload != nil && p.DownloadHandler == nil {
		p.DownloadHandler = v.download
	}

	if hooks.get().OnWebContentProcessTerminate != nil && p.OnWebContentProcessTerminateHandler == nil {
		p.OnWebContentProcessTerminateHandler = v.terminated
	}

	p.Extension = wry.Extension{
		Navigating: func(n wry.Navigation) { v.next = &n },
		Unreadable: func(address string) bool { return v.navigate(address, v.details()) },
		PageLoadFailed: func(f wry.PageLoadFailure) {
			v.loaded(core.PageLoadEvent{URL: f.URL, Event: core.PageLoadFailed, Error: f.Message, ErrorCode: f.Code})
		},
		DownloadFailed: func(url, message string) {
			if d := v.find(url, false); d != nil {
				d.message = message
			}
		},
		ProcessTerminated: v.terminated,
	}
}

// details takes what the engine said about this navigation, once.
func (v *browser) details() wry.Navigation {
	n := v.next
	v.next = nil
	if n == nil {
		return wry.Navigation{}
	}
	return *n
}

var navigationTypes = map[wry.NavigationType]core.NavigationType{
	wry.NavigationLinkClicked:     core.NavigationLinkClicked,
	wry.NavigationFormSubmitted:   core.NavigationFormSubmitted,
	wry.NavigationBackForward:     core.NavigationBackForward,
	wry.NavigationReload:          core.NavigationReload,
	wry.NavigationFormResubmitted: core.NavigationFormResubmit,
}

func (v *browser) navigate(address string, n wry.Navigation) bool {
	label, ok := v.window()
	if !ok {
		return false // for a webview that is gone
	}
	f := v.app.opts.Hooks.get().OnNavigation
	if f == nil {
		return true
	}
	kind, known := navigationTypes[n.Type]
	if !known {
		kind = core.NavigationOther
	}
	return v.app.ask("on_navigation_panic", func() bool {
		return f(core.NavigationRequest{WindowLabel: label, URL: address, IsMainFrame: !n.SubFrame, IsNewWindow: n.NewWindow, NavigationType: kind})
	})
}

func (v *browser) loaded(e core.PageLoadEvent) {
	f := v.app.opts.Hooks.get().OnPageLoad
	if f == nil {
		return
	}
	if label, ok := v.window(); ok {
		e.WindowLabel = label
		v.app.tell("on_page_load_panic", func() { f(e) })
	}
}

func (v *browser) terminated() {
	f := v.app.opts.Hooks.get().OnWebContentProcessTerminate
	if f == nil {
		return
	}
	if label, ok := v.window(); ok {
		v.app.tell("on_web_content_process_terminate_panic", func() { f(label) })
	}
}

// find is the oldest download of an address that is not done, or nil. Two at once can have the same
// address.
func (v *browser) find(url string, remove bool) *download {
	for i, d := range v.downloads {
		if d.url == url {
			if remove {
				v.downloads = append(v.downloads[:i:i], v.downloads[i+1:]...)
			}
			return d
		}
	}
	return nil
}

func (v *browser) download(e tauriruntime.DownloadEvent) bool {
	switch e := e.(type) {
	case tauriruntime.DownloadEventRequested:
		return v.requested(e)
	case tauriruntime.DownloadEventFinished:
		v.finished(e)
	}
	return true
}

// reportsCancelled reports whether wry 0.57.4 emits DownloadEventFinished (url, nil, false)
// when a download is cancelled in DownloadStartedHandler. WebKitGTK calls download.cancel()
// (failed + finished signals), and WebView2 attaches StateChanged before SetCancel(true)
// (INTERRUPTED state). WKWebView calls completion_handler(nil), which sends no end delegate call.
func (v *browser) reportsCancelled() bool {
	goos := v.app.opts.Settings.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	switch goos {
	case "darwin", "ios":
		return false
	default:
		return true
	}
}

func (v *browser) requested(e tauriruntime.DownloadEventRequested) bool {
	label, ok := v.window()
	if !ok {
		return false
	}
	d := &download{url: e.URL.String()}
	if e.Destination != nil && *e.Destination != "" { // what the engine or wry proposes
		d.path, d.suggested = *e.Destination, filepath.Base(*e.Destination)
	}
	if f := v.app.opts.Hooks.get().OnDownload; f != nil {
		var answer core.DownloadDecision
		v.app.tell("on_download_panic", func() {
			answer = f(core.DownloadEvent{Kind: core.DownloadRequested, WindowLabel: label, URL: d.url, SuggestedFilename: d.suggested, DestinationPath: d.path})
		})
		d.cancelled = answer.Cancel
		if path := strings.TrimSpace(answer.DestinationPath); path != "" && !d.cancelled {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				v.app.opts.Logger.Error("download_mkdir_failed", "path", path, "error", err)
				d.cancelled = true
			} else if e.Destination != nil {
				d.path, *e.Destination = path, path
			}
		}
	}
	if d.cancelled {
		if v.reportsCancelled() && v.cancelledCount < maxPendingCancelledDownloads {
			if v.cancelled == nil {
				v.cancelled = make(map[string]int)
			}
			v.cancelled[d.url]++
			v.cancelledCount++
		}
		return false
	}
	v.downloads = append(v.downloads, d)
	return true
}

// finished tells about an allowed download that this webview has asked about. Cancelled downloads
// never enter v.downloads, so engines that skip their end (WKWebView) cannot poison a later
// download of the same URL. On engines that do report cancelled ends (WebKitGTK, WebView2),
// v.cancelled absorbs the matching (nil path, success=false) end so it cannot pop a concurrent
// allowed download of the same URL. WebKitGTK tells every webview of a data directory about each
// download, so unknown URLs are ignored.
func (v *browser) finished(e tauriruntime.DownloadEventFinished) {
	addr := e.URL.String()
	if !e.Success && (e.Path == nil || *e.Path == "") && v.cancelled[addr] > 0 {
		v.cancelled[addr]--
		v.cancelledCount--
		if v.cancelled[addr] == 0 {
			delete(v.cancelled, addr)
		}
		return
	}
	d := v.find(addr, true)
	f := v.app.opts.Hooks.get().OnDownload
	label, ok := v.window()
	if d == nil || f == nil || !ok {
		return
	}
	if e.Path != nil && *e.Path != "" {
		d.path = *e.Path
	}
	if !e.Success && d.message == "" {
		d.message = "download failed"
	}
	v.app.tell("on_download_panic", func() {
		f(core.DownloadEvent{Kind: core.DownloadFinished, WindowLabel: label, URL: d.url, SuggestedFilename: d.suggested, DestinationPath: d.path, Success: e.Success, Error: d.message})
	})
}
