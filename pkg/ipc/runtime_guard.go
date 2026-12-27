package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// RuntimeGuard decides about the calls a runtime receives from its pages. The
// three runtimes build one from their current settings for every call, so a
// policy that is set or cleared later takes effect at once.
//
// An application can install a policy in the runtime, on the router, or both.
// When both have one, both must allow. When only one has a policy it decides
// alone: the runtime hands its policy to the router with the call, and without
// a policy of its own it asks the router before it dispatches. When neither has
// one, core and plugin commands are refused.
type RuntimeGuard struct {
	// Policy is the policy installed in the runtime, or nil.
	Policy *IPCPolicy
	// Origins are the application's own origins besides DefaultLocalOrigins:
	// the devUrl during development and the origins of WithLocalOrigins.
	Origins []string
	// Direct and Raw are the installed handlers; Direct wins, as in dispatch.
	Direct DirectIPCHandler
	Raw    func(ctx context.Context, raw []byte) (string, error)
}

// PageCall describes one message or request from a page, as the runtime saw it.
type PageCall struct {
	Window, Origin, PageURL string
	// Webview is the native label of the calling view. It defaults to Window.
	Webview string
	// ExactLabels means the runtime verified both labels, including empty
	// strings. Otherwise missing labels use the single-window defaults.
	ExactLabels bool
	// AppDocument is set when the page is a document the application loaded
	// from an HTML string.
	AppDocument bool
}

func (g RuntimeGuard) isLocal(c caller) bool {
	eff := c.effectiveOrigin()
	if !c.own && eff != "" && !strings.EqualFold(eff, aboutBlank) {
		c.own = matchExactOrigin(g.Origins, eff)
	}
	return g.Policy.isLocal(c)
}

func (g RuntimeGuard) caller(call PageCall) caller {
	c := caller{window: call.Window, webview: call.Webview, exactLabels: call.ExactLabels, origin: call.Origin, pageURL: call.PageURL, fromPage: true, message: true}
	if eff := c.effectiveOrigin(); eff == "" || strings.EqualFold(eff, aboutBlank) {
		c.own = call.AppDocument
	} else {
		c.own = matchExactOrigin(g.Origins, eff)
	}
	return c
}

// Context attaches what the runtime knows about the call to ctx: the window,
// the origin, the page and, for the router, the runtime's policy.
func (g RuntimeGuard) Context(ctx context.Context, call PageCall) context.Context {
	c := g.caller(call)
	window, _ := c.labels()
	ctx = WithNativeWindowLabel(ctx, window)
	if call.Origin != "" {
		ctx = WithOrigin(ctx, call.Origin)
	}
	if call.PageURL != "" {
		ctx = WithPageURL(ctx, call.PageURL)
	}
	return context.WithValue(ctx, runtimeCallKey{}, runtimeCall{webview: call.Webview, exactLabels: call.ExactLabels, own: c.own, policy: g.Policy, origins: g.Origins})
}

// SchemeContext attaches the runtime's policy and own origins to the context of
// a custom protocol request.
func (g RuntimeGuard) SchemeContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, runtimeCallKey{}, runtimeCall{policy: g.Policy, origins: g.Origins})
}

// WithSchemeWindow adds the window of a custom protocol request to a context
// made by SchemeContext: the page it shows, nil before the first one, and
// whether it was created with DisableIPC.
func WithSchemeWindow(ctx context.Context, page *PageCall, ipcDisabled bool) context.Context {
	rc := runtimeCallFrom(ctx)
	rc.page, rc.ipcDisabled = page, ipcDisabled
	rc.webview = ""
	if page != nil {
		rc.webview = page.Webview
	}
	return context.WithValue(ctx, runtimeCallKey{}, rc)
}

// isOwn reports whether a page is the application's own content.
func (g RuntimeGuard) isOwn(page PageCall) bool { return g.isLocal(g.caller(page)) }

// MayReceiveEvents reports whether events of the application go to page: to the
// application's own pages, and to other pages that a capability allows to
// listen, as in Tauri. page is nil before the window shows one.
func (g RuntimeGuard) MayReceiveEvents(page *PageCall) bool {
	const listen = "plugin:event|listen"
	if page == nil || g.isOwn(*page) {
		return page != nil
	}
	if g.Authorize(*page, listen) != nil {
		return false
	}
	// A policy on the router must allow it as well.
	reached, err := g.askRouter(*page, listen)
	return !reached || err == nil
}

// Authorize decides whether the page may call cmd.
func (g RuntimeGuard) Authorize(call PageCall, cmd string) error {
	c := g.caller(call)
	if g.Policy.decides() {
		_, err := g.Policy.authorizeCall(c, cmd)
		return err
	}
	label, _ := c.labels()
	if g.Policy.IsNativeWindowDisabled(label) {
		return fmt.Errorf("ipc permission denied: ipc disabled for window %q", label)
	}
	if g.Policy.isLocal(c) && !isCoreCommand(cmd) {
		// A router checks the call itself. Without one, this is a command the
		// application bound, called from its own page.
		return nil
	}
	if reached, err := g.askRouter(call, cmd); reached {
		return err
	}
	_, err := g.Policy.authorizeCall(c, cmd)
	return err
}

// AuthorizeOrigin checks only the origin of a page, for transport
// operations that do not invoke an application command.
func (g RuntimeGuard) AuthorizeOrigin(call PageCall, cmd string) error {
	return g.Policy.authorizeOrigin(g.caller(call), cmd)
}

// AuthorizeScoped decides whether the page may call cmd using g.Policy and
// returns the merged command scope when allowed.
func (g RuntimeGuard) AuthorizeScoped(call PageCall, cmd string) (*CommandScope, error) {
	return g.Policy.authorizeCall(g.caller(call), cmd)
}

// policyProbe travels to the router in place of a command. The router answers
// it with its decision about cmd and runs nothing.
type policyProbe struct {
	cmd     string
	reached bool
	err     error
}

const probeCommandSuffix = "__gouri_policy_probe"

// probeCommandName is a command no handler has, routed like cmd by handlers
// that look at the plugin name.
func probeCommandName(cmd string) string {
	if plugin, _, ok := strings.Cut(cmd, "|"); ok {
		return plugin + "|" + probeCommandSuffix
	}
	return probeCommandSuffix
}

// askRouter asks the policy of the router behind the installed handler about
// cmd. reached is false when no ipc.Router answered, for example because the
// application dispatches commands with its own function.
func (g RuntimeGuard) askRouter(call PageCall, cmd string) (reached bool, err error) {
	if g.Direct == nil && g.Raw == nil {
		return false, nil
	}
	probe := &policyProbe{cmd: cmd}
	ctx := g.Context(context.Background(), call)
	rc := runtimeCallFrom(ctx)
	rc.probe = probe
	ctx = context.WithValue(ctx, runtimeCallKey{}, rc)
	func() {
		defer func() { _ = recover() }()
		req := core.InvokeRequest{ID: probeCommandSuffix, Cmd: probeCommandName(cmd), Args: json.RawMessage("{}")}
		if g.Direct != nil {
			_ = g.Direct(ctx, req)
			return
		}
		_, _ = g.Raw(ctx, BuildRawRequestEnvelope(req.ID, req.Cmd, req.Args, call.Window))
	}()
	return probe.reached, probe.err
}

// BootstrapPolicy returns the policy for DocumentStartScripts: the runtime's
// policy with the application's own origins added, so the bridge is also
// installed in pages of the devUrl and in documents loaded from a string.
func (g RuntimeGuard) BootstrapPolicy() *IPCPolicy {
	p := g.Policy.Clone()
	if p == nil || len(p.LocalOrigins) > 0 {
		return p
	}
	p.LocalOrigins = append(append(append([]string(nil), DefaultLocalOrigins...), g.Origins...), aboutBlank)
	return p
}

func matchExactOrigin(origins []string, origin string) bool {
	origin = OriginFromURL(origin)
	if origin == "" {
		return false
	}
	for _, o := range origins {
		if OriginFromURL(o) == origin {
			return true
		}
	}
	return false
}

// ExactOrigin validates an address given to WithLocalOrigins and returns its
// origin. Wildcards, user names and paths are refused: the setting names one
// server, not a group of them.
func ExactOrigin(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	bad := func(why string) (string, error) {
		return "", fmt.Errorf("local origin %q: %s; write it as http://127.0.0.1:8080", raw, why)
	}
	if strings.ContainsAny(trimmed, "*?#") {
		return bad("wildcards, queries and fragments are not allowed")
	}
	u, err := url.Parse(trimmed)
	switch {
	case err != nil:
		return bad("not a valid address")
	case u.Scheme == "" || u.Hostname() == "":
		return bad("scheme and host are required")
	case strings.EqualFold(u.Scheme, "file"):
		return bad("file addresses have no origin")
	case u.User != nil:
		return bad("a user name is not allowed")
	case u.Path != "" && u.Path != "/":
		return bad("a path is not allowed")
	}
	return OriginFromURL(trimmed), nil
}
