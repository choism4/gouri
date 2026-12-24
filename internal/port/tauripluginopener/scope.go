// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/scope.rs.

package tauripluginopener

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// Entry mirrors scope::Entry.
type Entry struct {
	IsURL bool
	URL   *globPattern
	Path  *string
	App   Application
}

type globPattern struct {
	raw string
	re  *regexp.Regexp
}

// compileGlobPattern mirrors glob::Pattern::new (matching *, ?, and [...] against full string).
func compileGlobPattern(pat string) (*globPattern, error) {
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(pat); i++ {
		switch pat[i] {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteByte('.')
		case '[':
			end := strings.IndexByte(pat[i+1:], ']')
			if end < 0 {
				return nil, fmt.Errorf("Pattern syntax error: unclosed character class")
			}
			cls := pat[i+1 : i+1+end]
			b.WriteByte('[')
			if strings.HasPrefix(cls, "!") {
				b.WriteByte('^')
				cls = cls[1:]
			}
			b.WriteString(cls)
			b.WriteByte(']')
			i += end + 1
		default:
			b.WriteString(regexp.QuoteMeta(string(pat[i])))
		}
	}
	b.WriteByte('$')
	re, err := regexp.Compile("(?s)" + b.String())
	if err != nil {
		return nil, err
	}
	return &globPattern{raw: pat, re: re}, nil
}

func (g *globPattern) matches(s string) bool {
	return g != nil && g.re.MatchString(s)
}

// DecodeScopeEntry mirrors ScopeObject::deserialize for opener::scope::Entry.
func DecodeScopeEntry(app *tauri.AppHandle) func(acl.Value) (Entry, error) {
	return func(val acl.Value) (Entry, error) {
		raw, err := json.Marshal(val)
		if err != nil {
			return Entry{}, err
		}
		var m struct {
			URL  *string     `json:"url"`
			Path *string     `json:"path"`
			App  Application `json:"app"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return Entry{}, err
		}
		if m.URL != nil {
			pat, err := compileGlobPattern(*m.URL)
			if err != nil {
				return Entry{}, err
			}
			return Entry{IsURL: true, URL: pat, App: m.App}, nil
		}
		if m.Path != nil {
			var resolved *string
			if app != nil {
				cfg := app.Config()
				name := ""
				if cfg.ProductName != nil {
					name = *cfg.ProductName
				}
				parsed, err := path.NewPathResolver(cfg.Identifier, name).Parse(*m.Path)
				if err != nil {
					var te *tauri.Error
					if errors.As(err, &te) && te.Kind == tauri.ErrKindUnknownPath {
						resolved = nil
					} else {
						return Entry{}, err
					}
				} else {
					resolved = &parsed
				}
			} else {
				p := *m.Path
				resolved = &p
			}
			return Entry{IsURL: false, Path: resolved, App: m.App}, nil
		}
		return Entry{}, fmt.Errorf("data did not match any variant of untagged enum EntryRaw")
	}
}

func (e Entry) matchesURL(u string, with *string) bool {
	if !e.IsURL {
		return false
	}
	return e.URL.matches(u) && e.App.matches(with)
}

func (e Entry) matchesPathProgram(with *string) bool {
	if e.IsURL {
		return false
	}
	return e.App.matches(with)
}

// Scope mirrors opener::scope::Scope.
type Scope struct {
	Allowed                  []Entry
	Denied                   []Entry
	RequireLiteralLeadingDot *bool
}

// IsURLAllowed mirrors Scope::is_url_allowed.
func (s Scope) IsURLAllowed(url string, with *string) bool {
	for _, e := range s.Denied {
		if e.matchesURL(url, with) {
			return false
		}
	}
	for _, e := range s.Allowed {
		if e.matchesURL(url, with) {
			return true
		}
	}
	return false
}

type fsScopeConfig struct {
	allow                    []string
	deny                     []string
	requireLiteralLeadingDot *bool
}

func (c fsScopeConfig) AllowedPaths() []string          { return c.allow }
func (c fsScopeConfig) ForbiddenPaths() []string        { return c.deny }
func (c fsScopeConfig) RequireLiteralLeadingDot() *bool { return c.requireLiteralLeadingDot }

// IsPathAllowed mirrors Scope::is_path_allowed.
func (s Scope) IsPathAllowed(app *tauri.AppHandle, p string, with *string) (bool, error) {
	var allow, deny []string
	for _, e := range s.Allowed {
		if !e.IsURL && e.Path != nil {
			allow = append(allow, *e.Path)
		}
	}
	for _, e := range s.Denied {
		if !e.IsURL && e.Path != nil {
			deny = append(deny, *e.Path)
		}
	}
	var parser scope.PathParser
	if app != nil {
		cfg := app.Config()
		name := ""
		if cfg.ProductName != nil {
			name = *cfg.ProductName
		}
		parser = path.NewPathResolver(cfg.Identifier, name)
	} else {
		parser = path.NewPathResolver("", "")
	}
	fsScope, err := scope.New(parser, fsScopeConfig{
		allow:                    allow,
		deny:                     deny,
		requireLiteralLeadingDot: s.RequireLiteralLeadingDot,
	})
	if err != nil {
		return false, err
	}
	if !fsScope.IsAllowed(p) {
		return false, nil
	}
	for _, e := range s.Allowed {
		if e.matchesPathProgram(with) {
			return true, nil
		}
	}
	return false, nil
}
