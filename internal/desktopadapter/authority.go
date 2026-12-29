package desktopadapter

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/ipc"
)

// IPCOptions is captured before creating the first webview. The owner
// supplies the live registry for programmatic windows and document lifetimes.
// Neither lookup may wait on the event loop.
type IPCOptions struct {
	CapabilityRouter *ipc.Router
	Policy           *ipc.IPCPolicy
	// Direct and Router are WithDirectIPCHandler and WithRouter. Without rules in Policy, the policy of the router
	// behind them decides, see ipc.RuntimeGuard.
	Direct          ipc.DirectIPCHandler
	Router          func(context.Context, []byte) (string, error)
	LocalOrigins    []string
	InitScripts     []string
	GlobalAPIs      []string // of the plugins of the port, see tauri.Plugin
	WindowHTTPS     func(label string) bool
	Disabled        func(label string) bool
	Logger          *slog.Logger // nil is slog.Default
	DocumentContext func(window, view string) context.Context
}

// ConnectIPC installs the public checks on all transports before Build.
// The ACL comes from the application context. No command is registered here.
func ConnectIPC(o IPCOptions) func(*tauri.Builder, *tauri.Context, Application) (*tauri.Builder, error) {
	o.Policy = o.Policy.Clone()
	o.InitScripts = slices.Clone(o.InitScripts)
	o.GlobalAPIs = slices.Clone(o.GlobalAPIs)
	o.LocalOrigins = slices.Clone(o.LocalOrigins)
	return func(b *tauri.Builder, c *tauri.Context, app Application) (*tauri.Builder, error) {
		if c == nil || c.Authority == nil {
			return nil, errors.New("desktop IPC requires a Tauri runtime authority")
		}
		if c.DocumentPolicy != nil {
			return nil, errors.New("desktop IPC policy already installed")
		}
		validated := make([]string, 0, len(o.LocalOrigins))
		for _, raw := range o.LocalOrigins {
			origin, err := ipc.ExactOrigin(raw)
			if err != nil {
				return nil, err
			}
			validated = append(validated, origin)
		}
		o.LocalOrigins = validated
		var sourceGlobals *tauriGlobals
		if app.Config.App.WithGlobalTauri && (app.features.source || app.TauriCrateVersion != "") {
			sourceGlobals = tauriGlobalScripts(app, o.GlobalAPIs)
		}
		slot := new(policySlot)
		slot.current.Store(&documentPolicy{
			sourceDebug:    c.Dev && app.features.source,
			sourceGlobals:  sourceGlobals,
			IPCOptions:     o,
			disabled:       maps.Clone(app.DisableIPC),
			global:         app.Config.App.WithGlobalTauri,
			crateVersion:   app.TauriCrateVersion,
			useTauriOrigin: app.UseTauriOrigin,
			goos:           app.effectiveGOOS(),
			devURL:         app.DevURL,
			frontendURL:    app.FrontendURL,
			windowHTTPS:    maps.Clone(app.WindowHTTPS),
		})
		c.DocumentPolicy = slot
		return b, nil
	}
}

type documentPolicy struct {
	IPCOptions
	disabled       map[string]bool
	global         bool
	sourceDebug    bool
	sourceGlobals  *tauriGlobals
	crateVersion   string
	useTauriOrigin bool
	goos           string
	devURL         string
	frontendURL    string
	windowHTTPS    map[string]bool
}

// decides says whether Policy has an answer for every command of its own.
func (d *documentPolicy) decides() bool {
	return d.Policy != nil && (d.Policy.AllowAllCommands || d.Policy.DefaultDeny || len(d.Policy.Rules) > 0)
}

func (d *documentPolicy) usesHTTPS(window string) bool {
	if d.WindowHTTPS != nil {
		return d.WindowHTTPS(window)
	}
	return d.windowHTTPS[window]
}

func (d *documentPolicy) extraOrigins() []string {
	var out []string
	if origin := ipc.OriginFromURL(d.frontendURL); origin != "" {
		out = append(out, origin)
	} else if d.devURL != "" && !buildmode.Production() {
		if devOrigin := ipc.OriginFromURL(d.devURL); devOrigin != "" {
			out = append(out, devOrigin)
		}
	}
	out = append(out, d.LocalOrigins...)
	return out
}

// windowPolicy computes the origins once per call, including the current
// window's scheme. Rules are immutable after publication. Authorization
// copies only the scopes that the invocation receives.
func (d *documentPolicy) windowPolicy(window string) (*ipc.IPCPolicy, ipc.RuntimeGuard) {
	guard := ipc.RuntimeGuard{Policy: d.Policy, Origins: d.extraOrigins(), Direct: d.Direct, Raw: d.Router}
	if (d.Policy != nil && len(d.Policy.LocalOrigins) > 0) || (!d.useTauriOrigin && len(guard.Origins) == 0) {
		return d.Policy, guard
	}
	var eff ipc.IPCPolicy
	if d.Policy != nil {
		eff = *d.Policy
	}
	if d.useTauriOrigin {
		// A router with the raw project policy must also see the app's
		// Tauri origin as local, even when its default scheme is gouri.
		guard.Origins = append([]string{TauriOrigin(d.goos, d.usesHTTPS(window))}, guard.Origins...)
		eff.LocalOrigins = guard.Origins
		guard.Policy = &eff
	} else {
		eff.LocalOrigins = append(slices.Clone(ipc.DefaultLocalOrigins), guard.Origins...)
	}
	return &eff, guard
}

func (d *documentPolicy) guard(window string) ipc.RuntimeGuard {
	_, guard := d.windowPolicy(window)
	return guard
}

func rawOriginOfURL(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return raw
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	return scheme + "://" + rest
}

// The context and the built manager share the same slot. Each operation
// uses exactly one immutable snapshot even during a concurrent replacement.
type policySlot struct {
	current atomic.Pointer[documentPolicy]
	owner   atomic.Pointer[App]
	// bindings has the same policy for the commands of Bind. It is set before the first window.
	bindings *Bindings
}

var _ port.DocumentPolicy = (*policySlot)(nil)

func (s *policySlot) Scripts(w, v string, generated, user []rt.InitializationScript) []rt.InitializationScript {
	return s.current.Load().Scripts(w, v, generated, user)
}
func (s *policySlot) Authorize(w, v, doc, cmd string) (context.Context, string, error) {
	return s.current.Load().authorizeWithDoc(w, v, doc, cmd, s.OwnDocument(v), s.owner.Load())
}
func (s *policySlot) OwnDocument(v string) bool {
	owner := s.owner.Load()
	return owner != nil && owner.isAppHTMLDocument(v)
}

// TauriACLErrors selects the promise rejection used by packaged Tauri
// pages. Native Gouri pages and custom Go policies keep their diagnostics.
func (s *policySlot) TauriACLErrors() bool {
	d := s.current.Load()
	// A Tauri project without matching capability files has no rules.
	// Keep the setup advice in the host log even in that case.
	return d.useTauriOrigin && (d.Policy == nil || d.Policy.ScopedACL)
}

func (s *policySlot) Refused(w, v, doc, cmd, reason string) {
	s.current.Load().Refused(w, v, doc, cmd, reason)
}

// SetIPCPolicy replaces the policy for new calls and future script installations.
// It cannot retroactively remove JavaScript already evaluated by an engine.
func SetIPCPolicy(c *tauri.Context, p *ipc.IPCPolicy) error {
	if c == nil {
		return errors.New("desktop IPC policy is not installed")
	}
	s, ok := c.DocumentPolicy.(*policySlot)
	if !ok {
		return errors.New("desktop IPC policy is not installed")
	}
	s.bindings, _ = c.DesktopIPC.(*Bindings)
	return s.replace(p)
}

func (s *policySlot) replace(p *ipc.IPCPolicy) error {
	next := *s.current.Load()
	next.Policy = p.Clone()
	if s.bindings != nil {
		s.bindings.commands.SetPolicy(next.Policy)
	}
	if next.CapabilityRouter != nil {
		next.CapabilityRouter.SetPolicy(next.Policy)
	}
	s.current.Store(&next)
	return nil
}

func (d *documentPolicy) blocked(label string) bool {
	return d.disabled[label] || d.Policy.IsNativeWindowDisabled(label) || (d.Disabled != nil && d.Disabled(label))
}

func (d *documentPolicy) Authorize(window, view, document, command string) (context.Context, string, error) {
	return d.authorizeWithDoc(window, view, document, command, false, nil)
}

// Refused writes the line that a developer looks for when a command does nothing. Without the arguments, which may be
// private.
func (d *documentPolicy) Refused(window, view, document, command, reason string) {
	cmp.Or(d.Logger, slog.Default()).Warn("ipc_permission_denied", "window", window, "webview", view, "origin", ipc.OriginFromURL(document), "cmd", command, "error", reason)
}

// A Tauri label can be explicitly empty. Only the active app's registry
// can distinguish that pair from a missing native request identity.
func (a *App) registeredPair(window, view string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	native := a.native
	a.mu.Unlock()
	if native == nil {
		return false
	}
	v := native.GetWebview(view)
	return v != nil && v.Label() == view && v.WindowLabel() == window && v.IsRegistered()
}

type commandRefusal struct {
	error
	origin port.Origin
}

func (e commandRefusal) ACLOrigin() port.Origin { return e.origin }

func (d *documentPolicy) authorizeWithDoc(window, view, document, command string, appDoc bool, owner *App) (context.Context, string, error) {
	deny := func(err error) (context.Context, string, error) {
		return nil, "", fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	origin := ipc.OriginFromURL(document)
	if origin == "" || command == "" || (window == "" || view == "") && !owner.registeredPair(window, view) {
		return deny(errors.New("ipc permission denied: missing native request identity"))
	}
	ownBlank := appDoc && strings.EqualFold(origin, "about:blank")
	if d.useTauriOrigin && !ownBlank {
		// Validate the raw scheme and authority of document before URL
		// normalization so uppercase scheme/host, userinfo, trailing dots,
		// default ports (:80/:443), and opaque origins are always refused.
		if _, err := parseStrictOrigin(rawOriginOfURL(document)); err != nil {
			return deny(fmt.Errorf("ipc permission denied: invalid origin %q", document))
		}
	}
	if d.blocked(window) || d.blocked(view) {
		return deny(fmt.Errorf("ipc permission denied: ipc disabled for window %q", window))
	}
	policy, guard := d.windowPolicy(window)
	call := ipc.PageCall{Window: window, Webview: view, ExactLabels: true, Origin: origin, PageURL: document, AppDocument: ownBlank}
	// Identity, disabled windows and inactive documents retain their
	// own errors. Only the command check can report an ACL rejection.
	refuseCommand := func(err error) (context.Context, string, error) {
		_, _, reason := deny(err)
		if d.sourceDebug && d.useTauriOrigin && command != port.FetchChannelCommand {
			where := port.RemoteOrigin(document)
			if ownBlank || policy.IsLocalOrigin(origin, document) {
				where = port.LocalOrigin()
			}
			reason = commandRefusal{reason, where}
		}
		return nil, "", reason
	}
	var scope *ipc.CommandScope
	if command != port.FetchChannelCommand && !d.decides() && (d.Direct != nil || d.Router != nil) {
		if err := guard.Authorize(call, command); err != nil {
			return refuseCommand(err)
		}
	} else if ownBlank {
		if d.useTauriOrigin && (d.Policy == nil || len(d.Policy.LocalOrigins) == 0) {
			eff := *guard.Policy
			eff.LocalOrigins = append(slices.Clip(eff.LocalOrigins), "about:blank")
			guard.Policy = &eff
		}
		if command != port.FetchChannelCommand {
			var err error
			scope, err = guard.AuthorizeScoped(call, command)
			if err != nil {
				return refuseCommand(err)
			}
		} else if d.Policy != nil && len(d.Policy.LocalOrigins) > 0 && !ipc.MatchOriginList(d.Policy.LocalOrigins, "about:blank", "") {
			return deny(fmt.Errorf("ipc permission denied: command %q not allowed from remote origin %q on window %q", command, origin, window))
		}
	} else {
		// Use the effective origins and the native pair for every page,
		// including a child view that has moved to another window.
		check := ipc.RuntimeGuard{Policy: policy}
		var err error
		if command == port.FetchChannelCommand {
			err = check.AuthorizeOrigin(call, command)
		} else {
			scope, err = check.AuthorizeScoped(call, command)
		}
		if err != nil {
			return refuseCommand(err)
		}
	}
	if !policy.ShouldInjectBridgeForWebview(window, view) {
		return deny(fmt.Errorf("ipc permission denied: ipc disabled for window %q", window))
	}
	ctx := context.Background()
	if d.DocumentContext != nil {
		ctx = d.DocumentContext(window, view)
		if ctx == nil || ctx.Err() != nil {
			return deny(errors.New("ipc permission denied: inactive document"))
		}
	}
	ctx = guard.Context(ctx, call)
	// Carry this snapshot's locality decision to the host ACL lookup.
	ctx = context.WithValue(ctx, port.Origin{}, policy.IsLocalOrigin(origin, document))
	if command != port.FetchChannelCommand && d.Policy != nil && d.Policy.ScopedACL && d.Policy.IsActive() {
		ctx = ipc.WithCommandScope(ctx, scope)
	}
	return ctx, policy.CommandKey(command), nil
}

// Scripts keeps the port's marked key closure separate and top-frame-only.
// Origin checks execute in the new document on every navigation. The native
// check remains authoritative, including when a script does not run.
func (d *documentPolicy) Scripts(window, view string, generated, user []rt.InitializationScript) []rt.InitializationScript {
	enabled := !d.blocked(window) && !d.blocked(view) && d.Policy.ShouldInjectBridgeForWebview(window, view)
	guard := d.guard(window)
	bootstrapPol := guard.Policy
	if !d.useTauriOrigin {
		bootstrapPol = guard.BootstrapPolicy()
	} else if d.Policy == nil || len(d.Policy.LocalOrigins) == 0 {
		// LoadHTML can start at about:blank. The native check still requires OwnDocument.
		bootstrapPol.LocalOrigins = append(bootstrapPol.LocalOrigins, "about:blank")
	}
	var out []rt.InitializationScript
	bridge, internals, legacyGlobal := ipc.BridgeScript(), ipc.TauriInternalsScript(), ipc.GlobalTauriScript()
	addBridge := func(s rt.InitializationScript) {
		s.ForMainFrameOnly = true
		s.Script = ipc.WebviewStartScripts(bootstrapPol, window, view, false, []string{s.Script}, nil)[0]
		out = append(out, s)
	}
	if enabled {
		label, _ := json.Marshal(window)
		first := "window.__GOURI_WINDOW_LABEL__ = " + string(label) + ";"
		if d.sourceGlobals != nil && d.sourceGlobals.declarations != "" {
			addBridge(rt.InitializationScript{Script: d.sourceGlobals.declarations, GlobalDeclarations: true})
		}
		addBridge(rt.InitializationScript{Script: first})
		for _, s := range generated {
			addBridge(s)
		}
		// Inject the source crate's unchanged scripts/bundle.global.js where Tauri
		// injects global API scripts (after core/plugins/isolation, before user
		// scripts). Gouri's own internals and SDK live beside it without
		// modifying any upstream function.
		if d.sourceGlobals != nil {
			// Only Cargo-linked guest APIs belong to the original page. A
			// registered backend is not required for their JavaScript to exist.
			for _, script := range d.sourceGlobals.scripts {
				addBridge(rt.InitializationScript{Script: script})
			}
		} else if d.global {
			// Native Gouri apps can also use the legacy pkg/plugin exports.
			addBridge(rt.InitializationScript{Script: tauri.GlobalTauriScriptForVersion(d.crateVersion)})
			for _, s := range d.GlobalAPIs {
				addBridge(rt.InitializationScript{Script: s})
			}
			addBridge(rt.InitializationScript{Script: "(function () {\nconst tauri = window.__TAURI__;\n" + legacyGlobal + `
const own = window.__TAURI__;
window.__TAURI__ = tauri;
for (const name of Object.getOwnPropertyNames(own)) {
  if (!(name in tauri)) Object.defineProperty(tauri, name, Object.getOwnPropertyDescriptor(own, name));
}
})();`})
		}
		addBridge(rt.InitializationScript{Script: `window.__GOURI_INTERNALS__ = {invoke: window.__GOURI_INVOKE__ || window.__TAURI_INTERNALS__.invoke};` + "\n" + strings.TrimSuffix(bridge, internals)})
	}
	addUser := func(s rt.InitializationScript) {
		if s.InvokeKeyScript {
			return
		}
		// Framework scripts are installed above. An application may have put its own code behind one, and a second bridge
		// would take the place of the first.
		for _, framework := range []string{bridge, internals, legacyGlobal} {
			s.Script = strings.ReplaceAll(s.Script, framework, "")
		}
		// Avoid loading a historical bundle in projects that use only npm imports.
		if strings.Contains(s.Script, "__TAURI_IIFE__") {
			s.Script = strings.ReplaceAll(s.Script, tauri.GlobalTauriScriptForVersion(d.crateVersion), "")
		}
		if strings.TrimSpace(s.Script) != "" {
			out = append(out, s)
		}
	}
	for _, script := range d.InitScripts {
		addUser(rt.InitializationScript{Script: script, ForMainFrameOnly: true})
	}
	for _, s := range user {
		addUser(s)
	}
	return out
}

// AddCapability keeps the document guard, bound command router and native
// authority in sync. Resolve against the most recent policy, including
// earlier runtime additions. The builder has already run outside the lock.
func (s *policySlot) AddCapability(file acl.CapabilityFile) error {
	a := s.owner.Load()
	if a == nil {
		return errors.New("runtime capabilities require a running desktop application")
	}
	data, err := json.Marshal(file.All())
	if err != nil {
		return err
	}
	a.policyWrite.Lock()
	defer a.policyWrite.Unlock()
	a.mu.Lock()
	policy, cfg := a.opts.Policy, a.config
	active := a.ipc == s && a.authority != nil && a.phase < stopping
	a.mu.Unlock()
	if !active {
		return errors.New("desktop IPC policy is no longer active")
	}
	if policy == nil && !cfg.App.TauriWindowDefaults {
		return errors.New("runtime capabilities require a Tauri capability policy")
	}
	next, err := policy.WithRuntimeCapabilities(data, cfg, a.effectiveGOOS(), runtime.GOARCH)
	if err != nil {
		return err
	}
	return a.installPolicy(next)
}
