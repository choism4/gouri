// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/acl/manifest.rs.
// Missing: proc_macro2 ToTokens codegen impl.

package acl

import (
	"encoding/json"
	"fmt"
)

// DefaultPermission is the default permission set of a plugin.
type DefaultPermission struct {
	Version     *uint64  `json:"version"`
	Description *string  `json:"description"`
	Permissions []string `json:"permissions"`
}

// UnmarshalJSON enforces NonZeroU64 on Version like Rust.
func (d *DefaultPermission) UnmarshalJSON(data []byte) error {
	type rawDefault struct {
		Version     *uint64  `json:"version"`
		Description *string  `json:"description"`
		Permissions []string `json:"permissions"`
	}
	var raw rawDefault
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Version != nil && *raw.Version == 0 {
		return fmt.Errorf("invalid value: integer `0`, expected a nonzero u64")
	}
	d.Version = raw.Version
	d.Description = raw.Description
	d.Permissions = raw.Permissions
	return nil
}

// PermissionFile defines a default permission, permission sets, or inlined permissions.
type PermissionFile struct {
	Default    *DefaultPermission `json:"default"`
	Set        []PermissionSet    `json:"set,omitempty"`
	Permission []Permission       `json:"permission"`
}

// MarshalJSON ensures Permission encodes as [] instead of null when empty.
func (pf PermissionFile) MarshalJSON() ([]byte, error) {
	type outFile struct {
		Default    *DefaultPermission `json:"default"`
		Set        []PermissionSet    `json:"set,omitempty"`
		Permission []Permission       `json:"permission"`
	}
	perms := pf.Permission
	if perms == nil {
		perms = []Permission{}
	}
	return json.Marshal(outFile{
		Default:    pf.Default,
		Set:        pf.Set,
		Permission: perms,
	})
}

// Manifest is a plugin ACL manifest.
type Manifest struct {
	DefaultPermission *PermissionSet           `json:"default_permission"`
	Permissions       map[string]Permission    `json:"permissions"`
	PermissionSets    map[string]PermissionSet `json:"permission_sets"`
	GlobalScopeSchema json.RawMessage          `json:"global_scope_schema"`
}

// NewManifest builds a Manifest from permission files and an optional global scope schema.
// Matches Manifest::new in tauri-utils 2.10.4 src/acl/manifest.rs.
func NewManifest(permissionFiles []PermissionFile, globalScopeSchema json.RawMessage) Manifest {
	m := Manifest{
		Permissions:       make(map[string]Permission),
		PermissionSets:    make(map[string]PermissionSet),
		GlobalScopeSchema: globalScopeSchema,
	}

	for _, pf := range permissionFiles {
		if pf.Default != nil {
			desc := "Default plugin permissions."
			if pf.Default.Description != nil {
				desc = *pf.Default.Description
			}
			perms := append([]string(nil), pf.Default.Permissions...)
			if perms == nil {
				perms = []string{}
			}
			m.DefaultPermission = &PermissionSet{
				Identifier:  "default",
				Description: desc,
				Permissions: perms,
			}
		}
		for _, perm := range pf.Permission {
			m.Permissions[perm.Identifier] = perm
		}
		for _, set := range pf.Set {
			m.PermissionSets[set.Identifier] = set
		}
	}

	return m
}

// ScopeSchema pairs the wrapped array schema with extracted schema definitions.
type ScopeSchema struct {
	Schema      map[string]any
	Definitions map[string]any
}

// ParseGlobalScopeSchema wraps the manifest's global_scope_schema RootSchema as an
// array schema whose items validate against the root schema, returning its definitions.
// Matches Manifest::global_scope_schema in tauri-utils 2.10.4 src/acl/manifest.rs.
func (m Manifest) ParseGlobalScopeSchema() (*ScopeSchema, error) {
	if len(m.GlobalScopeSchema) == 0 || string(m.GlobalScopeSchema) == "null" {
		return nil, nil
	}
	var root map[string]any
	if err := json.Unmarshal(m.GlobalScopeSchema, &root); err != nil {
		return nil, &Error{Kind: ErrJson, Err: err}
	}
	defs := make(map[string]any)
	if rawDefs, ok := root["definitions"].(map[string]any); ok {
		for k, v := range rawDefs {
			defs[k] = v
		}
		delete(root, "definitions")
	}
	delete(root, "$schema")
	delete(root, "title")
	schema := map[string]any{
		"type":  "array",
		"items": root,
	}
	return &ScopeSchema{Schema: schema, Definitions: defs}, nil
}
