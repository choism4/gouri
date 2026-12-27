// Package appacl reads application permissions shared by migration and the
// IPC dispatcher. These files belong to the app, never to a bundled plugin.
package appacl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// ParseFile validates a Tauri permissions/*.json document or the equivalent
// JSON table produced by the TOML parser.
func ParseFile(data []byte) (acl.PermissionFile, error) {
	var file acl.PermissionFile
	if err := json.Unmarshal(data, &file); err != nil {
		return file, err
	}
	var raw struct {
		Set         json.RawMessage `json:"set"`
		Permissions json.RawMessage `json:"permission"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return file, err
	}
	isNull := func(b []byte) bool { return bytes.Equal(bytes.TrimSpace(b), []byte("null")) }
	if isNull(data) || isNull(raw.Set) || isNull(raw.Permissions) {
		return file, fmt.Errorf("expected a permission file with arrays for set and permission")
	}
	if file.Default != nil && file.Default.Permissions == nil {
		return file, fmt.Errorf("default.permissions is required")
	}
	if len(file.Set) > 0 {
		var sets []struct {
			Description *string `json:"description"`
		}
		if err := json.Unmarshal(raw.Set, &sets); err != nil {
			return file, err
		}
		for i, set := range file.Set {
			if set.Identifier == "" || sets[i].Description == nil || set.Permissions == nil {
				return file, fmt.Errorf("set[%d] requires identifier, description and permissions", i)
			}
		}
	}
	return file, nil
}

// Manifest follows tauri-build's app_manifest_permissions. The generated
// allow/deny pairs precede the application files. An absent manifest keeps
// the normal Tauri behavior for local commands.
func Manifest(declared []string, raw []json.RawMessage) (*acl.Manifest, error) {
	var generated acl.PermissionFile
	for _, name := range declared {
		slug := strings.ReplaceAll(name, "_", "-")
		generated.Permission = append(generated.Permission,
			acl.Permission{Identifier: "allow-" + slug, Commands: acl.Commands{Allow: []string{name}}},
			acl.Permission{Identifier: "deny-" + slug, Commands: acl.Commands{Deny: []string{name}}},
		)
	}
	files := []acl.PermissionFile{generated}
	for i, data := range raw {
		file, err := ParseFile(data)
		if err != nil {
			return nil, fmt.Errorf("app.security.appPermissions[%d]: %w", i, err)
		}
		files = append(files, file)
	}
	m := acl.NewManifest(files, nil)
	if m.DefaultPermission == nil && len(m.Permissions) == 0 && len(m.PermissionSets) == 0 {
		return nil, nil
	}
	return &m, nil
}
