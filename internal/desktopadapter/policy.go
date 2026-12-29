package desktopadapter

import (
	"context"
	"fmt"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/htmldoc"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/ipc"
)

// IPCGate connects what decides about commands and the bridge, step 7 of port/ADOPTION.md. It gets
// the builder before any window exists and asks access about each request, never once per window.
type IPCGate func(b *tauri.Builder, c *tauri.Context, access func(webview string) (IPCAccess, error)) (*tauri.Builder, error)

// IPCAccess is what applies to a webview now.
type IPCAccess struct {
	Window  string         // the label of its window, for the rules of Policy
	Policy  *ipc.IPCPolicy // of the application, nil if there is none; do not change it
	Blocked bool           // no bridge and no command at all
}

// A restriction that nobody enforces must not look like one.
var errNoIPCGate = fmt.Errorf("%w: IPC is restricted, but no gate is connected that enforces it", desktopowner.ErrUnavailable)

// holder is the entry of the window that a webview is in, or nil. A window that is being made or
// reported as destroyed can be without a webview in the port, and then its label finds it.
func (a *App) holder(webview string) *NativeWindow {
	a.mu.Lock()
	native := a.native
	a.mu.Unlock()
	if native == nil {
		return nil
	}
	view := native.GetWebview(webview)
	var w *NativeWindow
	if view != nil {
		w = a.adopt(view.Window())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, o := range a.windows {
		if o == w || view == nil && o.label == webview && (o.making || o.closed) {
			return o
		}
	}
	return nil
}

// trackPage forgets a view on removal, including a child closed without
// its window. OnDocumentEnd also runs on navigation, while the view is
// still registered. A replacement may already have taken the label.
func (a *App) trackPage(view *tauri.Webview) {
	label := view.Label()
	forget := func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if view.GetWebview(label) != nil {
			return
		}
		delete(a.htmlDocs, label)
		delete(a.asked, label)
		delete(a.shown, label)
		delete(a.warnedPage, label)
	}
	view.OnDocumentEnd(forget)
	if !view.IsRegistered() {
		forget()
	}
}

// htmlTrackerLocked returns the htmldoc.Tracker for viewLabel. Caller holds a.mu.
func (a *App) htmlTrackerLocked(viewLabel string) *htmldoc.Tracker {
	if a.htmlDocs == nil {
		a.htmlDocs = map[string]*htmldoc.Tracker{}
	}
	t := a.htmlDocs[viewLabel]
	if t == nil {
		t = &htmldoc.Tracker{}
		a.htmlDocs[viewLabel] = t
	}
	return t
}

func (a *App) expectHTMLDocument(viewLabel string) {
	a.mu.Lock()
	a.htmlTrackerLocked(viewLabel).Expect()
	a.mu.Unlock()
}

func (a *App) failHTMLDocument(viewLabel string) {
	a.mu.Lock()
	a.htmlTrackerLocked(viewLabel).Failed()
	a.mu.Unlock()
}

func (a *App) cancelHTMLDocument(viewLabel string) {
	a.mu.Lock()
	a.htmlTrackerLocked(viewLabel).Cancel()
	a.mu.Unlock()
}

// navigationStarted and navigationCommitted have the id that the engine gives the navigation.
func (a *App) navigationStarted(viewLabel string, id uint64, canBeOwn bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.htmlTrackerLocked(viewLabel).Started(id, canBeOwn)
}

func (a *App) navigationCommitted(viewLabel string, id uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.htmlTrackerLocked(viewLabel).Committed(id)
}

func (a *App) isAppHTMLDocument(viewLabel string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.htmlDocs == nil {
		return false
	}
	t := a.htmlDocs[viewLabel]
	return t != nil && t.Current()
}

// askLoad notes that the application has asked for a page (on) or that the engine has begun with it. In between, the
// address that the engine gives need not be the one of the document that it shows.
func (a *App) askLoad(viewLabel string, on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !on {
		delete(a.asked, viewLabel)
		return
	}
	if a.asked == nil {
		a.asked = map[string]bool{}
	}
	a.asked[viewLabel] = true
}

func (a *App) loadAsked(viewLabel string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.asked[viewLabel]
}

// setShownPage records the committed page of a webview (nil clears it).
func (a *App) setShownPage(viewLabel string, page *ipc.PageCall) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.shown == nil {
		a.shown = map[string]*ipc.PageCall{}
	}
	if page == nil {
		delete(a.shown, viewLabel)
		return
	}
	a.shown[viewLabel] = page
}

// shownPage returns the last committed page for a webview, or nil.
func (a *App) shownPage(viewLabel string) *ipc.PageCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.shown[viewLabel]
}

// The document remains committed when its webview is reparented. Use the
// current host for an event or scheme request without changing the snapshot.
func pageInWindow(page *ipc.PageCall, window, view string) *ipc.PageCall {
	if page == nil || page.Window == window && page.Webview == view {
		return page
	}
	copy := *page
	copy.Window, copy.Webview, copy.ExactLabels = window, view, true
	return &copy
}

// shouldWarnEvents reports whether events_not_sent should be logged for page.
func (a *App) shouldWarnEvents(viewLabel string, page *ipc.PageCall) bool {
	if page == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.warnedPage == nil {
		a.warnedPage = map[string]*ipc.PageCall{}
	}
	if a.warnedPage[viewLabel] == page {
		return false
	}
	a.warnedPage[viewLabel] = page
	return true
}

// ipcGuard builds the RuntimeGuard for windowLabel from the App's current
// configuration, policy, devUrl (obeying buildmode), and LocalOrigins.
func (a *App) ipcGuard(windowLabel string) ipc.RuntimeGuard {
	a.mu.Lock()
	cfg, slot := a.built, a.ipc
	a.mu.Unlock()
	if slot != nil {
		return slot.current.Load().guard(windowLabel)
	}
	dp := &documentPolicy{
		IPCOptions:     IPCOptions{Policy: a.policy(), LocalOrigins: a.opts.LocalOrigins},
		useTauriOrigin: cfg.UseTauriOrigin,
		goos:           cfg.effectiveGOOS(),
		devURL:         cfg.DevURL,
		frontendURL:    cfg.FrontendURL,
		windowHTTPS:    cfg.WindowHTTPS,
	}
	return dp.guard(windowLabel)
}

// schemeRequestContext attaches the adapter's RuntimeGuard.SchemeContext and
// WithSchemeWindow (window, committed page, main-frame status, DisableIPC) to
// ctx for a custom protocol request from webviewLabel.
func (a *App) schemeRequestContext(ctx context.Context, viewLabel string, r http.Request[[]byte], slot *policySlot) (context.Context, error) {
	w := a.holder(viewLabel)
	winLabel := viewLabel
	var blocked bool
	if w != nil {
		winLabel = w.label
		if ctx == nil {
			ctx = w.ctx
		}
		if ctx.Err() != nil {
			return nil, ErrWindowClosed
		}
		a.mu.Lock()
		configured, policy := a.converted.DisableIPC, a.opts.Policy
		a.mu.Unlock()
		blocked = w.disableIPC || configured[w.label] || configured[viewLabel] || !policy.ShouldInjectBridgeForWebview(w.label, viewLabel) || policy.IsNativeWindowDisabled(viewLabel)
	}
	if ctx == nil {
		ctx = ipc.WithWindowLabel(context.Background(), winLabel)
	}
	var guard ipc.RuntimeGuard
	if slot != nil {
		if dp := slot.current.Load(); dp != nil {
			guard = dp.guard(winLabel)
			blocked = blocked || dp.blocked(winLabel) || dp.blocked(viewLabel)
		}
	} else {
		guard = a.ipcGuard(winLabel)
	}
	page := a.schemePage(winLabel, viewLabel, r)
	ctx = guard.SchemeContext(ctx)
	return ipc.WithSchemeWindow(ctx, page, blocked), nil
}

// schemePage resolves the page metadata for a scheme request from native state:
// CommittedSender in r.Extensions first, otherwise the webview's tracked shown
// page. Untrusted headers are never consulted.
func (a *App) schemePage(winLabel, viewLabel string, r http.Request[[]byte]) *ipc.PageCall {
	if sender, ok := http.GetExtension[rt.CommittedSender](r.Extensions); ok {
		if sender.Label != "" && sender.Label != viewLabel {
			// Mismatched view identity: fail closed with empty origin.
			return &ipc.PageCall{Window: winLabel}
		}
		if sender.URL != "" {
			return &ipc.PageCall{
				Window:      winLabel,
				Webview:     viewLabel,
				ExactLabels: true,
				Origin:      ipc.OriginFromURL(sender.URL),
				PageURL:     sender.URL,
				AppDocument: sender.MainFrame && a.isAppHTMLDocument(viewLabel),
			}
		}
	}
	if a != nil {
		return pageInWindow(a.shownPage(viewLabel), winLabel, viewLabel)
	}
	return nil
}

// standaloneSchemeContext attaches SchemeContext and WithSchemeWindow when
// Schemes is used without a running desktopadapter.App (e.g. unit tests).
func standaloneSchemeContext(ctx context.Context, viewLabel string, r http.Request[[]byte], slot *policySlot, app Application) context.Context {
	if ctx == nil {
		if viewLabel != "" {
			ctx = ipc.WithWindowLabel(context.Background(), viewLabel)
		} else {
			ctx = context.Background()
		}
	}
	var dp *documentPolicy
	if slot != nil {
		dp = slot.current.Load()
	}
	if dp == nil {
		dp = &documentPolicy{
			useTauriOrigin: app.UseTauriOrigin,
			goos:           app.effectiveGOOS(),
			devURL:         app.DevURL,
			frontendURL:    app.FrontendURL,
			windowHTTPS:    app.WindowHTTPS,
		}
	}
	blocked := dp.blocked(viewLabel)
	var page *ipc.PageCall
	if sender, ok := http.GetExtension[rt.CommittedSender](r.Extensions); ok {
		if sender.Label != "" && sender.Label != viewLabel {
			page = &ipc.PageCall{Window: viewLabel}
		} else if sender.URL != "" {
			page = &ipc.PageCall{
				Window:      viewLabel,
				Webview:     viewLabel,
				ExactLabels: true,
				Origin:      ipc.OriginFromURL(sender.URL),
				PageURL:     sender.URL,
			}
		}
	}
	ctx = dp.guard(viewLabel).SchemeContext(ctx)
	return ipc.WithSchemeWindow(ctx, page, blocked)
}

// RequestContext is the context for a request of a webview, from any goroutine: it has the label of
// the window, exists before the first page is loaded, and ends with the window or the application.
func (a *App) RequestContext(webview string) (context.Context, error) {
	w := a.holder(webview)
	if w == nil {
		return nil, ErrWindowClosed
	}
	return w.ctx, nil
}

// IPCAccess finds the policy for a webview, whoever made its window and whenever. A webview that is
// not there has no access, so the answer for an unknown label is an error and never an empty policy.
func (a *App) IPCAccess(webview string) (IPCAccess, error) {
	w := a.holder(webview)
	if w == nil || w.ctx.Err() != nil {
		return IPCAccess{}, ErrWindowClosed
	}
	a.mu.Lock()
	configured, policy := a.converted.DisableIPC, a.opts.Policy
	a.mu.Unlock()
	// A second webview in a window has a label of its own. Neither may be excluded. A late Configure
	// can exclude the label of an open window; to let one in again takes a new window.
	blocked := w.disableIPC || configured[w.label] || configured[webview] || !policy.ShouldInjectBridgeForWebview(w.label, webview) || policy.IsNativeWindowDisabled(webview)
	return IPCAccess{Window: w.label, Policy: policy, Blocked: blocked}, nil
}

// policy is the one of the application now. Nobody changes it.
func (a *App) policy() *ipc.IPCPolicy {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.opts.Policy
}

// SetIPCPolicy replaces the policy for every call from now on, and for the scripts of new documents. A document that
// is open keeps the bridge it has. A policy that cannot be used is in the log, and the old one stays.
func (a *App) SetIPCPolicy(policy *ipc.IPCPolicy) {
	if err := a.replacePolicy(policy); err != nil {
		a.opts.Logger.Error("ipc_policy_refused", "error", err)
	}
}

func (a *App) replacePolicy(policy *ipc.IPCPolicy) error {
	a.policyWrite.Lock()
	defer a.policyWrite.Unlock()
	return a.installPolicy(policy)
}

// installPolicy requires policyWrite and publishes only a fully resolved policy.
func (a *App) installPolicy(policy *ipc.IPCPolicy) error {
	if policy != nil && a.opts.IPC == nil {
		return errNoIPCGate
	}
	policy = policy.Clone()
	var source *Application
	if a.opts.Settings.development() {
		a.mu.Lock()
		if a.built.features.source {
			built := a.built
			source = &built
		}
		a.mu.Unlock()
	}
	next, err := buildRuntimeAuthority(policy, a.effectiveGOOS(), source)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.opts.Policy = policy
	if a.ipc == nil {
		return nil // build and connect take it from the options
	}
	if err := a.ipc.replace(policy); err != nil {
		return err
	}
	a.authority.Replace(next)
	return nil
}
