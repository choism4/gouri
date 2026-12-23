// Copyright The Rust Project Developers
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from Rust 1.90.0, library/std/src/path.rs and
// library/std/src/sys/path/windows_prefix.rs: component iteration, parent,
// file_name, extension, push and pop.

// Package rustpath is Rust's std::path. path/filepath cleans "." and ".." and
// turns an empty parent into ".", which std::path does not. The rules of both
// systems are available everywhere, so either can be tested on any host.
package rustpath

import (
	"bytes"
	"strings"
)

// Style selects the path syntax.
type Style bool

// The two syntaxes of std::path.
const (
	Unix    Style = false
	Windows Style = true
)

// Separator is MAIN_SEPARATOR.
func (s Style) Separator() string {
	if s == Windows {
		return `\`
	}
	return "/"
}

func (s Style) isSep(b byte) bool { return b == '/' || (s == Windows && b == '\\') }

// ComponentKind tells the kinds of Component apart.
type ComponentKind uint8

// The variants of std::path::Component.
const (
	Prefix ComponentKind = iota + 1
	RootDir
	CurDir
	ParentDir
	Normal
)

// Component is one part of a path. Text is its as_os_str.
type Component struct {
	Kind ComponentKind
	Text string
}

type prefixKind uint8

const (
	noPrefix prefixKind = iota
	verbatim
	verbatimUNC
	verbatimDisk
	deviceNS
	unc
	disk
)

type prefix struct {
	kind prefixKind
	len  int
}

func (p prefix) isVerbatim() bool {
	return p.kind == verbatim || p.kind == verbatimUNC || p.kind == verbatimDisk
}

func (p prefix) isDrive() bool { return p.kind == disk }

func (p prefix) hasImplicitRoot() bool { return p.kind != noPrefix && !p.isDrive() }

func parsePrefix(style Style, path string) prefix {
	if style != Windows {
		return prefix{}
	}
	head := []byte(path[:min(8, len(path))])
	head = bytes.ReplaceAll(head, []byte("/"), []byte(`\`))
	pairLen := func(x, y string) int {
		if y == "" {
			return len(x)
		}
		return len(x) + 1 + len(y)
	}
	switch {
	// The meaning of verbatim paths can change when they use a different separator.
	case bytes.HasPrefix(head, []byte(`\\?\`)) && !strings.Contains(path[:4], "/"):
		if bytes.HasPrefix(head[4:], []byte(`UNC\`)) {
			server, rest := nextPrefixComponent(path[8:], true)
			share, _ := nextPrefixComponent(rest, true)
			return prefix{verbatimUNC, 8 + pairLen(server, share)}
		}
		rest := path[4:]
		if (len(rest) == 2 || (len(rest) > 2 && style.isSep(rest[2]))) && hasDrive(rest) {
			return prefix{verbatimDisk, 6}
		}
		name, _ := nextPrefixComponent(rest, true)
		return prefix{verbatim, 4 + len(name)}
	case bytes.HasPrefix(head, []byte(`\\.\`)):
		name, _ := nextPrefixComponent(path[4:], false)
		return prefix{deviceNS, 4 + len(name)}
	case bytes.HasPrefix(head, []byte(`\\`)):
		server, rest := nextPrefixComponent(path[2:], false)
		share, _ := nextPrefixComponent(rest, false)
		if server == "" || share == "" {
			return prefix{}
		}
		return prefix{unc, 2 + pairLen(server, share)}
	case hasDrive(path):
		return prefix{disk, 2}
	}
	return prefix{}
}

func hasDrive(path string) bool {
	return len(path) >= 2 && path[1] == ':' && (path[0]|0x20 >= 'a' && path[0]|0x20 <= 'z')
}

func nextPrefixComponent(path string, verbatim bool) (string, string) {
	seps := `\/`
	if verbatim {
		seps = `\`
	}
	if i := strings.IndexAny(path, seps); i >= 0 {
		return path[:i], path[i+1:]
	}
	return path, ""
}

type state uint8

const (
	statePrefix state = iota
	stateStartDir
	stateBody
	stateDone
)

// Components iterates over the parts of a path from both ends.
type Components struct {
	style           Style
	path            string
	prefix          prefix
	hasPhysicalRoot bool
	front, back     state
}

// NewComponents is Path::components.
func NewComponents(style Style, path string) *Components {
	p := parsePrefix(style, path)
	rest := path[p.len:]
	return &Components{
		style:           style,
		path:            path,
		prefix:          p,
		hasPhysicalRoot: rest != "" && style.isSep(rest[0]),
		front:           statePrefix,
		back:            stateBody,
	}
}

func (c *Components) prefixRemaining() int {
	if c.front == statePrefix {
		return c.prefix.len
	}
	return 0
}

// lenBeforeBody is how much of the path before its body is left.
func (c *Components) lenBeforeBody() int {
	n := c.prefixRemaining()
	if c.front <= stateStartDir && c.hasPhysicalRoot {
		n++
	}
	if c.front <= stateStartDir && c.includeCurDir() {
		n++
	}
	return n
}

func (c *Components) finished() bool {
	return c.front == stateDone || c.back == stateDone || c.front > c.back
}

func (c *Components) isSep(b byte) bool {
	if c.prefix.isVerbatim() {
		return b == '\\'
	}
	return c.style.isSep(b)
}

// AsPath returns the part of the path that has not been iterated.
func (c *Components) AsPath() string {
	rest := *c
	if rest.front == stateBody {
		rest.trimLeft()
	}
	if rest.back == stateBody {
		rest.trimRight()
	}
	return rest.path
}

func (c *Components) hasRoot() bool { return c.hasPhysicalRoot || c.prefix.hasImplicitRoot() }

// includeCurDir reports whether the normalized path has a leading ".".
func (c *Components) includeCurDir() bool {
	if c.hasRoot() {
		return false
	}
	rest := c.path[c.prefixRemaining():]
	return rest == "." || (len(rest) > 1 && rest[0] == '.' && c.isSep(rest[1]))
}

func (c *Components) parseSingle(comp string) (Component, bool) {
	switch comp {
	case ".":
		// Normalized away, except at the beginning; see includeCurDir.
		return Component{CurDir, "."}, c.prefix.isVerbatim()
	case "..":
		return Component{ParentDir, ".."}, true
	case "":
		return Component{}, false
	}
	return Component{Normal, comp}, true
}

func (c *Components) parseNext() (int, Component, bool) {
	for i := 0; i < len(c.path); i++ {
		if c.isSep(c.path[i]) {
			comp, ok := c.parseSingle(c.path[:i])
			return i + 1, comp, ok
		}
	}
	comp, ok := c.parseSingle(c.path)
	return len(c.path), comp, ok
}

func (c *Components) parseNextBack() (int, Component, bool) {
	start := c.lenBeforeBody()
	for i := len(c.path) - 1; i >= start; i-- {
		if c.isSep(c.path[i]) {
			comp, ok := c.parseSingle(c.path[i+1:])
			return len(c.path) - i, comp, ok
		}
	}
	comp, ok := c.parseSingle(c.path[start:])
	return len(c.path) - start, comp, ok
}

func (c *Components) trimLeft() {
	for c.path != "" {
		size, _, ok := c.parseNext()
		if ok {
			return
		}
		c.path = c.path[size:]
	}
}

func (c *Components) trimRight() {
	for len(c.path) > c.lenBeforeBody() {
		size, _, ok := c.parseNextBack()
		if ok {
			return
		}
		c.path = c.path[:len(c.path)-size]
	}
}

func (c *Components) rootDir() Component { return Component{RootDir, c.style.Separator()} }

// Next returns the next component from the front.
func (c *Components) Next() (Component, bool) {
	for !c.finished() {
		switch c.front {
		case statePrefix:
			c.front = stateStartDir
			if n := c.prefix.len; n > 0 {
				raw := c.path[:n]
				c.path = c.path[n:]
				return Component{Prefix, raw}, true
			}
		case stateStartDir:
			c.front = stateBody
			switch {
			case c.hasPhysicalRoot:
				c.path = c.path[1:]
				return c.rootDir(), true
			case c.prefix.kind != noPrefix:
				if c.prefix.hasImplicitRoot() && !c.prefix.isVerbatim() {
					return c.rootDir(), true
				}
			case c.includeCurDir():
				c.path = c.path[1:]
				return Component{CurDir, "."}, true
			}
		case stateBody:
			if c.path == "" {
				c.front = stateDone
				continue
			}
			size, comp, ok := c.parseNext()
			c.path = c.path[size:]
			if ok {
				return comp, true
			}
		}
	}
	return Component{}, false
}

// NextBack returns the next component from the back.
func (c *Components) NextBack() (Component, bool) {
	for !c.finished() {
		switch c.back {
		case stateBody:
			if len(c.path) <= c.lenBeforeBody() {
				c.back = stateStartDir
				continue
			}
			size, comp, ok := c.parseNextBack()
			c.path = c.path[:len(c.path)-size]
			if ok {
				return comp, true
			}
		case stateStartDir:
			c.back = statePrefix
			switch {
			case c.hasPhysicalRoot:
				c.path = c.path[:len(c.path)-1]
				return c.rootDir(), true
			case c.prefix.kind != noPrefix:
				if c.prefix.hasImplicitRoot() && !c.prefix.isVerbatim() {
					return c.rootDir(), true
				}
			case c.includeCurDir():
				c.path = c.path[:len(c.path)-1]
				return Component{CurDir, "."}, true
			}
		case statePrefix:
			c.back = stateDone
			if c.prefix.len > 0 {
				return Component{Prefix, c.path}, true
			}
			return Component{}, false
		}
	}
	return Component{}, false
}

func (c *Components) collect() []Component {
	var out []Component
	for {
		comp, ok := c.Next()
		if !ok {
			return out
		}
		out = append(out, comp)
	}
}

// Parent is Path::parent: false for a root, a prefix and the empty path, and the
// empty string for a single relative component.
func Parent(style Style, path string) (string, bool) {
	comps := NewComponents(style, path)
	last, ok := comps.NextBack()
	if !ok || last.Kind == RootDir || last.Kind == Prefix {
		return "", false
	}
	return comps.AsPath(), true
}

// FileName is Path::file_name: false when the path ends in "..", or is a root.
func FileName(style Style, path string) (string, bool) {
	last, ok := NewComponents(style, path).NextBack()
	if !ok || last.Kind != Normal {
		return "", false
	}
	return last.Text, true
}

// Extension is Path::extension.
func Extension(style Style, path string) (string, bool) {
	name, ok := FileName(style, path)
	if !ok {
		return "", false
	}
	i := strings.LastIndexByte(name, '.')
	if i <= 0 {
		return "", false
	}
	return name[i+1:], true
}

func fileStem(style Style, path string) (string, bool) {
	name, ok := FileName(style, path)
	if !ok {
		return "", false
	}
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		return name[:i], true
	}
	return name, true
}

// IsAbsolute is Path::is_absolute.
func IsAbsolute(style Style, path string) bool {
	c := NewComponents(style, path)
	return c.hasRoot() && (style == Unix || c.prefix.kind != noPrefix)
}

// Push is PathBuf::push: an absolute path replaces buf.
func Push(style Style, buf, path string) string {
	needSep := buf != "" && !style.isSep(buf[len(buf)-1])
	comps := NewComponents(style, buf)
	// in the special case of `C:` on Windows, do *not* add a separator
	if comps.prefix.isDrive() && comps.prefix.len == len(buf) {
		needSep = false
	}
	other := NewComponents(style, path)

	switch {
	case IsAbsolute(style, path) || other.prefix.kind != noPrefix:
		// absolute `path` replaces `self`
		return path
	case comps.prefix.isVerbatim() && path != "":
		// verbatim paths need . and .. removed
		return pushVerbatim(style, comps, other)
	case other.hasRoot():
		// `path` has a root but no prefix, e.g., `\windows` (Windows only)
		return buf[:comps.prefix.len] + path
	case needSep:
		return buf + style.Separator() + path
	}
	return buf + path
}

func pushVerbatim(style Style, comps, other *Components) string {
	drive := comps.prefix.isDrive()
	parts := comps.collect()
	for _, c := range other.collect() {
		switch c.Kind {
		case RootDir:
			parts = append(parts[:1], c)
		case CurDir:
		case ParentDir:
			if n := len(parts); n > 0 && parts[n-1].Kind == Normal {
				parts = parts[:n-1]
			}
		default:
			parts = append(parts, c)
		}
	}
	var b strings.Builder
	needSep := false
	for _, c := range parts {
		if needSep && c.Kind != RootDir {
			b.WriteString(style.Separator())
		}
		b.WriteString(c.Text)
		switch c.Kind {
		case RootDir:
			needSep = false
		case Prefix:
			needSep = !drive && c.Text != ""
		default:
			needSep = true
		}
	}
	return b.String()
}

// Pop is PathBuf::pop: without a parent buf stays as it is.
func Pop(style Style, buf string) string {
	if parent, ok := Parent(style, buf); ok {
		return parent
	}
	return buf
}
