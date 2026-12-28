package ipc

import (
	"encoding/json"
	"fmt"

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
	target           string // exact platform name for a Tauri source project
	coreMinor        int
	plugins          projectPluginPermissions
	app              map[string]tauriPermissionDef
}

func newPermissionResolver(security core.SecurityConfig, coreMinor int) (permissionResolver, error) {
	r := permissionResolver{coreMinor: coreMinor}
	if len(security.AppPermissions) == 0 && len(security.DeclaredCommands) == 0 {
		return r, nil
	}
	manifest, err := appacl.Manifest(security.DeclaredCommands, security.AppPermissions)
	if err != nil || manifest == nil {
		return r, err
	}
	r.app = map[string]tauriPermissionDef{"default": {}}
	for id, perm := range manifest.Permissions {
		def := tauriPermissionDef{Allow: perm.Commands.Allow, Deny: perm.Commands.Deny}
		if perm.Platforms != nil {
			def.Platforms = make([]string, 0, len(*perm.Platforms))
			for _, p := range *perm.Platforms {
				def.Platforms = append(def.Platforms, string(p))
			}
		}
		if def.ScopeAllow, err = appScopeValues(perm.Scope.Allow); err != nil {
			return r, fmt.Errorf("permission %q allow: %w", id, err)
		}
		if def.ScopeDeny, err = appScopeValues(perm.Scope.Deny); err != nil {
			return r, fmt.Errorf("permission %q deny: %w", id, err)
		}
		r.app[id] = def
	}
	for id, set := range manifest.PermissionSets {
		r.app[id] = tauriPermissionDef{Set: set.Permissions}
	}
	if set := manifest.DefaultPermission; set != nil {
		r.app["default"] = tauriPermissionDef{Set: set.Permissions}
	}
	return r, nil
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
