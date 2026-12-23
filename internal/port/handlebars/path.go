// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/json/path.rs.

package handlebars

import (
	"unicode/utf8"
)

// PathSegKind identifies the kind of path segment.
type PathSegKind int

const (
	PathSegNamed PathSegKind = iota
	PathSegRoot
	PathSegLocal
	PathSegUp
)

// PathSeg mirrors handlebars::json::path::PathSeg.
type PathSeg struct {
	Kind PathSegKind
	Name string
}

// Path mirrors handlebars::json::path::Path.
type Path struct {
	IsLocal bool
	Level   int
	Name    string
	Segs    []PathSeg
	Raw     string
}

func newPath(raw string, segs []PathSeg) Path {
	if level, name, ok := getLocalPathAndLevel(segs); ok {
		return Path{
			IsLocal: true,
			Level:   level,
			Name:    name,
			Raw:     raw,
		}
	}
	return Path{
		IsLocal: false,
		Segs:    segs,
		Raw:     raw,
	}
}

func getLocalPathAndLevel(paths []PathSeg) (int, string, bool) {
	if len(paths) == 0 || paths[0].Kind != PathSegLocal {
		return 0, "", false
	}
	level := 0
	for {
		if level+1 >= len(paths) {
			return 0, "", false
		}
		if paths[level+1].Kind != PathSegUp {
			break
		}
		level++
	}
	if paths[level+1].Kind == PathSegNamed {
		return level, paths[level+1].Name, true
	}
	return 0, "", false
}

func isSymbolChar(r rune) bool {
	if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
		return true
	}
	if r == '-' || r == '_' || r == '$' {
		return true
	}
	return r >= 0x80 && r <= 0x10ffff
}

func isPathSep(b byte) bool {
	return b == '/' || b == '.'
}

// ParsePath parses a Handlebars JSON path according to grammar.pest `path_inline`.
func ParsePath(raw string) (Path, error) {
	segs, consumed, ok := parsePathPrefix(raw)
	if !ok || consumed != len(raw) {
		return Path{}, &RenderError{
			Kind:    ErrInvalidJSONPath,
			Message: "Invalid json path " + raw,
		}
	}
	return newPath(raw, segs), nil
}

// parsePathPrefix parses `path_inline` from the start of s.
// Returns segments, bytes consumed, and ok.
func parsePathPrefix(s string) ([]PathSeg, int, bool) {
	i := 0
	var segs []PathSeg

	// path_current = { "this" ~ path_sep | "./" }
	if len(s) >= 5 && s[:4] == "this" && isPathSep(s[4]) {
		i = 5
	} else if len(s) >= 2 && s[:2] == "./" {
		i = 2
	}

	// (path_root ~ path_sep)?
	if len(s[i:]) >= 6 && s[i:i+5] == "@root" && isPathSep(s[i+5]) {
		segs = append(segs, PathSeg{Kind: PathSegRoot})
		i += 6
	}

	// path_local?
	if i < len(s) && s[i] == '@' {
		segs = append(segs, PathSeg{Kind: PathSegLocal})
		i++
	}

	// (path_up ~ path_sep)*
	for len(s[i:]) >= 3 && s[i:i+2] == ".." && isPathSep(s[i+2]) {
		segs = append(segs, PathSeg{Kind: PathSegUp})
		i += 3
	}

	// path_item = { path_id | path_key }
	name, n, ok := parsePathItem(s[i:])
	if !ok {
		return nil, 0, false
	}
	if name != "this" {
		segs = append(segs, PathSeg{Kind: PathSegNamed, Name: name})
	}
	i += n

	// (path_sep ~ path_item)*
	for i < len(s) && isPathSep(s[i]) {
		nextName, m, ok := parsePathItem(s[i+1:])
		if !ok {
			break
		}
		if nextName != "this" {
			segs = append(segs, PathSeg{Kind: PathSegNamed, Name: nextName})
		}
		i += 1 + m
	}

	return segs, i, true
}

func parsePathItem(s string) (string, int, bool) {
	if s == "" {
		return "", 0, false
	}
	if s[0] == '[' {
		end := -1
		for i := 1; i < len(s); i++ {
			if s[i] == ']' {
				end = i
				break
			}
		}
		if end < 0 {
			return "", 0, false
		}
		return s[1:end], end + 1, true
	}
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !isSymbolChar(r) {
			break
		}
		i += size
	}
	if i == 0 {
		return "", 0, false
	}
	return s[:i], i, true
}

func mergeJSONPath(pathStack []string, relativePath []PathSeg) []string {
	for _, seg := range relativePath {
		if seg.Kind == PathSegNamed {
			pathStack = append(pathStack, seg.Name)
		}
	}
	return pathStack
}
