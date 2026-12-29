// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ipc/authority.rs.
// Go selects debug diagnostics at the call site and passes the target explicitly.
// The app manager and CommandItem supply the arguments at integration time.

package ipc

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

// Origin has no implicit local default. Only a trusted webview may select local.
type Origin struct {
	local  bool
	remote string
}

func LocalOrigin() Origin { return Origin{local: true} }

// Security departure: an invalid or opaque remote origin must never enter a wildcard match.
func RemoteOrigin(raw string) Origin {
	u, err := url.Parse(raw)
	if err != nil || !u.HasHost() || !u.Origin().IsTuple() {
		return Origin{}
	}
	return Origin{remote: u.String()}
}
func (o Origin) String() string {
	if o.local {
		return "local"
	}
	if o.remote == "" {
		return "unknown"
	}
	return "remote: " + o.remote
}
func (o Origin) matches(c acl.ExecutionContext) bool {
	return o.local && c.Kind == acl.ContextLocal || o.remote != "" && c.Kind == acl.ContextRemote && c.URL.Test(o.remote)
}

// RuntimeAuthority owns its resolved ACL. The lock replaces the manager's Mutex.
// Do not copy after construction.
type RuntimeAuthority struct {
	mu        sync.RWMutex
	manifests map[string]acl.Manifest
	rules     acl.Resolved
	target    acl.Target
	scopes    ScopeManager
	host      hostRules
	covered   coveredCommands
}

// NewRuntimeAuthority covers both runtime_authority! expansions. A nil manifest
// map corresponds to a release build without dynamic ACL support.
func NewRuntimeAuthority(manifests map[string]acl.Manifest, r *acl.Resolved, target acl.Target) (*RuntimeAuthority, error) {
	if !r.IsOperational() {
		return nil, errors.New("non-operational ACL")
	}
	a := &RuntimeAuthority{target: target}
	// Freeze caller-owned input before publishing the authority.
	data, err := json.Marshal(manifests)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &a.manifests); err != nil {
		return nil, err
	}
	a.rules = acl.Resolved{HasAppACL: r.HasAppACL, AllowedCommands: map[string][]acl.ResolvedCommand{}, DeniedCommands: map[string][]acl.ResolvedCommand{}, CommandScope: map[uint64]acl.ResolvedScope{}, GlobalScope: map[string]acl.ResolvedScope{}}
	a.scopes = ScopeManager{commands: map[uint64]scopeCache{}, global: scopeCache{}}
	a.merge(r)
	return a, nil
}

func cloneCommands(entries []acl.ResolvedCommand) []acl.ResolvedCommand {
	out := slices.Clone(entries)
	for i, c := range out {
		out[i].Windows = slices.Clone(c.Windows)
		out[i].Webviews = slices.Clone(c.Webviews)
		if c.ScopeID != nil {
			id := *c.ScopeID
			out[i].ScopeID = &id
		}
	}
	return out
}
func cloneValue(v acl.Value) acl.Value {
	if v.List != nil {
		v.List = cloneValues(v.List)
	}
	if v.Map != nil {
		m := make(map[string]acl.Value, len(v.Map))
		for k, item := range v.Map {
			m[k] = cloneValue(item)
		}
		v.Map = m
	}
	return v
}
func cloneValues(v []acl.Value) []acl.Value {
	out := slices.Clone(v)
	for i, item := range out {
		out[i] = cloneValue(item)
	}
	return out
}
func (a *RuntimeAuthority) HasAppManifest() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.rules.HasAppACL
}
func (a *RuntimeAuthority) AllowCommand(cmd string, context acl.ExecutionContext) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rules.AllowedCommands == nil {
		a.rules.AllowedCommands = make(map[string][]acl.ResolvedCommand)
	}
	all, _ := (acl.DefaultGlobCompiler{}).CompileGlob("*")
	a.covered.forget()
	a.rules.AllowedCommands[cmd] = []acl.ResolvedCommand{{Context: context, Windows: []acl.GlobPattern{all}}}
}

// AddCapability accepts the RuntimeCapability.Build contract in capability_builder.rs.
func (a *RuntimeAuthority) AddCapability(builder interface {
	Build() (acl.CapabilityFile, error)
}) error {
	file, err := builder.Build()
	if err != nil {
		return err
	}
	return a.addCapabilityInner(file)
}
func (a *RuntimeAuthority) addCapabilityInner(file acl.CapabilityFile) error {
	caps := map[string]acl.Capability{}
	for _, c := range file.All() {
		caps[c.Identifier] = c
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.manifests == nil {
		return errors.New("dynamic ACL unavailable")
	}
	base := a.lastScopeID()
	r, err := acl.ResolveWithBaseScopeID(a.manifests, caps, a.target, base)
	// Upstream unwraps. Invalid dynamic capabilities must not crash the host.
	if err != nil {
		return err
	}
	for id := range r.CommandScope {
		if id <= base {
			return errors.New("scope id overflow")
		}
	}
	a.merge(r)
	return nil
}
func (a *RuntimeAuthority) merge(r *acl.Resolved) {
	a.covered.forget()
	for k, v := range r.GlobalScope {
		s := a.rules.GlobalScope[k]
		s.Allow = append(s.Allow, cloneValues(v.Allow)...)
		s.Deny = append(s.Deny, cloneValues(v.Deny)...)
		a.rules.GlobalScope[k] = s
		a.scopes.global = scopeCache{}
	}
	for id, v := range r.CommandScope {
		a.scopes.commands[id] = scopeCache{}
		a.rules.CommandScope[id] = acl.ResolvedScope{Allow: cloneValues(v.Allow), Deny: cloneValues(v.Deny)}
	}
	for k, v := range r.DeniedCommands {
		a.rules.DeniedCommands[k] = append(a.rules.DeniedCommands[k], cloneCommands(v)...)
	}
	for k, v := range r.AllowedCommands {
		a.rules.AllowedCommands[k] = append(a.rules.AllowedCommands[k], cloneCommands(v)...)
	}
}

func printReferences(entries []acl.ResolvedCommand) string {
	var refs []string
	for _, r := range entries {
		refs = append(refs, "capability: "+r.ReferencedBy.Capability+", permission: "+r.ReferencedBy.Permission)
	}
	return strings.Join(refs, " || ")
}
func printAllowedOn(entries []acl.ResolvedCommand) string {
	if len(entries) == 0 {
		return "command not allowed on any window/webview/URL context"
	}
	labels := func(name string, patterns []acl.GlobPattern) string {
		var names []string
		for _, p := range patterns {
			names = append(names, "\""+p.AsStr()+"\"")
		}
		if len(names) == 0 {
			return ""
		}
		return name + ": " + strings.Join(names, ", ") + ", "
	}
	var contexts []string
	for _, r := range entries {
		address := "local"
		if r.Context.Kind == acl.ContextRemote {
			address = r.Context.URL.AsStr()
		}
		contexts = append(contexts, "["+labels("windows", r.Windows)+labels("webviews", r.Webviews)+"URL: "+address+"]")
	}
	return "allowed on: " + strings.Join(contexts, ", ")
}
func hasPermissionsAllowingCommand(m acl.Manifest, set acl.PermissionSet, cmd string) bool {
	// Use a visited set to avoid overflowing the stack on cyclic permission sets.
	seen := map[string]bool{}
	queue := slices.Clone(set.Permissions)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		if id == "default" {
			if m.DefaultPermission != nil {
				queue = append(queue, m.DefaultPermission.Permissions...)
			}
		} else if s, ok := m.PermissionSets[id]; ok {
			queue = append(queue, s.Permissions...)
		} else if slices.Contains(m.Permissions[id].Commands.Allow, cmd) {
			return true
		}
	}
	return false
}
func (a *RuntimeAuthority) ResolveAccessMessage(key, name, window, webview string, o Origin) string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	cmd, pretty := name, name
	if key != acl.AppACLKey {
		cmd = "plugin:" + key + "|" + name
		pretty = key + "." + name
	}
	if denied := a.deniedOn(cmd, o); len(denied) > 0 {
		return fmt.Sprintf("%s explicitly denied on origin %s\n\nreferenced by: %s", pretty, o, printReferences(a.describe(denied, true)))
	}
	if entries := a.entries(false, cmd); len(entries) > 0 {
		for _, c := range entries {
			if a.applies(c.Context, o) && matchesLabels(c, window, webview) {
				return "allowed"
			}
		}
		entries = a.describe(entries, false)
		address := o.remote
		if address == "" {
			address = o.String()
		}
		return fmt.Sprintf("%s not allowed on window \"%s\", webview \"%s\", URL: %s\n\n%s\n\nreferenced by: %s", pretty, window, webview, address, printAllowedOn(entries), printReferences(entries))
	}
	// The later command_matches arm in Rust looks up the same absent key.
	m, ok := a.manifests[key]
	if !ok {
		key = "core:" + key
		m, ok = a.manifests[key]
	}
	prefix := pretty + " not allowed. "
	if !ok {
		return prefix + "Plugin not found"
	}
	var names []string
	if m.DefaultPermission != nil && hasPermissionsAllowingCommand(m, *m.DefaultPermission, name) {
		names = append(names, "default")
	}
	for _, s := range m.PermissionSets {
		if hasPermissionsAllowingCommand(m, s, name) {
			names = append(names, s.Identifier)
		}
	}
	for _, p := range m.Permissions {
		if slices.Contains(p.Commands.Allow, name) {
			names = append(names, p.Identifier)
		}
	}
	if len(names) == 0 {
		return prefix + "Command not found"
	}
	slices.Sort(names)
	if key != acl.AppACLKey {
		for i := range names {
			names[i] = key + ":" + names[i]
		}
	}
	return prefix + "Permissions associated with this command: " + strings.Join(names, ", ")
}
func (a *RuntimeAuthority) deniedOn(cmd string, o Origin) []acl.ResolvedCommand {
	var out []acl.ResolvedCommand
	for _, c := range a.entries(true, cmd) {
		if a.host.denyAcrossOrigins || a.applies(c.Context, o) {
			out = append(out, c)
		}
	}
	return out
}
func (a *RuntimeAuthority) isDenied(cmd string, o Origin) bool { return len(a.deniedOn(cmd, o)) != 0 }
func matchesLabels(c acl.ResolvedCommand, window, webview string) bool {
	for _, p := range c.Webviews {
		if p.Matches(webview) {
			return true
		}
	}
	for _, p := range c.Windows {
		if p.Matches(window) {
			return true
		}
	}
	return false
}
func (a *RuntimeAuthority) ResolveAccess(cmd, window, webview string, o Origin) []acl.ResolvedCommand {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.isDenied(cmd, o) {
		return nil
	}
	var out []acl.ResolvedCommand
	for _, c := range a.entries(false, cmd) {
		if a.applies(c.Context, o) && matchesLabels(c, window, webview) {
			out = append(out, c)
		}
	}
	return cloneCommands(out)
}

// ScopeValue holds shared typed objects. Treat them as immutable, as with Arc<T>.
type ScopeValue[T any] struct{ allow, deny []*T }

func (s ScopeValue[T]) clone() ScopeValue[T] {
	return ScopeValue[T]{slices.Clone(s.allow), slices.Clone(s.deny)}
}
func (s ScopeValue[T]) Allows() []*T { return slices.Clone(s.allow) }
func (s ScopeValue[T]) Denies() []*T { return slices.Clone(s.deny) }

type CommandScope[T any] struct{ ScopeValue[T] }
type GlobalScope[T any] struct{ ScopeValue[T] }
type ScopeObjectMatch[T, I any] func(*T, I) bool

func Matches[T, I any](s CommandScope[T], input I, test ScopeObjectMatch[T, I]) bool {
	for _, d := range s.deny {
		if test(d, input) {
			return false
		}
	}
	for _, v := range s.allow {
		if test(v, input) {
			return true
		}
	}
	return len(s.allow) == 0
}

// ScopeObject may capture the app handle. Callers must supply their plugin's
// serde rules. A permissive JSON fallback could turn a malformed deny into an
// empty value, so reject a missing decoder even on a cache hit.
// Decoders run under the authority lock and must not call back into it.
type ScopeObject[T any] func(acl.Value) (T, error)

var errMissingDecoder = errors.New("scope decoder is required")

func deserialize[T any](decode ScopeObject[T], v acl.Value) (T, error) {
	return decode(cloneValue(v))
}

type scopeCache map[reflect.Type]any
type ScopeManager struct {
	commands map[uint64]scopeCache
	global   scopeCache
}

func (a *RuntimeAuthority) lastScopeID() uint64 {
	var maxID uint64
	for k := range a.rules.CommandScope {
		maxID = max(k, maxID)
	}
	return maxID
}
func typedScope[T any](cache scopeCache, raw acl.ResolvedScope, decode ScopeObject[T]) (ScopeValue[T], error) {
	key := reflect.TypeFor[T]()
	if v, ok := cache[key]; ok {
		return v.(ScopeValue[T]).clone(), nil
	}
	var s ScopeValue[T]
	for _, part := range []struct {
		in  []acl.Value
		out *[]*T
	}{{raw.Allow, &s.allow}, {raw.Deny, &s.deny}} {
		for _, item := range part.in {
			v, err := deserialize(decode, item)
			if err != nil {
				return ScopeValue[T]{}, fmt.Errorf("error deserializing scope: %w", err)
			}
			*part.out = append(*part.out, &v)
		}
	}
	cache[key] = s.clone()
	return s, nil
}
func ResolveGlobalScope[T any](a *RuntimeAuthority, plugin *string, decode ScopeObject[T]) (GlobalScope[T], error) {
	if decode == nil {
		return GlobalScope[T]{}, errMissingDecoder
	}
	key := acl.AppACLKey
	if plugin != nil {
		key = *plugin
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scopes.global == nil {
		a.scopes.global = scopeCache{}
	}
	// Upstream uses one StateManager keyed only by type, even across plugins.
	s, err := typedScope(a.scopes.global, a.rules.GlobalScope[key], decode)
	return GlobalScope[T]{s}, err
}
func ResolveCommandScope[T any](a *RuntimeAuthority, entries []acl.ResolvedCommand, decode ScopeObject[T]) (CommandScope[T], error) {
	if decode == nil {
		return CommandScope[T]{}, errMissingDecoder
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var out CommandScope[T]
	for _, c := range entries {
		if c.ScopeID == nil {
			continue
		}
		id := *c.ScopeID
		raw, ok := a.rules.CommandScope[id]
		// Upstream unwraps this internal invariant. Return an error on stale IDs.
		if !ok {
			return CommandScope[T]{}, fmt.Errorf("missing command scope for key %d", id)
		}
		s, err := typedScope(a.scopes.commands[id], raw, decode)
		if err != nil {
			return CommandScope[T]{}, err
		}
		out.allow = append(out.allow, s.allow...)
		out.deny = append(out.deny, s.deny...)
	}
	return out, nil
}
