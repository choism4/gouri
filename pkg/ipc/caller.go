package ipc

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// caller describes where a command comes from.
type caller struct {
	window, webview, origin, pageURL string
	exactLabels                      bool
	// fromPage is set by the runtimes for messages of a webview. Such a call
	// without an origin and a page address is not local.
	fromPage bool
	// message is set for everything that arrived as a message rather than as a
	// Go call of Router.Handle, which needs no permission without a policy.
	message bool
	// own is set when the runtime confirmed that the page is the application's
	// own content (devUrl, WithLocalOrigins, a document it loaded itself).
	own bool
}

func (c caller) labels() (string, string) {
	if c.exactLabels {
		return c.window, c.webview
	}
	window := normalizeWindowLabel(c.window)
	if c.webview == "" {
		return window, window
	}
	return window, c.webview
}

func (c caller) effectiveOrigin() string {
	if o := strings.TrimSpace(c.origin); o != "" {
		return o
	}
	return OriginFromURL(c.pageURL)
}

type runtimeCallKey struct{}

// outerPoliciesKey carries the policies that allowed a call to the routers its
// handler passes the call on to.
type outerPoliciesKey struct{}

// authorizeAll asks every policy that applies to a call: the runtime's, those
// of the routers that passed the call on, and own, the one of the router. All
// must allow, and the limits of all apply. policies are the ones that decided;
// scope is nil if none of them comes from capability files.
func authorizeAll(ctx context.Context, c caller, own *IPCPolicy, cmd string) (policies []*IPCPolicy, scope *CommandScope, err error) {
	outer, _ := ctx.Value(outerPoliciesKey{}).([]*IPCPolicy)
	for _, p := range append(append([]*IPCPolicy{runtimeCallFrom(ctx).policy}, outer...), own) {
		if p.decides() && !slices.Contains(policies, p) {
			policies = append(policies, p)
		}
	}
	label, _ := c.labels()
	if len(policies) == 0 || (!own.decides() && own.IsNativeWindowDisabled(label)) {
		// A policy without rules can still disable a window. Without any policy
		// core commands are refused, and the error says how to add one.
		_, err = own.authorizeCall(c, cmd)
		return policies, nil, err
	}
	for _, p := range policies {
		s, err := p.authorizeCall(c, cmd)
		if err != nil {
			return policies, nil, err
		}
		if !p.ScopedACL {
			continue
		}
		if s == nil {
			s = &CommandScope{}
		}
		if scope == nil {
			scope = s
		} else {
			scope = scope.intersect(s)
		}
	}
	return policies, scope, nil
}

// runtimeCall is what the runtime tells the router about one call.
type runtimeCall struct {
	webview     string
	exactLabels bool
	own         bool
	policy      *IPCPolicy
	origins     []string
	probe       *policyProbe
	// page and ipcDisabled describe the window of a custom protocol request.
	page        *PageCall
	ipcDisabled bool
}

func runtimeCallFrom(ctx context.Context) runtimeCall {
	rc, _ := ctx.Value(runtimeCallKey{}).(runtimeCall)
	return rc
}

type pageCallKey struct{}

// withPageCall marks ctx as carrying a message that came from a page, even
// though nothing more is known about that page.
func withPageCall(ctx context.Context) context.Context {
	return context.WithValue(ctx, pageCallKey{}, true)
}

func callerFromContext(ctx context.Context) caller {
	window := NativeWindowLabelFromContext(ctx)
	native := HasNativeWindowLabel(ctx)
	if !native {
		window = WindowLabelFromContext(ctx)
	}
	page, _ := ctx.Value(pageCallKey{}).(bool)
	rc, fromRuntime := ctx.Value(runtimeCallKey{}).(runtimeCall)
	return caller{
		window:      window,
		webview:     rc.webview,
		exactLabels: native && (rc.exactLabels || window == ""),
		origin:      OriginFromContext(ctx),
		pageURL:     PageURLFromContext(ctx),
		fromPage:    native || (page && fromRuntime),
		message:     native || page,
		own:         rc.own || (fromRuntime && matchExactOrigin(rc.origins, OriginFromContext(ctx))),
	}
}

// IsAppOrigin reports whether origin is the application's own content for the
// request carried by ctx: one of DefaultLocalOrigins, or an origin the runtime
// put on ctx (devUrl, WithLocalOrigins).
func IsAppOrigin(ctx context.Context, origin string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" || ctx == nil {
		return false
	}
	rc := runtimeCallFrom(ctx)
	return RuntimeGuard{Policy: rc.policy, Origins: rc.origins}.isLocal(caller{origin: origin, fromPage: true, message: true})
}

// isCoreCommand reports whether cmd belongs to Gouri or a plugin rather than to
// the application.
func isCoreCommand(cmd string) bool {
	if strings.HasPrefix(cmd, "plugin:") {
		return true
	}
	_, gated := compatCommandGates[cmd]
	return gated
}

var commandPermissions = sync.OnceValue(func() map[string]string {
	out := make(map[string]string)
	for id, def := range tauriPermissionTable {
		_, name, _ := cutLast(id, ":")
		if len(def.Allow) != 1 || !strings.HasPrefix(name, "allow-") {
			continue
		}
		if old, ok := out[def.Allow[0]]; !ok || len(id) < len(old) || (len(id) == len(old) && id < old) {
			out[def.Allow[0]] = id
		}
	}
	return out
})

func cutLast(s, sep string) (before, after string, ok bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return "", s, false
	}
	return s[:i], s[i+len(sep):], true
}

// permissionForCommand names the permission that allows cmd in a capability
// file.
func (p *IPCPolicy) permissionForCommand(cmd string) string {
	if p != nil && p.dialogQuestions {
		if name, ok := strings.CutPrefix(cmd, "plugin:dialog|"); ok && (name == "message" || name == "ask" || name == "confirm") {
			return "dialog:allow-" + name
		}
	}
	if gate, ok := p.compatGate(cmd); ok {
		cmd = gate
	}
	canonical := CanonicalCommand(cmd)
	if id, ok := commandPermissions()[canonical]; ok {
		return id
	}
	rest, isPlugin := strings.CutPrefix(canonical, "plugin:")
	if !isPlugin {
		return "allow-" + strings.ReplaceAll(cmd, "_", "-")
	}
	plugin, name, _ := strings.Cut(rest, "|")
	return plugin + ":allow-" + strings.ReplaceAll(name, "_", "-")
}

func (p *IPCPolicy) permissionHint(cmd string) string {
	id := p.permissionForCommand(cmd)
	if validateIdentifier(id) != nil {
		return ""
	}
	return fmt.Sprintf("; the permission is %q", id)
}

// noPolicyError refuses a core or plugin command of a program that installed no
// policy, and says how to add one.
func noPolicyError(cmd, window string) error {
	perms := `"core:default"`
	if id := (*IPCPolicy)(nil).permissionForCommand(cmd); validateIdentifier(id) == nil {
		perms += fmt.Sprintf(", %q", id)
	}
	return fmt.Errorf(`ipc permission denied: command %q on window %q needs a permission and this application has no capability file; `+
		`add capabilities/default.json with {"identifier":"default","windows":[%q],"permissions":[%s]}, `+
		`embed the folder, load it with ipc.LoadCapabilities and pass the result to gourirt.WithIPCPolicy and router.SetPolicy; `+
		`an application that wants no checks passes ipc.AllowAll() instead`, cmd, window, window, perms)
}

// ownServerHint tells the author of an application with an HTTP server of its
// own how to name that server.
func ownServerHint(origin string) string {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	if ip := net.ParseIP(u.Hostname()); !strings.EqualFold(u.Hostname(), "localhost") && (ip == nil || !ip.IsLoopback()) {
		return ""
	}
	return fmt.Sprintf("; if this server delivers the application's own pages, name it with gourirt.WithLocalOrigins(%q)", origin)
}
