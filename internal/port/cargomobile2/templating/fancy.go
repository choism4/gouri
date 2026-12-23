// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/templating/fancy.rs.

package templating

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/cargomobile2/util/git"
)

// FancyPackParseErrorKind tags FancyPackParseError.
type FancyPackParseErrorKind int

const (
	FancyParseReadFailed FancyPackParseErrorKind = iota
	FancyParseInvalidTOML
	FancyParseNoHomeDir
	FancyParseBaseFailed
)

// FancyPackParseError mirrors cargo_mobile2::templating::FancyPackParseError.
type FancyPackParseError struct {
	Kind FancyPackParseErrorKind
	Path string
	Err  error
}

func (e *FancyPackParseError) Error() string {
	switch e.Kind {
	case FancyParseReadFailed:
		return fmt.Sprintf("Failed to read remote template pack spec %s: %v", e.Path, e.Err)
	case FancyParseInvalidTOML:
		return fmt.Sprintf("Failed to parse remote template pack spec %s: %v", e.Path, e.Err)
	case FancyParseNoHomeDir:
		return e.Err.Error()
	default:
		return fmt.Sprintf("Failed to lookup base template pack: %v", e.Err)
	}
}

func (e *FancyPackParseError) Unwrap() error { return e.Err }

// FancyPackResolveErrorKind tags FancyPackResolveError.
type FancyPackResolveErrorKind int

const (
	FancyResolveSubmoduleFailed FancyPackResolveErrorKind = iota
	FancyResolvePackNotFound
)

// FancyPackResolveError mirrors cargo_mobile2::templating::FancyPackResolveError.
type FancyPackResolveError struct {
	Kind FancyPackResolveErrorKind
	Path string
	Err  error
}

func (e *FancyPackResolveError) Error() string {
	if e.Kind == FancyResolveSubmoduleFailed {
		return fmt.Sprintf("Failed to initialize submodule: %v", e.Err)
	}
	return fmt.Sprintf("Template pack wasn't found at %s", e.Path)
}

func (e *FancyPackResolveError) Unwrap() error { return e.Err }

// FancyPack mirrors cargo_mobile2::templating::FancyPack.
type FancyPack struct {
	Path      string
	Base      *Pack
	Submodule *git.Submodule
}

// ParseFancyPack mirrors FancyPack::parse.
func ParseFancyPack(path string) (*FancyPack, error) {
	home, _ := util.HomeDir()
	return ParseFancyPackWithHome(path, home)
}

// ParseFancyPackWithHome parses a FancyPack TOML spec using an explicit home dir.
func ParseFancyPackWithHome(path, home string) (*FancyPack, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &FancyPackParseError{Kind: FancyParseReadFailed, Path: path, Err: err}
	}
	rawPathVal, baseVal, sub, err := parseFancyPackTOML(string(data))
	if err != nil {
		return nil, &FancyPackParseError{Kind: FancyParseInvalidTOML, Path: path, Err: err}
	}
	if rawPathVal == "" {
		return nil, &FancyPackParseError{Kind: FancyParseInvalidTOML, Path: path, Err: fmt.Errorf("missing field `path`")}
	}
	joined := rawPathVal
	if dir := filepath.Dir(path); dir != "." {
		joined = filepath.Join(dir, rawPathVal)
	}
	realPath, err := util.ExpandHome(joined, home)
	if err != nil {
		return nil, &FancyPackParseError{Kind: FancyParseNoHomeDir, Err: err}
	}
	var basePack *Pack
	if baseVal != nil {
		bp, err := Lookup(filepath.Dir(path), *baseVal)
		if err != nil {
			return nil, &FancyPackParseError{Kind: FancyParseBaseFailed, Err: err}
		}
		basePack = &bp
	}
	return &FancyPack{
		Path:      realPath,
		Base:      basePack,
		Submodule: sub,
	}, nil
}

// SubmodulePath mirrors FancyPack::submodule_path.
func (f *FancyPack) SubmodulePath() (string, bool) {
	if f.Submodule == nil {
		return "", false
	}
	return f.Submodule.Path, true
}

// Resolve mirrors FancyPack::resolve.
func (f *FancyPack) Resolve(g git.Git, submoduleCommit *string, goos string) ([]string, error) {
	if f.Submodule != nil {
		if err := f.Submodule.Init(g, submoduleCommit, goos); err != nil {
			return nil, &FancyPackResolveError{Kind: FancyResolveSubmoduleFailed, Err: err}
		}
	}
	if _, err := os.Stat(f.Path); err != nil {
		return nil, &FancyPackResolveError{Kind: FancyResolvePackNotFound, Path: f.Path}
	}
	var paths []string
	if f.Base != nil {
		var subCommit *string
		bSub, bOK := f.Base.SubmodulePath()
		fSub, fOK := f.SubmodulePath()
		if bOK == fOK && bSub == fSub {
			subCommit = submoduleCommit
		}
		bp, err := f.Base.Resolve(g, subCommit, goos)
		if err != nil {
			return nil, err
		}
		paths = append(paths, bp...)
	}
	paths = append(paths, f.Path)
	return paths, nil
}

func parseFancyPackTOML(src string) (pathVal string, baseVal *string, sub *git.Submodule, err error) {
	section := ""
	for lineNum, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			if section == "submodule" && sub == nil {
				sub = &git.Submodule{}
			}
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			return "", nil, nil, fmt.Errorf("line %d: expected key = value", lineNum+1)
		}
		key := strings.TrimSpace(line[:eq])
		val := stripInlineTOMLComment(strings.TrimSpace(line[eq+1:]))
		switch section {
		case "":
			s, err := parseTOMLStringValue(val)
			if err != nil {
				return "", nil, nil, fmt.Errorf("line %d (%s): %w", lineNum+1, key, err)
			}
			switch key {
			case "path":
				pathVal = s
			case "base":
				sv := s
				baseVal = &sv
			}
		case "submodule":
			switch key {
			case "name":
				s, err := parseTOMLStringValue(val)
				if err != nil {
					return "", nil, nil, fmt.Errorf("line %d (submodule.name): %w", lineNum+1, err)
				}
				sub.ExplicitName = &s
			case "remote":
				s, err := parseTOMLStringValue(val)
				if err != nil {
					return "", nil, nil, fmt.Errorf("line %d (submodule.remote): %w", lineNum+1, err)
				}
				sub.Remote = s
			case "path":
				s, err := parseTOMLStringValue(val)
				if err != nil {
					return "", nil, nil, fmt.Errorf("line %d (submodule.path): %w", lineNum+1, err)
				}
				sub.Path = s
			case "lfs":
				b, err := strconv.ParseBool(val)
				if err != nil {
					return "", nil, nil, fmt.Errorf("line %d (submodule.lfs): %w", lineNum+1, err)
				}
				sub.LFS = b
			}
		}
	}
	return pathVal, baseVal, sub, nil
}

func stripInlineTOMLComment(val string) string {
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

func parseTOMLStringValue(val string) (string, error) {
	if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
		return strconv.Unquote(val)
	}
	if len(val) >= 2 && val[0] == '\'' && val[len(val)-1] == '\'' {
		return val[1 : len(val)-1], nil
	}
	return "", fmt.Errorf("expected quoted string, got %q", val)
}
