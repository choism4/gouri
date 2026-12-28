// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4 src/config.rs (CSP, HeaderSource,
// HeaderConfig, SecurityConfig, FsScope, AssetProtocolConfig, PatternKind,
// AppDirectoriesOverride, AppConfig, TrayIconConfig) and the minimal inline
// subset of src/acl/{identifier,value,capability}.rs referenced by Config.
//
// Note: internal/port/tauriutils/acl/ belongs to another slice; the minimal
// acl types below keep this package self-contained until that slice lands.

package tauriutils

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// CspDirectiveSources mirrors tauri_utils::config::CspDirectiveSources.
type CspDirectiveSources struct {
	IsInline bool
	Inline   string
	List     []string
}

// ToSlice converts CspDirectiveSources to []string matching From<CspDirectiveSources> for Vec<String>.
func (s CspDirectiveSources) ToSlice() []string {
	if s.IsInline {
		return strings.Split(s.Inline, " ")
	}
	out := make([]string, len(s.List))
	copy(out, s.List)
	return out
}

// Contains mirrors CspDirectiveSources::contains in src/config.rs:2522-2527.
// Note: upstream checks `s.contains("{source} ") || s.contains(" {source}")` for Inline.
func (s CspDirectiveSources) Contains(source string) bool {
	if s.IsInline {
		return strings.Contains(s.Inline, source+" ") || strings.Contains(s.Inline, " "+source)
	}
	for _, item := range s.List {
		if item == source {
			return true
		}
	}
	return false
}

// Push appends source matching CspDirectiveSources::push.
func (s *CspDirectiveSources) Push(source string) {
	if s.IsInline {
		s.Inline += " " + source
		return
	}
	s.List = append(s.List, source)
}

// Extend appends all sources matching CspDirectiveSources::extend.
func (s *CspDirectiveSources) Extend(sources []string) {
	for _, src := range sources {
		s.Push(src)
	}
}

func decodeCspDirectiveSources(v any) (CspDirectiveSources, error) {
	if s, ok := v.(string); ok {
		return CspDirectiveSources{IsInline: true, Inline: s}, nil
	}
	if _, ok := v.([]any); ok {
		l, err := serdeExpectStringSlice(v)
		if err == nil {
			return CspDirectiveSources{List: l}, nil
		}
	}
	return CspDirectiveSources{}, fmt.Errorf("data did not match any variant of untagged enum CspDirectiveSources")
}

func (s CspDirectiveSources) writeJSON(j *jsonBuf) {
	if s.IsInline {
		j.writeString(s.Inline)
		return
	}
	j.writeStringSlice(s.List)
}

// Csp mirrors tauri_utils::config::Csp.
type Csp struct {
	IsPolicy     bool
	Policy       string
	DirectiveMap map[string]CspDirectiveSources
}

// DecodeCsp reads a policy string or a map of directive sources.
func DecodeCsp(v any) (Csp, error) {
	if s, ok := v.(string); ok {
		return Csp{IsPolicy: true, Policy: s}, nil
	}
	if obj, ok := asRawObject(v); ok {
		dm := make(map[string]CspDirectiveSources, len(obj.Pairs))
		okAll := true
		for _, kv := range obj.Pairs {
			src, err := decodeCspDirectiveSources(kv.Val)
			if err != nil {
				okAll = false
				break
			}
			dm[kv.Key] = src
		}
		if okAll {
			return Csp{DirectiveMap: dm}, nil
		}
	}
	return Csp{}, fmt.Errorf("data did not match any variant of untagged enum Csp")
}

// ToDirectiveMap mirrors From<Csp> for HashMap<String, CspDirectiveSources>.
func (c Csp) ToDirectiveMap() map[string]CspDirectiveSources {
	if !c.IsPolicy {
		out := make(map[string]CspDirectiveSources, len(c.DirectiveMap))
		for k, v := range c.DirectiveMap {
			out[k] = v
		}
		return out
	}
	out := make(map[string]CspDirectiveSources)
	for _, directive := range strings.Split(c.Policy, ";") {
		tokens := strings.Split(strings.TrimSpace(directive), " ")
		if len(tokens) > 0 {
			key := tokens[0]
			sources := make([]string, len(tokens)-1)
			copy(sources, tokens[1:])
			out[key] = CspDirectiveSources{List: sources}
		}
	}
	return out
}

// String implements fmt.Stringer matching Display for Csp.
// Difference from upstream: DirectiveMap iterates keys in sorted order for
// determinism; Rust iterates a HashMap in arbitrary order.
func (c Csp) String() string {
	if c.IsPolicy {
		return c.Policy
	}
	keys := make([]string, 0, len(c.DirectiveMap))
	for k := range c.DirectiveMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(k)
		b.WriteByte(' ')
		b.WriteString(strings.Join(c.DirectiveMap[k].ToSlice(), " "))
	}
	return b.String()
}

func (c Csp) writeJSON(j *jsonBuf) {
	if c.IsPolicy {
		j.writeString(c.Policy)
		return
	}
	// Match upstream Serialize for Csp: BTreeMap-sorted keys (tauri#14978).
	keys := make([]string, 0, len(c.DirectiveMap))
	for k := range c.DirectiveMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	j.writeByte('{')
	for i, k := range keys {
		if i > 0 {
			j.writeByte(',')
		}
		j.writeString(k)
		j.writeByte(':')
		c.DirectiveMap[k].writeJSON(j)
	}
	j.writeByte('}')
}

// DisabledCspModificationKind mirrors DisabledCspModificationKind (#[serde(untagged)]).
type DisabledCspModificationKind struct {
	IsList bool
	Flag   bool
	List   []string
}

// DefaultDisabledCspModificationKind returns Flag(false).
func DefaultDisabledCspModificationKind() DisabledCspModificationKind {
	return DisabledCspModificationKind{Flag: false}
}

// CanModify mirrors DisabledCspModificationKind::can_modify.
func (d DisabledCspModificationKind) CanModify(directive string) bool {
	if !d.IsList {
		return !d.Flag
	}
	for _, item := range d.List {
		if item == directive {
			return false
		}
	}
	return true
}

func decodeDisabledCspModificationKind(v any) (DisabledCspModificationKind, error) {
	if b, ok := v.(bool); ok {
		return DisabledCspModificationKind{Flag: b}, nil
	}
	if _, ok := v.([]any); ok {
		l, err := serdeExpectStringSlice(v)
		if err == nil {
			return DisabledCspModificationKind{IsList: true, List: l}, nil
		}
	}
	return DisabledCspModificationKind{}, fmt.Errorf("data did not match any variant of untagged enum DisabledCspModificationKind")
}

func (d DisabledCspModificationKind) writeJSON(j *jsonBuf) {
	if d.IsList {
		j.writeStringSlice(d.List)
		return
	}
	j.writeBool(d.Flag)
}

// FsScope mirrors FsScope (#[serde(untagged)]).
type FsScope struct {
	IsScope                  bool
	AllowedPaths             []string
	Allow                    []string
	Deny                     []string
	RequireLiteralLeadingDot *bool
}

// DefaultFsScope returns AllowedPaths(empty).
func DefaultFsScope() FsScope {
	return FsScope{AllowedPaths: []string{}}
}

// GetAllowedPaths mirrors FsScope::allowed_paths.
func (f FsScope) GetAllowedPaths() []string {
	if f.IsScope {
		return f.Allow
	}
	return f.AllowedPaths
}

// GetForbiddenPaths mirrors FsScope::forbidden_paths.
func (f FsScope) GetForbiddenPaths() []string {
	if f.IsScope {
		return f.Deny
	}
	return nil
}

var fsScopeKeys = map[string]string{
	"allow":                       "allow",
	"deny":                        "deny",
	"requireLiteralLeadingDot":    "requireLiteralLeadingDot",
	"require-literal-leading-dot": "requireLiteralLeadingDot",
}

func decodeFsScope(v any) (FsScope, error) {
	if _, ok := v.([]any); ok {
		l, err := serdeExpectStringSlice(v)
		if err == nil {
			return FsScope{AllowedPaths: l}, nil
		}
	}
	if m, ok := asRawObject(v); ok {
		// FsScope::Scope does NOT have deny_unknown_fields.
		fm, err := serdeMatchFields(m, fsScopeKeys, "`allow`, `deny`, `requireLiteralLeadingDot`", false)
		if err == nil {
			out := FsScope{IsScope: true, Allow: []string{}, Deny: []string{}}
			okAll := true
			if val, ok := fm["allow"]; ok {
				if out.Allow, err = serdeExpectStringSlice(val); err != nil {
					okAll = false
				}
			}
			if okAll {
				if val, ok := fm["deny"]; ok {
					if out.Deny, err = serdeExpectStringSlice(val); err != nil {
						okAll = false
					}
				}
			}
			if okAll {
				if val, ok := fm["requireLiteralLeadingDot"]; ok {
					if out.RequireLiteralLeadingDot, err = serdeExpectOptBool(val); err != nil {
						okAll = false
					}
				}
			}
			if okAll {
				return out, nil
			}
		}
	}
	return FsScope{}, fmt.Errorf("data did not match any variant of untagged enum FsScope")
}

func (f FsScope) writeJSON(j *jsonBuf) {
	if !f.IsScope {
		j.writeStringSlice(f.AllowedPaths)
		return
	}
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "allow")
	j.writeStringSlice(f.Allow)
	j.writeFieldPrefix(&first, "deny")
	j.writeStringSlice(f.Deny)
	j.writeOptBool(&first, "requireLiteralLeadingDot", f.RequireLiteralLeadingDot, false)
	j.writeByte('}')
}

// AssetProtocolConfig mirrors AssetProtocolConfig.
type AssetProtocolConfig struct {
	Scope  FsScope
	Enable bool
}

// DefaultAssetProtocolConfig returns AssetProtocolConfig::default().
func DefaultAssetProtocolConfig() AssetProtocolConfig {
	return AssetProtocolConfig{Scope: DefaultFsScope()}
}

func decodeAssetProtocolConfig(v any) (AssetProtocolConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return AssetProtocolConfig{}, err
	}
	fm, err := serdeMatchFields(m, map[string]string{"scope": "scope", "enable": "enable"}, "`scope`, `enable`", true)
	if err != nil {
		return AssetProtocolConfig{}, err
	}
	out := DefaultAssetProtocolConfig()
	if val, ok := fm["scope"]; ok {
		if out.Scope, err = decodeFsScope(val); err != nil {
			return AssetProtocolConfig{}, err
		}
	}
	if val, ok := fm["enable"]; ok {
		if out.Enable, err = serdeExpectBool(val); err != nil {
			return AssetProtocolConfig{}, err
		}
	}
	return out, nil
}

func (c AssetProtocolConfig) writeJSON(j *jsonBuf) {
	j.writeRaw(`{"scope":`)
	c.Scope.writeJSON(j)
	j.writeRaw(`,"enable":`)
	j.writeBool(c.Enable)
	j.writeByte('}')
}

// HeaderSourceKind identifies the HeaderSource variant.
type HeaderSourceKind int

const (
	HeaderSourceInline HeaderSourceKind = iota
	HeaderSourceList
	HeaderSourceMap
)

// HeaderSource mirrors HeaderSource (#[serde(untagged)]).
type HeaderSource struct {
	Kind   HeaderSourceKind
	Inline string
	List   []string
	Map    map[string]string
}

func decodeHeaderSource(v any) (HeaderSource, error) {
	if s, ok := v.(string); ok {
		return HeaderSource{Kind: HeaderSourceInline, Inline: s}, nil
	}
	if _, ok := v.([]any); ok {
		l, err := serdeExpectStringSlice(v)
		if err == nil {
			return HeaderSource{Kind: HeaderSourceList, List: l}, nil
		}
	}
	if _, ok := asRawObject(v); ok {
		m, err := serdeExpectStringMap(v)
		if err == nil {
			return HeaderSource{Kind: HeaderSourceMap, Map: m}, nil
		}
	}
	return HeaderSource{}, fmt.Errorf("data did not match any variant of untagged enum HeaderSource")
}

// String implements fmt.Stringer matching Display for HeaderSource:
//   - Inline: unchanged
//   - List: joined with ", "
//   - Map: BTreeMap-sorted keys, formatted as "key value", joined with "; "
func (h HeaderSource) String() string {
	switch h.Kind {
	case HeaderSourceList:
		return strings.Join(h.List, ", ")
	case HeaderSourceMap:
		keys := make([]string, 0, len(h.Map))
		for k := range h.Map {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		for i, k := range keys {
			if i > 0 {
				b.WriteString("; ")
			}
			b.WriteString(k)
			b.WriteByte(' ')
			b.WriteString(h.Map[k])
		}
		return b.String()
	default:
		return h.Inline
	}
}

func (h HeaderSource) writeJSON(j *jsonBuf) {
	switch h.Kind {
	case HeaderSourceList:
		j.writeStringSlice(h.List)
	case HeaderSourceMap:
		j.writeStringMapSorted(h.Map)
	default:
		j.writeString(h.Inline)
	}
}

// HeaderConfig mirrors HeaderConfig in config.rs (no skip_serializing_none, exact header names).
type HeaderConfig struct {
	AccessControlAllowCredentials *HeaderSource
	AccessControlAllowHeaders     *HeaderSource
	AccessControlAllowMethods     *HeaderSource
	AccessControlExposeHeaders    *HeaderSource
	AccessControlMaxAge           *HeaderSource
	CrossOriginEmbedderPolicy     *HeaderSource
	CrossOriginOpenerPolicy       *HeaderSource
	CrossOriginResourcePolicy     *HeaderSource
	PermissionsPolicy             *HeaderSource
	ServiceWorkerAllowed          *HeaderSource
	TimingAllowOrigin             *HeaderSource
	XContentTypeOptions           *HeaderSource
	TauriCustomHeader             *HeaderSource
}

var headerConfigKeys = map[string]string{
	"Access-Control-Allow-Credentials": "Access-Control-Allow-Credentials",
	"Access-Control-Allow-Headers":     "Access-Control-Allow-Headers",
	"Access-Control-Allow-Methods":     "Access-Control-Allow-Methods",
	"Access-Control-Expose-Headers":    "Access-Control-Expose-Headers",
	"Access-Control-Max-Age":           "Access-Control-Max-Age",
	"Cross-Origin-Embedder-Policy":     "Cross-Origin-Embedder-Policy",
	"Cross-Origin-Opener-Policy":       "Cross-Origin-Opener-Policy",
	"Cross-Origin-Resource-Policy":     "Cross-Origin-Resource-Policy",
	"Permissions-Policy":               "Permissions-Policy",
	"Service-Worker-Allowed":           "Service-Worker-Allowed",
	"Timing-Allow-Origin":              "Timing-Allow-Origin",
	"X-Content-Type-Options":           "X-Content-Type-Options",
	"Tauri-Custom-Header":              "Tauri-Custom-Header",
}

func decodeHeaderConfig(v any) (HeaderConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return HeaderConfig{}, err
	}
	fm, err := serdeMatchFields(m, headerConfigKeys, "`Access-Control-Allow-Credentials`, `Access-Control-Allow-Headers`, `Access-Control-Allow-Methods`, `Access-Control-Expose-Headers`, `Access-Control-Max-Age`, `Cross-Origin-Embedder-Policy`, `Cross-Origin-Opener-Policy`, `Cross-Origin-Resource-Policy`, `Permissions-Policy`, `Service-Worker-Allowed`, `Timing-Allow-Origin`, `X-Content-Type-Options`, `Tauri-Custom-Header`", true)
	if err != nil {
		return HeaderConfig{}, err
	}
	var out HeaderConfig
	decodeOpt := func(key string, dst **HeaderSource) error {
		if val, ok := fm[key]; ok && val != nil {
			hs, err := decodeHeaderSource(val)
			if err != nil {
				return err
			}
			*dst = &hs
		}
		return nil
	}
	pairs := []struct {
		k string
		p **HeaderSource
	}{
		{"Access-Control-Allow-Credentials", &out.AccessControlAllowCredentials},
		{"Access-Control-Allow-Headers", &out.AccessControlAllowHeaders},
		{"Access-Control-Allow-Methods", &out.AccessControlAllowMethods},
		{"Access-Control-Expose-Headers", &out.AccessControlExposeHeaders},
		{"Access-Control-Max-Age", &out.AccessControlMaxAge},
		{"Cross-Origin-Embedder-Policy", &out.CrossOriginEmbedderPolicy},
		{"Cross-Origin-Opener-Policy", &out.CrossOriginOpenerPolicy},
		{"Cross-Origin-Resource-Policy", &out.CrossOriginResourcePolicy},
		{"Permissions-Policy", &out.PermissionsPolicy},
		{"Service-Worker-Allowed", &out.ServiceWorkerAllowed},
		{"Timing-Allow-Origin", &out.TimingAllowOrigin},
		{"X-Content-Type-Options", &out.XContentTypeOptions},
		{"Tauri-Custom-Header", &out.TauriCustomHeader},
	}
	for _, p := range pairs {
		if err := decodeOpt(p.k, p.p); err != nil {
			return HeaderConfig{}, err
		}
	}
	return out, nil
}

func (h HeaderConfig) writeJSON(j *jsonBuf) {
	writeOpt := func(first *bool, name string, p *HeaderSource) {
		j.writeFieldPrefix(first, name)
		if p == nil {
			j.writeRaw("null")
			return
		}
		p.writeJSON(j)
	}
	j.writeByte('{')
	first := true
	writeOpt(&first, "Access-Control-Allow-Credentials", h.AccessControlAllowCredentials)
	writeOpt(&first, "Access-Control-Allow-Headers", h.AccessControlAllowHeaders)
	writeOpt(&first, "Access-Control-Allow-Methods", h.AccessControlAllowMethods)
	writeOpt(&first, "Access-Control-Expose-Headers", h.AccessControlExposeHeaders)
	writeOpt(&first, "Access-Control-Max-Age", h.AccessControlMaxAge)
	writeOpt(&first, "Cross-Origin-Embedder-Policy", h.CrossOriginEmbedderPolicy)
	writeOpt(&first, "Cross-Origin-Opener-Policy", h.CrossOriginOpenerPolicy)
	writeOpt(&first, "Cross-Origin-Resource-Policy", h.CrossOriginResourcePolicy)
	writeOpt(&first, "Permissions-Policy", h.PermissionsPolicy)
	if j.contextSince(5) {
		writeOpt(&first, "Service-Worker-Allowed", h.ServiceWorkerAllowed)
	}
	writeOpt(&first, "Timing-Allow-Origin", h.TimingAllowOrigin)
	writeOpt(&first, "X-Content-Type-Options", h.XContentTypeOptions)
	writeOpt(&first, "Tauri-Custom-Header", h.TauriCustomHeader)
	j.writeByte('}')
}

// HeaderEntries returns the configured header (name, value) pairs in upstream
// HeaderAddition::add_configured_headers order.
func (h *HeaderConfig) HeaderEntries() [][2]string {
	if h == nil {
		return nil
	}
	var out [][2]string
	add := func(name string, src *HeaderSource) {
		if src != nil {
			out = append(out, [2]string{name, src.String()})
		}
	}
	add("Access-Control-Allow-Credentials", h.AccessControlAllowCredentials)
	add("Access-Control-Allow-Headers", h.AccessControlAllowHeaders)
	add("Access-Control-Allow-Methods", h.AccessControlAllowMethods)
	add("Access-Control-Expose-Headers", h.AccessControlExposeHeaders)
	add("Access-Control-Max-Age", h.AccessControlMaxAge)
	add("Cross-Origin-Embedder-Policy", h.CrossOriginEmbedderPolicy)
	add("Cross-Origin-Opener-Policy", h.CrossOriginOpenerPolicy)
	add("Cross-Origin-Resource-Policy", h.CrossOriginResourcePolicy)
	add("Permissions-Policy", h.PermissionsPolicy)
	add("Service-Worker-Allowed", h.ServiceWorkerAllowed)
	add("Timing-Allow-Origin", h.TimingAllowOrigin)
	add("X-Content-Type-Options", h.XContentTypeOptions)
	add("Tauri-Custom-Header", h.TauriCustomHeader)
	return out
}

// --- Minimal inline ACL types referenced by SecurityConfig.Capabilities ---
// These mirror src/acl/{identifier,value,capability}.rs until internal/port/tauriutils/acl lands.

const (
	aclIdentifierSep        = ':'
	aclPluginPrefix         = "tauri-plugin-"
	aclCoreIdentifierPrefix = "core:"
	aclMaxLenPrefix         = 64 - len(aclPluginPrefix)
	aclMaxLenBase           = 64
	aclMaxLenIdentifier     = aclMaxLenPrefix + 1 + aclMaxLenBase
)

// ParseACLIdentifier mirrors Identifier::try_from in src/acl/identifier.rs:154-213.
func ParseACLIdentifier(value string) (string, error) {
	if strings.HasPrefix(value, aclPluginPrefix) {
		return "", fmt.Errorf("invalid plugin or permission identifier '%s': identifiers cannot start with %s", value, aclPluginPrefix)
	}
	if value == "" {
		return "", fmt.Errorf("invalid plugin or permission identifier '%s': identifiers cannot be empty", value)
	}
	if len(value) > aclMaxLenIdentifier {
		return "", fmt.Errorf("invalid plugin or permission identifier '%s': identifiers cannot be longer than %d, found %d", value, aclMaxLenIdentifier, len(value))
	}
	isCore := strings.HasPrefix(value, aclCoreIdentifierPrefix)
	isAlphaNum := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
	}
	isAlphaNumHyphen := func(b byte) bool {
		return isAlphaNum(b) || b == '-'
	}
	if !isAlphaNum(value[0]) {
		return "", fmt.Errorf("invalid plugin or permission identifier '%s': identifiers can only include lowercase ASCII, hyphens which are not leading or trailing, and a single colon if using a prefix", value)
	}
	prev := value[0]
	hasSep := false
	for i := 1; i < len(value); i++ {
		b := value[i]
		if b == aclIdentifierSep {
			if prev == '-' {
				return "", fmt.Errorf("invalid plugin or permission identifier '%s': identifiers can only include lowercase ASCII, hyphens which are not leading or trailing, and a single colon if using a prefix", value)
			}
			if !hasSep || isCore {
				hasSep = true
				prev = aclIdentifierSep
			} else {
				return "", fmt.Errorf("invalid plugin or permission identifier '%s': identifiers can only include a single separator '%d'", value, aclIdentifierSep)
			}
			continue
		}
		if prev == aclIdentifierSep {
			if !isAlphaNum(b) {
				return "", fmt.Errorf("invalid plugin or permission identifier '%s': identifiers can only include lowercase ASCII, hyphens which are not leading or trailing, and a single colon if using a prefix", value)
			}
			prev = b
			continue
		}
		if !isAlphaNumHyphen(b) {
			return "", fmt.Errorf("invalid plugin or permission identifier '%s': identifiers can only include lowercase ASCII, hyphens which are not leading or trailing, and a single colon if using a prefix", value)
		}
		prev = b
	}
	if prev == aclIdentifierSep {
		return "", fmt.Errorf("invalid plugin or permission identifier '%s': identifiers cannot have a prefix without a base", value)
	}
	if prev == '-' {
		return "", fmt.Errorf("invalid plugin or permission identifier '%s': identifiers cannot have a trailing hyphen", value)
	}
	return value, nil
}

// Scopes mirrors tauri_utils::acl::Scopes.
type Scopes struct {
	Allow *[]any
	Deny  *[]any
}

// PermissionEntry mirrors tauri_utils::acl::capability::PermissionEntry (#[serde(untagged)]).
type PermissionEntry struct {
	IsExtended bool
	Identifier string
	Scope      Scopes
}

func decodePermissionEntry(v any) (PermissionEntry, error) {
	if s, ok := v.(string); ok {
		id, err := ParseACLIdentifier(s)
		if err != nil {
			return PermissionEntry{}, err
		}
		return PermissionEntry{Identifier: id}, nil
	}
	if obj, ok := asRawObject(v); ok {
		fm, err := serdeMatchFields(obj, map[string]string{"identifier": "identifier", "allow": "allow", "deny": "deny"}, "`identifier`, `allow`, `deny`", false)
		if err != nil {
			return PermissionEntry{}, err
		}
		iv, okID := fm["identifier"]
		if !okID {
			return PermissionEntry{}, serdeMissingField("identifier")
		}
		s, err := serdeExpectString(iv)
		if err != nil {
			return PermissionEntry{}, err
		}
		id, err := ParseACLIdentifier(s)
		if err != nil {
			return PermissionEntry{}, err
		}
		var scope Scopes
		if av, ok := fm["allow"]; ok && av != nil {
			rawArr, err := serdeExpectArray(av)
			if err != nil {
				return PermissionEntry{}, err
			}
			arr := rawToGenericValue(rawArr).([]any)
			scope.Allow = &arr
		}
		if dv, ok := fm["deny"]; ok && dv != nil {
			rawArr, err := serdeExpectArray(dv)
			if err != nil {
				return PermissionEntry{}, err
			}
			arr := rawToGenericValue(rawArr).([]any)
			scope.Deny = &arr
		}
		return PermissionEntry{IsExtended: true, Identifier: id, Scope: scope}, nil
	}
	return PermissionEntry{}, fmt.Errorf("invalid type: %s, expected a string or map", serdeTypeName(v))
}

func (p PermissionEntry) writeJSON(j *jsonBuf) {
	if !p.IsExtended {
		j.writeString(p.Identifier)
		return
	}
	j.writeRaw(`{"identifier":`)
	j.writeString(p.Identifier)
	if p.Scope.Allow != nil {
		j.writeRaw(`,"allow":`)
		j.writeAnySorted(*p.Scope.Allow)
	}
	if p.Scope.Deny != nil {
		j.writeRaw(`,"deny":`)
		j.writeAnySorted(*p.Scope.Deny)
	}
	j.writeByte('}')
}

// CapabilityRemote mirrors tauri_utils::acl::capability::CapabilityRemote.
type CapabilityRemote struct {
	URLs []string
}

func decodeCapabilityRemote(v any) (CapabilityRemote, error) {
	obj, err := serdeExpectObject(v)
	if err != nil {
		return CapabilityRemote{}, err
	}
	fm, err := serdeMatchFields(obj, map[string]string{"urls": "urls"}, "`urls`", false)
	if err != nil {
		return CapabilityRemote{}, err
	}
	uv, ok := fm["urls"]
	if !ok {
		return CapabilityRemote{}, serdeMissingField("urls")
	}
	urls, err := serdeExpectStringSlice(uv)
	if err != nil {
		return CapabilityRemote{}, err
	}
	return CapabilityRemote{URLs: urls}, nil
}

func (r CapabilityRemote) writeJSON(j *jsonBuf) {
	j.writeRaw(`{"urls":`)
	j.writeStringSlice(r.URLs)
	j.writeByte('}')
}

// Capability mirrors tauri_utils::acl::capability::Capability (no deny_unknown_fields).
type Capability struct {
	Identifier  string
	Description string
	Remote      *CapabilityRemote
	Local       bool
	Windows     []string
	Webviews    []string
	Permissions []PermissionEntry
	Platforms   *[]Target
}

func decodeCapability(v any) (Capability, error) {
	obj, err := serdeExpectObject(v)
	if err != nil {
		return Capability{}, err
	}
	capKeys := map[string]string{
		"identifier":  "identifier",
		"description": "description",
		"remote":      "remote",
		"local":       "local",
		"windows":     "windows",
		"webviews":    "webviews",
		"permissions": "permissions",
		"platforms":   "platforms",
	}
	m, err := serdeMatchFields(obj, capKeys, "`identifier`, `description`, `remote`, `local`, `windows`, `webviews`, `permissions`, `platforms`", false)
	if err != nil {
		return Capability{}, err
	}
	idv, ok := m["identifier"]
	if !ok {
		return Capability{}, serdeMissingField("identifier")
	}
	id, err := serdeExpectString(idv)
	if err != nil {
		return Capability{}, err
	}
	pv, ok := m["permissions"]
	if !ok {
		return Capability{}, serdeMissingField("permissions")
	}
	parr, err := serdeExpectArray(pv)
	if err != nil {
		return Capability{}, err
	}
	perms := make([]PermissionEntry, len(parr))
	for i, item := range parr {
		pe, err := decodePermissionEntry(item)
		if err != nil {
			return Capability{}, err
		}
		perms[i] = pe
	}
	out := Capability{
		Identifier:  id,
		Local:       true,
		Windows:     []string{},
		Webviews:    []string{},
		Permissions: perms,
	}
	if val, ok := m["description"]; ok {
		if out.Description, err = serdeExpectString(val); err != nil {
			return Capability{}, err
		}
	}
	if val, ok := m["remote"]; ok && val != nil {
		rem, err := decodeCapabilityRemote(val)
		if err != nil {
			return Capability{}, err
		}
		out.Remote = &rem
	}
	if val, ok := m["local"]; ok {
		if out.Local, err = serdeExpectBool(val); err != nil {
			return Capability{}, err
		}
	}
	if val, ok := m["windows"]; ok {
		if out.Windows, err = serdeExpectStringSlice(val); err != nil {
			return Capability{}, err
		}
	}
	if val, ok := m["webviews"]; ok {
		if out.Webviews, err = serdeExpectStringSlice(val); err != nil {
			return Capability{}, err
		}
	}
	if val, ok := m["platforms"]; ok && val != nil {
		arr, err := serdeExpectArray(val)
		if err != nil {
			return Capability{}, err
		}
		plats := make([]Target, len(arr))
		for i, item := range arr {
			s, err := serdeExpectString(item)
			if err != nil {
				return Capability{}, err
			}
			if !validTargets[Target(s)] {
				return Capability{}, serdeUnknownVariant(s, targetVariants)
			}
			plats[i] = Target(s)
		}
		out.Platforms = &plats
	}
	return out, nil
}

func (c Capability) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "identifier")
	j.writeString(c.Identifier)
	j.writeFieldPrefix(&first, "description")
	j.writeString(c.Description)
	if c.Remote != nil {
		j.writeFieldPrefix(&first, "remote")
		c.Remote.writeJSON(j)
	}
	j.writeFieldPrefix(&first, "local")
	j.writeBool(c.Local)
	if len(c.Windows) > 0 {
		j.writeFieldPrefix(&first, "windows")
		j.writeStringSlice(c.Windows)
	}
	if len(c.Webviews) > 0 {
		j.writeFieldPrefix(&first, "webviews")
		j.writeStringSlice(c.Webviews)
	}
	j.writeFieldPrefix(&first, "permissions")
	j.writeByte('[')
	for i, p := range c.Permissions {
		if i > 0 {
			j.writeByte(',')
		}
		p.writeJSON(j)
	}
	j.writeByte(']')
	if c.Platforms != nil {
		j.writeFieldPrefix(&first, "platforms")
		j.writeByte('[')
		for i, t := range *c.Platforms {
			if i > 0 {
				j.writeByte(',')
			}
			j.writeString(string(t))
		}
		j.writeByte(']')
	}
	j.writeByte('}')
}

// CapabilityEntry mirrors tauri_utils::config::CapabilityEntry (#[serde(untagged)]).
type CapabilityEntry struct {
	IsInlined bool
	Inlined   Capability
	Reference string
}

func decodeCapabilityEntry(v any) (CapabilityEntry, error) {
	if s, ok := v.(string); ok {
		return CapabilityEntry{Reference: s}, nil
	}
	if _, ok := asRawObject(v); ok {
		capVal, err := decodeCapability(v)
		if err != nil {
			return CapabilityEntry{}, err
		}
		return CapabilityEntry{IsInlined: true, Inlined: capVal}, nil
	}
	return CapabilityEntry{}, fmt.Errorf("invalid type: %s, expected a string or map", serdeTypeName(v))
}

func (e CapabilityEntry) writeJSON(j *jsonBuf) {
	if e.IsInlined {
		e.Inlined.writeJSON(j)
		return
	}
	j.writeString(e.Reference)
}

// PatternKind mirrors PatternKind (#[serde(rename_all = "lowercase", tag = "use", content = "options")]).
type PatternKind struct {
	Use string // "brownfield" or "isolation"
	Dir string // set when Use == "isolation"
}

// DefaultPatternKind returns PatternKind::Brownfield.
func DefaultPatternKind() PatternKind { return PatternKind{Use: "brownfield"} }

// UnmarshalPatternJSON reads app.security.pattern using the config decoder.
func UnmarshalPatternJSON(data []byte) (PatternKind, error) {
	v, err := decodeStrictJSONRaw(data)
	if err != nil {
		return PatternKind{}, err
	}
	return decodePatternKind(v)
}

// MarshalJSON preserves Tauri's tagged representation after rebasing the path.
func (p PatternKind) MarshalJSON() ([]byte, error) {
	var j jsonBuf
	p.writeJSON(&j)
	return []byte(j.b.String()), nil
}

func decodePatternKind(v any) (PatternKind, error) {
	obj, err := serdeExpectObject(v)
	if err != nil {
		return PatternKind{}, err
	}
	uv, rest, ok, err := takeTag(obj, "use")
	if err != nil {
		return PatternKind{}, err
	}
	if !ok {
		return PatternKind{}, serdeMissingField("use")
	}
	useStr, err := serdeExpectString(uv)
	if err != nil {
		return PatternKind{}, err
	}
	switch useStr {
	case "brownfield":
		return PatternKind{Use: "brownfield"}, nil
	case "isolation":
		fm, err := serdeMatchFields(rest, map[string]string{"options": "options"}, "`options`", false)
		if err != nil {
			return PatternKind{}, err
		}
		ov, ok := fm["options"]
		if !ok {
			return PatternKind{}, serdeMissingField("options")
		}
		oobj, err := serdeExpectObject(ov)
		if err != nil {
			return PatternKind{}, err
		}
		ofm, err := serdeMatchFields(oobj, map[string]string{"dir": "dir"}, "`dir`", false)
		if err != nil {
			return PatternKind{}, err
		}
		dv, ok := ofm["dir"]
		if !ok {
			return PatternKind{}, serdeMissingField("dir")
		}
		dir, err := serdeExpectString(dv)
		if err != nil {
			return PatternKind{}, err
		}
		return PatternKind{Use: "isolation", Dir: dir}, nil
	default:
		return PatternKind{}, serdeUnknownVariant(useStr, "`brownfield`, `isolation`")
	}
}

func (p PatternKind) writeJSON(j *jsonBuf) {
	if p.Use == "isolation" {
		j.writeRaw(`{"use":"isolation","options":{"dir":`)
		j.writeString(p.Dir)
		j.writeRaw(`}}`)
		return
	}
	j.writeRaw(`{"use":"brownfield"}`)
}

// SecurityConfig mirrors SecurityConfig (#[skip_serializing_none]).
type SecurityConfig struct {
	Csp                                  *Csp
	DevCsp                               *Csp
	FreezePrototype                      bool
	DangerousDisableAssetCspModification DisabledCspModificationKind
	AssetProtocol                        AssetProtocolConfig
	Pattern                              PatternKind
	Capabilities                         []CapabilityEntry
	Headers                              *HeaderConfig
}

// DefaultSecurityConfig returns SecurityConfig::default().
func DefaultSecurityConfig() SecurityConfig {
	return SecurityConfig{
		DangerousDisableAssetCspModification: DefaultDisabledCspModificationKind(),
		AssetProtocol:                        DefaultAssetProtocolConfig(),
		Pattern:                              DefaultPatternKind(),
		Capabilities:                         []CapabilityEntry{},
	}
}

var securityKeys = map[string]string{
	"csp":                                  "csp",
	"devCsp":                               "devCsp",
	"dev-csp":                              "devCsp",
	"freezePrototype":                      "freezePrototype",
	"freeze-prototype":                     "freezePrototype",
	"dangerousDisableAssetCspModification": "dangerousDisableAssetCspModification",
	"dangerous-disable-asset-csp-modification": "dangerousDisableAssetCspModification",
	"assetProtocol":  "assetProtocol",
	"asset-protocol": "assetProtocol",
	"pattern":        "pattern",
	"capabilities":   "capabilities",
	"headers":        "headers",
}

// DecodeSecurityConfig reads a SecurityConfig from a parsed configuration value.
func DecodeSecurityConfig(v any) (SecurityConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return SecurityConfig{}, err
	}
	fm, err := serdeMatchFields(m, securityKeys, "`csp`, `devCsp`, `freezePrototype`, `dangerousDisableAssetCspModification`, `assetProtocol`, `pattern`, `capabilities`, `headers`", true)
	if err != nil {
		return SecurityConfig{}, err
	}
	out := DefaultSecurityConfig()
	if val, ok := fm["csp"]; ok && val != nil {
		c, err := DecodeCsp(val)
		if err != nil {
			return SecurityConfig{}, err
		}
		out.Csp = &c
	}
	if val, ok := fm["devCsp"]; ok && val != nil {
		c, err := DecodeCsp(val)
		if err != nil {
			return SecurityConfig{}, err
		}
		out.DevCsp = &c
	}
	if val, ok := fm["freezePrototype"]; ok {
		if out.FreezePrototype, err = serdeExpectBool(val); err != nil {
			return SecurityConfig{}, err
		}
	}
	if val, ok := fm["dangerousDisableAssetCspModification"]; ok {
		if out.DangerousDisableAssetCspModification, err = decodeDisabledCspModificationKind(val); err != nil {
			return SecurityConfig{}, err
		}
	}
	if val, ok := fm["assetProtocol"]; ok {
		if out.AssetProtocol, err = decodeAssetProtocolConfig(val); err != nil {
			return SecurityConfig{}, err
		}
	}
	if val, ok := fm["pattern"]; ok {
		if out.Pattern, err = decodePatternKind(val); err != nil {
			return SecurityConfig{}, err
		}
	}
	if val, ok := fm["capabilities"]; ok {
		arr, err := serdeExpectArray(val)
		if err != nil {
			return SecurityConfig{}, err
		}
		caps := make([]CapabilityEntry, len(arr))
		for i, item := range arr {
			ce, err := decodeCapabilityEntry(item)
			if err != nil {
				return SecurityConfig{}, err
			}
			caps[i] = ce
		}
		out.Capabilities = caps
	}
	if val, ok := fm["headers"]; ok && val != nil {
		hc, err := decodeHeaderConfig(val)
		if err != nil {
			return SecurityConfig{}, err
		}
		out.Headers = &hc
	}
	return out, nil
}

func (c SecurityConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	if c.Csp != nil {
		j.writeFieldPrefix(&first, "csp")
		c.Csp.writeJSON(j)
	}
	if c.DevCsp != nil {
		j.writeFieldPrefix(&first, "devCsp")
		c.DevCsp.writeJSON(j)
	}
	j.writeFieldPrefix(&first, "freezePrototype")
	j.writeBool(c.FreezePrototype)
	j.writeFieldPrefix(&first, "dangerousDisableAssetCspModification")
	c.DangerousDisableAssetCspModification.writeJSON(j)
	j.writeFieldPrefix(&first, "assetProtocol")
	c.AssetProtocol.writeJSON(j)
	j.writeFieldPrefix(&first, "pattern")
	c.Pattern.writeJSON(j)
	j.writeFieldPrefix(&first, "capabilities")
	j.writeByte('[')
	for i, ce := range c.Capabilities {
		if i > 0 {
			j.writeByte(',')
		}
		ce.writeJSON(j)
	}
	j.writeByte(']')
	if c.Headers != nil {
		j.writeFieldPrefix(&first, "headers")
		c.Headers.writeJSON(j)
	}
	j.writeByte('}')
}

// AppDirectoriesOverrideVariables lists supported base directory variables.
var AppDirectoriesOverrideVariables = []string{
	"$AUDIO",
	"$CACHE",
	"$CONFIG",
	"$DATA",
	"$LOCALDATA",
	"$DESKTOP",
	"$DOCUMENT",
	"$DOWNLOAD",
	"$HOME",
	"$PICTURE",
	"$PUBLIC",
	"$TEMP",
	"$VIDEO",
}

func validateAppDirectoryOverride(path string) error {
	if path != "" {
		first := path
		if idx := strings.IndexAny(path, "/\\"); idx >= 0 {
			first = path[:idx]
		}
		if strings.HasPrefix(first, "$") {
			found := false
			for _, v := range AppDirectoriesOverrideVariables {
				if v == first {
					found = true
					break
				}
			}
			if !found {
				parts := make([]string, len(AppDirectoriesOverrideVariables))
				for i, v := range AppDirectoriesOverrideVariables {
					parts[i] = "`" + v + "`"
				}
				return fmt.Errorf("`%s` starts with the unsupported base directory variable `%s`, expected one of %s", path, first, strings.Join(parts, ", "))
			}
			return nil
		}
	}
	if !filepath.IsAbs(path) && (pathHasRoot(path) || pathStartsWithDrivePrefix(path)) {
		return fmt.Errorf("`%s` must be an absolute path, a path relative to the executable or a path starting with a base directory variable", path)
	}
	return nil
}

// AppDirectoryOverrides mirrors AppDirectoryOverrides (#[skip_serializing_none]).
type AppDirectoryOverrides struct {
	Config    *string
	Data      *string
	LocalData *string
	Cache     *string
	Log       *string
}

// AppDirectoriesOverride mirrors AppDirectoriesOverride (#[serde(untagged)]).
type AppDirectoriesOverride struct {
	IsDirectories bool
	Root          string
	Directories   AppDirectoryOverrides
}

var appDirOverrideKeys = map[string]string{
	"config":     "config",
	"data":       "data",
	"localData":  "localData",
	"local-data": "localData",
	"local_data": "local_data",
	"cache":      "cache",
	"log":        "log",
}

func init() {
	appDirOverrideKeys["local_data"] = "localData"
}

func decodeAppDirectoriesOverride(v any) (AppDirectoriesOverride, error) {
	var out AppDirectoriesOverride
	if s, ok := v.(string); ok {
		out = AppDirectoriesOverride{Root: s}
	} else if m, ok := asRawObject(v); ok {
		fm, err := serdeMatchFields(m, appDirOverrideKeys, "`config`, `data`, `localData`, `cache`, `log`", true)
		if err != nil {
			return AppDirectoriesOverride{}, err
		}
		var dirs AppDirectoryOverrides
		if val, ok := fm["config"]; ok {
			if dirs.Config, err = serdeExpectOptString(val); err != nil {
				return AppDirectoriesOverride{}, err
			}
		}
		if val, ok := fm["data"]; ok {
			if dirs.Data, err = serdeExpectOptString(val); err != nil {
				return AppDirectoriesOverride{}, err
			}
		}
		if val, ok := fm["localData"]; ok {
			if dirs.LocalData, err = serdeExpectOptString(val); err != nil {
				return AppDirectoriesOverride{}, err
			}
		}
		if val, ok := fm["cache"]; ok {
			if dirs.Cache, err = serdeExpectOptString(val); err != nil {
				return AppDirectoriesOverride{}, err
			}
		}
		if val, ok := fm["log"]; ok {
			if dirs.Log, err = serdeExpectOptString(val); err != nil {
				return AppDirectoriesOverride{}, err
			}
		}
		out = AppDirectoriesOverride{IsDirectories: true, Directories: dirs}
	} else {
		return AppDirectoriesOverride{}, fmt.Errorf("invalid type: %s, expected a string or map", serdeTypeName(v))
	}

	var paths []string
	if !out.IsDirectories {
		paths = []string{out.Root}
	} else {
		for _, p := range []*string{out.Directories.Config, out.Directories.Data, out.Directories.LocalData, out.Directories.Cache, out.Directories.Log} {
			if p != nil {
				paths = append(paths, *p)
			}
		}
	}
	for _, p := range paths {
		if err := validateAppDirectoryOverride(p); err != nil {
			return AppDirectoriesOverride{}, err
		}
	}
	return out, nil
}

func (a AppDirectoriesOverride) writeJSON(j *jsonBuf) {
	if !a.IsDirectories {
		j.writeString(a.Root)
		return
	}
	j.writeByte('{')
	first := true
	j.writeOptString(&first, "config", a.Directories.Config, true)
	j.writeOptString(&first, "data", a.Directories.Data, true)
	j.writeOptString(&first, "localData", a.Directories.LocalData, true)
	j.writeOptString(&first, "cache", a.Directories.Cache, true)
	j.writeOptString(&first, "log", a.Directories.Log, true)
	j.writeByte('}')
}

// TrayIconConfig mirrors TrayIconConfig (#[skip_serializing_none]).
type TrayIconConfig struct {
	ID                   *string
	IconPath             string
	IconAsTemplate       bool
	IconIsTemplate       bool
	AutosaveName         *string
	ShowMenuOnRightClick bool
	MenuOnLeftClick      bool
	ShowMenuOnLeftClick  bool
	Title                *string
	Tooltip              *string
}

var trayIconKeys = map[string]string{
	"iconIsTemplate": "iconIsTemplate", "icon-is-template": "iconIsTemplate",
	"showMenuOnRightClick": "showMenuOnRightClick", "show-menu-on-right-click": "showMenuOnRightClick",
	"autosaveName": "autosaveName", "autosave-name": "autosaveName",
	"id":                      "id",
	"iconPath":                "iconPath",
	"icon-path":               "iconPath",
	"iconAsTemplate":          "iconAsTemplate",
	"icon-as-template":        "iconAsTemplate",
	"menuOnLeftClick":         "menuOnLeftClick",
	"menu-on-left-click":      "menuOnLeftClick",
	"showMenuOnLeftClick":     "showMenuOnLeftClick",
	"show-menu-on-left-click": "showMenuOnLeftClick",
	"title":                   "title",
	"tooltip":                 "tooltip",
}

func decodeTrayIconConfig(v any) (TrayIconConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return TrayIconConfig{}, err
	}
	fm, err := serdeMatchFields(m, trayIconKeys, "`id`, `iconPath`, `iconAsTemplate`, `iconIsTemplate`, `menuOnLeftClick`, `showMenuOnLeftClick`, `showMenuOnRightClick`, `title`, `tooltip`, `autosaveName`", true)
	if err != nil {
		return TrayIconConfig{}, err
	}
	iv, ok := fm["iconPath"]
	if !ok {
		return TrayIconConfig{}, serdeMissingField("iconPath")
	}
	iconPath, err := serdeExpectString(iv)
	if err != nil {
		return TrayIconConfig{}, err
	}
	out := TrayIconConfig{
		IconPath:             iconPath,
		MenuOnLeftClick:      true,
		ShowMenuOnLeftClick:  true,
		ShowMenuOnRightClick: true,
	}
	if val, ok := fm["id"]; ok {
		if out.ID, err = serdeExpectOptString(val); err != nil {
			return TrayIconConfig{}, err
		}
	}
	if val, ok := fm["iconAsTemplate"]; ok {
		if out.IconAsTemplate, err = serdeExpectBool(val); err != nil {
			return TrayIconConfig{}, err
		}
	}
	if val, ok := fm["iconIsTemplate"]; ok {
		if out.IconIsTemplate, err = serdeExpectBool(val); err != nil {
			return TrayIconConfig{}, err
		}
	}
	if val, ok := fm["showMenuOnRightClick"]; ok {
		if out.ShowMenuOnRightClick, err = serdeExpectBool(val); err != nil {
			return TrayIconConfig{}, err
		}
	}
	if val, ok := fm["autosaveName"]; ok {
		if out.AutosaveName, err = serdeExpectOptString(val); err != nil {
			return TrayIconConfig{}, err
		}
	}
	if val, ok := fm["menuOnLeftClick"]; ok {
		if out.MenuOnLeftClick, err = serdeExpectBool(val); err != nil {
			return TrayIconConfig{}, err
		}
	}
	if val, ok := fm["showMenuOnLeftClick"]; ok {
		if out.ShowMenuOnLeftClick, err = serdeExpectBool(val); err != nil {
			return TrayIconConfig{}, err
		}
	}
	if val, ok := fm["title"]; ok {
		if out.Title, err = serdeExpectOptString(val); err != nil {
			return TrayIconConfig{}, err
		}
	}
	if val, ok := fm["tooltip"]; ok {
		if out.Tooltip, err = serdeExpectOptString(val); err != nil {
			return TrayIconConfig{}, err
		}
	}
	return out, nil
}

func (t TrayIconConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptString(&first, "id", t.ID, true)
	j.writeFieldPrefix(&first, "iconPath")
	j.writeString(t.IconPath)
	j.writeFieldPrefix(&first, "iconAsTemplate")
	j.writeBool(t.IconAsTemplate)
	// Keep older config output unchanged when the new options have their defaults.
	if t.IconIsTemplate || j.context != nil && j.contextSince(11) {
		j.writeFieldPrefix(&first, "iconIsTemplate")
		j.writeBool(t.IconIsTemplate)
	}
	j.writeFieldPrefix(&first, "menuOnLeftClick")
	j.writeBool(t.MenuOnLeftClick)
	if j.contextSincePatch(1, 1) {
		j.writeFieldPrefix(&first, "showMenuOnLeftClick")
		j.writeBool(t.ShowMenuOnLeftClick)
	}
	if !t.ShowMenuOnRightClick || j.context != nil && j.contextSince(11) {
		j.writeFieldPrefix(&first, "showMenuOnRightClick")
		j.writeBool(t.ShowMenuOnRightClick)
	}
	j.writeOptString(&first, "autosaveName", t.AutosaveName, true)
	j.writeOptString(&first, "title", t.Title, true)
	j.writeOptString(&first, "tooltip", t.Tooltip, true)
	j.writeByte('}')
}

// AppConfig mirrors AppConfig (#[skip_serializing_none]).
type AppConfig struct {
	Windows                      []WindowConfig
	Security                     SecurityConfig
	TrayIcon                     *TrayIconConfig
	MacOSPrivateAPI              bool
	WithGlobalTauri              bool
	EnableGTKAppID               bool
	AndroidTauriProtocolHostname *string
	AppDirectoriesOverride       *AppDirectoriesOverride
}

// DefaultAppConfig returns AppConfig::default().
func DefaultAppConfig() AppConfig {
	return AppConfig{
		Windows:  []WindowConfig{},
		Security: DefaultSecurityConfig(),
	}
}

// AllFeatures returns AppConfig::all_features().
func AllFeatures() []string {
	return []string{"tray-icon", "macos-private-api", "protocol-asset", "isolation"}
}

// Features returns AppConfig::features() sorted lexicographically.
func (a AppConfig) Features() []string {
	var features []string
	if a.TrayIcon != nil {
		features = append(features, "tray-icon")
	}
	if a.MacOSPrivateAPI {
		features = append(features, "macos-private-api")
	}
	if a.Security.AssetProtocol.Enable {
		features = append(features, "protocol-asset")
	}
	if a.Security.Pattern.Use == "isolation" {
		features = append(features, "isolation")
	}
	sort.Strings(features)
	return features
}

var appKeys = map[string]string{
	"windows":                         "windows",
	"security":                        "security",
	"trayIcon":                        "trayIcon",
	"tray-icon":                       "trayIcon",
	"macOSPrivateApi":                 "macOSPrivateApi",
	"macos-private-api":               "macOSPrivateApi",
	"withGlobalTauri":                 "withGlobalTauri",
	"with-global-tauri":               "withGlobalTauri",
	"enableGTKAppId":                  "enableGTKAppId",
	"androidTauriProtocolHostname":    "androidTauriProtocolHostname",
	"android-tauri-protocol-hostname": "androidTauriProtocolHostname",
	"enable-gtk-app-id":               "enableGTKAppId",
	"appDirectoriesOverride":          "appDirectoriesOverride",
	"app-directories-override":        "appDirectoriesOverride",
}

// DecodeAppConfig reads an AppConfig from a parsed configuration value.
func DecodeAppConfig(v any) (AppConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return AppConfig{}, err
	}
	fm, err := serdeMatchFields(m, appKeys, "`windows`, `security`, `trayIcon`, `macOSPrivateApi`, `withGlobalTauri`, `enableGTKAppId`, `appDirectoriesOverride`, `androidTauriProtocolHostname`", true)
	if err != nil {
		return AppConfig{}, err
	}
	out := DefaultAppConfig()
	if val, ok := fm["windows"]; ok {
		arr, err := serdeExpectArray(val)
		if err != nil {
			return AppConfig{}, err
		}
		wins := make([]WindowConfig, len(arr))
		for i, item := range arr {
			w, err := currentWindowSchema.decodeWindowConfig(item)
			if err != nil {
				return AppConfig{}, err
			}
			wins[i] = w
		}
		out.Windows = wins
	}
	if val, ok := fm["security"]; ok {
		if out.Security, err = DecodeSecurityConfig(val); err != nil {
			return AppConfig{}, err
		}
	}
	if val, ok := fm["trayIcon"]; ok && val != nil {
		ti, err := decodeTrayIconConfig(val)
		if err != nil {
			return AppConfig{}, err
		}
		out.TrayIcon = &ti
	}
	if val, ok := fm["macOSPrivateApi"]; ok {
		if out.MacOSPrivateAPI, err = serdeExpectBool(val); err != nil {
			return AppConfig{}, err
		}
	}
	if val, ok := fm["withGlobalTauri"]; ok {
		if out.WithGlobalTauri, err = serdeExpectBool(val); err != nil {
			return AppConfig{}, err
		}
	}
	if val, ok := fm["enableGTKAppId"]; ok {
		if out.EnableGTKAppID, err = serdeExpectBool(val); err != nil {
			return AppConfig{}, err
		}
	}
	if val, ok := fm["appDirectoriesOverride"]; ok && val != nil {
		ado, err := decodeAppDirectoriesOverride(val)
		if err != nil {
			return AppConfig{}, err
		}
		out.AppDirectoriesOverride = &ado
	}
	if val, ok := fm["androidTauriProtocolHostname"]; ok && val != nil {
		host, err := serdeExpectString(val)
		if err != nil {
			return AppConfig{}, err
		}
		if err = ValidateAndroidTauriProtocolHostname(host); err != nil {
			return AppConfig{}, err
		}
		out.AndroidTauriProtocolHostname = &host
	}
	return out, nil
}

func (c AppConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "windows")
	j.writeByte('[')
	for i, w := range c.Windows {
		if i > 0 {
			j.writeByte(',')
		}
		if j.context != nil {
			w.writeForSchema(j, &j.context.WindowSchema)
		} else {
			w.writeJSON(j)
		}
	}
	j.writeByte(']')
	j.writeFieldPrefix(&first, "security")
	c.Security.writeJSON(j)
	if c.TrayIcon != nil {
		j.writeFieldPrefix(&first, "trayIcon")
		c.TrayIcon.writeJSON(j)
	}
	j.writeFieldPrefix(&first, "macOSPrivateApi")
	j.writeBool(c.MacOSPrivateAPI)
	j.writeFieldPrefix(&first, "withGlobalTauri")
	j.writeBool(c.WithGlobalTauri)
	j.writeFieldPrefix(&first, "enableGTKAppId")
	j.writeBool(c.EnableGTKAppID)
	if c.AppDirectoriesOverride != nil {
		j.writeFieldPrefix(&first, "appDirectoriesOverride")
		c.AppDirectoriesOverride.writeJSON(j)
	}
	j.writeOptString(&first, "androidTauriProtocolHostname", c.AndroidTauriProtocolHostname, true)
	j.writeByte('}')
}
