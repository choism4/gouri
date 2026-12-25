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
	c := caller{window: call.Window, origin: call.Origin, pageURL: call.PageURL, fromPage: true, message: true}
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
	ctx = WithNativeWindowLabel(ctx, call.Window)
	if call.Origin != "" {
		ctx = WithOrigin(ctx, call.Origin)
	}
	if call.PageURL != "" {
		ctx = WithPageURL(ctx, call.PageURL)
	}
	return context.WithValue(ctx, runtimeCallKey{}, runtimeCall{own: g.caller(call).own, policy: g.Policy, origins: g.Origins})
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
	reached, err := g.askRouter(g.Context(context.Background(), *page), listen)
	return !reached || err == nil
}

// Authorize decides whether the page may call cmd.
func (g RuntimeGuard) Authorize(call PageCall, cmd string) error {
	c := g.caller(call)
	if g.Policy.decides() {
		_, err := g.Policy.authorizeCall(c, cmd)
		return err
	}
	if g.Policy.IsWindowDisabled(call.Window) {
		return fmt.Errorf("ipc permission denied: ipc disabled for window %q", normalizeWindowLabel(call.Window))
	}
	if g.Policy.isLocal(c) && !isCoreCommand(cmd) {
		// A router checks the call itself. Without one, this is a command the
		// application bound, called from its own page.
		return nil
	}
	if reached, err := g.askRouter(g.Context(context.Background(), call), cmd); reached {
		return err
	}
	_, err := g.Policy.authorizeCall(c, cmd)
	return err
}

// AuthorizeScoped decides whether the page may call cmd using g.Policy and
// returns the merged command scope when allowed.
func (g RuntimeGuard) AuthorizeScoped(call PageCall, cmd string) (*CommandScope, error) {
	return g.Policy.authorizeCall(g.caller(call), cmd)
}

// NativeCommand goes with a request for a command that the runtime can carry out
// itself. The application's handler gets the request as any other. Its router
// decides whether the command may run and then leaves it to the runtime.
type NativeCommand struct {
	page         context.Context
	cmd          string
	runtimeFirst bool
	args         json.RawMessage
	run          func() core.InvokeResponse
}

type nativeCommandKey struct{}

// laterContext is for a command that runs when the application's handler has
// returned. It has the values that the handler put on the context, but does not
// end with the handler, which may have given it a limit of time.
type laterContext struct {
	context.Context
	values context.Context
}

func (c laterContext) Value(key any) any { return c.values.Value(key) }

// WithNativeCommand is for one call of the application's handler. The router
// leaves cmd to the runtime if it has no handler for it, or in any case if the
// runtime comes first.
func WithNativeCommand(ctx context.Context, cmd string, runtimeFirst bool) (context.Context, *NativeCommand) {
	n := &NativeCommand{page: ctx, cmd: cmd, runtimeFirst: runtimeFirst}
	return context.WithValue(ctx, nativeCommandKey{}, n), n
}

// Left says whether the router has left the command to the runtime, and with
// which arguments. If not, the answer of the handler is that to the command: it
// has refused it or carried it out.
func (n *NativeCommand) Left() (json.RawMessage, bool) { return n.args, n.run != nil }

// Run has the router carry out the command after all, because the runtime does
// not know it. The router does not ask its CapabilityChecker again.
func (n *NativeCommand) Run() core.InvokeResponse { return n.run() }

// policyProbe travels to the router in place of a command. The router answers
// it with its decision about cmd and runs no handler.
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
func (g RuntimeGuard) askRouter(ctx context.Context, cmd string) (reached bool, err error) {
	if g.Direct == nil && g.Raw == nil {
		return false, nil
	}
	probe := &policyProbe{cmd: cmd}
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
		_, _ = g.Raw(ctx, BuildRawRequestEnvelope(req.ID, req.Cmd, req.Args, NativeWindowLabelFromContext(ctx)))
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
