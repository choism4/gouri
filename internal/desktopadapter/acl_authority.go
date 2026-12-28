package desktopadapter

import (
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/appacl"
	tauriipc "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/ipc"
)

var (
	bundledManifestsOnce sync.Once
	bundledManifestsData map[string]acl.Manifest
	bundledManifestsErr  error
)

func tauriTargetForGOOS(goos string) acl.Target {
	switch strings.ToLower(goos) {
	case "darwin", "macos":
		return acl.TargetMacOS
	case "windows":
		return acl.TargetWindows
	case "android":
		return acl.TargetAndroid
	case "ios":
		return acl.TargetIOS
	default:
		return acl.TargetLinux
	}
}

func shortCommandName(cmd string) string {
	if _, name, ok := strings.Cut(cmd, "|"); ok {
		return name
	}
	return cmd
}

func decodeACLValues(raws []json.RawMessage) ([]acl.Value, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	out := make([]acl.Value, 0, len(raws))
	for _, raw := range raws {
		var v acl.Value
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func decodeACLStringValues(raws []string) ([]acl.Value, error) {
	if len(raws) == 0 {
		return nil, nil
	}
	out := make([]acl.Value, 0, len(raws))
	for _, s := range raws {
		var v acl.Value
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func bundledACLManifests() (map[string]acl.Manifest, error) {
	bundledManifestsOnce.Do(func() {
		defs := make(map[string]ipc.TauriPermissionDef)
		for _, id := range ipc.TauriPermissionIdentifiers() {
			if def, ok := ipc.TauriPermission(id); ok {
				defs[id] = def
			}
		}
		bundledManifestsData, bundledManifestsErr = compileACLManifests(defs)
	})
	return bundledManifestsData, bundledManifestsErr
}

func compileACLManifests(defs map[string]ipc.TauriPermissionDef) (map[string]acl.Manifest, error) {
	out := make(map[string]acl.Manifest)
	for id, def := range defs {
		idx := strings.LastIndexByte(id, ':')
		if idx <= 0 || idx+1 >= len(id) {
			continue
		}
		key, permID := id[:idx], id[idx+1:]
		m, exists := out[key]
		if !exists {
			m = acl.Manifest{
				Permissions:    make(map[string]acl.Permission),
				PermissionSets: make(map[string]acl.PermissionSet),
			}
		}

		if len(def.Set) > 0 || (permID == "default" && len(def.Allow) == 0 && len(def.Deny) == 0) {
			members := make([]string, 0, len(def.Set))
			prefix := key + ":"
			for _, member := range def.Set {
				members = append(members, strings.TrimPrefix(member, prefix))
			}
			set := acl.PermissionSet{
				Identifier:  permID,
				Permissions: members,
			}
			if permID == "default" {
				m.DefaultPermission = &set
			} else {
				m.PermissionSets[permID] = set
			}
			out[key] = m
			continue
		}

		allow := make([]string, 0, len(def.Allow))
		for _, cmd := range def.Allow {
			allow = append(allow, shortCommandName(cmd))
		}
		deny := make([]string, 0, len(def.Deny))
		for _, cmd := range def.Deny {
			deny = append(deny, shortCommandName(cmd))
		}
		var scope acl.Scopes
		if len(def.ScopeAllow) > 0 {
			vals, err := decodeACLStringValues(def.ScopeAllow)
			if err != nil {
				return nil, fmt.Errorf("bundled permission %q allow scope: %w", id, err)
			}
			scope.Allow = &vals
		}
		if len(def.ScopeDeny) > 0 {
			vals, err := decodeACLStringValues(def.ScopeDeny)
			if err != nil {
				return nil, fmt.Errorf("bundled permission %q deny scope: %w", id, err)
			}
			scope.Deny = &vals
		}
		var platforms *[]acl.Target
		if len(def.Platforms) > 0 {
			ts := make([]acl.Target, 0, len(def.Platforms))
			for _, p := range def.Platforms {
				ts = append(ts, tauriTargetForGOOS(p))
			}
			platforms = &ts
		}
		perm := acl.Permission{
			Identifier: permID,
			Commands:   acl.Commands{Allow: allow, Deny: deny},
			Scope:      scope,
			Platforms:  platforms,
		}
		m.Permissions[permID] = perm
		out[key] = m
	}
	return out, nil
}

// A command may be absent from the current capability yet still have
// a permission in the project. ResolveAccessMessage uses these manifests
// for suggestions only. It never grants commands from this list.
func (app Application) diagnosticManifests() (map[string]acl.Manifest, error) {
	out, err := compileACLManifests(ipc.TauriProjectPermissions(app.TauriCrateVersion, app.TauriPluginVersions))
	if err != nil {
		return nil, err
	}
	if source := app.TauriACL; source != nil {
		names, ok := source.TargetPlugins[runtime.GOARCH]
		if !ok {
			names = source.Plugins
		}
		for name := range out {
			if name != "core" && !strings.HasPrefix(name, "core:") && !slices.Contains(names, name) {
				delete(out, name)
			}
		}
		for _, name := range names {
			if _, ok := out[name]; !ok {
				out[name] = acl.NewManifest(nil, nil)
			}
		}
	}
	for name, data := range app.InlinedPlugins {
		var m acl.Manifest
		if err := json.Unmarshal([]byte(data), &m); err != nil {
			return nil, fmt.Errorf("plugin %q: %w", name, err)
		}
		out[name] = m
	}
	files := make([]json.RawMessage, len(app.AppPermissions))
	for i, raw := range app.AppPermissions {
		files[i] = json.RawMessage(raw)
	}
	m, err := appacl.Manifest(app.DeclaredCommands, files)
	if err != nil {
		return nil, err
	}
	if m != nil {
		out[acl.AppACLKey] = *m
	}
	return out, nil
}

// The bare wildcard belongs to Gouri. Leave it to the host matcher below.
type originCompiler struct{}

func (originCompiler) CompileURLPattern(raw string) (acl.URLPatternMatcher, error) {
	if raw == "*" {
		return acl.RemoteURLPattern{}, nil
	}
	return acl.DefaultURLPatternCompiler{}.CompileURLPattern(raw)
}

// BuildRuntimeAuthority translates an application's ipc.IPCPolicy into a
// fail-closed Tauri RuntimeAuthority populated with the bundled upstream ACL
// manifests (for accurate debug ResolveAccessMessage diagnostics).
//
// The authority reads the entries as the policy does. A policy without rules is
// nil, AllowAll or a plain DefaultDeny: then the public checks decide alone,
// which refuse every command of a plugin unless the policy or the one on the
// application's own router allows it.
func BuildRuntimeAuthority(policy *ipc.IPCPolicy, goos string) (*tauriipc.RuntimeAuthority, error) {
	return buildRuntimeAuthority(policy, goos, nil)
}

func buildRuntimeAuthority(policy *ipc.IPCPolicy, goos string, source *Application) (*tauriipc.RuntimeAuthority, error) {
	var manifests map[string]acl.Manifest
	var err error
	if source != nil {
		manifests, err = source.diagnosticManifests()
	} else {
		manifests, err = bundledACLManifests()
	}
	if err != nil {
		return nil, err
	}
	target := tauriTargetForGOOS(goos)
	resolved := &acl.Resolved{
		HasAppACL:       false,
		AllowedCommands: map[string][]acl.ResolvedCommand{},
		DeniedCommands:  map[string][]acl.ResolvedCommand{},
		CommandScope:    map[acl.ScopeKey]acl.ResolvedScope{},
		GlobalScope:     map[string]acl.ResolvedScope{},
	}
	if policy == nil || policy.AllowAllCommands || len(policy.Rules) == 0 {
		return hostAuthority(policy, manifests, resolved, target, true)
	}

	resolved.HasAppACL = !policy.AllowLocalAppCommands

	globCompiler := acl.DefaultGlobCompiler{}
	urlCompiler := originCompiler{}
	var nextScopeID acl.ScopeKey

	for _, rule := range policy.Rules {
		capID := rule.ID
		if capID == "" {
			capID = "default"
		}

		for plugin, gscope := range rule.GlobalScopes {
			if gscope == nil {
				continue
			}
			allow, err := decodeACLValues(gscope.Allow)
			if err != nil {
				return nil, fmt.Errorf("capability %q global scope %q allow: %w", capID, plugin, err)
			}
			deny, err := decodeACLValues(gscope.Deny)
			if err != nil {
				return nil, fmt.Errorf("capability %q global scope %q deny: %w", capID, plugin, err)
			}
			cur := resolved.GlobalScope[plugin]
			cur.Allow = append(cur.Allow, allow...)
			cur.Deny = append(cur.Deny, deny...)
			resolved.GlobalScope[plugin] = cur
		}

		// The source resolver compiles contexts and label patterns per
		// command. A scope-only permission still contributes global scope.
		if len(rule.AllowedCommands) == 0 && len(rule.DeniedCommands) == 0 {
			continue
		}

		compile := func(kind string, patterns []string) ([]acl.GlobPattern, error) {
			if source != nil {
				patterns = slices.Clone(patterns)
				slices.Sort(patterns)
			}
			var out []acl.GlobPattern
			for _, pat := range patterns {
				compiled, err := globCompiler.CompileGlob(pat)
				if err != nil {
					return nil, fmt.Errorf("capability %q %s pattern %q: %w", capID, kind, pat, err)
				}
				out = append(out, compiled)
			}
			return out, nil
		}
		windows, err := compile("window", rule.Windows)
		if err != nil {
			return nil, err
		}
		webviews, err := compile("webview", rule.Webviews)
		if err != nil {
			return nil, err
		}

		contexts := make([]acl.ExecutionContext, 0, 1+len(rule.AllowedOrigins))
		origins := rule.AllowedOrigins
		if !rule.Local && len(origins) == 0 {
			origins = []string{"*"} // the policy says beforehand which pages may call at all
		}
		if rule.Local || slices.Contains(origins, "*") {
			contexts = append(contexts, acl.LocalContext())
		}
		for _, rawOrigin := range origins {
			pat, err := acl.ParseRemoteURLPattern(rawOrigin, urlCompiler)
			if err != nil {
				return nil, fmt.Errorf("capability %q remote origin %q: %w", capID, rawOrigin, err)
			}
			contexts = append(contexts, acl.RemoteContext(pat))
		}

		cmdScopes := make(map[string]acl.ResolvedScope)
		for _, sc := range rule.Scopes {
			allow, err := decodeACLValues(sc.Scope.Allow)
			if err != nil {
				return nil, fmt.Errorf("capability %q command scope allow: %w", capID, err)
			}
			deny, err := decodeACLValues(sc.Scope.Deny)
			if err != nil {
				return nil, fmt.Errorf("capability %q command scope deny: %w", capID, err)
			}
			if sc.Scope.Allow == nil && sc.Scope.Deny == nil {
				continue
			}
			for _, cmd := range sc.Commands {
				canon := ipc.CanonicalCommand(cmd)
				cur := cmdScopes[canon]
				cur.Allow = append(cur.Allow, allow...)
				cur.Deny = append(cur.Deny, deny...)
				cmdScopes[canon] = cur
			}
		}

		for _, cmd := range rule.AllowedCommands {
			canon := ipc.CanonicalCommand(cmd)
			var scopeID *acl.ScopeKey
			if sc, ok := cmdScopes[canon]; ok {
				nextScopeID++
				id := nextScopeID
				resolved.CommandScope[id] = sc
				scopeID = &id
			}
			for _, ctx := range contexts {
				resolved.AllowedCommands[canon] = append(resolved.AllowedCommands[canon], acl.ResolvedCommand{
					Context:      ctx,
					ReferencedBy: acl.ResolvedCommandReference{Capability: capID, Permission: cmd},
					Windows:      windows,
					Webviews:     webviews,
					ScopeID:      scopeID,
				})
			}
		}

		// RuntimeAuthority.isDenied checks origin across all windows. Only push
		// denies that apply to every window so window-scoped hand-written rules
		// continue to be enforced precisely by policySlot.Authorize.
		denyAllWindows := rule.DenyAllWindows
		if !denyAllWindows {
			for _, w := range rule.Windows {
				if w == "*" {
					denyAllWindows = true
					break
				}
			}
		}
		if denyAllWindows {
			for _, cmd := range rule.DeniedCommands {
				canon := ipc.CanonicalCommand(cmd)
				for _, ctx := range contexts {
					resolved.DeniedCommands[canon] = append(resolved.DeniedCommands[canon], acl.ResolvedCommand{
						Context:      ctx,
						ReferencedBy: acl.ResolvedCommandReference{Capability: capID, Permission: cmd},
						Windows:      windows,
						Webviews:     webviews,
					})
				}
			}
		}
	}

	return hostAuthority(policy, manifests, resolved, target, false)
}

func hostAuthority(policy *ipc.IPCPolicy, manifests map[string]acl.Manifest, resolved *acl.Resolved, target acl.Target, decides bool) (*tauriipc.RuntimeAuthority, error) {
	a, err := tauriipc.NewRuntimeAuthority(manifests, resolved, target)
	if err == nil {
		// Match aliases exactly once, here. Also inserting a second entry under
		// the alias would duplicate the command's scope and bypass version checks.
		a.ReadLikeHost(policy.CommandCovers, func(origin, page string) bool {
			if origin == "*" {
				return tauriipc.RemoteOrigin(page) != (tauriipc.Origin{})
			}
			return ipc.MatchOrigin(origin, ipc.OriginFromURL(page), page)
		}, decides)
		a.SourcePermissions(policy.DeniesAcrossOrigins(), policy.PermissionReferences)
	}
	return a, err
}
