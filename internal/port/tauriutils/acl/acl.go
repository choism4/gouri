// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/acl/mod.rs (and Target from src/platform.rs).
// External crates (urlpattern 0.6, glob 0.3.1, url 2, toml) are placed behind
// fail-closed interfaces (URLPatternCompiler, GlobCompiler, TOMLParser): the
// default matchers refuse every URL and glob match rather than approximating
// them with Go's net/url or path packages.
// Missing: proc_macro2 ToTokens codegen impl, json5 (feature config-json5), and
// cargo_metadata Error variant.

package acl

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// PermissionSchemasFolderName is the folder name of permission schema files.
	PermissionSchemasFolderName = "schemas"
	// PermissionSchemaFileName is the filename of the permission schema JSON file.
	PermissionSchemaFileName = "schema.json"
	// AppACLKey is the ACL key for app permissions.
	AppACLKey = "__app-acl__"
	// ACLManifestsFileName is the ACL manifests file name.
	ACLManifestsFileName = "acl-manifests.json"
	// CapabilitiesFileName is the capabilities file name.
	CapabilitiesFileName = "capabilities.json"
	// AllowedCommandsFileName is the allowed commands file name.
	AllowedCommandsFileName = "allowed-commands.json"
	// RemoveUnusedCommandsEnvVar is set by the CLI for dead code elimination.
	RemoveUnusedCommandsEnvVar = "REMOVE_UNUSED_COMMANDS"
)

// Target mirrors tauri_utils::platform::Target (src/platform.rs).
type Target string

const (
	TargetMacOS   Target = "macOS"
	TargetWindows Target = "windows"
	TargetLinux   Target = "linux"
	TargetAndroid Target = "android"
	TargetIOS     Target = "iOS"
)

// UnmarshalJSON accepts only the exact pinned Target spellings from tauri-utils.
func (t *Target) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch Target(s) {
	case TargetMacOS, TargetWindows, TargetLinux, TargetAndroid, TargetIOS:
		*t = Target(s)
		return nil
	default:
		return fmt.Errorf("unknown variant `%s`, expected one of `macOS`, `windows`, `linux`, `android`, `iOS`", s)
	}
}

// TargetFromTriple parses a target from a Rust target triple.
func TargetFromTriple(triple string) Target {
	switch {
	case strings.Contains(triple, "darwin"):
		return TargetMacOS
	case strings.Contains(triple, "windows"):
		return TargetWindows
	case strings.Contains(triple, "android"):
		return TargetAndroid
	case strings.Contains(triple, "ios"):
		return TargetIOS
	default:
		return TargetLinux
	}
}

// IsMobile reports whether the target is Android or iOS.
func (t Target) IsMobile() bool { return t == TargetAndroid || t == TargetIOS }

// IsDesktop reports whether the target is desktop.
func (t Target) IsDesktop() bool { return !t.IsMobile() }

// TOMLParser parses TOML bytes into dst. Another worker owns internal/port/toml.
type TOMLParser interface {
	ParseTOML(data []byte, dst any) error
}

type defaultTOMLParser struct{}

func (defaultTOMLParser) ParseTOML([]byte, any) error {
	return errors.New("TOML parser is not configured")
}

// GlobPattern represents a compiled glob 0.3.1 pattern.
type GlobPattern interface {
	AsStr() string
	Matches(value string) bool
}

// GlobCompiler compiles glob 0.3.1 patterns for window/webview labels and build paths.
type GlobCompiler interface {
	CompileGlob(pattern string) (GlobPattern, error)
}

type rejectAllGlobPattern struct{ raw string }

func (p rejectAllGlobPattern) AsStr() string       { return p.raw }
func (p rejectAllGlobPattern) Matches(string) bool { return false }

// RejectAllGlobCompiler is the default fail-closed GlobCompiler when no real
// glob compiler is configured. It returns an explicit error so Resolve never
// silently succeeds without real glob matching.
type RejectAllGlobCompiler struct{}

func (RejectAllGlobCompiler) CompileGlob(string) (GlobPattern, error) {
	return nil, errors.New("glob matcher is not configured")
}

// RecordingOnlyGlobCompiler stores raw glob pattern strings for resolution
// serialization only and refuses every operational match. Use only in tests
// that inspect Resolved JSON without evaluating permissions.
type RecordingOnlyGlobCompiler struct{}

func (RecordingOnlyGlobCompiler) CompileGlob(pattern string) (GlobPattern, error) {
	return rejectAllGlobPattern{raw: pattern}, nil
}

// URLPatternMatcher represents a compiled urlpattern 0.6 pattern over url 2 URLs.
type URLPatternMatcher interface {
	AsStr() string
	Test(rawURL string) bool
}

// URLPatternCompiler compiles urlpattern 0.6 remote URL patterns.
type URLPatternCompiler interface {
	CompileURLPattern(raw string) (URLPatternMatcher, error)
}

type rejectAllURLPattern struct{ raw string }

func (p rejectAllURLPattern) AsStr() string    { return p.raw }
func (p rejectAllURLPattern) Test(string) bool { return false }

// RejectAllURLPatternCompiler is the default fail-closed URLPatternCompiler
// when no real URL pattern compiler is configured. It returns an explicit error
// so Resolve never silently succeeds without real URL pattern matching.
type RejectAllURLPatternCompiler struct{}

func (RejectAllURLPatternCompiler) CompileURLPattern(string) (URLPatternMatcher, error) {
	return nil, errors.New("URL pattern matcher is not configured")
}

// RecordingOnlyURLPatternCompiler stores raw URL pattern strings for resolution
// serialization only and refuses every operational URL match. Use only in tests
// that inspect Resolved JSON without evaluating permissions.
type RecordingOnlyURLPatternCompiler struct{}

func (RecordingOnlyURLPatternCompiler) CompileURLPattern(raw string) (URLPatternMatcher, error) {
	return rejectAllURLPattern{raw: raw}, nil
}

// ErrorKind identifies ACL processing errors matching tauri_utils::acl::Error.
type ErrorKind uint8

const (
	ErrBuildVar ErrorKind = iota + 1
	ErrLinksMissing
	ErrLinksName
	ErrReadFile
	ErrWriteFile
	ErrCreateFile
	ErrCreateDir
	ErrGlob
	ErrToml
	ErrJson
	ErrUnknownPermissionFormat
	ErrUnknownCapabilityFormat
	ErrSetPermissionNotFound
	ErrUnknownManifest
	ErrUnknownPermission
	ErrCapabilityAlreadyExists
	ErrInvalidURLPattern
	ErrInvalidIdentifier
)

// Error represents an ACL processing failure with exact upstream error messages.
type Error struct {
	Kind       ErrorKind
	Var        string
	Path       string
	Format     string
	Permission string
	Set        string
	Key        string
	Available  string
	Identifier string
	URL        string
	Err        error
}

func (e *Error) Unwrap() error { return e.Err }

func (e *Error) Error() string {
	switch e.Kind {
	case ErrBuildVar:
		return fmt.Sprintf("expected build script env var %s, but it was not found - ensure this is called in a build script", e.Var)
	case ErrLinksMissing:
		return "package.links field in the Cargo manifest is not set, it should be set to the same as package.name"
	case ErrLinksName:
		return "package.links field in the Cargo manifest MUST be set to the same value as package.name"
	case ErrReadFile:
		return fmt.Sprintf("failed to read file '%s': %v", e.Path, e.Err)
	case ErrWriteFile:
		return fmt.Sprintf("failed to write file '%s': %v", e.Path, e.Err)
	case ErrCreateFile:
		return fmt.Sprintf("failed to create file '%s': %v", e.Path, e.Err)
	case ErrCreateDir:
		return fmt.Sprintf("failed to create dir '%s': %v", e.Path, e.Err)
	case ErrGlob:
		return fmt.Sprintf("failed to run glob: %v", e.Err)
	case ErrToml:
		return fmt.Sprintf("failed to parse TOML: %v", e.Err)
	case ErrJson:
		return fmt.Sprintf("failed to parse JSON: %v", e.Err)
	case ErrUnknownPermissionFormat:
		return fmt.Sprintf("unknown permission format %s", e.Format)
	case ErrUnknownCapabilityFormat:
		return fmt.Sprintf("unknown capability format %s", e.Format)
	case ErrSetPermissionNotFound:
		return fmt.Sprintf("permission %s not found from set %s", e.Permission, e.Set)
	case ErrUnknownManifest:
		return fmt.Sprintf("unknown ACL for %s, expected one of %s", e.Key, e.Available)
	case ErrUnknownPermission:
		return fmt.Sprintf("unknown permission %s for %s", e.Permission, e.Key)
	case ErrCapabilityAlreadyExists:
		return fmt.Sprintf("capability with identifier `%s` already exists", e.Identifier)
	case ErrInvalidURLPattern:
		return fmt.Sprintf("invalid URL pattern for remote URL %s: %v", e.URL, e.Err)
	case ErrInvalidIdentifier:
		return fmt.Sprintf("invalid identifier in permission set %s: %v", e.Set, e.Err)
	default:
		if e.Err != nil {
			return e.Err.Error()
		}
		return "ACL error"
	}
}

// Commands holds allowed and denied command names inside a Permission.
// If a command appears in both allow and deny, deny takes priority.
type Commands struct {
	Allow []string `json:"allow"`
	Deny  []string `json:"deny"`
}

// MarshalJSON ensures nil slices serialize as [] like Rust Vec<String>.
func (c Commands) MarshalJSON() ([]byte, error) {
	allow := c.Allow
	if allow == nil {
		allow = []string{}
	}
	deny := c.Deny
	if deny == nil {
		deny = []string{}
	}
	return json.Marshal(struct {
		Allow []string `json:"allow"`
		Deny  []string `json:"deny"`
	}{Allow: allow, Deny: deny})
}

// Scopes configures fine-grained allow/deny scope objects.
type Scopes struct {
	Allow *[]Value `json:"allow,omitempty"`
	Deny  *[]Value `json:"deny,omitempty"`
}

// IsEmpty reports whether both Allow and Deny are nil (unset).
func (s Scopes) IsEmpty() bool {
	return s.Allow == nil && s.Deny == nil
}

// Permission describes explicit command privileges and scopes.
type Permission struct {
	Version     *uint64   `json:"version,omitempty"`
	Identifier  string    `json:"identifier"`
	Description *string   `json:"description,omitempty"`
	Commands    Commands  `json:"commands"`
	Scope       Scopes    `json:"scope"`
	Platforms   *[]Target `json:"platforms,omitempty"`
}

// MarshalJSON omits empty scope matching serde skip_serializing_if = "Scopes::is_empty".
func (p Permission) MarshalJSON() ([]byte, error) {
	out := map[string]any{
		"identifier": p.Identifier,
		"commands":   p.Commands,
	}
	if p.Version != nil {
		out["version"] = *p.Version
	}
	if p.Description != nil {
		out["description"] = *p.Description
	}
	if !p.Scope.IsEmpty() {
		out["scope"] = p.Scope
	}
	if p.Platforms != nil {
		out["platforms"] = *p.Platforms
	}
	return json.Marshal(out)
}

// UnmarshalJSON enforces NonZeroU64 on Version like Rust.
func (p *Permission) UnmarshalJSON(data []byte) error {
	type rawPerm struct {
		Version     *uint64   `json:"version"`
		Identifier  *string   `json:"identifier"`
		Description *string   `json:"description"`
		Commands    Commands  `json:"commands"`
		Scope       Scopes    `json:"scope"`
		Platforms   *[]Target `json:"platforms"`
	}
	var raw rawPerm
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Identifier == nil {
		return errors.New("missing field `identifier`")
	}
	if raw.Version != nil && *raw.Version == 0 {
		return errors.New("invalid value: integer `0`, expected a nonzero u64")
	}
	*p = Permission{
		Version:     raw.Version,
		Identifier:  *raw.Identifier,
		Description: raw.Description,
		Commands:    raw.Commands,
		Scope:       raw.Scope,
		Platforms:   raw.Platforms,
	}
	return nil
}

// IsActive reports whether this permission is active for target.
func (p Permission) IsActive(target Target) bool {
	if p.Platforms == nil {
		return true
	}
	for _, t := range *p.Platforms {
		if t == target {
			return true
		}
	}
	return false
}

// PermissionSet groups permissions under a single identifier.
type PermissionSet struct {
	Identifier  string   `json:"identifier"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

// RemoteURLPattern wraps a compiled URLPatternMatcher for ExecutionContext::Remote.
type RemoteURLPattern struct {
	matcher URLPatternMatcher
	raw     string
}

// ParseRemoteURLPattern compiles raw using compiler (RejectAllURLPatternCompiler if nil).
func ParseRemoteURLPattern(raw string, compiler URLPatternCompiler) (RemoteURLPattern, error) {
	if compiler == nil {
		compiler = RejectAllURLPatternCompiler{}
	}
	m, err := compiler.CompileURLPattern(raw)
	if err != nil {
		return RemoteURLPattern{}, err
	}
	return RemoteURLPattern{matcher: m, raw: raw}, nil
}

// AsStr returns the original URL pattern string.
func (p RemoteURLPattern) AsStr() string { return p.raw }

// Test reports whether rawURL matches the pattern (false if matcher is nil or fail-closed).
func (p RemoteURLPattern) Test(rawURL string) bool {
	if p.matcher == nil {
		return false
	}
	return p.matcher.Test(rawURL)
}

// ExecutionContextKind identifies Local vs Remote execution context.
type ExecutionContextKind uint8

const (
	ContextLocal ExecutionContextKind = iota
	ContextRemote
)

// ExecutionContext represents the execution context of an IPC call.
type ExecutionContext struct {
	Kind ExecutionContextKind
	URL  RemoteURLPattern
}

// LocalContext returns ExecutionContext::Local.
func LocalContext() ExecutionContext { return ExecutionContext{Kind: ContextLocal} }

// RemoteContext returns ExecutionContext::Remote.
func RemoteContext(url RemoteURLPattern) ExecutionContext {
	return ExecutionContext{Kind: ContextRemote, URL: url}
}

// MarshalJSON encodes Local as "local" and Remote as {"remote": {"url": "..."}}.
func (c ExecutionContext) MarshalJSON() ([]byte, error) {
	if c.Kind == ContextRemote {
		return json.Marshal(map[string]any{
			"remote": map[string]string{"url": c.URL.AsStr()},
		})
	}
	return []byte(`"local"`), nil
}

// HasAppManifest reports whether acl contains APP_ACL_KEY.
func HasAppManifest(acl map[string]Manifest) bool {
	_, ok := acl[AppACLKey]
	return ok
}

// CapabilityEntry mirrors config::CapabilityEntry for GetCapabilities.
type CapabilityEntry struct {
	IsInlined bool
	Inlined   Capability
	Reference string
}

// GetCapabilities selects capabilities per config entries and appends additional capability files.
// Matches get_capabilities in tauri-utils 2.10.4 src/acl/mod.rs.
func GetCapabilities(
	configured []CapabilityEntry,
	capabilitiesFromFiles map[string]Capability,
	additionalCapabilityFiles []string,
	tomlParser TOMLParser,
) (map[string]Capability, error) {
	var capabilities map[string]Capability
	if len(configured) == 0 {
		capabilities = make(map[string]Capability, len(capabilitiesFromFiles))
		for k, v := range capabilitiesFromFiles {
			capabilities[k] = v
		}
	} else {
		capabilities = make(map[string]Capability, len(configured))
		remaining := make(map[string]Capability, len(capabilitiesFromFiles))
		for k, v := range capabilitiesFromFiles {
			remaining[k] = v
		}
		for _, entry := range configured {
			if entry.IsInlined {
				capabilities[entry.Inlined.Identifier] = entry.Inlined
			} else {
				c, ok := remaining[entry.Reference]
				if !ok {
					return nil, fmt.Errorf("capability with identifier %s not found", entry.Reference)
				}
				delete(remaining, entry.Reference)
				capabilities[entry.Reference] = c
			}
		}
	}

	for _, path := range additionalCapabilityFiles {
		cf, err := LoadCapabilityFile(path, tomlParser)
		if err != nil {
			return nil, fmt.Errorf("failed to read capability %s: %w", path, err)
		}
		for _, c := range cf.All() {
			capabilities[c.Identifier] = c
		}
	}

	return capabilities, nil
}

// AllowedCommands communicates allowed commands between generate_handler and generate_allowed_commands.
type AllowedCommands struct {
	Commands  map[string]struct{} `json:"commands"`
	HasAppACL bool                `json:"has_app_acl"`
}

// MarshalJSON serializes Commands as a sorted JSON array of strings, matching
// Rust's HashSet<String> representation in allowed-commands.json.
func (a AllowedCommands) MarshalJSON() ([]byte, error) {
	cmds := make([]string, 0, len(a.Commands))
	for c := range a.Commands {
		cmds = append(cmds, c)
	}
	sort.Strings(cmds)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(struct {
		Commands  []string `json:"commands"`
		HasAppACL bool     `json:"has_app_acl"`
	}{Commands: cmds, HasAppACL: a.HasAppACL}); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), nil
}

// UnmarshalJSON decodes allowed-commands.json where commands is an array of strings.
// Missing or null required fields return an error matching Rust serde.
func (a *AllowedCommands) UnmarshalJSON(data []byte) error {
	var raw struct {
		Commands  *[]string `json:"commands"`
		HasAppACL *bool     `json:"has_app_acl"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Commands == nil {
		return fmt.Errorf("missing or null field `commands`")
	}
	if raw.HasAppACL == nil {
		return fmt.Errorf("missing or null field `has_app_acl`")
	}
	set := make(map[string]struct{}, len(*raw.Commands))
	for _, c := range *raw.Commands {
		set[c] = struct{}{}
	}
	*a = AllowedCommands{Commands: set, HasAppACL: *raw.HasAppACL}
	return nil
}

// ReadAllowedCommands reads allowed-commands.json from outDir, returning nil if absent or invalid.
func ReadAllowedCommands(outDir string) *AllowedCommands {
	if outDir == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(outDir, AllowedCommandsFileName))
	if err != nil {
		return nil
	}
	var out AllowedCommands
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	return &out
}
