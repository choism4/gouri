// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/acl/schema.rs.
// Note: schemars is not imported (no new Go dependency); base schemas are built
// as plain JSON maps matching the upstream definitions structure.

package acl

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed capability_schema_base.json
var capabilitySchemaBaseJSON []byte

//go:embed permission_schema_base.json
var permissionSchemaBaseJSON []byte

func marshalIndentNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), nil
}

const (
	// CapabilitiesSchemaFileName is the capability schema file name.
	CapabilitiesSchemaFileName = "schema.json"
	// CapabilitiesSchemaFolderPath is the default folder path where schemas are saved.
	CapabilitiesSchemaFolderPath = "gen/schemas"
)

func permIDSchema(name *string, id string, description *string) map[string]any {
	commandName := id
	if name != nil {
		if *name == AppACLKey {
			commandName = id
		} else {
			commandName = *name + ":" + id
		}
	}
	out := map[string]any{
		"type":  "string",
		"const": commandName,
	}
	if description != nil {
		out["description"] = *description
		out["markdownDescription"] = *description
	}
	return out
}

func addPermissionsToDescription(description string, permissions []string, isDefault bool) string {
	if len(permissions) == 0 {
		return description
	}
	items := make([]string, len(permissions))
	for i, p := range permissions {
		items[i] = fmt.Sprintf("- `%s`", p)
	}
	kind := "permission set"
	if isDefault {
		kind = "default permission set"
	}
	return fmt.Sprintf("%s\n#### This %s includes:\n\n%s", description, kind, strings.Join(items, "\n"))
}

func manifestPermissionSchemas(m Manifest, name string) []map[string]any {
	var out []map[string]any
	if m.DefaultPermission != nil {
		desc := addPermissionsToDescription(m.DefaultPermission.Description, m.DefaultPermission.Permissions, true)
		if desc != "" {
			out = append(out, permIDSchema(&name, "default", &desc))
		}
	}
	setKeys := make([]string, 0, len(m.PermissionSets))
	for k := range m.PermissionSets {
		setKeys = append(setKeys, k)
	}
	sort.Strings(setKeys)
	for _, k := range setKeys {
		s := m.PermissionSets[k]
		desc := addPermissionsToDescription(s.Description, s.Permissions, false)
		out = append(out, permIDSchema(&name, s.Identifier, &desc))
	}
	permKeys := make([]string, 0, len(m.Permissions))
	for k := range m.Permissions {
		permKeys = append(permKeys, k)
	}
	sort.Strings(permKeys)
	for _, k := range permKeys {
		p := m.Permissions[k]
		out = append(out, permIDSchema(&name, p.Identifier, p.Description))
	}
	return out
}

func permissionFileSchemas(pf PermissionFile) []map[string]any {
	var out []map[string]any
	if pf.Default != nil {
		desc := ""
		if pf.Default.Description != nil {
			desc = *pf.Default.Description
		}
		desc = addPermissionsToDescription(desc, pf.Default.Permissions, true)
		if desc != "" {
			out = append(out, permIDSchema(nil, "default", &desc))
		}
	}
	for _, s := range pf.Set {
		desc := addPermissionsToDescription(s.Description, s.Permissions, false)
		out = append(out, permIDSchema(nil, s.Identifier, &desc))
	}
	for _, p := range pf.Permission {
		out = append(out, permIDSchema(nil, p.Identifier, p.Description))
	}
	return out
}

func baseCapabilitySchema() map[string]any {
	var schema map[string]any
	if err := json.Unmarshal(capabilitySchemaBaseJSON, &schema); err != nil {
		panic(fmt.Sprintf("invalid embedded capability_schema_base.json: %v", err))
	}
	return schema
}

func extendIdentifierSchema(schema map[string]any, acl map[string]Manifest) {
	defs, _ := schema["definitions"].(map[string]any)
	idSchema, _ := defs["Identifier"].(map[string]any)
	if idSchema == nil {
		return
	}
	keys := make([]string, 0, len(acl))
	for k := range acl {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	permSchemas := []map[string]any{}
	for _, k := range keys {
		permSchemas = append(permSchemas, manifestPermissionSchemas(acl[k], k)...)
	}
	delete(idSchema, "type")
	idSchema["oneOf"] = permSchemas
	idSchema["description"] = "Permission identifier"
}

func extendPermissionEntrySchema(schema map[string]any, acl map[string]Manifest) error {
	defs, _ := schema["definitions"].(map[string]any)
	entrySchema, _ := defs["PermissionEntry"].(map[string]any)
	if entrySchema == nil {
		return nil
	}
	anyOf, _ := entrySchema["anyOf"].([]any)
	if len(anyOf) == 0 {
		return nil
	}
	extEntry, _ := anyOf[len(anyOf)-1].(map[string]any)
	defaultProps, _ := extEntry["properties"].(map[string]any)
	if defaultProps == nil {
		// capability_schema_base.json was produced by generate_capability_schema,
		// so the unextended object properties live inside allOf[last].properties.
		if existingAllOf, ok := extEntry["allOf"].([]any); ok && len(existingAllOf) > 0 {
			if last, ok := existingAllOf[len(existingAllOf)-1].(map[string]any); ok {
				defaultProps, _ = last["properties"].(map[string]any)
			}
		}
	}
	if defaultProps == nil {
		return fmt.Errorf("capability base schema missing PermissionEntry object properties")
	}
	delete(extEntry, "properties")
	defaultID := defaultProps["identifier"]

	keys := make([]string, 0, len(acl))
	for k := range acl {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var allOf []any
	for _, k := range keys {
		m := acl[k]
		ss, err := m.ParseGlobalScopeSchema()
		if err != nil {
			return fmt.Errorf("invalid JSON schema for plugin %s: %w", k, err)
		}
		if ss == nil {
			continue
		}
		permSchemas := manifestPermissionSchemas(m, k)
		allOf = append(allOf, map[string]any{
			"properties": map[string]any{"identifier": defaultID},
			"if": map[string]any{
				"properties": map[string]any{
					"identifier": map[string]any{"anyOf": permSchemas},
				},
			},
			"then": map[string]any{
				"properties": map[string]any{
					"allow": ss.Schema,
					"deny":  ss.Schema,
				},
			},
		})
		for dk, dv := range ss.Definitions {
			defs[dk] = dv
		}
	}
	allOf = append(allOf, map[string]any{"properties": defaultProps})
	extEntry["allOf"] = allOf
	return nil
}

// GenerateCapabilitySchema generates and writes capability schemas into outDir
// (defaults to CapabilitiesSchemaFolderPath when empty).
func GenerateCapabilitySchema(acl map[string]Manifest, target Target, outDir string) error {
	schema := baseCapabilitySchema()
	extendIdentifierSchema(schema, acl)
	if err := extendPermissionEntrySchema(schema, acl); err != nil {
		return err
	}
	b, err := marshalIndentNoEscape(schema)
	if err != nil {
		return err
	}
	schemaStr := strings.ReplaceAll(string(b), `\r\n`, `\n`)
	if outDir == "" {
		outDir = CapabilitiesSchemaFolderPath
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	schemaPath := filepath.Join(outDir, fmt.Sprintf("%s-%s", target, CapabilitiesSchemaFileName))
	existing, _ := os.ReadFile(schemaPath)
	if schemaStr != string(existing) {
		if err := os.WriteFile(schemaPath, []byte(schemaStr), 0o644); err != nil {
			return err
		}
		group := "desktop"
		if !target.IsDesktop() {
			group = "mobile"
		}
		if err := os.WriteFile(filepath.Join(outDir, fmt.Sprintf("%s-%s", group, CapabilitiesSchemaFileName)), []byte(schemaStr), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// GeneratePermissionsSchema generates and writes schema.json for permission files.
func GeneratePermissionsSchema(permissions []PermissionFile, outDir string) error {
	var permSchemas []map[string]any
	for _, pf := range permissions {
		permSchemas = append(permSchemas, permissionFileSchemas(pf)...)
	}
	var schema map[string]any
	if err := json.Unmarshal(permissionSchemaBaseJSON, &schema); err != nil {
		return &Error{Kind: ErrJson, Err: err}
	}
	defs, _ := schema["definitions"].(map[string]any)
	pk, _ := defs["PermissionKind"].(map[string]any)
	if permSchemas == nil {
		permSchemas = []map[string]any{}
	}
	pk["oneOf"] = permSchemas
	b, err := marshalIndentNoEscape(schema)
	if err != nil {
		return &Error{Kind: ErrJson, Err: err}
	}
	schemaStr := strings.ReplaceAll(string(b), `\r\n`, `\n`)
	dir := filepath.Join(outDir, PermissionSchemasFolderName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return &Error{Kind: ErrCreateDir, Path: dir, Err: err}
	}
	schemaPath := filepath.Join(dir, PermissionSchemaFileName)
	if err := writeIfChanged(schemaPath, []byte(schemaStr)); err != nil {
		return &Error{Kind: ErrWriteFile, Path: schemaPath, Err: err}
	}
	return nil
}

func writeIfChanged(path string, content []byte) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == string(content) {
		return nil
	}
	return os.WriteFile(path, content, 0o644)
}
