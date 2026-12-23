// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/config/raw.rs.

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

// WriteRaw mirrors Raw::write.
func (r Raw) Write(rootDir string) error {
	var b strings.Builder
	b.WriteString("[app]\n")
	fmt.Fprintf(&b, "name = %s\n", strconv.Quote(r.App.Name))
	if r.App.LibName != nil {
		fmt.Fprintf(&b, "lib-name = %s\n", strconv.Quote(*r.App.LibName))
	}
	if r.App.StylizedName != nil {
		fmt.Fprintf(&b, "stylized-name = %s\n", strconv.Quote(*r.App.StylizedName))
	}
	fmt.Fprintf(&b, "identifier = %s\n", strconv.Quote(r.App.Identifier))
	if r.App.AssetDir != nil {
		fmt.Fprintf(&b, "asset-dir = %s\n", strconv.Quote(*r.App.AssetDir))
	}
	if r.App.TemplatePack != nil {
		fmt.Fprintf(&b, "template-pack = %s\n", strconv.Quote(*r.App.TemplatePack))
	}
	if r.Apple != nil {
		b.WriteString("\n[apple]\n")
		if r.Apple.DevelopmentTeam != nil {
			fmt.Fprintf(&b, "development-team = %s\n", strconv.Quote(*r.Apple.DevelopmentTeam))
		}
		if r.Apple.ProjectDir != nil {
			fmt.Fprintf(&b, "project-dir = %s\n", strconv.Quote(*r.Apple.ProjectDir))
		}
		if r.Apple.IOSVersion != nil {
			fmt.Fprintf(&b, "ios-version = %s\n", strconv.Quote(*r.Apple.IOSVersion))
		}
		if r.Apple.BundleVersion != nil {
			fmt.Fprintf(&b, "bundle-version = %s\n", strconv.Quote(*r.Apple.BundleVersion))
		}
	}
	if r.Android != nil {
		b.WriteString("\n[android]\n")
		if r.Android.ProjectDir != nil {
			fmt.Fprintf(&b, "project-dir = %s\n", strconv.Quote(*r.Android.ProjectDir))
		}
		if r.Android.MinSDKVersion != nil {
			fmt.Fprintf(&b, "min-sdk-version = %d\n", *r.Android.MinSDKVersion)
		}
		if r.Android.NoDefaultFeatures != nil {
			fmt.Fprintf(&b, "no-default-features = %t\n", *r.Android.NoDefaultFeatures)
		}
	}
	return os.WriteFile(filepath.Join(rootDir, FileName()), []byte(b.String()), 0o644)
}

// ParseRawTOML parses mobile.toml into Raw without external TOML dependencies.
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
	if v, ok := appSec["name"]; ok {
		s, err := parseTOMLString(v)
		if err != nil {
			return Raw{}, err
		}
		raw.App.Name = s
	} else {
		return Raw{}, fmt.Errorf("missing field `app.name`")
	}
	if v, ok := appSec["identifier"]; ok {
		s, err := parseTOMLString(v)
		if err != nil {
			return Raw{}, err
		}
		raw.App.Identifier = s
	} else {
		return Raw{}, fmt.Errorf("missing field `app.identifier`")
	}
	if v, ok := appSec["lib-name"]; ok {
		s, err := parseTOMLString(v)
		if err != nil {
			return Raw{}, err
		}
		raw.App.LibName = &s
	}
	if v, ok := appSec["stylized-name"]; ok {
		s, err := parseTOMLString(v)
		if err != nil {
			return Raw{}, err
		}
		raw.App.StylizedName = &s
	}
	if v, ok := appSec["asset-dir"]; ok {
		s, err := parseTOMLString(v)
		if err != nil {
			return Raw{}, err
		}
		raw.App.AssetDir = &s
	}
	if v, ok := appSec["template-pack"]; ok {
		s, err := parseTOMLString(v)
		if err != nil {
			return Raw{}, err
		}
		raw.App.TemplatePack = &s
	}
	if aSec, ok := sections["apple"]; ok {
		ar := &applecfg.Raw{}
		if v, ok := aSec["development-team"]; ok {
			s, err := parseTOMLString(v)
			if err != nil {
				return Raw{}, err
			}
			ar.DevelopmentTeam = &s
		}
		if v, ok := aSec["project-dir"]; ok {
			s, err := parseTOMLString(v)
			if err != nil {
				return Raw{}, err
			}
			ar.ProjectDir = &s
		}
		if v, ok := aSec["ios-version"]; ok {
			s, err := parseTOMLString(v)
			if err != nil {
				return Raw{}, err
			}
			ar.IOSVersion = &s
		}
		if v, ok := aSec["bundle-version"]; ok {
			s, err := parseTOMLString(v)
			if err != nil {
				return Raw{}, err
			}
			ar.BundleVersion = &s
		}
		raw.Apple = ar
	}
	if adSec, ok := sections["android"]; ok {
		adr := &android.Raw{}
		if v, ok := adSec["project-dir"]; ok {
			s, err := parseTOMLString(v)
			if err != nil {
				return Raw{}, err
			}
			adr.ProjectDir = &s
		}
		if v, ok := adSec["min-sdk-version"]; ok {
			u, err := strconv.ParseUint(v, 10, 32)
			if err != nil {
				return Raw{}, err
			}
			u32 := uint32(u)
			adr.MinSDKVersion = &u32
		}
		if v, ok := adSec["no-default-features"]; ok {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return Raw{}, err
			}
			adr.NoDefaultFeatures = &b
		}
		raw.Android = adr
	}
	return raw, nil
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
