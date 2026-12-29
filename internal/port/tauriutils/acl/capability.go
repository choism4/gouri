// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/acl/capability.rs.
// Missing: json5 format (feature config-json5), schemars JsonSchema, and
// proc_macro2 ToTokens codegen impl. TOML parsing goes through TOMLParser.

package acl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// encoding/json matches struct fields case-insensitively and accepts
// null for string, bool and slice elements. Serde distinguishes missing
// fields, explicit nulls and unknown names in the capability format.
type fieldKind uint8

const (
	required fieldKind = iota
	defaulted
	optional
)

type capabilityField struct {
	key   string
	value any
	kind  fieldKind
}

func decodeCapabilityFields(data []byte, fields ...capabilityField) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	for _, f := range fields {
		raw, ok := obj[f.key]
		if !ok {
			if f.kind == required {
				return fmt.Errorf("missing field `%s`", f.key)
			}
			continue
		}
		if bytes.Equal(raw, []byte("null")) && f.kind != optional {
			return fmt.Errorf("invalid null for field `%s`", f.key)
		}
		if list, ok := f.value.(*[]string); ok {
			var items []*string
			if err := json.Unmarshal(raw, &items); err != nil {
				return fmt.Errorf("%s: %w", f.key, err)
			}
			*list = make([]string, len(items))
			for i, item := range items {
				if item == nil {
					return fmt.Errorf("%s[%d]: expected a string", f.key, i)
				}
				(*list)[i] = *item
			}
		} else if err := json.Unmarshal(raw, f.value); err != nil {
			return fmt.Errorf("%s: %w", f.key, err)
		}
	}
	return nil
}

// PermissionEntry is either a raw permission Identifier or an ExtendedPermission
// object that references an identifier and extends its scope.
type PermissionEntry struct {
	Extended   bool
	Identifier Identifier
	Scope      Scopes
}

// GetIdentifier returns the referenced permission identifier.
func (p PermissionEntry) GetIdentifier() Identifier {
	return p.Identifier
}

// MarshalJSON implements json.Marshaler matching serde(untagged).
func (p PermissionEntry) MarshalJSON() ([]byte, error) {
	if !p.Extended {
		return json.Marshal(p.Identifier)
	}
	out := make(map[string]any, 3)
	out["identifier"] = p.Identifier
	if p.Scope.Allow != nil {
		out["allow"] = p.Scope.Allow
	}
	if p.Scope.Deny != nil {
		out["deny"] = p.Scope.Deny
	}
	return json.Marshal(out)
}

// UnmarshalJSON implements json.Unmarshaler matching serde_untagged UntaggedEnumVisitor.
func (p *PermissionEntry) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty permission entry")
	}
	if trimmed[0] == '"' {
		var id Identifier
		if err := json.Unmarshal(trimmed, &id); err != nil {
			return err
		}
		*p = PermissionEntry{Extended: false, Identifier: id}
		return nil
	}
	if trimmed[0] == '{' {
		entry := PermissionEntry{Extended: true}
		if err := decodeCapabilityFields(trimmed,
			capabilityField{"identifier", &entry.Identifier, required},
			capabilityField{"allow", &entry.Scope.Allow, optional},
			capabilityField{"deny", &entry.Scope.Deny, optional},
		); err != nil {
			return err
		}
		*p = entry
		return nil
	}
	return fmt.Errorf("data did not match any variant of untagged enum PermissionEntry")
}

// CapabilityRemote configures remote URL patterns associated with a capability.
type CapabilityRemote struct {
	URLs []string `json:"urls"`
}

// UnmarshalJSON enforces required field `urls` like Rust.
func (r *CapabilityRemote) UnmarshalJSON(data []byte) error {
	var urls []string
	if err := decodeCapabilityFields(data, capabilityField{"urls", &urls, required}); err != nil {
		return err
	}
	r.URLs = urls
	return nil
}

// Capability isolates IPC access for matching windows/webviews and execution contexts.
type Capability struct {
	Identifier  string            `json:"identifier"`
	Description string            `json:"description"`
	Remote      *CapabilityRemote `json:"remote,omitempty"`
	Local       bool              `json:"local"`
	Windows     []string          `json:"windows,omitempty"`
	Webviews    []string          `json:"webviews,omitempty"`
	Permissions []PermissionEntry `json:"permissions"`
	Platforms   *[]Target         `json:"platforms,omitempty"`
}

// UnmarshalJSON applies upstream defaults (local defaults to true, description to "").
func (c *Capability) UnmarshalJSON(data []byte) error {
	out := Capability{Local: true}
	if err := decodeCapabilityFields(data,
		capabilityField{"identifier", &out.Identifier, required},
		capabilityField{"description", &out.Description, defaulted},
		capabilityField{"remote", &out.Remote, optional},
		capabilityField{"local", &out.Local, defaulted},
		capabilityField{"windows", &out.Windows, defaulted},
		capabilityField{"webviews", &out.Webviews, defaulted},
		capabilityField{"permissions", &out.Permissions, required},
		capabilityField{"platforms", &out.Platforms, optional},
	); err != nil {
		return err
	}
	*c = out
	return nil
}

// IsActive reports whether this capability is active for target.
// Matches Capability::is_active in tauri-utils 2.10.4 src/acl/capability.rs.
func (c Capability) IsActive(target Target) bool {
	if c.Platforms == nil {
		return true
	}
	for _, p := range *c.Platforms {
		if p == target {
			return true
		}
	}
	return false
}

// CapabilityFileKind identifies the parsed CapabilityFile variant.
type CapabilityFileKind uint8

const (
	CapabilityFileSingle CapabilityFileKind = iota + 1
	CapabilityFileList
	CapabilityFileNamedList
)

// CapabilityFile holds a single Capability, a list, or a {"capabilities": [...]} named list.
type CapabilityFile struct {
	Kind         CapabilityFileKind
	Capability   Capability
	Capabilities []Capability
}

// All returns the slice of capabilities regardless of variant.
func (cf CapabilityFile) All() []Capability {
	if cf.Kind == CapabilityFileSingle {
		return []Capability{cf.Capability}
	}
	return cf.Capabilities
}

// UnmarshalJSON implements json.Unmarshaler matching CapabilityFile's Deserialize impl.
func (cf *CapabilityFile) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty capability file")
	}
	if trimmed[0] == '[' {
		var list []Capability
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return err
		}
		*cf = CapabilityFile{Kind: CapabilityFileList, Capabilities: list}
		return nil
	}
	if trimmed[0] == '{' {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return err
		}
		if raw, has := obj["capabilities"]; has {
			var named []Capability
			if err := json.Unmarshal(raw, &named); err != nil {
				return err
			}
			if named == nil {
				return fmt.Errorf("missing field `capabilities`")
			}
			*cf = CapabilityFile{Kind: CapabilityFileNamedList, Capabilities: named}
			return nil
		}
		var cap Capability
		if err := json.Unmarshal(trimmed, &cap); err != nil {
			return err
		}
		*cf = CapabilityFile{Kind: CapabilityFileSingle, Capability: cap}
		return nil
	}
	return fmt.Errorf("expected capability object or array")
}

// ParseCapabilityFileFromStr mirrors CapabilityFile::from_str: tries JSON first,
// then falls back to TOML via parser.
func ParseCapabilityFileFromStr(s string, parser TOMLParser) (CapabilityFile, error) {
	var cf CapabilityFile
	if err := json.Unmarshal([]byte(s), &cf); err == nil {
		return cf, nil
	}
	if parser == nil {
		parser = defaultTOMLParser{}
	}
	if err := parser.ParseTOML([]byte(s), &cf); err != nil {
		return CapabilityFile{}, &Error{Kind: ErrToml, Err: err}
	}
	return cf, nil
}

// LoadCapabilityFile loads a capability file from path using parser for TOML files.
func LoadCapabilityFile(path string, parser TOMLParser) (CapabilityFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CapabilityFile{}, &Error{Kind: ErrReadFile, Err: err, Path: path}
	}
	ext := strings.TrimPrefix(filepath.Ext(path), ".")
	var cf CapabilityFile
	switch ext {
	case "toml":
		if parser == nil {
			parser = defaultTOMLParser{}
		}
		if err := parser.ParseTOML(data, &cf); err != nil {
			return CapabilityFile{}, &Error{Kind: ErrToml, Err: err}
		}
	case "json":
		if err := json.Unmarshal(data, &cf); err != nil {
			return CapabilityFile{}, &Error{Kind: ErrJson, Err: err}
		}
	default:
		return CapabilityFile{}, &Error{Kind: ErrUnknownCapabilityFormat, Format: ext}
	}
	return cf, nil
}
