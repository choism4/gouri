package ipc

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/appacl"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/core"
)

// A resolver belongs to one project. A local permission must never alter the
// bundled plugin table or the permissions of another running app.
type permissionResolver struct {
	collectCommands  bool
	validateAllFiles bool
	linked           map[string]bool
	inlined          map[string]map[string]tauriPermissionDef
	target           string // exact platform name for a Tauri source project
	coreMinor        int
	plugins          projectPluginPermissions
	app              map[string]tauriPermissionDef
}

func newPermissionResolver(security core.SecurityConfig, coreMinor int) (permissionResolver, error) {
	r := permissionResolver{coreMinor: coreMinor}
	if len(security.InlinedPlugins) > 0 {
		r.inlined = make(map[string]map[string]tauriPermissionDef, len(security.InlinedPlugins))
		for name, raw := range security.InlinedPlugins {
			var manifest acl.Manifest
			if err := json.Unmarshal(raw, &manifest); err != nil {
				return r, fmt.Errorf("plugin %q: %w", name, err)
			}
			defs, err := manifestDefinitions(name, &manifest)
			if err != nil {
				return r, fmt.Errorf("plugin %q: %w", name, err)
			}
			r.inlined[name] = defs
		}
	}
	if len(security.AppPermissions) == 0 && len(security.DeclaredCommands) == 0 {
		return r, nil
	}
	manifest, err := appacl.Manifest(security.DeclaredCommands, security.AppPermissions)
	if err != nil || manifest == nil {
		return r, err
	}
	r.app, err = manifestDefinitions("", manifest)
	return r, err
}

// Permission sets use local names within their own manifest. Command
// names acquire a plugin prefix only for plugin manifests.
func manifestDefinitions(name string, manifest *acl.Manifest) (map[string]tauriPermissionDef, error) {
	prefix := func(ids []string, commands bool) []string {
		if name == "" || len(ids) == 0 {
			return ids
		}
		out := make([]string, len(ids))
		for i, id := range ids {
			switch {
			case commands:
				out[i] = "plugin:" + name + "|" + id
			case strings.Contains(id, ":"):
				out[i] = id
			default:
				out[i] = name + ":" + id
			}
		}
		return out
	}
	defs := map[string]tauriPermissionDef{"default": {}}
	var err error
	for id, perm := range manifest.Permissions {
		def := tauriPermissionDef{Allow: prefix(perm.Commands.Allow, true), Deny: prefix(perm.Commands.Deny, true)}
		if perm.Platforms != nil {
			def.Platforms = make([]string, 0, len(*perm.Platforms))
			for _, p := range *perm.Platforms {
				def.Platforms = append(def.Platforms, string(p))
			}
		}
		if def.ScopeAllow, err = appScopeValues(perm.Scope.Allow); err != nil {
			return nil, fmt.Errorf("permission %q allow: %w", id, err)
		}
		if def.ScopeDeny, err = appScopeValues(perm.Scope.Deny); err != nil {
			return nil, fmt.Errorf("permission %q deny: %w", id, err)
		}
		defs[id] = def
	}
	for id, set := range manifest.PermissionSets {
		defs[id] = tauriPermissionDef{Set: prefix(set.Permissions, false)}
	}
	if set := manifest.DefaultPermission; set != nil {
		defs["default"] = tauriPermissionDef{Set: prefix(set.Permissions, false)}
	}
	return defs, nil
}

func appScopeValues(values *[]acl.Value) ([]string, error) {
	if values == nil {
		return nil, nil
	}
	out := make([]string, 0, len(*values))
	for _, v := range *values {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		out = append(out, string(b))
	}
	return out, nil
}

func cloneJSONList(in []json.RawMessage) []json.RawMessage {
	if in == nil {
		return nil
	}
	out := make([]json.RawMessage, len(in))
	for i, data := range in {
		out[i] = append(json.RawMessage(nil), data...)
	}
	return out
}
