package ipc

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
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
}

// Clone returns a deep copy of p (or nil if p is nil).
func (p *IPCPolicy) Clone() *IPCPolicy {
	if p == nil {
		return nil
	}
	cp := &IPCPolicy{
		DisableIPCWindows: append([]string(nil), p.DisableIPCWindows...),
		DefaultDeny:       p.DefaultDeny,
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
		if len(r.AllowedOrigins) == 0 {
			return nil, false
		}
		for _, o := range r.AllowedOrigins {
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
	if p == nil || !p.IsActive() {
		return nil
	}
	label := normalizeWindowLabel(windowLabel)
	if p.IsWindowDisabled(label) {
		return fmt.Errorf("ipc permission denied: ipc disabled for window %q", label)
	}
	if len(p.Rules) == 0 {
		if p.DefaultDeny {
			return fmt.Errorf("ipc permission denied: command %q denied by default-deny policy for window %q", cmd, label)
		}
		return nil
	}

	effOrigin := strings.TrimSpace(origin)
	if effOrigin == "" && pageURL != "" {
		effOrigin = OriginFromURL(pageURL)
	}

	matchedWindow := false
	matchedOrigin := false
	allowed := false
	denied := false

	for _, r := range p.Rules {
		if !matchGlobList(r.Windows, label) {
			continue
		}
		matchedWindow = true
		if len(r.AllowedOrigins) > 0 && !MatchOriginList(r.AllowedOrigins, effOrigin, pageURL) {
			continue
		}
		matchedOrigin = true
		if matchGlobList(r.DeniedCommands, cmd) {
			denied = true
		}
		if matchGlobList(r.AllowedCommands, cmd) {
			allowed = true
		}
	}

	if denied {
		return fmt.Errorf("ipc permission denied: command %q is explicitly denied for window %q (origin %q)", cmd, label, effOrigin)
	}
	if !matchedWindow {
		return fmt.Errorf("ipc permission denied: window %q has no matching capability rule for command %q", label, cmd)
	}
	if !matchedOrigin {
		return fmt.Errorf("ipc permission denied: origin %q is not allowed on window %q for command %q", effOrigin, label, cmd)
	}
	if !allowed {
		return fmt.Errorf("ipc permission denied: command %q is not in allowlist for window %q (origin %q)", cmd, label, effOrigin)
	}
	return nil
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
	Identifier string   `json:"identifier"`
	Windows    []string `json:"windows"`
	Local      *bool    `json:"local"`
	Remote     *struct {
		URLs []string `json:"urls"`
	} `json:"remote"`
	Permissions []json.RawMessage `json:"permissions"`
}

// ParseTauriCapabilityJSON converts a standard Tauri v2 capability JSON document
// into a Gouri CapabilityRule.
func ParseTauriCapabilityJSON(data []byte) (CapabilityRule, error) {
	var raw tauriCapabilityJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return CapabilityRule{}, fmt.Errorf("parse tauri capability JSON: %w", err)
	}

	windows := normalizeCleanStrings(raw.Windows)
	if raw.Windows == nil {
		windows = []string{"*"}
	}

	var allowedOrigins []string
	localEnabled := raw.Local == nil || *raw.Local
	if localEnabled {
		allowedOrigins = append(allowedOrigins,
			"gouri://localhost",
			"http://localhost:*",
			"https://localhost:*",
			"http://127.0.0.1:*",
		)
	}
	if raw.Remote != nil {
		for _, u := range raw.Remote.URLs {
			if trimmed := strings.TrimSpace(u); trimmed != "" {
				allowedOrigins = append(allowedOrigins, trimmed)
			}
		}
	}
	allowedOrigins = dedupStrings(allowedOrigins)

	var allowedCmds []string
	for _, permRaw := range raw.Permissions {
		perm := extractCapabilityPermission(permRaw)
		if perm == "" {
			continue
		}
		allowedCmds = append(allowedCmds, MapTauriPermissionToCommands(perm)...)
	}
	allowedCmds = dedupStrings(allowedCmds)

	return CapabilityRule{
		ID:                strings.TrimSpace(raw.Identifier),
		Windows:           windows,
		AllowedOrigins:    allowedOrigins,
		AllowedCommands:   allowedCmds,
		AllowGlobalBridge: len(allowedCmds) > 0,
	}, nil
}

// ParseTauriCapabilitiesDir reads all *.json files in dir and builds a combined IPCPolicy.
// If dir does not exist, returns (nil, nil).
func ParseTauriCapabilitiesDir(dir string) (*IPCPolicy, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read capabilities dir %q: %w", dir, err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	policy := &IPCPolicy{DefaultDeny: true}
	for _, name := range files {
		data, rErr := os.ReadFile(filepath.Join(dir, name))
		if rErr != nil {
			return nil, fmt.Errorf("read capability %s: %w", name, rErr)
		}
		rule, pErr := ParseTauriCapabilityJSON(data)
		if pErr != nil {
			return nil, fmt.Errorf("capability %s: %w", name, pErr)
		}
		if rule.ID == "" {
			rule.ID = strings.TrimSuffix(name, ".json")
		}
		policy.Rules = append(policy.Rules, rule)
	}
	if len(policy.Rules) == 0 {
		return nil, nil
	}
	return policy, nil
}

func extractCapabilityPermission(raw json.RawMessage) string {
	var asStr string
	if json.Unmarshal(raw, &asStr) == nil {
		return strings.TrimSpace(asStr)
	}
	var asObj struct {
		Identifier string `json:"identifier"`
	}
	if json.Unmarshal(raw, &asObj) == nil {
		return strings.TrimSpace(asObj.Identifier)
	}
	return ""
}

// MapTauriPermissionToCommands translates a Tauri v2 permission identifier (such as
// "core:default", "dialog:allow-open", "fs:allow-read-text-file", or a custom command)
// into Gouri IPC command patterns.
func MapTauriPermissionToCommands(perm string) []string {
	trimmed := strings.TrimSpace(perm)
	if trimmed == "" {
		return nil
	}
	lower := strings.ToLower(trimmed)
	prefix, action, hasColon := strings.Cut(lower, ":")
	if !hasColon {
		if strings.HasPrefix(trimmed, "allow-") {
			return []string{strings.TrimPrefix(trimmed, "allow-")}
		}
		return []string{trimmed}
	}

	switch prefix {
	case "core":
		switch {
		case action == "default", action == "*":
			return []string{
				"plugin:window|*",
				"plugin:app|*",
				"plugin:path|*",
				"plugin:webview|*",
				"plugin:event|*",
				"plugin:menu|*",
				"plugin:tray|*",
			}
		case strings.HasPrefix(action, "window"):
			return []string{"plugin:window|*"}
		case strings.HasPrefix(action, "app"):
			return []string{"plugin:app|*"}
		case strings.HasPrefix(action, "path"):
			return []string{"plugin:path|*"}
		case strings.HasPrefix(action, "webview"):
			return []string{"plugin:webview|*"}
		case strings.HasPrefix(action, "event"):
			return []string{"plugin:event|*"}
		case strings.HasPrefix(action, "menu"):
			return []string{"plugin:menu|*"}
		case strings.HasPrefix(action, "tray"):
			return []string{"plugin:tray|*"}
		default:
			return []string{"plugin:window|*", "plugin:app|*", "plugin:path|*"}
		}
	case "dialog":
		if action == "default" || action == "*" || action == "allow-all" {
			return []string{"plugin:dialog|*"}
		}
		if strings.Contains(action, "save") {
			return []string{"plugin:dialog|save"}
		}
		if strings.Contains(action, "message") {
			return []string{"plugin:dialog|message"}
		}
		if strings.Contains(action, "ask") {
			return []string{"plugin:dialog|ask"}
		}
		if strings.Contains(action, "confirm") {
			return []string{"plugin:dialog|confirm"}
		}
		return []string{"plugin:dialog|open"}
	case "fs":
		if action == "default" || action == "*" || action == "allow-all" {
			return []string{"plugin:fs|*"}
		}
		switch {
		case strings.Contains(action, "write-text"):
			return []string{"plugin:fs|writeTextFile"}
		case strings.Contains(action, "read-text"):
			return []string{"plugin:fs|readTextFile"}
		case strings.Contains(action, "read-dir"):
			return []string{"plugin:fs|readDir"}
		case strings.Contains(action, "mkdir"):
			return []string{"plugin:fs|mkdir"}
		case strings.Contains(action, "remove"):
			return []string{"plugin:fs|remove"}
		case strings.Contains(action, "exists"):
			return []string{"plugin:fs|exists"}
		case strings.Contains(action, "write"):
			return []string{"plugin:fs|writeFile"}
		default:
			return []string{"plugin:fs|*"}
		}
	case "clipboard", "clipboard-manager":
		if action == "default" || action == "*" || action == "allow-all" {
			return []string{"plugin:clipboard|*"}
		}
		if strings.Contains(action, "read") {
			return []string{"plugin:clipboard|readText"}
		}
		if strings.Contains(action, "write") {
			return []string{"plugin:clipboard|writeText"}
		}
		return []string{"plugin:clipboard|*"}
	case "shell":
		return []string{"plugin:shell|*"}
	case "opener":
		return []string{"plugin:opener|*", "plugin:shell|open"}
	case "notification":
		return []string{"plugin:notification|*"}
	case "os":
		return []string{"plugin:os|*"}
	case "process":
		return []string{"plugin:process|*"}
	case "updater":
		return []string{"plugin:updater|*"}
	case "sql":
		return []string{"plugin:sql|*"}
	case "log":
		return []string{"plugin:log|*"}
	case "global-shortcut":
		return []string{"plugin:global-shortcut|*"}
	case "autostart":
		return []string{"plugin:autostart|*"}
	case "deep-link":
		return []string{"plugin:deep-link|*"}
	case "window-state":
		return []string{"plugin:window-state|*"}
	default:
		// Preserve custom plugin/command prefixes.
		return []string{"plugin:" + prefix + "|*"}
	}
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
