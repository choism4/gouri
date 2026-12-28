package ipc

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/glob"
	"github.com/choism4/gouri/pkg/core"
)

// ErrCodePermissionDenied is returned when an IPC request violates per-window or per-origin policy.
const ErrCodePermissionDenied = "ERR_PERMISSION_DENIED"

// CapabilityRule defines scoped IPC permissions for matching windows, webviews and origins.
type CapabilityRule struct {
	ID                  string   `json:"id,omitempty"`
	Windows             []string `json:"windows,omitempty"`
	Webviews            []string `json:"webviews,omitempty"`
	AllowedOrigins      []string `json:"allowedOrigins,omitempty"`
	AllowedCommands     []string `json:"allowedCommands,omitempty"`
	DeniedCommands      []string `json:"deniedCommands,omitempty"`
	AllowGlobalBridge   bool     `json:"allowGlobalBridge,omitempty"`
	DisableGlobalBridge bool     `json:"disableGlobalBridge,omitempty"`
	// Scopes attaches command scopes (for example fs path globs) to the
	// commands they were granted with.
	Scopes []ScopedCommands `json:"scopes,omitempty"`
	// GlobalScopes holds scope entries that apply to every command of a
	// plugin (keyed by Tauri plugin name, e.g. "fs") for callers matched by
	// this rule.
	GlobalScopes map[string]*CommandScope `json:"globalScopes,omitempty"`
	// Local makes the rule match the application's own content (the
	// policy's effective local origins, evaluated at authorization time) in
	// addition to AllowedOrigins, like a Tauri capability with local: true.
	// AllowedOrigins then lists remote origins only.
	Local bool `json:"local,omitempty"`
	// DenyAllWindows makes DeniedCommands, and the deny entries of
	// GlobalScopes, count in every window instead of only in Windows. Rules
	// built from capability files set it, because Tauri checks a denied
	// command before it looks at the window.
	DenyAllWindows bool `json:"denyAllWindows,omitempty"`
	// notes are remarks about the permissions for the log at the start.
	notes         []string
	buildCommands []string              // collected before filtering for the target platform
	references    []permissionReference // immutable source identifiers for developer diagnostics
}

type permissionReference struct {
	command, permission string
	deny                bool
}

// IPCPolicy enforces per-window and per-origin IPC isolation across WebView bridge
// injection and Router command dispatch.
type IPCPolicy struct {
	// DisableIPCWindows lists window labels (exact or glob) where IPC is completely disabled.
	DisableIPCWindows []string `json:"disableIpcWindows,omitempty"`
	// Rules defines capability rules evaluated for bridge setup and IPC command authorization.
	// When Rules is non-empty (or DefaultDeny is true), access is fail-closed: a window/origin
	// must match at least one rule permitting the command.
	Rules []CapabilityRule `json:"rules,omitempty"`
	// DefaultDeny rejects IPC commands when no rule matches, even if Rules is empty.
	DefaultDeny bool `json:"defaultDeny,omitempty"`
	// LocalOrigins, when set, is the complete list of origins treated as the
	// application's own content. It replaces DefaultLocalOrigins, the devUrl
	// and the origins of runtime.WithLocalOrigins. Calls from any other origin
	// need a rule that lists that origin explicitly in AllowedOrigins.
	LocalOrigins []string `json:"localOrigins,omitempty"`
	// AllowLocalAppCommands mirrors Tauri's ACL semantics for application
	// (non-"plugin:") commands: when no capability declares application
	// permissions, app commands are allowed from local origins without a
	// matching rule. Set by ParseTauriCapabilitiesDir.
	AllowLocalAppCommands bool `json:"allowLocalAppCommands,omitempty"`
	// ScopedACL marks a policy built from Tauri capabilities. The Router then
	// attaches the resolved command scope to every authorized call so plugins
	// enforce capability scopes (an empty scope allows nothing).
	ScopedACL bool `json:"scopedAcl,omitempty"`
	// AllowAllCommands switches the permission checks off: every command may
	// be called from the application's own pages. Pages from other origins
	// still need a rule. It can only be set in Go; see AllowAll.
	AllowAllCommands bool `json:"-"`

	// security is the configuration LoadCapabilities built the policy from.
	security  *core.SecurityConfig
	sources   map[string][]permissionReference
	selection *commandSelection
	// Older dialog plugins expose three independent message permissions.
	dialogQuestions   bool
	denyAcrossOrigins bool
	// Command names in a source plugin manifest are literal. Native Gouri
	// policies also support camelCase aliases. Immutable after loading.
	sourcePlugins map[string]bool
}

// DeniesAcrossOrigins reports the pre-2.12 Tauri command rule. Earlier
// releases tested for a deny entry even if no execution context matched.
func (p *IPCPolicy) DeniesAcrossOrigins() bool { return p != nil && p.denyAcrossOrigins }

// PermissionReferences returns the original leaf permission names for
// developer errors. Command checks use the deduplicated rules instead.
func (p *IPCPolicy) PermissionReferences(capability, command string, deny bool) []string {
	if p == nil {
		return nil
	}
	var names []string
	for _, ref := range p.sources[capability] {
		if ref.command == command && ref.deny == deny {
			names = append(names, ref.permission)
		}
	}
	return names
}

// AllowAll returns a policy without permission checks for the application's own
// pages: they may call every registered command, plugins included. It is meant
// for programs that load no content but their own and do not want a capability
// file. Pages from other origins stay refused.
func AllowAll() *IPCPolicy { return &IPCPolicy{AllowAllCommands: true} }

// decides reports whether p says anything about which commands are allowed. A
// nil or empty policy does not.
func (p *IPCPolicy) decides() bool {
	return p != nil && (p.AllowAllCommands || p.DefaultDeny || len(p.Rules) > 0)
}

// localOrigins returns the effective local origin patterns of p.
func (p *IPCPolicy) localOrigins() []string {
	if p != nil && len(p.LocalOrigins) > 0 {
		return p.LocalOrigins
	}
	return DefaultLocalOrigins
}

// IsLocalOrigin reports whether (origin, pageURL) is the application's own
// content according to p (or DefaultLocalOrigins when p is nil). A call with
// neither origin nor page URL is in-process and treated as local. The devUrl,
// WithLocalOrigins and about:blank documents are known to the runtime only and
// are not local here.
func (p *IPCPolicy) IsLocalOrigin(origin, pageURL string) bool {
	return p.isLocal(caller{origin: origin, pageURL: pageURL})
}

func (p *IPCPolicy) isLocal(c caller) bool {
	eff := c.effectiveOrigin()
	switch {
	case eff == "" && !c.own:
		// Go code calling the router has no page. A message from a page whose
		// address the runtime could not tell is not local.
		return !c.fromPage
	case eff == "" || strings.EqualFold(eff, aboutBlank):
		return c.own && (len(p.localOriginsOverride()) == 0 || MatchOriginList(p.LocalOrigins, aboutBlank, ""))
	case len(p.localOriginsOverride()) > 0:
		return MatchOriginList(p.LocalOrigins, eff, c.pageURL)
	}
	return c.own || MatchOriginList(DefaultLocalOrigins, eff, c.pageURL)
}

func (p *IPCPolicy) localOriginsOverride() []string {
	if p == nil {
		return nil
	}
	return p.LocalOrigins
}

func (r *CapabilityRule) matchesTarget(window, webview string) bool {
	return matchCapabilityLabel(r.Windows, window) || matchCapabilityLabel(r.Webviews, webview)
}

// Match Tauri's label grammar independently of command and URL wildcards.
// Literal labels and the common all-labels pattern avoid parsing a glob.
func matchCapabilityLabel(patterns []string, label string) bool {
	for _, pat := range patterns {
		if pat == "*" {
			return true
		}
		if !strings.ContainsAny(pat, "*?[\\/") {
			if pat == label {
				return true
			}
			continue
		}
		if pattern, err := glob.New(pat); err == nil && pattern.Matches(label) {
			return true
		}
	}
	return false
}

// AllowsRemoteOrigin reports whether some rule matching windowLabel lists
// (origin, pageURL) explicitly in its AllowedOrigins.
func (p *IPCPolicy) AllowsRemoteOrigin(windowLabel, origin, pageURL string) bool {
	label := normalizeWindowLabel(windowLabel)
	return p.allowsRemoteOrigin(label, label, origin, pageURL)
}

func (p *IPCPolicy) allowsRemoteOrigin(label, view, origin, pageURL string) bool {
	if p == nil {
		return false
	}
	for _, r := range p.Rules {
		if !r.matchesTarget(label, view) || len(r.AllowedOrigins) == 0 {
			continue
		}
		if MatchOriginList(r.AllowedOrigins, origin, pageURL) {
			return true
		}
	}
	return false
}

// matchesOrigin reports whether rule r applies to the caller. A non-Local
// rule without AllowedOrigins applies to every origin (hand-written policies);
// a Local rule applies to the application's own content and to its
// AllowedOrigins.
func (r *CapabilityRule) matchesOrigin(c caller, local bool) bool {
	if r.Local {
		return local || MatchOriginList(r.AllowedOrigins, c.origin, c.pageURL)
	}
	return len(r.AllowedOrigins) == 0 || MatchOriginList(r.AllowedOrigins, c.origin, c.pageURL)
}

// AuthorizeOrigin rejects calls coming from a remote (non-local) origin unless
// a capability rule for windowLabel explicitly allows that origin. This gate
// applies even when no policy is configured, matching Tauri where remote
// content can never reach IPC without a "remote" capability.
func (p *IPCPolicy) AuthorizeOrigin(windowLabel, origin, pageURL, cmd string) error {
	return p.authorizeOrigin(caller{window: windowLabel, origin: origin, pageURL: pageURL}, cmd)
}

func (p *IPCPolicy) authorizeOrigin(c caller, cmd string) error {
	label, view := c.labels()
	if p.isLocal(c) || p.allowsRemoteOrigin(label, view, c.origin, c.pageURL) {
		return nil
	}
	return fmt.Errorf("ipc permission denied: command %q not allowed from remote origin %q on window %q%s", cmd, c.effectiveOrigin(), label, ownServerHint(c.effectiveOrigin()))
}

// AuthorizeNative authorizes an IPC message received from a webview: it applies
// the remote-origin gate and then the capability policy. Without a policy, core
// and plugin commands are refused. The runtimes use RuntimeGuard, which also
// knows the devUrl and the documents the application loaded itself.
func (p *IPCPolicy) AuthorizeNative(windowLabel, origin, pageURL, cmd string) error {
	_, err := p.authorizeCall(caller{window: windowLabel, origin: origin, pageURL: pageURL, fromPage: true, message: true}, cmd)
	return err
}

// authorizeCall applies the remote-origin gate and then the policy.
func (p *IPCPolicy) authorizeCall(c caller, cmd string) (*CommandScope, error) {
	if err := p.authorizeOrigin(c, cmd); err != nil {
		return nil, err
	}
	return p.authorizeCommand(c, cmd)
}

// Clone returns a deep copy of p (or nil if p is nil).
func (p *IPCPolicy) Clone() *IPCPolicy {
	if p == nil {
		return nil
	}
	cp := &IPCPolicy{
		DisableIPCWindows:     append([]string(nil), p.DisableIPCWindows...),
		DefaultDeny:           p.DefaultDeny,
		LocalOrigins:          append([]string(nil), p.LocalOrigins...),
		AllowLocalAppCommands: p.AllowLocalAppCommands,
		ScopedACL:             p.ScopedACL,
		AllowAllCommands:      p.AllowAllCommands,
		dialogQuestions:       p.dialogQuestions,
		denyAcrossOrigins:     p.denyAcrossOrigins,
		sourcePlugins:         p.sourcePlugins,
		security:              p.security,
		sources:               p.sources,
		selection:             p.selection, // immutable once the policy is loaded
	}
	if len(p.Rules) > 0 {
		cp.Rules = make([]CapabilityRule, len(p.Rules))
		for i, r := range p.Rules {
			cp.Rules[i] = CapabilityRule{
				ID:                  r.ID,
				Windows:             append([]string(nil), r.Windows...),
				Webviews:            append([]string(nil), r.Webviews...),
				AllowedOrigins:      append([]string(nil), r.AllowedOrigins...),
				AllowedCommands:     append([]string(nil), r.AllowedCommands...),
				DeniedCommands:      append([]string(nil), r.DeniedCommands...),
				AllowGlobalBridge:   r.AllowGlobalBridge,
				DisableGlobalBridge: r.DisableGlobalBridge,
				Local:               r.Local,
				DenyAllWindows:      r.DenyAllWindows,
			}
			for _, sc := range r.Scopes {
				cp.Rules[i].Scopes = append(cp.Rules[i].Scopes, ScopedCommands{
					Commands: append([]string(nil), sc.Commands...),
					Scope:    *sc.Scope.clone(),
				})
			}
			if len(r.GlobalScopes) > 0 {
				cp.Rules[i].GlobalScopes = make(map[string]*CommandScope, len(r.GlobalScopes))
				for k, v := range r.GlobalScopes {
					cp.Rules[i].GlobalScopes[k] = v.clone()
				}
			}
		}
	}
	return cp
}

// IsActive reports whether p enforces any IPC restrictions.
func (p *IPCPolicy) IsActive() bool {
	if p == nil {
		return false
	}
	return len(p.DisableIPCWindows) > 0 || len(p.Rules) > 0 || p.DefaultDeny
}

// IsWindowDisabled reports whether windowLabel is in DisableIPCWindows.
func (p *IPCPolicy) IsWindowDisabled(windowLabel string) bool {
	return p.IsNativeWindowDisabled(normalizeWindowLabel(windowLabel))
}

// IsNativeWindowDisabled checks the exact label of a registered window or view.
func (p *IPCPolicy) IsNativeWindowDisabled(label string) bool {
	if p == nil || len(p.DisableIPCWindows) == 0 {
		return false
	}
	return matchGlobList(p.DisableIPCWindows, label)
}

// ShouldInjectBridge reports whether the global IPC bridge (__GOURI__ / __TAURI_INTERNALS__)
// should be injected for windowLabel during WebView creation.
func (p *IPCPolicy) ShouldInjectBridge(windowLabel string) bool {
	label := normalizeWindowLabel(windowLabel)
	return p.ShouldInjectBridgeForWebview(label, label)
}

// ShouldInjectBridgeForWebview applies bridge settings to the native pair.
func (p *IPCPolicy) ShouldInjectBridgeForWebview(label, view string) bool {
	if p == nil || !p.IsActive() {
		return true
	}
	if p.IsNativeWindowDisabled(label) {
		return false
	}
	if p.AllowLocalAppCommands || p.AllowAllCommands {
		// Tauri exposes the IPC bridge to every local webview; application
		// commands remain callable without a capability.
		return true
	}
	if len(p.Rules) == 0 {
		return !p.DefaultDeny
	}
	for _, r := range p.Rules {
		if !r.matchesTarget(label, view) {
			continue
		}
		if r.DisableGlobalBridge {
			continue
		}
		if len(r.AllowedCommands) > 0 || r.AllowGlobalBridge {
			return true
		}
	}
	return false
}

// AllowedOriginsForWindow returns the union of AllowedOrigins from matching bridge-enabled
// rules for windowLabel. If any matching bridge-enabled rule has empty AllowedOrigins
// (meaning no origin restriction for that rule), restricted is false.
func (p *IPCPolicy) AllowedOriginsForWindow(windowLabel string) (origins []string, restricted bool) {
	label := normalizeWindowLabel(windowLabel)
	return p.allowedOriginsForWebview(label, label)
}

func (p *IPCPolicy) allowedOriginsForWebview(label, view string) (origins []string, restricted bool) {
	if p == nil || len(p.Rules) == 0 {
		return nil, false
	}
	seen := make(map[string]struct{})
	var out []string
	hasMatchingRule := false
	for _, r := range p.Rules {
		if !r.matchesTarget(label, view) {
			continue
		}
		if r.DisableGlobalBridge {
			continue
		}
		if len(r.AllowedCommands) == 0 && !r.AllowGlobalBridge {
			continue
		}
		hasMatchingRule = true
		if len(r.AllowedOrigins) == 0 && !r.Local {
			return nil, false
		}
		ruleOrigins := r.AllowedOrigins
		if r.Local {
			ruleOrigins = append(append([]string(nil), p.localOrigins()...), r.AllowedOrigins...)
		}
		for _, o := range ruleOrigins {
			trimmed := strings.TrimSpace(o)
			if trimmed == "" {
				continue
			}
			if _, ok := seen[trimmed]; !ok {
				seen[trimmed] = struct{}{}
				out = append(out, trimmed)
			}
		}
	}
	if !hasMatchingRule {
		return nil, false
	}
	return out, true
}

// Authorize checks whether cmd is permitted from (windowLabel, origin, pageURL).
// Returns nil when permitted or an error prefixed with "ipc permission denied: ..." when rejected.
// It does not apply the remote-origin gate; AuthorizeNative does.
func (p *IPCPolicy) Authorize(windowLabel, origin, pageURL, cmd string) error {
	_, err := p.AuthorizeScoped(windowLabel, origin, pageURL, cmd)
	return err
}

// AuthorizeScoped is Authorize that also returns the merged command scope
// (command-specific and plugin-global entries of every matching rule). The
// scope is nil when the policy does not decide about commands.
func (p *IPCPolicy) AuthorizeScoped(windowLabel, origin, pageURL, cmd string) (*CommandScope, error) {
	return p.authorizeCommand(caller{window: windowLabel, origin: origin, pageURL: pageURL}, cmd)
}

func (p *IPCPolicy) authorizeCommand(c caller, cmd string) (*CommandScope, error) {
	label, view := c.labels()
	if p.IsNativeWindowDisabled(label) {
		return nil, fmt.Errorf("ipc permission denied: ipc disabled for window %q", label)
	}
	local := p.isLocal(c)
	ownCommand := local && !isCoreCommand(cmd)
	if !p.decides() {
		// Go code calling the router directly is not a page.
		if ownCommand || (local && !c.message && c.effectiveOrigin() == "") {
			return nil, nil
		}
		return nil, noPolicyError(cmd, label)
	}
	if p.AllowAllCommands && local {
		return nil, nil
	}
	if len(p.Rules) == 0 {
		if p.AllowLocalAppCommands && ownCommand {
			return nil, nil
		}
		return nil, fmt.Errorf("ipc permission denied: command %q denied by default-deny policy for window %q", cmd, label)
	}

	effOrigin := c.effectiveOrigin()
	gate, hasGate := p.compatGate(cmd)
	literal := p.UsesExactCommandNames(cmd)
	matches := func(list []string) bool {
		return commandListMatches(list, cmd, literal) || (hasGate && commandListMatches(list, gate, literal))
	}

	matchedWindow := false
	matchedOrigin := false
	allowed := false
	denied := false
	scope := &CommandScope{}
	plugin := pluginOfCommand(cmd)

	for i := range p.Rules {
		r := &p.Rules[i]
		inWindow := r.matchesTarget(label, view)
		if !inWindow && !r.DenyAllWindows {
			continue
		}
		// Locality belongs to the caller. Only the explicit remote origin
		// patterns vary per rule. Global denials still apply across windows.
		originOK := r.matchesOrigin(c, local)
		// Before 2.12, Tauri denied the command on every origin once
		// a source capability denied it anywhere. Host rules stay local.
		denyHere := originOK || p.denyAcrossOrigins && r.DenyAllWindows
		if denyHere && (commandListMatches(r.DeniedCommands, cmd, false) || (hasGate && commandListMatches(r.DeniedCommands, gate, false))) {
			denied = true
		}
		globalScope := r.GlobalScopes[plugin]
		if globalScope != nil && r.DenyAllWindows && !(inWindow && originOK) {
			// Tauri keeps one global scope per plugin for all windows and
			// origins. Its deny entries count everywhere; its allow entries
			// stay with the windows and origins of their capability here.
			scope.Deny = appendScopeEntries(scope.Deny, globalScope.Deny)
		}
		if !inWindow {
			continue
		}
		matchedWindow = true
		if !originOK {
			continue
		}
		matchedOrigin = true
		if matches(r.AllowedCommands) {
			allowed = true
			for _, sc := range r.Scopes {
				if matches(sc.Commands) {
					scope.merge(&sc.Scope)
				}
			}
		}
		scope.merge(globalScope)
	}

	if denied {
		return nil, fmt.Errorf("ipc permission denied: command %q is explicitly denied for window %q (origin %q)", cmd, label, effOrigin)
	}
	if p.AllowLocalAppCommands && ownCommand {
		return scope, nil
	}
	if !matchedWindow {
		return nil, fmt.Errorf("ipc permission denied: window %q has no matching capability rule for command %q%s", label, cmd, p.permissionHint(cmd))
	}
	if !matchedOrigin {
		return nil, fmt.Errorf("ipc permission denied: origin %q is not allowed on window %q for command %q", effOrigin, label, cmd)
	}
	if !allowed {
		return nil, fmt.Errorf("ipc permission denied: command %q is not in allowlist for window %q (origin %q)%s", cmd, label, effOrigin, p.permissionHint(cmd))
	}
	return scope, nil
}

// CommandCovers reports whether an entry of AllowedCommands, DeniedCommands or ScopedCommands.Commands applies to
// cmd: by name or glob, in either spelling of a command, or as the upstream command that governs cmd.
func CommandCovers(entry, cmd string) bool {
	return (*IPCPolicy)(nil).CommandCovers(entry, cmd)
}

// CommandCovers applies only the aliases of the project's plugin versions.
func (p *IPCPolicy) CommandCovers(entry, cmd string) bool {
	gate, hasGate := p.compatGate(cmd)
	literal := p.UsesExactCommandNames(cmd)
	return commandMatches(entry, cmd, literal) || (hasGate && commandMatches(entry, gate, literal))
}

// compatCommandGates maps commands the @gouri-apps/tauri-compat shims (and
// earlier vendored copies of them) invoke under a Gouri name to the upstream
// Tauri command whose permission governs the same operation. Capabilities
// written for Tauri can only name upstream commands, so these are authorized,
// denied and scoped as their gate (in addition to rules naming the Gouri
// command itself).
var compatCommandGates = map[string]string{
	// Upstream ask() and confirm() are plugin:dialog|message with buttons.
	"plugin:dialog|ask":     "plugin:dialog|message",
	"plugin:dialog|confirm": "plugin:dialog|message",
	// Upstream FileHandle and Update are Resources closed via plugin:resources|close.
	"plugin:fs|close":      "plugin:resources|close",
	"plugin:updater|close": "plugin:resources|close",
	// Upstream Store is a Resource; the compat shim closes it per plugin.
	"plugin:store|close": "plugin:resources|close",
	// Upstream watchImmediate() is plugin:fs|watch without a delay.
	"plugin:fs|watch_immediate": "plugin:fs|watch",
	// Upstream relaunch() is plugin:process|restart.
	"plugin:process|relaunch": "plugin:process|restart",
	// Upstream restoreStateCurrent() is restore_state with the current label.
	"plugin:window-state|restore_state_current": "plugin:window-state|restore_state",
	// Upstream Window.getByLabel()/getAll() read plugin:window|get_all_windows.
	"plugin:window|exists": "plugin:window|get_all_windows",
	"plugin:window|list":   "plugin:window|get_all_windows",
	// Upstream intercepts close for any webview listening to
	// tauri://close-requested; Gouri arms that interception explicitly.
	"plugin:window|set_close_listener": "plugin:event|listen",
	// Directory getters of earlier compat versions; upstream resolves every
	// BaseDirectory through plugin:path|resolve_directory.
	"plugin:path|home_dir":           "plugin:path|resolve_directory",
	"plugin:path|temp_dir":           "plugin:path|resolve_directory",
	"plugin:path|video_dir":          "plugin:path|resolve_directory",
	"plugin:path|app_data_dir":       "plugin:path|resolve_directory",
	"plugin:path|app_config_dir":     "plugin:path|resolve_directory",
	"plugin:path|app_cache_dir":      "plugin:path|resolve_directory",
	"plugin:path|app_local_data_dir": "plugin:path|resolve_directory",
	"plugin:path|desktop_dir":        "plugin:path|resolve_directory",
	"plugin:path|document_dir":       "plugin:path|resolve_directory",
	"plugin:path|download_dir":       "plugin:path|resolve_directory",
	"plugin:path|runtime_dir":        "plugin:path|resolve_directory",
	"plugin:path|resolve_resource":   "plugin:path|resolve_directory",
	// Gouri's own names for the two window commands of the drag region.
	"__gouri_internal_start_dragging":  "plugin:window|start_dragging",
	"__gouri_internal_toggle_maximize": "plugin:window|internal_toggle_maximize",
}

// IsGatedCommand reports whether cmd is a Gouri alias governed by a
// different command's Tauri permission. It does not grant that permission.
func IsGatedCommand(cmd string) bool {
	return (*IPCPolicy)(nil).IsGatedCommand(cmd)
}

// IsGatedCommand respects the exact command names of the imported project.
func (p *IPCPolicy) IsGatedCommand(cmd string) bool {
	_, ok := p.compatGate(cmd)
	return ok
}

func (p *IPCPolicy) compatGate(cmd string) (string, bool) {
	if p != nil && p.dialogQuestions && (cmd == "plugin:dialog|ask" || cmd == "plugin:dialog|confirm") {
		return "", false
	}
	gate, ok := compatCommandGates[cmd]
	return gate, ok
}

// GatedCommands returns the commands of the @gouri-apps/tauri-compat shims that need the permission of the
// upstream command cmd, sorted.
func GatedCommands(cmd string) []string {
	var out []string
	for own, gate := range compatCommandGates {
		if gate == cmd {
			out = append(out, own)
		}
	}
	slices.Sort(out)
	return out
}

func normalizeWindowLabel(label string) string {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return core.DefaultWindowLabel
	}
	return trimmed
}

func matchGlobList(patterns []string, value string) bool {
	for _, pat := range patterns {
		if pat == "" {
			continue
		}
		if matchGlob(pat, value) {
			return true
		}
	}
	return false
}

// matchGlob matches pattern against s supporting '*' (zero or more chars) and '?' (single char).
func matchGlob(pattern, s string) bool {
	if pattern == "*" {
		return true
	}
	px, sx := 0, 0
	starIdx, matchIdx := -1, 0
	for sx < len(s) {
		if px < len(pattern) && (pattern[px] == '?' || pattern[px] == s[sx]) {
			px++
			sx++
		} else if px < len(pattern) && pattern[px] == '*' {
			starIdx = px
			matchIdx = sx
			px++
		} else if starIdx != -1 {
			px = starIdx + 1
			matchIdx++
			sx = matchIdx
		} else {
			return false
		}
	}
	for px < len(pattern) && pattern[px] == '*' {
		px++
	}
	return px == len(pattern)
}

// BuildOriginCheckedBootstrap wraps scripts in a document-start origin check so
// __GOURI__ / __TAURI_INTERNALS__ are never exposed when a window navigates outside allowedOrigins.
func BuildOriginCheckedBootstrap(allowedOrigins []string, scripts []string) string {
	var body strings.Builder
	for _, s := range scripts {
		if strings.TrimSpace(s) != "" {
			body.WriteString(s)
			body.WriteByte('\n')
		}
	}
	if len(allowedOrigins) == 0 {
		return body.String()
	}

	encodedOrigins, err := json.Marshal(allowedOrigins)
	if err != nil {
		encodedOrigins = []byte("[]")
	}

	return fmt.Sprintf(`(function() {
  var __allowed = %s;
  function __globMatch(pat, val) {
    var re = "^" + String(pat).replace(/[.+^${}()|[\]\\]/g, "\\$&").replace(/\*/g, ".*").replace(/\?/g, ".") + "$";
    return new RegExp(re, "i").test(val);
  }
  function __matchOrigin(pat, orig, href) {
    pat = String(pat || "").trim();
    if (!pat) return false;
    if (pat === "*") return true;
    try {
      var p = new URL(pat.replace(/:\*(?=\/|$)/, ":0"));
      var hasWildPort = /:\*(?=\/|$)/.test(pat);
      var c = new URL(orig && orig !== "null" ? orig : href);
      var ps = p.protocol.toLowerCase();
      var cs = c.protocol.toLowerCase();
      if (!__globMatch(ps, cs)) return false;
      if (ps === "file:") return true;
      var ph = p.hostname.toLowerCase();
      var ch = c.hostname.toLowerCase();
      if (ph.indexOf("*.") === 0) {
        var suf = ph.slice(1);
        if (!(ch.length > suf.length && ch.endsWith(suf))) return false;
      } else if (!__globMatch(ph, ch)) {
        return false;
      }
      if (!hasWildPort) {
        var pp = p.port;
        var cp = c.port;
        if ((ps === "http:" && pp === "80") || (ps === "https:" && pp === "443")) pp = "";
        if ((cs === "http:" && cp === "80") || (cs === "https:" && cp === "443")) cp = "";
        if (pp !== cp) return false;
      }
      if (p.pathname && p.pathname !== "/") {
        var h = new URL(href);
        return __globMatch(p.pathname, h.pathname);
      }
      return true;
    } catch (_) {
      return false;
    }
  }
  var __loc = typeof window !== "undefined" ? window.location : null;
  var __href = __loc ? String(__loc.href || "") : "";
  var __orig = (__loc && __loc.origin && __loc.origin !== "null")
    ? String(__loc.origin)
    : ((__loc && __loc.protocol && __loc.host) ? (__loc.protocol + "//" + __loc.host) : __href);
  var __ok = false;
  for (var i = 0; i < __allowed.length; i++) {
    if (__matchOrigin(__allowed[i], __orig, __href)) {
      __ok = true;
      break;
    }
  }
  if (!__ok) {
    return;
  }
%s
})();`, sanitizeSafeJSONBytes(encodedOrigins), body.String())
}

func sanitizeSafeJSONBytes(b []byte) string {
	s := string(b)
	s = strings.ReplaceAll(s, "\u2028", `\u2028`)
	s = strings.ReplaceAll(s, "\u2029", `\u2029`)
	return s
}

type tauriCapabilityJSON struct {
	Identifier  string            `json:"identifier"`
	Windows     []string          `json:"windows"`
	Webviews    []string          `json:"webviews"`
	Local       *bool             `json:"local"`
	Platforms   []string          `json:"platforms"`
	Permissions []json.RawMessage `json:"permissions"`
	Remote      *struct {
		URLs []string `json:"urls"`
	} `json:"remote"`
}

// ParseTauriCapabilityJSON converts a standard Tauri v2 capability JSON document
// into a Gouri CapabilityRule.
//
// Semantics follow tauri-utils' Capability: the rule applies to the union of
// "windows" or "webviews" (two empty lists match nothing), "local" defaults
// to true, "remote.urls" adds explicitly trusted remote origins, permission
// sets are expanded from the bundled upstream manifests, "deny-*" permissions
// become deny entries that override any allow, and scope entries are kept for
// plugins to enforce. A capability restricted to other "platforms" yields a
// rule that matches nothing.
func ParseTauriCapabilityJSON(data []byte) (CapabilityRule, error) {
	rule, _, err := (permissionResolver{coreMinor: bundledCore}).parseTauriCapability(data)
	return rule, err
}

func (r permissionResolver) parseTauriCapability(data []byte) (CapabilityRule, bool, error) {
	var raw tauriCapabilityJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return CapabilityRule{}, false, fmt.Errorf("parse tauri capability JSON: %w", err)
	}
	return r.buildCapabilityRule(raw)
}

func (r permissionResolver) buildCapabilityRule(raw tauriCapabilityJSON) (CapabilityRule, bool, error) {
	rule := CapabilityRule{ID: strings.TrimSpace(raw.Identifier), DenyAllWindows: true}

	// Patterns are literal inputs to the Tauri glob parser. In particular,
	// "" matches a view explicitly named "", and " main " never matches main.
	windows := dedupStrings(raw.Windows)
	webviews := dedupStrings(raw.Webviews)

	// Local origins are not copied into the rule: they are resolved from the
	// policy at authorization time, so IPCPolicy.LocalOrigins can narrow them.
	local := raw.Local == nil || *raw.Local
	var allowedOrigins []string
	if raw.Remote != nil {
		for _, u := range raw.Remote.URLs {
			if trimmed := strings.TrimSpace(u); trimmed != "" {
				allowedOrigins = append(allowedOrigins, trimmed)
			}
		}
	}
	allowedOrigins = dedupStrings(allowedOrigins)

	appACL := false
	globalScopes := map[string]*CommandScope{}
	for i, permRaw := range raw.Permissions {
		entry, err := parseCapabilityPermission(permRaw)
		if err != nil {
			return CapabilityRule{}, false, fmt.Errorf("capability %q permission #%d: %w", rule.ID, i, err)
		}
		if entry.Identifier == "" {
			return CapabilityRule{}, false, fmt.Errorf("capability %q permission #%d: identifier must not be empty", rule.ID, i)
		}
		res, err := r.resolveTauriPermission(entry)
		if err != nil {
			return CapabilityRule{}, false, fmt.Errorf("capability %q: %w", rule.ID, err)
		}
		appACL = appACL || res.appACL
		rule.references = append(rule.references, res.references...)
		rule.notes = append(rule.notes, res.notes...)
		rule.buildCommands = append(rule.buildCommands, res.buildCommands...)
		rule.AllowedCommands = append(rule.AllowedCommands, res.allow...)
		rule.DeniedCommands = append(rule.DeniedCommands, res.deny...)
		rule.Scopes = append(rule.Scopes, res.scopes...)
		for plugin, sc := range res.globalScopes {
			addGlobalScope(globalScopes, plugin, sc)
		}
	}
	rule.AllowedCommands = dedupStrings(rule.AllowedCommands)
	rule.DeniedCommands = dedupStrings(rule.DeniedCommands)
	if len(globalScopes) > 0 {
		rule.GlobalScopes = globalScopes
	}

	if err := checkPlatforms(raw.Platforms); err != nil {
		return CapabilityRule{}, false, fmt.Errorf("capability %q: %w", rule.ID, err)
	}
	// A capability for another platform, or for no platform at all (an empty
	// list), is inactive: it neither allows nor denies.
	if (raw.Platforms != nil && len(raw.Platforms) == 0) || !r.includesTarget(raw.Platforms) {
		return CapabilityRule{ID: rule.ID, buildCommands: rule.buildCommands}, appACL, nil
	}
	if r.target != "" && (len(rule.AllowedCommands) > 0 || len(rule.DeniedCommands) > 0) {
		if err := validateCapabilityPatterns(raw, local); err != nil {
			return CapabilityRule{}, false, fmt.Errorf("capability %q: %w", rule.ID, err)
		}
	}
	// A capability without any origin matches nothing.
	if !local && len(allowedOrigins) == 0 {
		return CapabilityRule{ID: rule.ID, buildCommands: rule.buildCommands}, appACL, nil
	}
	// Tauri matches the host window OR the invoking webview. Keeping
	// the labels separate is essential when a window contains multiple views.
	rule.Windows = windows
	rule.Webviews = webviews
	rule.Local = local
	rule.AllowedOrigins = allowedOrigins
	rule.AllowGlobalBridge = (len(windows) > 0 || len(webviews) > 0) && len(rule.AllowedCommands) > 0
	return rule, appACL, nil
}

// MapTauriPermissionToCommands translates a Tauri v2 permission identifier (such as
// "core:default", "dialog:allow-open", "fs:allow-read-text-file", or a custom command)
// into the fully qualified IPC commands it allows, expanding permission sets from
// the bundled upstream manifests. Deny permissions, scope-only permissions and
// unknown identifiers map to no allowed commands.
func MapTauriPermissionToCommands(perm string) []string {
	trimmed := strings.TrimSpace(perm)
	if trimmed == "" {
		return nil
	}
	res, err := (permissionResolver{coreMinor: bundledCore}).resolveTauriPermission(capabilityPermission{Identifier: trimmed})
	if err != nil {
		return nil
	}
	return dedupStrings(res.allow)
}

func dedupStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}
