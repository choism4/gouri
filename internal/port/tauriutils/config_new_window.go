// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.11.1 src/config.rs and src/url.rs.

package tauriutils

import (
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/port/glob"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/urlpattern"
)

// OnNewWindow mirrors the internally tagged enum. A nil URLs slice means
// unrestricted, while an explicit empty list permits no initial URL.
type OnNewWindow struct {
	Action string
	URLs   []string
}

const (
	NewWindowDeny         = "deny"
	NewWindowAllowDefault = "allowDefault"
	NewWindowAllowTauri   = "allowTauriWindow"
)

func decodeOnNewWindow(v any) (out OnNewWindow, err error) {
	var tag any
	var rest []any
	obj, object := asRawObject(v)
	if object {
		seen := false
		for _, p := range obj.Pairs {
			if p.Key == "action" {
				if seen {
					return out, fmt.Errorf("duplicate field `action`")
				}
				seen, tag = true, p.Val
			}
		}
		if !seen {
			return out, fmt.Errorf("missing field `action`")
		}
	} else if items, ok := v.([]any); ok {
		if len(items) == 0 {
			return out, fmt.Errorf("missing field `action`")
		}
		tag, rest = items[0], items[1:]
	} else {
		return out, fmt.Errorf("invalid type: %s, expected internally tagged enum OnNewWindow", serdeTypeName(v))
	}
	action, ok := tag.(string)
	if !ok {
		return out, fmt.Errorf("invalid type: %s, expected variant identifier", serdeTypeName(tag))
	}
	out.Action = action
	switch action {
	case NewWindowDeny:
		if len(rest) != 0 {
			return out, fmt.Errorf("invalid length %d, expected 0 elements in sequence", len(rest))
		}
		return out, nil
	case NewWindowAllowDefault, NewWindowAllowTauri:
	default:
		return out, fmt.Errorf("unknown variant `%s`, expected one of `allowDefault`, `allowTauriWindow`, `deny`", action)
	}
	if object {
		seen := false
		for _, p := range obj.Pairs {
			switch p.Key {
			case "action":
			case "urls":
				if seen {
					return out, fmt.Errorf("duplicate field `urls`")
				}
				seen = true
				if p.Val != nil {
					out.URLs, err = serdeExpectStringSlice(p.Val)
					if err != nil {
						return out, err
					}
				}
			default:
				return out, fmt.Errorf("unknown field `%s`, expected `urls`", p.Key)
			}
		}
	} else {
		if len(rest) == 0 {
			name := "AllowDefault"
			if action == NewWindowAllowTauri {
				name = "AllowTauriWindow"
			}
			return out, fmt.Errorf("invalid length 0, expected struct variant OnNewWindow::%s with 1 element", name)
		}
		if rest[0] != nil {
			out.URLs, err = serdeExpectStringSlice(rest[0])
		}
		if err == nil && len(rest) > 1 {
			return out, fmt.Errorf("invalid length %d, expected 1 element in sequence", len(rest))
		}
	}
	return out, err
}

func (o OnNewWindow) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeFieldPrefix(&first, "action")
	j.writeString(o.Action)
	if o.Action != NewWindowDeny {
		j.writeFieldPrefix(&first, "urls")
		if o.URLs == nil {
			j.writeRaw("null")
		} else {
			j.writeStringSlice(o.URLs)
		}
	}
	j.writeByte('}')
}

// URLMatcher returns the compiled initial URL constraint, or nil if no
// constraint was configured. The imported Cargo feature chooses the syntax.
func (o OnNewWindow) URLMatcher(useURLPattern bool) (func(*url.URL) bool, error) {
	if o.URLs == nil {
		return nil, nil
	}
	match := make([]func(*url.URL) bool, 0, len(o.URLs))
	for _, raw := range o.URLs {
		f, err := compileWindowScope(raw, useURLPattern)
		if err != nil {
			return nil, fmt.Errorf("invalid URL scope `%s`: %w", raw, err)
		}
		match = append(match, f)
	}
	return func(u *url.URL) bool {
		if u == nil {
			return false
		}
		for _, f := range match {
			if f(u) {
				return true
			}
		}
		return false
	}, nil
}

func compileWindowScope(raw string, useURLPattern bool) (func(*url.URL) bool, error) {
	if useURLPattern {
		pattern, err := urlpattern.ParseRemoteURLPattern(raw)
		if err != nil {
			return nil, err
		}
		return pattern.TestURL, nil
	}
	if _, rest, ok := strings.Cut(raw, "://"); ok && !strings.Contains(rest, "/") {
		raw += "/**"
	}
	pattern, err := glob.New(raw)
	if err != nil {
		return nil, err
	}
	return func(u *url.URL) bool {
		target := *u
		_ = target.SetUsername("")
		_ = target.SetPassword("", false)
		return pattern.MatchesWith(target.AsStr(), glob.MatchOptions{CaseSensitive: true, RequireLiteralSeparator: true})
	}, nil
}
