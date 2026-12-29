package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// tauriPermissionDef is one entry of the generated upstream permission table
// (see tauri_acl_gen.go). Allow/Deny hold fully qualified commands such as
// "plugin:fs|read_text_file"; Set lists member permission identifiers.
type tauriPermissionDef struct {
	Allow      []string
	Deny       []string
	ScopeAllow []string
	ScopeDeny  []string
	Platforms  []string
	Set        []string
}

// CommandScope carries the scope entries (raw JSON objects such as
// {"path":"$APPDATA/**"}) that a capability attached to a command.
type CommandScope struct {
	Allow []json.RawMessage `json:"allow,omitempty"`
	Deny  []json.RawMessage `json:"deny,omitempty"`
}

// IsEmpty reports whether the scope has neither allow nor deny entries.
func (s *CommandScope) IsEmpty() bool {
	return s == nil || (len(s.Allow) == 0 && len(s.Deny) == 0)
}

func (s *CommandScope) clone() *CommandScope {
	if s == nil {
		return nil
	}
	var copied CommandScope
	copied.merge(s)
	return &copied
}

// A policy lives across calls, while a command is free to mutate its own
// scope. Each JSON entry needs its own bytes, not just a new slice of entries.
func appendScopeEntries(dst, entries []json.RawMessage) []json.RawMessage {
	if len(entries) == 0 {
		return dst
	}
	dst = slices.Grow(dst, len(entries))
	for _, entry := range entries {
		dst = append(dst, slices.Clone(entry))
	}
	return dst
}

// intersect returns the limits of two policies together. Every deny entry
// counts. An allow entry counts if both have it; the plugins alone know how to
// compare two different entries, so a policy pair that shares none allows
// nothing.
func (s *CommandScope) intersect(o *CommandScope) *CommandScope {
	entry := func(raw json.RawMessage) string {
		var v any
		if json.Unmarshal(raw, &v) != nil {
			return string(raw)
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	both := make(map[string]bool, len(o.Allow))
	for _, raw := range o.Allow {
		both[entry(raw)] = true
	}
	out := &CommandScope{Deny: append(append([]json.RawMessage(nil), s.Deny...), o.Deny...)}
	for _, raw := range s.Allow {
		if both[entry(raw)] {
			out.Allow = append(out.Allow, raw)
		}
	}
	return out
}

func (s *CommandScope) merge(o *CommandScope) {
	if s == nil || o == nil {
		return
	}
	s.Allow = appendScopeEntries(s.Allow, o.Allow)
	s.Deny = appendScopeEntries(s.Deny, o.Deny)
}

// ScopedCommands attaches a command scope to a set of command patterns.
type ScopedCommands struct {
	Commands []string     `json:"commands"`
	Scope    CommandScope `json:"scope"`
}

type commandScopeContextKey struct{}

// WithCommandScope stores the ACL-resolved scope of the current command on ctx.
func WithCommandScope(ctx context.Context, scope *CommandScope) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, commandScopeContextKey{}, scope)
}

// CommandScopeFromContext returns the ACL-resolved scope attached by the
// Router for the current command. ok is false when the call was not resolved
// against a Tauri capability ACL (no capability policy is active), in which
// case plugins apply their own configured defaults. When ok is true an empty
// scope means nothing is allowed.
func CommandScopeFromContext(ctx context.Context) (scope *CommandScope, ok bool) {
	if ctx == nil {
		return nil, false
	}
	v, present := ctx.Value(commandScopeContextKey{}).(*CommandScope)
	if !present {
		return nil, false
	}
	if v == nil {
		v = &CommandScope{}
	}
	return v, true
}

// pluginNameAliases maps Gouri-internal plugin names onto the upstream Tauri
// plugin identifiers used in capability files.
var pluginNameAliases = map[string]string{
	"clipboard": "clipboard-manager",
}

// CanonicalCommand normalizes an IPC command name to the upstream Tauri form
// used by capability permissions: plugin aliases are resolved and camelCase
// command names are converted to snake_case ("plugin:fs|readTextFile" ->
// "plugin:fs|read_text_file"). Non-plugin commands are returned unchanged.
func CanonicalCommand(cmd string) string {
	rest, ok := strings.CutPrefix(cmd, "plugin:")
	if !ok {
		return cmd
	}
	plugin, name, hasSep := strings.Cut(rest, "|")
	alias, found := pluginNameAliases[plugin]
	if !found && !strings.ContainsFunc(name, func(r rune) bool { return r == '-' || unicode.IsUpper(r) }) {
		return cmd // as nearly every name in a policy, which is read for each command
	}
	if found {
		plugin = alias
	}
	if !hasSep {
		return "plugin:" + plugin
	}
	return "plugin:" + plugin + "|" + camelToSnake(name)
}

func camelToSnake(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		if r == '-' {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// UsesExactCommandNames reports whether cmd belongs to an imported plugin
// whose command names must be kept distinct, even when one looks like an alias.
func (p *IPCPolicy) UsesExactCommandNames(cmd string) bool {
	if p == nil || len(p.sourcePlugins) == 0 {
		return false
	}
	prefix, _, ok := strings.Cut(cmd, "|")
	return ok && p.sourcePlugins[prefix]
}

// CommandKey names the command in this policy's permission and scope
// tables. A Tauri plugin may declare two commands whose spellings would
// be aliases in a native Gouri policy.
func (p *IPCPolicy) CommandKey(cmd string) string {
	if p.UsesExactCommandNames(cmd) {
		return cmd
	}
	return CanonicalCommand(cmd)
}

// commandMatches also checks camelCase/snake_case aliases for native
// Gouri policies and for explicit host denials.
func commandMatches(pattern, cmd string, literal bool) bool {
	if pattern == "" {
		return false
	}
	if matchGlob(pattern, cmd) {
		return true
	}
	return !literal && matchGlob(CanonicalCommand(pattern), CanonicalCommand(cmd))
}

func commandListMatches(patterns []string, cmd string, literal bool) bool {
	for _, pattern := range patterns {
		if commandMatches(pattern, cmd, literal) {
			return true
		}
	}
	return false
}

func pluginOfCommand(cmd string) string {
	rest, ok := strings.CutPrefix(CanonicalCommand(cmd), "plugin:")
	if !ok {
		return ""
	}
	plugin, _, _ := strings.Cut(rest, "|")
	return plugin
}

func tauriPlatform(goos string) string {
	switch goos {
	case "darwin":
		return "macOS"
	case "ios":
		return "iOS"
	default:
		return goos
	}
}

func (r permissionResolver) includesTarget(platforms []string) bool {
	if len(platforms) == 0 {
		return true
	}
	cur := r.target
	if cur == "" {
		cur = tauriPlatform(runtime.GOOS)
	}
	for _, p := range platforms {
		if strings.EqualFold(strings.TrimSpace(p), cur) {
			return true
		}
	}
	return false
}

// resolvedPermission is the flattened result of expanding a permission
// identifier (including nested sets) against the upstream table.
type resolvedPermission struct {
	references    []permissionReference
	buildCommands []string
	allow         []string
	deny          []string
	scopes        []ScopedCommands
	globalScopes  map[string]*CommandScope
	appACL        bool
	notes         []string // for the log
}

// capabilityPermission is one entry of a capability's "permissions" array.
type capabilityPermission struct {
	Identifier string
	Allow      []json.RawMessage
	Deny       []json.RawMessage
}

func parseCapabilityPermission(raw json.RawMessage) (capabilityPermission, error) {
	var asStr string
	if json.Unmarshal(raw, &asStr) == nil {
		return capabilityPermission{Identifier: strings.TrimSpace(asStr)}, nil
	}
	var asObj struct {
		Identifier string            `json:"identifier"`
		Allow      []json.RawMessage `json:"allow"`
		Deny       []json.RawMessage `json:"deny"`
	}
	if err := json.Unmarshal(raw, &asObj); err != nil {
		return capabilityPermission{}, fmt.Errorf("permission entry must be a string or an object with an identifier: %w", err)
	}
	return capabilityPermission{
		Identifier: strings.TrimSpace(asObj.Identifier),
		Allow:      asObj.Allow,
		Deny:       asObj.Deny,
	}, nil
}

// resolveTauriPermission expands one capability permission entry.
// validateIdentifier applies tauri-utils' acl::Identifier byte rules: ASCII
// alphanumerics and hyphens, ':' separators, no leading/trailing hyphen
// around a separator or at the end. In particular glob characters are
// rejected: "allow-*" would otherwise become the command pattern "*".
func validateIdentifier(id string) error {
	bad := func() error {
		return fmt.Errorf("invalid permission identifier %q: identifiers can only include ASCII alphanumerics, hyphens which are not leading or trailing, and ':' separators", id)
	}
	prev := byte(':')
	for i := 0; i < len(id); i++ {
		c := id[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		switch {
		case c == ':':
			if prev == ':' || prev == '-' {
				return bad()
			}
		case c == '-':
			if prev == ':' {
				return bad()
			}
		case !alnum:
			return bad()
		}
		prev = c
	}
	if prev == '-' || prev == ':' {
		return bad()
	}
	return nil
}

func (r permissionResolver) resolveTauriPermission(entry capabilityPermission) (resolvedPermission, error) {
	return r.resolvePermission(entry, true)
}

func (r permissionResolver) resolvePermission(entry capabilityPermission, expandSets bool) (resolvedPermission, error) {
	out := resolvedPermission{globalScopes: map[string]*CommandScope{}}
	id := entry.Identifier
	if id == "" {
		return out, fmt.Errorf("permission identifier must not be empty")
	}
	if err := validateIdentifier(id); err != nil {
		return out, err
	}
	extra := &CommandScope{Allow: entry.Allow, Deny: entry.Deny}

	if r.app == nil && !strings.Contains(id, ":") {
		if r.target != "" {
			return out, fmt.Errorf("unknown application permission %q", id)
		}
		// Application permission (no plugin prefix). Without an app ACL
		// manifest Gouri maps "allow-foo-bar"/"deny-foo-bar" onto the
		// "foo_bar" command, mirroring tauri-build's autogenerated app
		// permissions.
		out.appACL = true
		switch {
		case strings.HasPrefix(id, "allow-"):
			out.allow = []string{strings.ReplaceAll(strings.TrimPrefix(id, "allow-"), "-", "_")}
		case strings.HasPrefix(id, "deny-"):
			out.deny = []string{strings.ReplaceAll(strings.TrimPrefix(id, "deny-"), "-", "_")}
		case strings.Contains(id, "-deny-"):
			return out, fmt.Errorf("permission %q denies nothing: write <plugin>:deny-<command>", id)
		default:
			out.allow = []string{id}
		}
		if !extra.IsEmpty() {
			out.scopes = append(out.scopes, ScopedCommands{Commands: append([]string(nil), out.allow...), Scope: *extra})
		}
		return out, nil
	}

	visited := map[string]bool{}
	// Only a bundled permission set may refer to members introduced
	// after the project's locked version. Every explicit source member,
	// even inside another set, must resolve in the project's manifests.
	var walk func(pid string, depth int, fromBundle bool) error
	walk = func(pid string, depth int, fromBundle bool) error {
		if depth > 32 {
			return fmt.Errorf("permission set %q nests too deeply", id)
		}
		prefix, base, qualified := strings.Cut(pid, ":")
		local := r.inlined[prefix]
		if qualified && r.linked != nil && prefix != "core" && local == nil && !r.linked[prefix] {
			return fmt.Errorf("unknown permission %q: plugin %q has no manifest for %s", pid, prefix, r.target)
		}
		if local == nil && r.plugins.absent[pid] {
			if !fromBundle {
				return fmt.Errorf("unknown permission %q", pid)
			}
			// A later release added a command to this default set.
			return nil
		}
		def, ok := r.plugins.permission(pid)
		if qualified && local != nil {
			def, ok = local[base]
			if !ok {
				return fmt.Errorf("unknown permission %q", pid)
			}
		} else if !qualified {
			out.appACL = true
			def, ok = r.app[pid]
			if !ok {
				return fmt.Errorf("unknown application permission %q", pid)
			}
		}
		if !ok {
			if _, official := tauriPermissionTable[prefix+":default"]; r.linked != nil && official {
				return fmt.Errorf("unknown permission %q", pid)
			}
			previous := len(out.allow)
			err := resolveUnknownPermission(pid, &out)
			if r.collectCommands {
				out.buildCommands = append(out.buildCommands, out.allow[previous:]...)
			}
			return err
		}
		if strings.HasPrefix(pid, "core:") && !availableInCore(def, r.coreMinor) {
			if !fromBundle {
				return resolveUnknownPermission(pid, &out)
			}
			// The member had not been added to this default set yet.
			return nil
		}
		if !expandSets || visited[pid] {
			return nil
		}
		visited[pid] = true
		// tauri-utils collects allow lists at build time before platform
		// filtering. A deny or an inactive platform still applies at runtime.
		if r.collectCommands {
			out.buildCommands = append(out.buildCommands, def.Allow...)
		}
		if (def.Platforms != nil && len(def.Platforms) == 0) || !r.includesTarget(def.Platforms) {
			return nil
		}
		for _, member := range def.Set {
			if err := walk(member, depth+1, qualified && local == nil); err != nil {
				return err
			}
		}
		if r.target != "" && !buildmode.Production() {
			name := pid[strings.LastIndexByte(pid, ':')+1:]
			for _, cmd := range def.Allow {
				out.references = append(out.references, permissionReference{cmd, name, false})
			}
			for _, cmd := range def.Deny {
				out.references = append(out.references, permissionReference{cmd, name, true})
			}
		}
		out.allow = append(out.allow, def.Allow...)
		out.deny = append(out.deny, def.Deny...)
		scope := &CommandScope{}
		for _, s := range def.ScopeAllow {
			scope.Allow = append(scope.Allow, json.RawMessage(s))
		}
		for _, s := range def.ScopeDeny {
			scope.Deny = append(scope.Deny, json.RawMessage(s))
		}
		if scope.IsEmpty() {
			return nil
		}
		if len(def.Allow) == 0 && len(def.Deny) == 0 {
			addGlobalScope(out.globalScopes, globalScopeOwner(pid), scope)
			return nil
		}
		out.scopes = append(out.scopes, ScopedCommands{Commands: append([]string(nil), def.Allow...), Scope: *scope})
		return nil
	}
	if err := walk(id, 0, false); err != nil {
		return out, err
	}

	if !extra.IsEmpty() {
		// Inline allow/deny scope on an object permission applies to the
		// commands enabled by that permission, or to the whole plugin when the
		// referenced permission only carries scope (e.g. "fs:scope").
		if len(out.allow) == 0 && len(out.deny) == 0 {
			addGlobalScope(out.globalScopes, globalScopeOwner(id), extra)
		} else {
			out.scopes = append(out.scopes, ScopedCommands{Commands: append([]string(nil), out.allow...), Scope: *extra})
		}
	}
	return out, nil
}

// resolveUnknownPermission handles identifiers that are not part of the
// upstream table (third-party plugins). Only the autogenerated
// "<plugin>:allow-<cmd>" / "<plugin>:deny-<cmd>" shapes can be mapped
// faithfully; everything else is rejected rather than widened.
func resolveUnknownPermission(pid string, out *resolvedPermission) error {
	plugin, action, _ := strings.Cut(pid, ":")
	if strings.HasPrefix(plugin, "core") {
		return fmt.Errorf("unknown core permission %q", pid)
	}
	if strings.Contains(action, ":") {
		return fmt.Errorf("unknown permission %q", pid)
	}
	switch {
	case strings.HasPrefix(action, "allow-"):
		cmd := "plugin:" + plugin + "|" + strings.ReplaceAll(strings.TrimPrefix(action, "allow-"), "-", "_")
		if why := unknownCommand(cmd); why != "" {
			out.notes = append(out.notes, fmt.Sprintf("permission %q: %s; it only has an effect if the application binds %s itself", pid, why, cmd))
		}
		out.allow = append(out.allow, cmd)
		return nil
	case strings.HasPrefix(action, "deny-"):
		cmd := "plugin:" + plugin + "|" + strings.ReplaceAll(strings.TrimPrefix(action, "deny-"), "-", "_")
		if why := unknownCommand(cmd); why != "" {
			// It would deny nothing, and nobody would notice.
			return fmt.Errorf("permission %q denies nothing: %s; for a command of your own plugin leave the entry out, "+
				"it is refused as long as no permission allows it", pid, why)
		}
		out.deny = append(out.deny, cmd)
		return nil
	}
	return fmt.Errorf("unknown permission %q: only <plugin>:allow-<command> and <plugin>:deny-<command> can be resolved for plugins without a bundled manifest", pid)
}

func globalScopeOwner(id string) string {
	if plugin, _, qualified := strings.Cut(id, ":"); qualified {
		return plugin
	}
	return acl.AppACLKey
}

func addGlobalScope(m map[string]*CommandScope, plugin string, s *CommandScope) {
	if s.IsEmpty() {
		return
	}
	cur, ok := m[plugin]
	if !ok {
		m[plugin] = s.clone()
		return
	}
	cur.merge(s)
}

// TauriPermissionIdentifiers returns every permission identifier known from the
// bundled upstream Tauri manifests, sorted.
func TauriPermissionIdentifiers() []string {
	out := make([]string, 0, len(tauriPermissionTable))
	for k := range tauriPermissionTable {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TauriPermissionDef is a read-only copy of an entry in the bundled upstream
// permission table (see tauri_acl_gen.go).
type TauriPermissionDef struct {
	Allow      []string
	Deny       []string
	ScopeAllow []string
	ScopeDeny  []string
	Platforms  []string
	Set        []string
}

// TauriPermission returns a cloned entry from the bundled upstream permission
// table, or ok=false if id is not present.
func TauriPermission(id string) (TauriPermissionDef, bool) {
	def, ok := tauriPermissionTable[id]
	if !ok {
		return TauriPermissionDef{}, false
	}
	return copyPermissionDef(def), true
}

func copyPermissionDef(def tauriPermissionDef) TauriPermissionDef {
	return TauriPermissionDef{
		Allow:      slices.Clone(def.Allow),
		Deny:       slices.Clone(def.Deny),
		ScopeAllow: slices.Clone(def.ScopeAllow),
		ScopeDeny:  slices.Clone(def.ScopeDeny),
		Platforms:  slices.Clone(def.Platforms),
		Set:        slices.Clone(def.Set),
	}
}
