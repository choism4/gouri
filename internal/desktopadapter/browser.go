package desktopadapter

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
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

// browser is one webview. Its fields are for the owner thread, where all its events come.
type browser struct {
	app    *App
	view   func() *tauri.Webview
	label  string        // of the webview
	making *NativeWindow // nil if a page or a command makes the window

	attached  bool            // view has given a webview
	loading   bool            // a page has started and did not end
	next      *wry.Navigation // what the engine says about the next question
	downloads []*download     // allowed downloads awaiting DownloadEventFinished
}

type download struct {
	url, suggested, path string
	message              string // why it failed
}

// window is the label for the callbacks. It is false once the window or the webview is gone. Before the
// webview is attached its first page can already ask, and nobody may take that for a webview that is
// gone.
func (v *browser) window() (label string, ok bool) {
	if view := v.view(); view != nil {
		v.attached = true
		if w := v.app.openWindow(view.Window()); w != nil {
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
	// Without a handler wry grants media capture. Let WebKit ask the user.
	if v.app.effectiveGOOS() == "darwin" && p.PermissionRequestHandler == nil {
		p.PermissionRequestHandler = func(tauriruntime.PermissionKind) tauriruntime.PermissionResponse {
			return tauriruntime.PermissionResponseDefault
		}
	}
	hooks := v.app.opts.Hooks

	navigation := p.NavigationHandler
	p.NavigationHandler = func(u *url.URL) bool {
		v.app.askLoad(v.label, false)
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
		if label, ok := v.window(); ok && u != nil {
			addr := u.String()
			// Started comes when the engine has replaced the old document: didCommit, ContentLoading, LOAD_COMMITTED.
			// From here on the page runs, asks for resources and listens to events.
			if page := (&ipc.PageCall{Window: label, Webview: v.label, ExactLabels: true}); v.app.loadAsked(v.label) {
				// The application wants another page already, and WebKitGTK gives us the address of that one.
				v.app.setShownPage(v.label, page)
			} else {
				page.Origin, page.PageURL, page.AppDocument = ipc.OriginFromURL(addr), addr, v.app.isAppHTMLDocument(v.label)
				v.app.setShownPage(v.label, page)
			}
		}
		kind := core.PageLoadStarted
		if e == tauriruntime.PageLoadEventFinished {
			kind = core.PageLoadFinished
		}
		// The engines also end what has not started: a refused navigation, what became a download, and a load that
		// failed, which has been told.
		if started := v.loading; e == tauriruntime.PageLoadEventFinished {
			if v.loading = false; !started {
				return
			}
		} else {
			v.loading = true
		}
		v.loaded(core.PageLoadEvent{URL: u.String(), Event: kind})
	}

	// With a handler WebKit of macOS saves files that it would show or drop otherwise. So there is one
	// only if the application has one when the webview is made, or has made one itself.
	if hooks.get().OnDownload != nil && p.DownloadHandler == nil {
		p.DownloadHandler = v.download
	}

	if p.OnWebContentProcessTerminateHandler == nil {
		observers := hooks.get()
		if fn := observers.OnWebviewProcessTerminate; fn != nil && v.app.effectiveGOOS() == "darwin" {
			// The lookup is tied to this webview's lifetime. A new view may
			// already have reused its label when WebKit reports a termination.
			p.OnWebContentProcessTerminateHandler = func() {
				if view := v.view(); view != nil {
					label := view.WindowLabel()
					notify := hooks.get().OnWebContentProcessTerminate
					v.app.tell("on_webview_process_terminate_panic", func() { fn(view) })
					if notify != nil {
						v.app.tell("on_web_content_process_terminate_panic", func() { notify(label) })
					}
				}
			}
		} else if observers.OnWebContentProcessTerminate != nil {
			p.OnWebContentProcessTerminateHandler = v.terminated
		}
	}

	p.Extension = wry.Extension{
		Navigating: func(n wry.Navigation) { v.next = &n },
		// Which document is that of LoadHTML. The adapter cannot do this in the OnPageLoadHandler: the first of two
		// can come after LoadHTML has announced the second, and there it would look like that one.
		NavigationStarted:   func(id uint64, address string) { v.app.navigationStarted(v.label, id, canBeOwnHTML(address)) },
		NavigationCommitted: func(id uint64) { v.app.navigationCommitted(v.label, id) },
		Unreadable:          func(address string) bool { return v.navigate(address, v.details()) },
		PageLoadFailed: func(f wry.PageLoadFailure) {
			v.loading = false
			v.loaded(core.PageLoadEvent{URL: f.URL, Event: core.PageLoadFailed, Error: f.Message, ErrorCode: f.Code})
		},
		DownloadFailed: func(url, message string) {
			if d := v.find(url, false); d != nil {
				d.message = message
			}
		},
		OwnDownloads:      true,
		PageDrags:         true,
		ProcessTerminated: v.terminated,
		Schemes:           v.app.schemes,
	}
}

// canBeOwnHTML tells whether LoadHTML can have started a navigation, by its address. WebView2 gives such a document a
// data: address until it is there, WebKitGTK none or about:blank.
func canBeOwnHTML(address string) bool {
	address = strings.ToLower(address)
	return address == "" || address == "about:blank" || strings.HasPrefix(address, "data:text/html")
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
	return v.app.askBool("on_navigation_panic", func() bool {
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

// find is the oldest allowed download of an address that is not done, or nil.
// With two downloads of one address and no identity from the engine, they are taken in the order in which they started.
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

// takeDownload removes and returns the oldest allowed download that the given end event can belong to,
// or nil when no allowed download matches. When the engine gives a path, an exact path match is taken
// first, then an allowed download with no recorded path; an end for a different non-empty path leaves
// the allowed download's bookkeeping untouched. With two downloads of one address and no identity from
// the engine (no path, or the same path), they are taken in the order in which they started.
func (v *browser) takeDownload(url, path string) *download {
	if path != "" {
		for i, d := range v.downloads {
			if d.url == url && d.path == path {
				v.downloads = append(v.downloads[:i:i], v.downloads[i+1:]...)
				return d
			}
		}
		for i, d := range v.downloads {
			if d.url == url && d.path == "" {
				v.downloads = append(v.downloads[:i:i], v.downloads[i+1:]...)
				return d
			}
		}
		return nil
	}
	return v.find(url, true)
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

func (v *browser) requested(e tauriruntime.DownloadEventRequested) bool {
	label, ok := v.window()
	if !ok {
		return false
	}
	d := &download{url: e.URL.String()}
	if e.Destination != nil && *e.Destination != "" { // what the engine or wry proposes
		d.path, d.suggested = *e.Destination, filepath.Base(*e.Destination)
	}
	cancelled := false
	if f := v.app.opts.Hooks.get().OnDownload; f != nil {
		answer := core.DownloadDecision{Cancel: true} // if it panics
		v.app.tell("on_download_panic", func() {
			answer = f(core.DownloadEvent{Kind: core.DownloadRequested, WindowLabel: label, URL: d.url, SuggestedFilename: d.suggested, DestinationPath: d.path})
		})
		cancelled = answer.Cancel
		if path := strings.TrimSpace(answer.DestinationPath); path != "" && !cancelled {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				v.app.opts.Logger.Error("download_mkdir_failed", "path", path, "error", err)
				cancelled = true
			} else if e.Destination != nil {
				d.path, *e.Destination = path, path
			}
		}
	}
	if cancelled {
		return false
	}
	v.downloads = append(v.downloads, d)
	return true
}

// finished forwards every DownloadEventFinished reported by the engine while the window is open,
// matching Tauri 2.12.7. On Windows (WebView2) and Linux (WebKitGTK) a refused download still emits
// a finished event with success=false and no path; on macOS and iOS (WKWebView) none arrives.
// Nothing is swallowed. Bookkeeping in v.downloads is changed only by an end that can belong to an
// allowed download; with two downloads of one address and no identity from the engine, they are
// taken in the order in which they started.
func (v *browser) finished(e tauriruntime.DownloadEventFinished) {
	addr := e.URL.String()
	path := ""
	if e.Path != nil {
		path = *e.Path
	}
	d := v.takeDownload(addr, path)
	f := v.app.opts.Hooks.get().OnDownload
	label, ok := v.window()
	if f == nil || !ok {
		return
	}
	event := core.DownloadEvent{
		Kind:            core.DownloadFinished,
		WindowLabel:     label,
		URL:             addr,
		DestinationPath: path,
		Success:         e.Success,
	}
	if d != nil {
		event.SuggestedFilename = d.suggested
		if event.DestinationPath == "" {
			event.DestinationPath = d.path
		}
		event.Error = d.message
	}
	if !e.Success && event.Error == "" {
		event.Error = "download failed"
	}
	v.app.tell("on_download_panic", func() {
		f(event)
	})
}
