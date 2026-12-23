package ipc

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// ErrCodePermissionDenied is returned when an IPC request violates per-window or per-origin policy.
const ErrCodePermissionDenied = "ERR_PERMISSION_DENIED"

// CapabilityRule defines scoped IPC permissions for matching windows and origins.
type CapabilityRule struct {
	ID                  string   `json:"id,omitempty"`
	Windows             []string `json:"windows,omitempty"`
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
	// LocalOrigins overrides DefaultLocalOrigins: the origins treated as the
	// application's own content. Calls from any other origin need a rule that
	// lists that origin explicitly in AllowedOrigins.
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
}

// DefaultLocalOrigins are the origins Gouri treats as the application's own
// content: the gouri:// app protocol (and its http(s)://gouri.localhost form)
// plus loopback dev servers. Every other origin is remote and can only reach
// IPC through a capability that lists it explicitly.
var DefaultLocalOrigins = []string{
	"gouri://localhost",
	"http://gouri.localhost",
	"https://gouri.localhost",
	"http://localhost:*",
	"https://localhost:*",
	"http://127.0.0.1:*",
	"https://127.0.0.1:*",
	"http://[::1]:*",
	// Top-level documents loaded from an HTML string by the application
	// (Window.LoadHTML without a base URL) report the opaque about:blank
	// origin. Subframes and popups inherit their creator's origin instead, so
	// remote content cannot obtain this origin with its own script.
	"about:blank",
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
// neither origin nor page URL is in-process and treated as local.
func (p *IPCPolicy) IsLocalOrigin(origin, pageURL string) bool {
	if strings.TrimSpace(origin) == "" && strings.TrimSpace(pageURL) == "" {
		return true
	}
	effOrigin := strings.TrimSpace(origin)
	if effOrigin == "" {
		effOrigin = OriginFromURL(pageURL)
	}
	for _, pat := range p.localOrigins() {
		pat = strings.TrimSpace(pat)
		if !strings.Contains(pat, "://") {
			// Opaque origins (about:blank) only ever match exactly.
			if pat != "" && strings.EqualFold(pat, effOrigin) {
				return true
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(effOrigin), "about:") || strings.HasPrefix(strings.ToLower(effOrigin), "data:") || strings.HasPrefix(strings.ToLower(effOrigin), "blob:") {
			continue
		}
		if MatchOrigin(pat, effOrigin, pageURL) {
			return true
		}
	}
	return false
}

// AllowsRemoteOrigin reports whether some rule matching windowLabel lists
// (origin, pageURL) explicitly in its AllowedOrigins.
func (p *IPCPolicy) AllowsRemoteOrigin(windowLabel, origin, pageURL string) bool {
	if p == nil {
		return false
	}
	label := normalizeWindowLabel(windowLabel)
	for _, r := range p.Rules {
		if !matchGlobList(r.Windows, label) || len(r.AllowedOrigins) == 0 {
			continue
		}
		if MatchOriginList(r.AllowedOrigins, origin, pageURL) {
			return true
		}
	}
	return false
}

// ruleMatchesOrigin reports whether rule r applies to (origin, pageURL). A
// non-Local rule without AllowedOrigins applies to every origin (hand-written
// policies); a Local rule applies to the policy's local origins and to its
// AllowedOrigins.
func (p *IPCPolicy) ruleMatchesOrigin(r CapabilityRule, origin, pageURL string) bool {
	if r.Local {
		if p.IsLocalOrigin(origin, pageURL) {
			return true
		}
		return len(r.AllowedOrigins) > 0 && MatchOriginList(r.AllowedOrigins, origin, pageURL)
	}
	return len(r.AllowedOrigins) == 0 || MatchOriginList(r.AllowedOrigins, origin, pageURL)
}

// AuthorizeOrigin rejects calls coming from a remote (non-local) origin unless
// a capability rule for windowLabel explicitly allows that origin. This gate
// applies even when no policy is configured, matching Tauri where remote
// content can never reach IPC without a "remote" capability.
func (p *IPCPolicy) AuthorizeOrigin(windowLabel, origin, pageURL, cmd string) error {
	if p.IsLocalOrigin(origin, pageURL) {
		return nil
	}
	if p.AllowsRemoteOrigin(windowLabel, origin, pageURL) {
		return nil
	}
	effOrigin := strings.TrimSpace(origin)
	if effOrigin == "" {
		effOrigin = OriginFromURL(pageURL)
	}
	return fmt.Errorf("ipc permission denied: command %q not allowed from remote origin %q on window %q", cmd, effOrigin, normalizeWindowLabel(windowLabel))
}

// AuthorizeNative is the single authorization entry point for IPC messages
// received from a webview: it applies the remote-origin gate and then the
// capability policy (when active).
func (p *IPCPolicy) AuthorizeNative(windowLabel, origin, pageURL, cmd string) error {
	if err := p.AuthorizeOrigin(windowLabel, origin, pageURL, cmd); err != nil {
		return err
	}
	return p.Authorize(windowLabel, origin, pageURL, cmd)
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
	}
	if len(p.Rules) > 0 {
		cp.Rules = make([]CapabilityRule, len(p.Rules))
		for i, r := range p.Rules {
			cp.Rules[i] = CapabilityRule{
				ID:                  r.ID,
				Windows:             append([]string(nil), r.Windows...),
				AllowedOrigins:      append([]string(nil), r.AllowedOrigins...),
				AllowedCommands:     append([]string(nil), r.AllowedCommands...),
				DeniedCommands:      append([]string(nil), r.DeniedCommands...),
				AllowGlobalBridge:   r.AllowGlobalBridge,
				DisableGlobalBridge: r.DisableGlobalBridge,
				Local:               r.Local,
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
	if p == nil || len(p.DisableIPCWindows) == 0 {
		return false
	}
	label := normalizeWindowLabel(windowLabel)
	return matchGlobList(p.DisableIPCWindows, label)
}

// ShouldInjectBridge reports whether the global IPC bridge (__GOURI__ / __TAURI_INTERNALS__)
// should be injected for windowLabel during WebView creation.
func (p *IPCPolicy) ShouldInjectBridge(windowLabel string) bool {
	if p == nil || !p.IsActive() {
		return true
	}
	label := normalizeWindowLabel(windowLabel)
	if p.IsWindowDisabled(label) {
		return false
	}
	if len(p.Rules) == 0 {
		return !p.DefaultDeny
	}
	if p.AllowLocalAppCommands {
		// Tauri exposes the IPC bridge to every local webview; application
		// commands remain callable without a capability.
		return true
	}
	for _, r := range p.Rules {
		if !matchGlobList(r.Windows, label) {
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
	if p == nil || len(p.Rules) == 0 {
		return nil, false
	}
	label := normalizeWindowLabel(windowLabel)
	seen := make(map[string]struct{})
	var out []string
	hasMatchingRule := false
	for _, r := range p.Rules {
		if !matchGlobList(r.Windows, label) {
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
func (p *IPCPolicy) Authorize(windowLabel, origin, pageURL, cmd string) error {
	_, err := p.AuthorizeScoped(windowLabel, origin, pageURL, cmd)
	return err
}

// AuthorizeScoped is Authorize that also returns the merged command scope
// (command-specific and plugin-global entries of every matching rule). The
// scope is nil when the policy is inactive.
func (p *IPCPolicy) AuthorizeScoped(windowLabel, origin, pageURL, cmd string) (*CommandScope, error) {
	if p == nil || !p.IsActive() {
		return nil, nil
	}
	label := normalizeWindowLabel(windowLabel)
	if p.IsWindowDisabled(label) {
		return nil, fmt.Errorf("ipc permission denied: ipc disabled for window %q", label)
	}
	if len(p.Rules) == 0 {
		if p.DefaultDeny {
			return nil, fmt.Errorf("ipc permission denied: command %q denied by default-deny policy for window %q", cmd, label)
		}
		return nil, nil
	}

	effOrigin := strings.TrimSpace(origin)
	if effOrigin == "" && pageURL != "" {
		effOrigin = OriginFromURL(pageURL)
	}
	gate, hasGate := compatCommandGates[cmd]
	matches := func(list []string) bool {
		return commandListMatches(list, cmd) || (hasGate && commandListMatches(list, gate))
	}
	allows := matches
	if needs, ok := combinedCommands[cmd]; ok {
		gate, hasGate = needs, true
		allows = func(list []string) bool { return commandListMatches(list, needs) }
	}

	matchedWindow := false
	matchedOrigin := false
	allowed := false
	denied := false
	scope := &CommandScope{}
	plugin := pluginOfCommand(cmd)

	for _, r := range p.Rules {
		if !matchGlobList(r.Windows, label) {
			continue
		}
		matchedWindow = true
		if !p.ruleMatchesOrigin(r, origin, pageURL) {
			continue
		}
		matchedOrigin = true
		if matches(r.DeniedCommands) {
			denied = true
		}
		if allows(r.AllowedCommands) {
			allowed = true
			for _, sc := range r.Scopes {
				if matches(sc.Commands) {
					scope.merge(&sc.Scope)
				}
			}
		}
		if plugin != "" {
			if gs, ok := r.GlobalScopes[plugin]; ok {
				scope.merge(gs)
			}
		}
	}

	if denied {
		return nil, fmt.Errorf("ipc permission denied: command %q is explicitly denied for window %q (origin %q)", cmd, label, effOrigin)
	}
	if p.AllowLocalAppCommands && !strings.HasPrefix(cmd, "plugin:") && p.IsLocalOrigin(origin, pageURL) {
		return scope, nil
	}
	if !matchedWindow {
		return nil, fmt.Errorf("ipc permission denied: window %q has no matching capability rule for command %q", label, cmd)
	}
	if !matchedOrigin {
		return nil, fmt.Errorf("ipc permission denied: origin %q is not allowed on window %q for command %q", effOrigin, label, cmd)
	}
	if !allowed {
		return nil, fmt.Errorf("ipc permission denied: command %q is not in allowlist for window %q (origin %q)", cmd, label, effOrigin)
	}
	return scope, nil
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
}

// combinedCommands maps commands that do more in Gouri than the Tauri command of the
// same name to the Tauri command that covers all of it. Only a grant of the latter
// allows them; a denial of either denies them.
var combinedCommands = map[string]string{
	// Upstream's creates a window without a web view. Gouri has no such window: its
	// command, kept for earlier compat versions, also loads a page into it.
	"plugin:window|create": "plugin:webview|create_webview_window",
}

func normalizeWindowLabel(label string) string {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return core.DefaultWindowLabel
	}
	return trimmed
}

// MatchOriginList reports whether (origin, pageURL) matches any pattern in patterns.
func MatchOriginList(patterns []string, origin, pageURL string) bool {
	for _, pat := range patterns {
		if MatchOrigin(pat, origin, pageURL) {
			return true
		}
	}
	return false
}

// MatchOrigin reports whether a single origin/URL pattern matches the caller's origin or pageURL.
// Supported pattern forms include:
//   - "*" (any origin)
//   - "gouri://localhost", "https://trusted.example.com" (exact scheme + host)
//   - "http://localhost:*" (wildcard port)
//   - "https://*.example.com" (subdomain wildcard)
//   - "https://trusted.example.com/app/*" (URL path prefix/glob against pageURL)
func MatchOrigin(pattern, origin, pageURL string) bool {
	pat := strings.TrimSpace(pattern)
	if pat == "" {
		return false
	}
	if pat == "*" {
		return true
	}

	effOrigin := strings.TrimSpace(origin)
	if effOrigin == "" && pageURL != "" {
		effOrigin = OriginFromURL(pageURL)
	}
	if effOrigin == "" && pageURL == "" {
		return false
	}

	// If the pattern contains an explicit non-root path/query (e.g., https://example.com/app/*),
	// match both scheme/host/port against origin AND path against pageURL.
	patURL, err := url.Parse(pat)
	if err != nil || patURL.Scheme == "" {
		// Fall back to glob match on normalized origin/URL strings.
		if effOrigin != "" && matchGlob(strings.ToLower(pat), strings.ToLower(effOrigin)) {
			return true
		}
		if pageURL != "" && matchGlob(strings.ToLower(pat), strings.ToLower(pageURL)) {
			return true
		}
		return false
	}

	patScheme := strings.ToLower(patURL.Scheme)
	if patScheme != "file" && patURL.Host == "" {
		// Opaque origins (about:blank, data:...) only ever match exactly;
		// otherwise about:blank would match every about: origin, including
		// sandboxed about:srcdoc frames.
		return effOrigin != "" && strings.EqualFold(pat, effOrigin)
	}
	if patScheme == "file" {
		if strings.EqualFold(effOrigin, "file://") {
			if patURL.Path == "" || patURL.Path == "/" || patURL.Path == "/*" {
				return true
			}
			return pageURL != "" && matchGlob(strings.ToLower(pat), strings.ToLower(pageURL))
		}
		return false
	}

	// Parse caller origin (or pageURL).
	callerURL, cErr := url.Parse(effOrigin)
	if cErr != nil || callerURL.Scheme == "" {
		if pageURL == "" {
			return false
		}
		callerURL, cErr = url.Parse(pageURL)
		if cErr != nil || callerURL.Scheme == "" {
			return false
		}
	}

	callerScheme := strings.ToLower(callerURL.Scheme)
	if !matchGlob(patScheme, callerScheme) {
		return false
	}

	patHost := strings.ToLower(patURL.Hostname())
	callerHost := strings.ToLower(callerURL.Hostname())
	if callerHost == "" {
		// Opaque callers (about:srcdoc, data:, blob:) never match a host pattern.
		return false
	}
	if !matchHostPattern(patHost, callerHost) {
		return false
	}

	// Extract raw port from patURL.Host because url.Parse fails on literal ":*" in Port() on some inputs.
	patPort := extractRawHostPort(patURL.Host)
	callerPort := callerURL.Port()
	if (callerScheme == "http" && callerPort == "80") || (callerScheme == "https" && callerPort == "443") {
		callerPort = ""
	}
	if patPort != "*" {
		normPatPort := patPort
		if (patScheme == "http" && normPatPort == "80") || (patScheme == "https" && normPatPort == "443") {
			normPatPort = ""
		}
		if normPatPort != callerPort {
			return false
		}
	}

	if patURL.Path != "" && patURL.Path != "/" {
		if pageURL == "" {
			return false
		}
		pageParsed, pErr := url.Parse(pageURL)
		if pErr != nil {
			return false
		}
		return matchGlob(patURL.Path, pageParsed.Path)
	}
	return true
}

func extractRawHostPort(hostPort string) string {
	if hostPort == "" {
		return ""
	}
	if strings.HasPrefix(hostPort, "[") {
		idx := strings.LastIndex(hostPort, "]:")
		if idx >= 0 {
			return hostPort[idx+2:]
		}
		return ""
	}
	idx := strings.LastIndexByte(hostPort, ':')
	if idx >= 0 {
		return hostPort[idx+1:]
	}
	return ""
}

func matchHostPattern(pattern, host string) bool {
	if pattern == "" || host == "" {
		return pattern == host
	}
	if pattern == "*" {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := pattern[1:] // ".example.com"
		// Require at least one non-empty subdomain label before ".example.com".
		return len(host) > len(suffix) && strings.HasSuffix(host, suffix)
	}
	return matchGlob(pattern, host)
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
  function __extractPort(hostPort) {
    var idx = String(hostPort || "").lastIndexOf(":");
    return idx >= 0 ? hostPort.slice(idx + 1) : "";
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
      return __globMatch(pat, orig) || __globMatch(pat, href);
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
// "windows" and "webviews" (an empty union matches nothing), "local" defaults
// to true, "remote.urls" adds explicitly trusted remote origins, permission
// sets are expanded from the bundled upstream manifests, "deny-*" permissions
// become deny entries that override any allow, and scope entries are kept for
// plugins to enforce. A capability restricted to other "platforms" yields a
// rule that matches nothing.
func ParseTauriCapabilityJSON(data []byte) (CapabilityRule, error) {
	rule, _, err := parseTauriCapability(data)
	return rule, err
}

func parseTauriCapability(data []byte) (CapabilityRule, bool, error) {
	var raw tauriCapabilityJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return CapabilityRule{}, false, fmt.Errorf("parse tauri capability JSON: %w", err)
	}
	return buildCapabilityRule(raw)
}

func buildCapabilityRule(raw tauriCapabilityJSON) (CapabilityRule, bool, error) {
	rule := CapabilityRule{ID: strings.TrimSpace(raw.Identifier)}

	targets := normalizeCleanStrings(append(append([]string(nil), raw.Windows...), raw.Webviews...))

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
		res, err := resolveTauriPermission(entry)
		if err != nil {
			return CapabilityRule{}, false, fmt.Errorf("capability %q: %w", rule.ID, err)
		}
		appACL = appACL || res.appACL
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

	// A capability without any target, without any origin, or for another
	// platform must not match anything: leave Windows empty and drop origins
	// so the rule can never authorize a call.
	if len(targets) == 0 || (!local && len(allowedOrigins) == 0) || !platformListIncludesCurrent(raw.Platforms) {
		rule.Windows = nil
		rule.AllowedOrigins = nil
		rule.AllowGlobalBridge = false
		return rule, appACL, nil
	}
	rule.Windows = targets
	rule.Local = local
	rule.AllowedOrigins = allowedOrigins
	rule.AllowGlobalBridge = len(rule.AllowedCommands) > 0
	return rule, appACL, nil
}

// parseTauriCapabilityFile parses any of the capability file shapes accepted by
// Tauri: a single capability object, an array of capabilities, or an object
// with a "capabilities" array.
func parseTauriCapabilityFile(data []byte) ([]CapabilityRule, bool, error) {
	trimmed := strings.TrimSpace(string(data))
	var list []tauriCapabilityJSON
	switch {
	case strings.HasPrefix(trimmed, "["):
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, false, fmt.Errorf("parse tauri capability list: %w", err)
		}
	default:
		var named struct {
			Capabilities []tauriCapabilityJSON `json:"capabilities"`
			Identifier   string                `json:"identifier"`
		}
		if err := json.Unmarshal(data, &named); err != nil {
			return nil, false, fmt.Errorf("parse tauri capability JSON: %w", err)
		}
		if named.Identifier == "" && named.Capabilities != nil {
			list = named.Capabilities
		} else {
			var one tauriCapabilityJSON
			if err := json.Unmarshal(data, &one); err != nil {
				return nil, false, fmt.Errorf("parse tauri capability JSON: %w", err)
			}
			list = []tauriCapabilityJSON{one}
		}
	}
	var rules []CapabilityRule
	appACL := false
	for _, c := range list {
		rule, acl, err := buildCapabilityRule(c)
		if err != nil {
			return nil, false, err
		}
		appACL = appACL || acl
		rules = append(rules, rule)
	}
	return rules, appACL, nil
}

// ParseTauriCapabilitiesDir reads all capability files (*.json and *.toml) in
// dir and builds a combined, fail-closed IPCPolicy with Tauri ACL semantics.
// If dir does not exist, returns (nil, nil).
func ParseTauriCapabilitiesDir(dir string) (*IPCPolicy, error) {
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read capabilities dir %q: %w", dir, err)
	}
	return ParseTauriCapabilitiesFS(os.DirFS(dir), ".")
}

// ParseTauriCapabilitiesFS is ParseTauriCapabilitiesDir for a directory inside
// fsys (for example an embedded capabilities/ folder). Hidden files are
// ignored. Returns (nil, nil) when dir does not exist or holds no capability.
func ParseTauriCapabilitiesFS(fsys fs.FS, dir string) (*IPCPolicy, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read capabilities dir %q: %w", dir, err)
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		switch strings.ToLower(path.Ext(e.Name())) {
		case ".json", ".toml":
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	policy := &IPCPolicy{DefaultDeny: true, ScopedACL: true}
	appACL := false
	for _, name := range files {
		data, rErr := fs.ReadFile(fsys, path.Join(dir, name))
		if rErr != nil {
			return nil, fmt.Errorf("read capability %s: %w", name, rErr)
		}
		if strings.EqualFold(path.Ext(name), ".toml") {
			data, rErr = capabilityTOMLToJSON(data)
			if rErr != nil {
				return nil, fmt.Errorf("capability %s: %w", name, rErr)
			}
		}
		rules, acl, pErr := parseTauriCapabilityFile(data)
		if pErr != nil {
			return nil, fmt.Errorf("capability %s: %w", name, pErr)
		}
		appACL = appACL || acl
		for _, rule := range rules {
			if rule.ID == "" {
				rule.ID = strings.TrimSuffix(name, path.Ext(name))
			}
			policy.Rules = append(policy.Rules, rule)
		}
	}
	if len(policy.Rules) == 0 {
		return nil, nil
	}
	policy.AllowLocalAppCommands = !appACL
	return policy, nil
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
	res, err := resolveTauriPermission(capabilityPermission{Identifier: trimmed})
	if err != nil {
		return nil
	}
	return dedupStrings(res.allow)
}

func normalizeCleanStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	var out []string
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return dedupStrings(out)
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
