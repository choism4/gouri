// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/raw.rs.
//
// NOTE: parseTOMLSections is a temporary caller placeholder awaiting the
// dedicated internal/port/toml package being translated in parallel. It maps
// every key of [app], [apple], and [android] for reading and writing. Do not
// expand this placeholder into a TOML parser; wire internal/port/toml here once
// that branch lands.

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/android"
	applecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Raw mirrors cargo_mobile2::config::Raw.
type Raw struct {
	App     app.Raw
	Apple   *applecfg.Raw
	Android *android.Raw
}

// DiscoverRoot mirrors Raw::discover_root.
func DiscoverRoot(cwd string) (string, bool, error) {
	fn := FileName()
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", false, err
	}
	if canon, err := filepath.EvalSymlinks(abs); err == nil {
		abs = canon
	}
	cur := abs
	for {
		cand := filepath.Join(cur, fn)
		if _, err := os.Stat(cand); err == nil {
			return cur, true, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false, nil
		}
		cur = parent
	}
}

// LoadErrorKind tags LoadError.
type LoadErrorKind int

const (
	LoadErrDiscover LoadErrorKind = iota
	LoadErrRead
	LoadErrParse
)

// LoadError mirrors cargo_mobile2::config::raw::LoadError.
type LoadError struct {
	Kind LoadErrorKind
	Path string
	Err  error
}

func (e *LoadError) Error() string {
	switch e.Kind {
	case LoadErrDiscover:
		return fmt.Sprintf("Failed to canonicalize path while searching for config file: %v", e.Err)
	case LoadErrRead:
		return fmt.Sprintf("Failed to read config file at %s: %v", e.Path, e.Err)
	default:
		return fmt.Sprintf("Failed to parse config file at %s: %v", e.Path, e.Err)
	}
}

func (e *LoadError) Unwrap() error { return e.Err }

// LoadRaw mirrors Raw::load.
func LoadRaw(cwd string) (rootDir string, raw Raw, found bool, err error) {
	root, ok, err := DiscoverRoot(cwd)
	if err != nil {
		return "", Raw{}, false, &LoadError{Kind: LoadErrDiscover, Err: err}
	}
	if !ok {
		return "", Raw{}, false, nil
	}
	cfgPath := filepath.Join(root, FileName())
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", Raw{}, false, &LoadError{Kind: LoadErrRead, Path: cfgPath, Err: err}
	}
	parsed, err := ParseRawTOML(string(data))
	if err != nil {
		return "", Raw{}, false, &LoadError{Kind: LoadErrParse, Path: cfgPath, Err: err}
	}
	return root, parsed, true, nil
}

// quoteTOMLString formats a basic TOML string without emitting Go-only escapes
// such as \a or \v (uses \uXXXX for control chars not in TOML's short list).
func quoteTOMLString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func formatTOMLStringArray(items []string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = quoteTOMLString(s)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func formatPlistValueTOML(v applecfg.PlistValue) string {
	switch x := v.(type) {
	case applecfg.PlistBool:
		return strconv.FormatBool(bool(x))
	case applecfg.PlistString:
		return quoteTOMLString(string(x))
	case applecfg.PlistArray:
		parts := make([]string, len(x))
		for i, elem := range x {
			parts[i] = formatPlistValueTOML(elem)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case applecfg.PlistDictionary:
		parts := make([]string, len(x.Dictionary))
		for i, pair := range x.Dictionary {
			parts[i] = fmt.Sprintf("{ key = %s, value = %s }", quoteTOMLString(pair.Key), formatPlistValueTOML(pair.Value))
		}
		return "{ dictionary = [" + strings.Join(parts, ", ") + "] }"
	default:
		return `""`
	}
}

// WriteRaw mirrors Raw::write, emitting every [app], [apple], and [android] key.
func (r Raw) Write(rootDir string) error {
	var b strings.Builder
	b.WriteString("[app]\n")
	fmt.Fprintf(&b, "name = %s\n", quoteTOMLString(r.App.Name))
	if r.App.LibName != nil {
		fmt.Fprintf(&b, "lib-name = %s\n", quoteTOMLString(*r.App.LibName))
	}
	if r.App.StylizedName != nil {
		fmt.Fprintf(&b, "stylized-name = %s\n", quoteTOMLString(*r.App.StylizedName))
	}
	fmt.Fprintf(&b, "identifier = %s\n", quoteTOMLString(r.App.Identifier))
	if r.App.AssetDir != nil {
		fmt.Fprintf(&b, "asset-dir = %s\n", quoteTOMLString(*r.App.AssetDir))
	}
	if r.App.TemplatePack != nil {
		fmt.Fprintf(&b, "template-pack = %s\n", quoteTOMLString(*r.App.TemplatePack))
	}
	if r.Apple != nil {
		b.WriteString("\n[apple]\n")
		if r.Apple.DevelopmentTeam != nil {
			fmt.Fprintf(&b, "development-team = %s\n", quoteTOMLString(*r.Apple.DevelopmentTeam))
		}
		if r.Apple.ProjectDir != nil {
			fmt.Fprintf(&b, "project-dir = %s\n", quoteTOMLString(*r.Apple.ProjectDir))
		}
		if r.Apple.IOSNoDefaultFeatures != nil {
			fmt.Fprintf(&b, "ios-no-default-features = %t\n", *r.Apple.IOSNoDefaultFeatures)
		}
		if r.Apple.IOSFeatures != nil {
			fmt.Fprintf(&b, "ios-features = %s\n", formatTOMLStringArray(r.Apple.IOSFeatures))
		}
		if r.Apple.MacOSNoDefaultFeatures != nil {
			fmt.Fprintf(&b, "macos-no-default-features = %t\n", *r.Apple.MacOSNoDefaultFeatures)
		}
		if r.Apple.MacOSFeatures != nil {
			fmt.Fprintf(&b, "macos-features = %s\n", formatTOMLStringArray(r.Apple.MacOSFeatures))
		}
		if r.Apple.BundleVersion != nil {
			fmt.Fprintf(&b, "bundle-version = %s\n", quoteTOMLString(*r.Apple.BundleVersion))
		}
		if r.Apple.BundleVersionShort != nil {
			fmt.Fprintf(&b, "bundle-version-short = %s\n", quoteTOMLString(*r.Apple.BundleVersionShort))
		}
		if r.Apple.IOSVersion != nil {
			fmt.Fprintf(&b, "ios-version = %s\n", quoteTOMLString(*r.Apple.IOSVersion))
		}
		if r.Apple.MacOSVersion != nil {
			fmt.Fprintf(&b, "macos-version = %s\n", quoteTOMLString(*r.Apple.MacOSVersion))
		}
		if r.Apple.UseLegacyBuildSystem != nil {
			fmt.Fprintf(&b, "use-legacy-build-system = %t\n", *r.Apple.UseLegacyBuildSystem)
		}
		if r.Apple.EnableBitcode != nil {
			fmt.Fprintf(&b, "enable-bitcode = %t\n", *r.Apple.EnableBitcode)
		}
		if r.Apple.ExportOptionsPlistPath != nil {
			fmt.Fprintf(&b, "export-options-plist-path = %s\n", quoteTOMLString(*r.Apple.ExportOptionsPlistPath))
		}
		if len(r.Apple.PlistPairs) > 0 {
			for _, pair := range r.Apple.PlistPairs {
				fmt.Fprintf(&b, "\n[[apple.plist-pairs]]\nkey = %s\nvalue = %s\n", quoteTOMLString(pair.Key), formatPlistValueTOML(pair.Value))
			}
		}
	}
	if r.Android != nil {
		b.WriteString("\n[android]\n")
		if r.Android.MinSDKVersion != nil {
			fmt.Fprintf(&b, "min-sdk-version = %d\n", *r.Android.MinSDKVersion)
		}
		if r.Android.ProjectDir != nil {
			fmt.Fprintf(&b, "project-dir = %s\n", quoteTOMLString(*r.Android.ProjectDir))
		}
		if r.Android.NoDefaultFeatures != nil {
			fmt.Fprintf(&b, "no-default-features = %t\n", *r.Android.NoDefaultFeatures)
		}
		if r.Android.Features != nil {
			fmt.Fprintf(&b, "features = %s\n", formatTOMLStringArray(r.Android.Features))
		}
		if r.Android.LogcatFilterSpecs != nil {
			fmt.Fprintf(&b, "logcat-filter-specs = %s\n", formatTOMLStringArray(r.Android.LogcatFilterSpecs))
		}
	}
	return os.WriteFile(filepath.Join(rootDir, FileName()), []byte(b.String()), 0o644)
}

// ParseRawTOML maps every [app], [apple], and [android] key into Raw.
// Placeholder parser: will be wired to internal/port/toml once that branch arrives.
func ParseRawTOML(src string) (Raw, error) {
	sections, err := parseTOMLSections(src)
	if err != nil {
		return Raw{}, err
	}
	appSec, ok := sections["app"]
	if !ok {
		return Raw{}, fmt.Errorf("missing section [app]")
	}
	raw := Raw{}
	if err := readReqStr(appSec, "name", &raw.App.Name); err != nil {
		return Raw{}, err
	}
	if err := readReqStr(appSec, "identifier", &raw.App.Identifier); err != nil {
		return Raw{}, err
	}
	if err := readOptStr(appSec, "lib-name", &raw.App.LibName); err != nil {
		return Raw{}, err
	}
	if err := readOptStr(appSec, "stylized-name", &raw.App.StylizedName); err != nil {
		return Raw{}, err
	}
	if err := readOptStr(appSec, "asset-dir", &raw.App.AssetDir); err != nil {
		return Raw{}, err
	}
	if err := readOptStr(appSec, "template-pack", &raw.App.TemplatePack); err != nil {
		return Raw{}, err
	}
	if aSec, ok := sections["apple"]; ok {
		ar := &applecfg.Raw{}
		if err := readOptStr(aSec, "development-team", &ar.DevelopmentTeam); err != nil {
			return Raw{}, err
		}
		if err := readOptStr(aSec, "project-dir", &ar.ProjectDir); err != nil {
			return Raw{}, err
		}
		if err := readOptBool(aSec, "ios-no-default-features", &ar.IOSNoDefaultFeatures); err != nil {
			return Raw{}, err
		}
		if err := readOptStrArray(aSec, "ios-features", &ar.IOSFeatures); err != nil {
			return Raw{}, err
		}
		if err := readOptBool(aSec, "macos-no-default-features", &ar.MacOSNoDefaultFeatures); err != nil {
			return Raw{}, err
		}
		if err := readOptStrArray(aSec, "macos-features", &ar.MacOSFeatures); err != nil {
			return Raw{}, err
		}
		if err := readOptStr(aSec, "bundle-version", &ar.BundleVersion); err != nil {
			return Raw{}, err
		}
		if err := readOptStr(aSec, "bundle-version-short", &ar.BundleVersionShort); err != nil {
			return Raw{}, err
		}
		if err := readOptStr(aSec, "ios-version", &ar.IOSVersion); err != nil {
			return Raw{}, err
		}
		if err := readOptStr(aSec, "macos-version", &ar.MacOSVersion); err != nil {
			return Raw{}, err
		}
		if err := readOptBool(aSec, "use-legacy-build-system", &ar.UseLegacyBuildSystem); err != nil {
			return Raw{}, err
		}
		if err := readOptBool(aSec, "enable-bitcode", &ar.EnableBitcode); err != nil {
			return Raw{}, err
		}
		if err := readOptStr(aSec, "export-options-plist-path", &ar.ExportOptionsPlistPath); err != nil {
			return Raw{}, err
		}
		raw.Apple = ar
	}
	if adSec, ok := sections["android"]; ok {
		adr := &android.Raw{}
		if err := readOptUint32(adSec, "min-sdk-version", &adr.MinSDKVersion); err != nil {
			return Raw{}, err
		}
		if err := readOptStr(adSec, "project-dir", &adr.ProjectDir); err != nil {
			return Raw{}, err
		}
		if err := readOptBool(adSec, "no-default-features", &adr.NoDefaultFeatures); err != nil {
			return Raw{}, err
		}
		if err := readOptStrArray(adSec, "features", &adr.Features); err != nil {
			return Raw{}, err
		}
		if err := readOptStrArray(adSec, "logcat-filter-specs", &adr.LogcatFilterSpecs); err != nil {
			return Raw{}, err
		}
		raw.Android = adr
	}
	return raw, nil
}

func readReqStr(sec map[string]string, key string, dst *string) error {
	v, ok := sec[key]
	if !ok {
		return fmt.Errorf("missing field %q", key)
	}
	s, err := parseTOMLString(v)
	if err != nil {
		return fmt.Errorf("field %q: %w", key, err)
	}
	*dst = s
	return nil
}

func readOptStr(sec map[string]string, key string, dst **string) error {
	v, ok := sec[key]
	if !ok {
		return nil
	}
	s, err := parseTOMLString(v)
	if err != nil {
		return fmt.Errorf("field %q: %w", key, err)
	}
	*dst = &s
	return nil
}

func readOptBool(sec map[string]string, key string, dst **bool) error {
	v, ok := sec[key]
	if !ok {
		return nil
	}
	b, err := parseTOMLBoolStrict(v)
	if err != nil {
		return fmt.Errorf("field %q: %w", key, err)
	}
	*dst = &b
	return nil
}

func readOptUint32(sec map[string]string, key string, dst **uint32) error {
	v, ok := sec[key]
	if !ok {
		return nil
	}
	u, err := strconv.ParseUint(v, 10, 32)
	if err != nil {
		return fmt.Errorf("field %q: %w", key, err)
	}
	u32 := uint32(u)
	*dst = &u32
	return nil
}

func readOptStrArray(sec map[string]string, key string, dst *[]string) error {
	v, ok := sec[key]
	if !ok {
		return nil
	}
	arr, err := parseTOMLStringArray(v)
	if err != nil {
		return fmt.Errorf("field %q: %w", key, err)
	}
	*dst = arr
	return nil
}

func parseTOMLBoolStrict(v string) (bool, error) {
	if v == "true" {
		return true, nil
	}
	if v == "false" {
		return false, nil
	}
	return false, fmt.Errorf("expected boolean (true or false), got %q", v)
}

func parseTOMLSections(src string) (map[string]map[string]string, error) {
	sections := map[string]map[string]string{"": {}}
	cur := ""
	for lineNum, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			cur = strings.TrimSpace(line[1 : len(line)-1])
			if _, ok := sections[cur]; !ok {
				sections[cur] = map[string]string{}
			}
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			return nil, fmt.Errorf("line %d: expected key = value", lineNum+1)
		}
		k := strings.TrimSpace(line[:eq])
		v := stripTOMLComment(strings.TrimSpace(line[eq+1:]))
		sections[cur][k] = v
	}
	return sections, nil
}

func stripTOMLComment(val string) string {
	inSingle, inDouble, escaped := false, false, false
	for i := 0; i < len(val); i++ {
		c := val[i]
		if escaped {
			escaped = false
			continue
		}
		if inDouble && c == '\\' {
			escaped = true
			continue
		}
		if !inSingle && c == '"' {
			inDouble = !inDouble
		} else if !inDouble && c == '\'' {
			inSingle = !inSingle
		} else if !inSingle && !inDouble && c == '#' {
			return strings.TrimSpace(val[:i])
		}
	}
	return val
}

func parseTOMLString(val string) (string, error) {
	if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
		return strconv.Unquote(val)
	}
	if len(val) >= 2 && val[0] == '\'' && val[len(val)-1] == '\'' {
		return val[1 : len(val)-1], nil
	}
	return "", fmt.Errorf("expected quoted string, got %q", val)
}

// Unused import guard when util types are referenced by future M2/M3 callers.
var _ util.Runner
