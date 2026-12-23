// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/acl/resolved.rs.
// Departures per port/ARCHITECTURE.md (Panics rule):
//   - Invalid remote URL pattern in resolveCommand returns ErrInvalidURLPattern
//     instead of panicking.
//   - Invalid identifier inside a permission set in getPermissionSetPermissions
//     returns ErrInvalidIdentifier instead of panicking.
// Missing: proc_macro2 ToTokens codegen impl.
// Origin/access check helper (IsAllowed / IsDenied) mirrors tauri 2.12.7
// src/ipc/authority.rs:435-489 and is documented accordingly.

package acl

import (
	"encoding/json"
	"sort"
	"strings"
)

// ScopeKey links a ResolvedCommand to its entry in Resolved.CommandScope.
type ScopeKey = uint64

// ResolvedCommandReference records which capability and permission referenced a command.
type ResolvedCommandReference struct {
	Capability string `json:"capability"`
	Permission string `json:"permission"`
}

// ResolvedCommand represents a single resolved command allow/deny entry.
type ResolvedCommand struct {
	Context      ExecutionContext         `json:"context"`
	ReferencedBy ResolvedCommandReference `json:"referenced_by"`
	Windows      []GlobPattern            `json:"windows"`
	Webviews     []GlobPattern            `json:"webviews"`
	ScopeID      *ScopeKey                `json:"scope_id"`
}

// MarshalJSON serializes windows and webviews as raw pattern strings.
func (rc ResolvedCommand) MarshalJSON() ([]byte, error) {
	wins := make([]string, len(rc.Windows))
	for i, w := range rc.Windows {
		wins[i] = w.AsStr()
	}
	wvs := make([]string, len(rc.Webviews))
	for i, w := range rc.Webviews {
		wvs[i] = w.AsStr()
	}
	return json.Marshal(struct {
		Context      ExecutionContext         `json:"context"`
		ReferencedBy ResolvedCommandReference `json:"referenced_by"`
		Windows      []string                 `json:"windows"`
		Webviews     []string                 `json:"webviews"`
		ScopeID      *ScopeKey                `json:"scope_id"`
	}{
		Context:      rc.Context,
		ReferencedBy: rc.ReferencedBy,
		Windows:      wins,
		Webviews:     wvs,
		ScopeID:      rc.ScopeID,
	})
}

// ResolvedScope merges all allow/deny scope values for a single command or plugin.
type ResolvedScope struct {
	Allow []Value `json:"allow"`
	Deny  []Value `json:"deny"`
}

// MarshalJSON ensures empty slices serialize as [] rather than null.
func (rs ResolvedScope) MarshalJSON() ([]byte, error) {
	allow := rs.Allow
	if allow == nil {
		allow = []Value{}
	}
	deny := rs.Deny
	if deny == nil {
		deny = []Value{}
	}
	return json.Marshal(struct {
		Allow []Value `json:"allow"`
		Deny  []Value `json:"deny"`
	}{Allow: allow, Deny: deny})
}

// Resolved is the resolved access control list ready for runtime evaluation.
type Resolved struct {
	HasAppACL       bool                         `json:"has_app_acl"`
	AllowedCommands map[string][]ResolvedCommand `json:"allowed_commands"`
	DeniedCommands  map[string][]ResolvedCommand `json:"denied_commands"`
	CommandScope    map[ScopeKey]ResolvedScope   `json:"command_scope"`
	GlobalScope     map[string]ResolvedScope     `json:"global_scope"`
	recordingOnly   bool
}

// IsOperational reports whether r was resolved with real (non-recording-only)
// glob and URL pattern compilers. ResolveAccess always refuses non-operational Resolved values.
func (r *Resolved) IsOperational() bool {
	return r != nil && !r.recordingOnly
}

// ResolveOptions supplies external crate compilers (glob 0.3.4, urlpattern 0.6.0).
// Nil fields default to DefaultGlobCompiler and DefaultURLPatternCompiler.
type ResolveOptions struct {
	GlobCompiler       GlobCompiler
	URLPatternCompiler URLPatternCompiler
}

func (o ResolveOptions) globCompiler() GlobCompiler {
	if o.GlobCompiler != nil {
		return o.GlobCompiler
	}
	return DefaultGlobCompiler{}
}

func (o ResolveOptions) urlPatternCompiler() URLPatternCompiler {
	if o.URLPatternCompiler != nil {
		return o.URLPatternCompiler
	}
	return DefaultURLPatternCompiler{}
}

// Resolve resolves acl and capabilities for target starting scope IDs at 1.
// Matches Resolved::resolve in tauri-utils 2.10.4 src/acl/resolved.rs.
func Resolve(acl map[string]Manifest, capabilities map[string]Capability, target Target) (*Resolved, error) {
	return ResolveWithOptions(acl, capabilities, target, 0, ResolveOptions{})
}

// ResolveWithBaseScopeID resolves acl and capabilities starting scope IDs after baseScopeID.
// Matches Resolved::resolve_with_base_scope_id in tauri-utils 2.10.4 src/acl/resolved.rs.
func ResolveWithBaseScopeID(acl map[string]Manifest, capabilities map[string]Capability, target Target, baseScopeID ScopeKey) (*Resolved, error) {
	return ResolveWithOptions(acl, capabilities, target, baseScopeID, ResolveOptions{})
}

// ResolveWithOptions is ResolveWithBaseScopeID with explicit glob/URLPattern compilers.
func ResolveWithOptions(
	acl map[string]Manifest,
	capabilities map[string]Capability,
	target Target,
	baseScopeID ScopeKey,
	opts ResolveOptions,
) (*Resolved, error) {
	allowedCommands := make(map[string][]ResolvedCommand)
	deniedCommands := make(map[string][]ResolvedCommand)

	currentScopeID := baseScopeID
	commandScope := make(map[ScopeKey]ResolvedScope)
	globalScopeAccum := make(map[string][]Scopes)

	// Rust BTreeMap iterates capabilities in sorted key order.
	capKeys := make([]string, 0, len(capabilities))
	for k := range capabilities {
		capKeys = append(capKeys, k)
	}
	sort.Strings(capKeys)

	for _, capKey := range capKeys {
		capability := capabilities[capKey]
		if !capability.IsActive(target) {
			continue
		}
		err := withResolvedPermissions(capability, acl, target, func(rp resolvedPermission) error {
			if len(rp.commands.Allow) == 0 && len(rp.commands.Deny) == 0 {
				globalScopeAccum[rp.key] = append(globalScopeAccum[rp.key], rp.scope)
				return nil
			}
			var scopeID *ScopeKey
			if rp.scope.Allow != nil || rp.scope.Deny != nil {
				currentScopeID++
				id := currentScopeID
				scopeID = &id
				allow := []Value{}
				if rp.scope.Allow != nil {
					allow = *rp.scope.Allow
				}
				deny := []Value{}
				if rp.scope.Deny != nil {
					deny = *rp.scope.Deny
				}
				commandScope[id] = ResolvedScope{Allow: allow, Deny: deny}
			}

			for _, allowedCmd := range rp.commands.Allow {
				if err := resolveCommand(
					allowedCommands,
					formatCommandName(rp.key, allowedCmd),
					capability,
					scopeID,
					rp.permissionName,
					opts,
				); err != nil {
					return err
				}
			}
			for _, deniedCmd := range rp.commands.Deny {
				if err := resolveCommand(
					deniedCommands,
					formatCommandName(rp.key, deniedCmd),
					capability,
					scopeID,
					rp.permissionName,
					opts,
				); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	globalScope := make(map[string]ResolvedScope, len(globalScopeAccum))
	for key, scopes := range globalScopeAccum {
		rs := ResolvedScope{Allow: []Value{}, Deny: []Value{}}
		for _, s := range scopes {
			if s.Allow != nil {
				rs.Allow = append(rs.Allow, *s.Allow...)
			}
			if s.Deny != nil {
				rs.Deny = append(rs.Deny, *s.Deny...)
			}
		}
		globalScope[key] = rs
	}

	globRec := isRecordingOnlyGlob(opts.globCompiler())
	urlRec := isRecordingOnlyURL(opts.urlPatternCompiler())
	return &Resolved{
		HasAppACL:       HasAppManifest(acl),
		AllowedCommands: allowedCommands,
		DeniedCommands:  deniedCommands,
		CommandScope:    commandScope,
		GlobalScope:     globalScope,
		recordingOnly:   globRec || urlRec,
	}, nil
}

func isRecordingOnlyGlob(c GlobCompiler) bool {
	switch c.(type) {
	case RecordingOnlyGlobCompiler, *RecordingOnlyGlobCompiler:
		return true
	}
	return false
}

func isRecordingOnlyURL(c URLPatternCompiler) bool {
	switch c.(type) {
	case RecordingOnlyURLPatternCompiler, *RecordingOnlyURLPatternCompiler:
		return true
	}
	return false
}

func formatCommandName(key, cmd string) string {
	if key == AppACLKey {
		return cmd
	}
	if corePlugin, ok := strings.CutPrefix(key, "core:"); ok {
		return "plugin:" + corePlugin + "|" + cmd
	}
	return "plugin:" + key + "|" + cmd
}

func parseGlobPatterns(raw []string, compiler GlobCompiler) ([]GlobPattern, error) {
	sorted := make([]string, len(raw))
	copy(sorted, raw)
	sort.Strings(sorted)

	patterns := make([]GlobPattern, 0, len(sorted))
	for _, pat := range sorted {
		compiled, err := compiler.CompileGlob(pat)
		if err != nil {
			return nil, &Error{Kind: ErrGlob, Err: err}
		}
		patterns = append(patterns, compiled)
	}
	return patterns, nil
}

func resolveCommand(
	commands map[string][]ResolvedCommand,
	command string,
	capability Capability,
	scopeID *ScopeKey,
	referencedByPermission string,
	opts ResolveOptions,
) error {
	var contexts []ExecutionContext
	if capability.Local {
		contexts = append(contexts, LocalContext())
	}
	if capability.Remote != nil {
		for _, rawURL := range capability.Remote.URLs {
			pattern, err := ParseRemoteURLPattern(rawURL, opts.urlPatternCompiler())
			if err != nil {
				return &Error{Kind: ErrInvalidURLPattern, URL: rawURL, Err: err}
			}
			contexts = append(contexts, RemoteContext(pattern))
		}
	}

	for _, ctx := range contexts {
		wins, err := parseGlobPatterns(capability.Windows, opts.globCompiler())
		if err != nil {
			return err
		}
		wvs, err := parseGlobPatterns(capability.Webviews, opts.globCompiler())
		if err != nil {
			return err
		}
		commands[command] = append(commands[command], ResolvedCommand{
			Context: ctx,
			ReferencedBy: ResolvedCommandReference{
				Capability: capability.Identifier,
				Permission: referencedByPermission,
			},
			Windows:  wins,
			Webviews: wvs,
			ScopeID:  scopeID,
		})
	}
	return nil
}

type resolvedPermission struct {
	key            string
	permissionName string
	commands       Commands
	scope          Scopes
}

func withResolvedPermissions(
	capability Capability,
	acl map[string]Manifest,
	target Target,
	fn func(resolvedPermission) error,
) error {
	for _, entry := range capability.Permissions {
		permID := entry.GetIdentifier()
		permissions, err := GetPermissions(permID, acl)
		if err != nil {
			return err
		}
		for _, tp := range permissions {
			if !tp.Permission.IsActive(target) {
				continue
			}
			var resolvedScope Scopes
			var commands Commands

			// Capability entry scope is appended BEFORE permission scope (exact upstream order).
			if entry.Extended {
				if entry.Scope.Allow != nil {
					copied := append([]Value(nil), (*entry.Scope.Allow)...)
					resolvedScope.Allow = &copied
				}
				if entry.Scope.Deny != nil {
					copied := append([]Value(nil), (*entry.Scope.Deny)...)
					resolvedScope.Deny = &copied
				}
			}
			if tp.Permission.Scope.Allow != nil {
				if resolvedScope.Allow == nil {
					copied := append([]Value(nil), (*tp.Permission.Scope.Allow)...)
					resolvedScope.Allow = &copied
				} else {
					next := append(*resolvedScope.Allow, (*tp.Permission.Scope.Allow)...)
					resolvedScope.Allow = &next
				}
			}
			if tp.Permission.Scope.Deny != nil {
				if resolvedScope.Deny == nil {
					copied := append([]Value(nil), (*tp.Permission.Scope.Deny)...)
					resolvedScope.Deny = &copied
				} else {
					next := append(*resolvedScope.Deny, (*tp.Permission.Scope.Deny)...)
					resolvedScope.Deny = &next
				}
			}

			commands.Allow = append(commands.Allow, tp.Permission.Commands.Allow...)
			commands.Deny = append(commands.Deny, tp.Permission.Commands.Deny...)

			if err := fn(resolvedPermission{
				key:            tp.Key,
				permissionName: tp.PermissionName,
				commands:       commands,
				scope:          resolvedScope,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// TraversedPermission represents a single permission reached while expanding an identifier.
type TraversedPermission struct {
	Key            string
	PermissionName string
	Permission     *Permission
}

// GetPermissions expands permissionID against acl.
// Matches get_permissions in tauri-utils 2.10.4 src/acl/resolved.rs.
func GetPermissions(permissionID Identifier, acl map[string]Manifest) ([]TraversedPermission, error) {
	key, hasPrefix := permissionID.GetPrefix()
	if !hasPrefix {
		key = AppACLKey
	}
	permissionName := permissionID.GetBase()

	manifest, ok := acl[key]
	if !ok {
		keys := make([]string, 0, len(acl))
		for k := range acl {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return nil, &Error{
			Kind:      ErrUnknownManifest,
			Key:       displayPermKey(key),
			Available: strings.Join(keys, ", "),
		}
	}

	if permissionName == "default" {
		if manifest.DefaultPermission == nil {
			return []TraversedPermission{}, nil
		}
		return getPermissionSetPermissions(permissionID, acl, manifest, *manifest.DefaultPermission)
	}
	if set, ok := manifest.PermissionSets[permissionName]; ok {
		return getPermissionSetPermissions(permissionID, acl, manifest, set)
	}
	if perm, ok := manifest.Permissions[permissionName]; ok {
		p := perm
		return []TraversedPermission{{
			Key:            key,
			PermissionName: permissionName,
			Permission:     &p,
		}}, nil
	}
	return nil, &Error{
		Kind:       ErrUnknownPermission,
		Key:        displayPermKey(key),
		Permission: permissionName,
	}
}

func getPermissionSetPermissions(
	permissionID Identifier,
	acl map[string]Manifest,
	manifest Manifest,
	set PermissionSet,
) ([]TraversedPermission, error) {
	key, hasPrefix := permissionID.GetPrefix()
	if !hasPrefix {
		key = AppACLKey
	}

	var permissions []TraversedPermission
	for _, perm := range set.Permissions {
		id, err := ParseIdentifier(perm)
		if err != nil {
			return nil, &Error{Kind: ErrInvalidIdentifier, Set: set.Identifier, Err: err}
		}

		curManifest := manifest
		curPermID := permissionID
		curKey := key
		curPermName := perm
		if newKey, ok := id.GetPrefix(); ok {
			if m, exists := acl[newKey]; exists {
				curManifest = m
				curPermID = id
				curKey = newKey
				curPermName = id.GetBase()
			}
		}

		if curPermName == "default" {
			if curManifest.DefaultPermission != nil {
				nested, err := getPermissionSetPermissions(curPermID, acl, curManifest, *curManifest.DefaultPermission)
				if err != nil {
					return nil, err
				}
				permissions = append(permissions, nested...)
			}
			continue
		}
		if p, ok := curManifest.Permissions[curPermName]; ok {
			permCopy := p
			permissions = append(permissions, TraversedPermission{
				Key:            curKey,
				PermissionName: curPermName,
				Permission:     &permCopy,
			})
			continue
		}
		if nestedSet, ok := curManifest.PermissionSets[curPermName]; ok {
			nested, err := getPermissionSetPermissions(curPermID, acl, curManifest, nestedSet)
			if err != nil {
				return nil, err
			}
			permissions = append(permissions, nested...)
			continue
		}
		return nil, &Error{
			Kind:       ErrSetPermissionNotFound,
			Permission: curPermName,
			Set:        set.Identifier,
		}
	}
	return permissions, nil
}

func displayPermKey(prefix string) string {
	if prefix == AppACLKey {
		return "app manifest"
	}
	return prefix
}

// Origin mirrors tauri 2.12.7 src/ipc/authority.rs Origin for evaluating Resolved.
type Origin struct {
	Remote    bool
	RemoteURL string
}

func (o Origin) matches(ctx ExecutionContext) bool {
	if !o.Remote && ctx.Kind == ContextLocal {
		return true
	}
	if o.Remote && ctx.Kind == ContextRemote {
		return ctx.URL.Test(o.RemoteURL)
	}
	return false
}

// IsDenied reports whether command is explicitly denied for origin.
// Matches RuntimeAuthority::is_denied (tauri 2.12.7 src/ipc/authority.rs:441-456):
// window and webview labels are NOT considered for denial.
func (r *Resolved) IsDenied(command string, origin Origin) bool {
	if r == nil || r.recordingOnly {
		return true
	}
	for _, cmd := range r.DeniedCommands[command] {
		if origin.matches(cmd.Context) {
			return true
		}
	}
	return false
}

// ResolveAccess returns the matching allowed ResolvedCommand entries, or nil if denied or unmatched.
// Matches RuntimeAuthority::resolve_access (tauri 2.12.7 src/ipc/authority.rs:462-489).
func (r *Resolved) ResolveAccess(command, window, webview string, origin Origin) []ResolvedCommand {
	if r == nil || r.recordingOnly || r.IsDenied(command, origin) {
		return nil
	}
	var matched []ResolvedCommand
	for _, cmd := range r.AllowedCommands[command] {
		if !origin.matches(cmd.Context) {
			continue
		}
		if anyGlobMatches(cmd.Webviews, webview) || anyGlobMatches(cmd.Windows, window) {
			matched = append(matched, cmd)
		}
	}
	if len(matched) == 0 {
		return nil
	}
	return matched
}

func anyGlobMatches(patterns []GlobPattern, value string) bool {
	for _, p := range patterns {
		if p.Matches(value) {
			return true
		}
	}
	return false
}
