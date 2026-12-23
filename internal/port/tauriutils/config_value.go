// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Helpers translating serde / serde_json / url / semver / uuid rules used by
// tauri-utils 2.10.4 src/config.rs.

package tauriutils

import (
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// rawKV preserves source order and duplicate object keys for typed serde
// deserialization (which rejects duplicate struct fields while serde_json::Value
// keeps the last occurrence).
type rawKV struct {
	Key string
	Val any
}

type rawObject struct {
	pairs []rawKV
}

// json5Float marks a floating-point literal produced by json5 0.4.1 so typed
// integer deserializers can perform Rust's saturating `f64 as T` cast
// (json5-0.4.1/src/de.rs:89-200) while generic Value keeps float64.
type json5Float float64

func rawToGenericValue(v any) any {
	switch x := v.(type) {
	case *rawObject:
		m := make(map[string]any, len(x.pairs))
		for _, kv := range x.pairs {
			m[kv.Key] = rawToGenericValue(kv.Val)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = rawToGenericValue(item)
		}
		return out
	case json5Float:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return f
	default:
		return v
	}
}

// validateTypedRawConfig checks every struct object in a parsed raw JSON/JSON5
// Config tree for duplicate keys (including camelCase/kebab-case aliases) and
// converts *rawObject to map[string]any while keeping json5Float intact on
// typed struct fields and converting generic subtrees (plugins, *.files, etc.)
// with last-key-wins semantics.
func validateAndConvertTypedConfig(raw any) (any, error) {
	return convertTypedStruct(raw, configKeys, configChildSchema)
}

type structSchema func(canonKey string) (keys map[string]string, child structSchema, isSlice bool, isGeneric bool)

func convertTypedStruct(v any, keys map[string]string, childFn structSchema) (any, error) {
	obj, ok := v.(*rawObject)
	if !ok {
		return rawToGenericValue(v), nil
	}
	seen := make(map[string]bool, len(obj.pairs))
	out := make(map[string]any, len(obj.pairs))
	for _, kv := range obj.pairs {
		canon, known := keys[kv.Key]
		if !known {
			out[kv.Key] = rawToGenericValue(kv.Val)
			continue
		}
		if seen[canon] {
			return nil, fmt.Errorf("duplicate field `%s`", canon)
		}
		seen[canon] = true
		if childFn != nil {
			ck, cc, isSlice, isGeneric := childFn(canon)
			if isGeneric {
				out[kv.Key] = rawToGenericValue(kv.Val)
				continue
			}
			if ck != nil {
				if isSlice {
					if arr, ok := kv.Val.([]any); ok {
						res := make([]any, len(arr))
						for i, item := range arr {
							cv, err := convertTypedStruct(item, ck, cc)
							if err != nil {
								return nil, err
							}
							res[i] = cv
						}
						out[kv.Key] = res
						continue
					}
				} else {
					cv, err := convertTypedStruct(kv.Val, ck, cc)
					if err != nil {
						return nil, err
					}
					out[kv.Key] = cv
					continue
				}
			}
		}
		out[kv.Key] = rawPreserveJSON5Float(kv.Val)
	}
	return out, nil
}

func rawPreserveJSON5Float(v any) any {
	switch x := v.(type) {
	case *rawObject:
		m := make(map[string]any, len(x.pairs))
		for _, kv := range x.pairs {
			m[kv.Key] = rawPreserveJSON5Float(kv.Val)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = rawPreserveJSON5Float(item)
		}
		return out
	default:
		return v
	}
}

func configChildSchema(canon string) (map[string]string, structSchema, bool, bool) {
	switch canon {
	case "app":
		return appKeys, appChildSchema, false, false
	case "build":
		return buildKeys, buildChildSchema, false, false
	case "bundle":
		return bundleKeys, bundleChildSchema, false, false
	case "plugins":
		return nil, nil, false, true
	}
	return nil, nil, false, false
}

func appChildSchema(canon string) (map[string]string, structSchema, bool, bool) {
	switch canon {
	case "windows":
		return windowKeys, windowChildSchema, true, false
	case "security":
		return securityKeys, securityChildSchema, false, false
	case "trayIcon":
		return trayIconKeys, nil, false, false
	case "appDirectoriesOverride":
		return appDirOverrideKeys, nil, false, false
	}
	return nil, nil, false, false
}

func windowChildSchema(canon string) (map[string]string, structSchema, bool, bool) {
	if canon == "windowEffects" {
		return windowEffectsKeys, nil, false, false
	}
	return nil, nil, false, false
}

func securityChildSchema(canon string) (map[string]string, structSchema, bool, bool) {
	switch canon {
	case "assetProtocol":
		return fsScopeKeys, nil, false, false
	case "headers":
		return headerConfigKeys, nil, false, false
	}
	return nil, nil, false, false
}

func buildChildSchema(canon string) (map[string]string, structSchema, bool, bool) {
	switch canon {
	case "runner":
		return runnerKeys, nil, false, false
	case "beforeDevCommand":
		return beforeDevKeys, nil, false, false
	case "beforeBuildCommand", "beforeBundleCommand":
		return hookCommandKeys, nil, false, false
	case "windows":
		return windowsBuildKeys, nil, false, false
	}
	return nil, nil, false, false
}

func bundleChildSchema(canon string) (map[string]string, structSchema, bool, bool) {
	switch canon {
	case "windows":
		return windowsKeys, windowsBundleChildSchema, false, false
	case "linux":
		return linuxKeys, linuxChildSchema, false, false
	case "macOS":
		return macKeys, macChildSchema, false, false
	case "iOS":
		return iosKeys, nil, false, false
	case "android":
		return androidKeys, nil, false, false
	case "fileAssociations":
		return fileAssocKeys, nil, true, false
	}
	return nil, nil, false, false
}

func windowsBundleChildSchema(canon string) (map[string]string, structSchema, bool, bool) {
	switch canon {
	case "wix":
		return wixKeys, nil, false, false
	case "nsis":
		return nsisKeys, nil, false, false
	}
	return nil, nil, false, false
}

func linuxChildSchema(canon string) (map[string]string, structSchema, bool, bool) {
	switch canon {
	case "appimage":
		return appImageKeys, nil, false, false
	case "deb":
		return debKeys, nil, false, false
	case "rpm":
		return rpmKeys, nil, false, false
	}
	return nil, nil, false, false
}

func macChildSchema(canon string) (map[string]string, structSchema, bool, bool) {
	switch canon {
	case "dmg":
		return dmgKeys, nil, false, false
	case "files":
		return nil, nil, false, true
	}
	return nil, nil, false, false
}

func json5FloatToU32(f float64) uint32 {
	if math.IsNaN(f) || f <= 0 {
		return 0
	}
	if f >= float64(math.MaxUint32) {
		return math.MaxUint32
	}
	return uint32(f)
}

func json5FloatToI32(f float64) int32 {
	if math.IsNaN(f) {
		return 0
	}
	if f <= float64(math.MinInt32) {
		return math.MinInt32
	}
	if f >= float64(math.MaxInt32) {
		return math.MaxInt32
	}
	return int32(f)
}

func json5FloatToU8(f float64) uint8 {
	if math.IsNaN(f) || f <= 0 {
		return 0
	}
	if f >= float64(math.MaxUint8) {
		return math.MaxUint8
	}
	return uint8(f)
}

func serdeExpectObject(v any) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid type: %s, expected a map", serdeTypeName(v))
	}
	return m, nil
}

func serdeExpectArray(v any) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("invalid type: %s, expected a sequence", serdeTypeName(v))
	}
	return a, nil
}

func serdeExpectString(v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("invalid type: %s, expected a string", serdeTypeName(v))
	}
	return s, nil
}

func serdeExpectBool(v any) (bool, error) {
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("invalid type: %s, expected a boolean", serdeTypeName(v))
	}
	return b, nil
}

func serdeExpectF64(v any) (float64, error) {
	switch x := v.(type) {
	case json5Float:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, fmt.Errorf("invalid value: floating point number out of range")
		}
		return f, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, fmt.Errorf("invalid value: floating point number out of range")
		}
		return x, nil
	case int64:
		return float64(x), nil
	case uint64:
		return float64(x), nil
	default:
		return 0, fmt.Errorf("invalid type: %s, expected f64", serdeTypeName(v))
	}
}

func serdeExpectU32(v any) (uint32, error) {
	switch x := v.(type) {
	case json5Float:
		return json5FloatToU32(float64(x)), nil
	case int64:
		if x < 0 || x > math.MaxUint32 {
			return 0, fmt.Errorf("invalid value: integer `%d`, expected u32", x)
		}
		return uint32(x), nil
	case uint64:
		if x > math.MaxUint32 {
			return 0, fmt.Errorf("invalid value: integer `%d`, expected u32", x)
		}
		return uint32(x), nil
	default:
		return 0, fmt.Errorf("invalid type: %s, expected u32", serdeTypeName(v))
	}
}

func serdeExpectI32(v any) (int32, error) {
	switch x := v.(type) {
	case json5Float:
		return json5FloatToI32(float64(x)), nil
	case int64:
		if x < math.MinInt32 || x > math.MaxInt32 {
			return 0, fmt.Errorf("invalid value: integer `%d`, expected i32", x)
		}
		return int32(x), nil
	case uint64:
		if x > math.MaxInt32 {
			return 0, fmt.Errorf("invalid value: integer `%d`, expected i32", x)
		}
		return int32(x), nil
	default:
		return 0, fmt.Errorf("invalid type: %s, expected i32", serdeTypeName(v))
	}
}

func serdeExpectU8(v any) (uint8, error) {
	switch x := v.(type) {
	case json5Float:
		return json5FloatToU8(float64(x)), nil
	case int64:
		if x < 0 || x > math.MaxUint8 {
			return 0, fmt.Errorf("invalid value: integer `%d`, expected u8", x)
		}
		return uint8(x), nil
	case uint64:
		if x > math.MaxUint8 {
			return 0, fmt.Errorf("invalid value: integer `%d`, expected u8", x)
		}
		return uint8(x), nil
	default:
		return 0, fmt.Errorf("invalid type: %s, expected u8", serdeTypeName(v))
	}
}

func serdeTypeName(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return fmt.Sprintf("boolean `%t`", x)
	case int64:
		return fmt.Sprintf("integer `%d`", x)
	case uint64:
		return fmt.Sprintf("integer `%d`", x)
	case float64:
		return fmt.Sprintf("floating point `%s`", formatSerdeFloat64(x))
	case json5Float:
		return fmt.Sprintf("floating point `%s`", formatSerdeFloat64(float64(x)))
	case string:
		return fmt.Sprintf("string %q", x)
	case []any:
		return "sequence"
	case map[string]any:
		return "map"
	default:
		return fmt.Sprintf("%T", v)
	}
}

func serdeExpectOptString(v any) (*string, error) {
	if v == nil {
		return nil, nil
	}
	s, err := serdeExpectString(v)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func serdeExpectOptBool(v any) (*bool, error) {
	if v == nil {
		return nil, nil
	}
	b, err := serdeExpectBool(v)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func serdeExpectOptF64(v any) (*float64, error) {
	if v == nil {
		return nil, nil
	}
	f, err := serdeExpectF64(v)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func serdeExpectOptU32(v any) (*uint32, error) {
	if v == nil {
		return nil, nil
	}
	u, err := serdeExpectU32(v)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func serdeExpectStringSlice(v any) ([]string, error) {
	arr, err := serdeExpectArray(v)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(arr))
	for i, item := range arr {
		s, err := serdeExpectString(item)
		if err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}

func serdeExpectOptStringSlice(v any) (*[]string, error) {
	if v == nil {
		return nil, nil
	}
	sl, err := serdeExpectStringSlice(v)
	if err != nil {
		return nil, err
	}
	return &sl, nil
}

func serdeExpectStringMap(v any) (map[string]string, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		s, err := serdeExpectString(val)
		if err != nil {
			return nil, err
		}
		out[k] = s
	}
	return out, nil
}

// serdeMatchFields validates object keys against canonical names and aliases,
// rejects unknown fields when denyUnknown is true, and rejects duplicate keys
// mapping to the same canonical field (matching serde's derived Deserialize).
func serdeMatchFields(m map[string]any, canonicalByKey map[string]string, expectedList string, denyUnknown bool) (map[string]any, error) {
	out := make(map[string]any, len(m))
	// Deterministic error order for unknown fields.
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		canon, ok := canonicalByKey[k]
		if !ok {
			if denyUnknown {
				if expectedList == "" {
					return nil, fmt.Errorf("unknown field `%s`, there are no fields", k)
				}
				return nil, fmt.Errorf("unknown field `%s`, expected one of %s", k, expectedList)
			}
			continue
		}
		if _, dup := out[canon]; dup {
			return nil, fmt.Errorf("duplicate field `%s`", canon)
		}
		out[canon] = m[k]
	}
	return out, nil
}

func serdeMissingField(name string) error {
	return fmt.Errorf("missing field `%s`", name)
}

func serdeUnknownVariant(got, expected string) error {
	return fmt.Errorf("unknown variant `%s`, expected %s", got, expected)
}

// parseAbsoluteURL validates a URL string matching the url crate's Url::parse
// behavior for config fields (requires a valid ASCII scheme followed by ':').
// Note: Go's net/url differs from the Rust url crate (WHATWG) on some edge cases
// such as whitespace stripping, backslash normalization, and opaque paths.
func parseAbsoluteURL(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("relative URL without a base")
	}
	// Strip ASCII C0 control chars and leading/trailing whitespace like WHATWG url 2.5.8.
	s := strings.TrimFunc(raw, func(r rune) bool { return r <= 0x20 })
	colon := strings.IndexByte(s, ':')
	if colon <= 0 {
		return "", fmt.Errorf("relative URL without a base")
	}
	scheme := s[:colon]
	if !isURLScheme(scheme) {
		return "", fmt.Errorf("relative URL without a base")
	}
	if _, err := url.Parse(s); err != nil {
		return "", err
	}
	// Normalize scheme to lowercase like url::Url::as_str().
	lowerScheme := strings.ToLower(scheme)
	rest := s[colon+1:]
	// For special schemes (http/https/ws/wss/ftp), url::Url normalizes authority and adds trailing '/'.
	if (lowerScheme == "http" || lowerScheme == "https" || lowerScheme == "ws" || lowerScheme == "wss" || lowerScheme == "ftp") && strings.HasPrefix(rest, "//") {
		u, err := url.Parse(lowerScheme + ":" + rest)
		if err != nil {
			return "", err
		}
		if u.Host == "" {
			return "", fmt.Errorf("empty host")
		}
		if u.Path == "" {
			u.Path = "/"
		}
		// Lowercase host.
		u.Host = strings.ToLower(u.Host)
		// Strip default ports.
		if (lowerScheme == "http" || lowerScheme == "ws") && strings.HasSuffix(u.Host, ":80") {
			u.Host = strings.TrimSuffix(u.Host, ":80")
		} else if (lowerScheme == "https" || lowerScheme == "wss") && strings.HasSuffix(u.Host, ":443") {
			u.Host = strings.TrimSuffix(u.Host, ":443")
		} else if lowerScheme == "ftp" && strings.HasSuffix(u.Host, ":21") {
			u.Host = strings.TrimSuffix(u.Host, ":21")
		}
		return u.String(), nil
	}
	return lowerScheme + ":" + rest, nil
}

func isURLScheme(s string) bool {
	if s == "" {
		return false
	}
	c0 := s[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z')) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

// parseSemver validates and normalizes a version string matching semver 1.0.28 Version::from_str.
func parseSemver(s string) (string, error) {
	if s == "" {
		return "", fmt.Errorf("empty string, expected a semver version")
	}
	core := s
	var build, pre string
	if idx := strings.IndexByte(core, '+'); idx >= 0 {
		build = core[idx+1:]
		core = core[:idx]
		if !isValidSemverBuild(build) {
			return "", fmt.Errorf("invalid build metadata in semver version")
		}
	}
	if idx := strings.IndexByte(core, '-'); idx >= 0 {
		pre = core[idx+1:]
		core = core[:idx]
		if !isValidSemverPre(pre) {
			return "", fmt.Errorf("invalid pre-release identifier in semver version")
		}
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("unexpected end of input while parsing minor version number")
	}
	for _, part := range parts {
		if part == "" {
			return "", fmt.Errorf("empty version number component")
		}
		if len(part) > 1 && part[0] == '0' {
			return "", fmt.Errorf("leading zero in version number component")
		}
		if _, err := strconv.ParseUint(part, 10, 64); err != nil {
			return "", fmt.Errorf("invalid version number component: %s", part)
		}
	}
	out := strings.Join(parts, ".")
	if pre != "" {
		out += "-" + pre
	}
	if build != "" {
		out += "+" + build
	}
	return out, nil
}

func isValidSemverIdentChar(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-'
}

func isValidSemverBuild(s string) bool {
	if s == "" {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if part == "" {
			return false
		}
		for i := 0; i < len(part); i++ {
			if !isValidSemverIdentChar(part[i]) {
				return false
			}
		}
	}
	return true
}

func isValidSemverPre(s string) bool {
	if s == "" {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if part == "" {
			return false
		}
		allDigits := true
		for i := 0; i < len(part); i++ {
			c := part[i]
			if !isValidSemverIdentChar(c) {
				return false
			}
			if c < '0' || c > '9' {
				allDigits = false
			}
		}
		if allDigits && len(part) > 1 && part[0] == '0' {
			return false
		}
	}
	return true
}

// parseUUID validates and lowercases a UUID string matching uuid 1.11.0 serde Deserialize
// (accepts simple 32-hex, hyphenated 36-char, braced {..}, and urn:uuid:..).
func parseUUID(s string) (string, error) {
	raw := s
	if strings.HasPrefix(strings.ToLower(raw), "urn:uuid:") {
		raw = raw[len("urn:uuid:"):]
	} else if len(raw) >= 2 && raw[0] == '{' && raw[len(raw)-1] == '}' {
		raw = raw[1 : len(raw)-1]
	}
	var hexDigits [32]byte
	switch len(raw) {
	case 32:
		for i := 0; i < 32; i++ {
			if !isASCIIHexDigit(raw[i]) {
				return "", fmt.Errorf("UUID parsing failed: invalid character")
			}
			hexDigits[i] = toLowerASCII(raw[i])
		}
	case 36:
		j := 0
		for i := 0; i < 36; i++ {
			if i == 8 || i == 13 || i == 18 || i == 23 {
				if raw[i] != '-' {
					return "", fmt.Errorf("UUID parsing failed: invalid character")
				}
				continue
			}
			if !isASCIIHexDigit(raw[i]) {
				return "", fmt.Errorf("UUID parsing failed: invalid character")
			}
			hexDigits[j] = toLowerASCII(raw[i])
			j++
		}
	default:
		return "", fmt.Errorf("UUID parsing failed: invalid length: expected length 32 for simple format, found %d", len(raw))
	}
	h := string(hexDigits[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32], nil
}

func toLowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

// pathHasRoot reports whether p starts with a path separator or Windows drive root.
func pathHasRoot(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\")
}

func pathIsAbsCrossPlatform(p string) bool {
	return filepath.IsAbs(p)
}

func pathStartsWithDrivePrefix(p string) bool {
	return len(p) >= 2 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':'
}
