// Copyright The Rust Project Contributors
// SPDX-License-Identifier: MIT
// From library/std/src/path.rs and sys/path/windows_prefix.rs at 48a229cea.

// Package rustpath applies Rust path semantics independently of the host OS.
// All arguments are byte strings. No operation consults the process directory.
package rustpath

import (
	"encoding/binary"
	"hash"
	"math/bits"
	"strings"
)

type System uint8

const (
	Unix System = iota
	Windows
)

func (s System) Separator() string {
	if s == Windows {
		return "\\"
	}
	return "/"
}
func (s System) sep(b byte) bool { return b == '/' || s == Windows && b == '\\' }

type PrefixKind uint8

// Rust discriminant order matters to Hash.
const (
	Verbatim PrefixKind = iota
	VerbatimUNC
	VerbatimDisk
	DeviceNS
	UNC
	Disk
	NoPrefix
)

type Prefix struct {
	Kind PrefixKind
	// Raw preserves separators and case. Name is the normalized drive,
	// server, device or verbatim name, as appropriate.
	Raw, Name, Share string
}

func (p Prefix) IsVerbatim() bool { return p.Kind <= VerbatimDisk }
func (p Prefix) implicit() bool   { return p.Kind != NoPrefix && p.Kind != Disk }
func drive(p string) bool         { return len(p) >= 2 && p[1] == ':' && p[0]|32 >= 'a' && p[0]|32 <= 'z' }
func split(p, seps string) (string, string) {
	if i := strings.IndexAny(p, seps); i >= 0 {
		return p[:i], p[i+1:]
	}
	return p, ""
}
func (s System) Prefix(p string) Prefix {
	none := Prefix{Kind: NoPrefix}
	if s != Windows {
		return none
	}
	if drive(p) {
		return Prefix{Disk, p[:2], strings.ToUpper(p[:1]), ""}
	}
	probe := strings.ReplaceAll(p[:min(len(p), 8)], "/", "\\")
	if !strings.HasPrefix(probe, "\\\\") {
		return none
	}
	network := func(k PrefixKind, skip int, seps string) Prefix {
		server, tail := split(p[skip:], seps)
		share, _ := split(tail, seps)
		if k == UNC && (server == "" || share == "") {
			return none
		}
		end := skip + len(server)
		if share != "" {
			end += 1 + len(share)
		}
		return Prefix{k, p[:end], server, share}
	}
	switch {
	case strings.HasPrefix(p, "\\\\?\\"):
		if strings.HasPrefix(probe, "\\\\?\\UNC\\") {
			return network(VerbatimUNC, 8, "\\")
		}
		if drive(p[4:]) && (len(p) == 6 || s.sep(p[6])) {
			return Prefix{VerbatimDisk, p[:6], strings.ToUpper(p[4:5]), ""}
		}
		x, _ := split(p[4:], "\\")
		return Prefix{Verbatim, p[:4+len(x)], x, ""}
	case strings.HasPrefix(probe, "\\\\.\\"):
		x, _ := split(p[4:], "\\/")
		return Prefix{DeviceNS, p[:4+len(x)], x, ""}
	default:
		return network(UNC, 2, "\\/")
	}
}

type Kind uint8

const (
	PrefixComponent Kind = iota
	RootDir
	CurDir
	ParentDir
	Normal
)

type Component struct {
	Kind   Kind
	Text   string
	Prefix Prefix
}

func (c Component) Equal(d Component) bool {
	if c.Kind != d.Kind {
		return false
	}
	if c.Kind != PrefixComponent {
		return c.Text == d.Text
	}
	a, b := c.Prefix, d.Prefix
	return a.Kind == b.Kind && a.Name == b.Name && a.Share == b.Share
}

type part struct {
	Component
	start, end int
}

// Components retains byte boundaries for Path, Parent and StripPrefix.
// A root implied by a UNC share consumes zero bytes.
type Components struct {
	raw string
	// A leading dot after a drive is retained by len_before_body, but
	// StartDir emits no CurDir when there is a prefix.
	driveDot int
	lo, hi   int  // normalized byte range returned by as_path
	done     bool // front and back states crossed
	parts    []part
}

func (s System) Components(p string) Components {
	it := Components{raw: p}
	pref := s.Prefix(p)
	i := len(pref.Raw)
	if pref.Kind == Disk && i < len(p) && p[i] == '.' && (i+1 == len(p) || s.sep(p[i+1])) {
		it.driveDot = i + 1
	}
	if i > 0 {
		it.parts = append(it.parts, part{Component{PrefixComponent, pref.Raw, pref}, 0, i})
	}
	sep := func(b byte) bool {
		if pref.IsVerbatim() {
			return b == '\\'
		}
		return s.sep(b)
	}
	add := func(k Kind, text string, a, b int) {
		it.parts = append(it.parts, part{Component{Kind: k, Text: text}, a, b})
	}
	if i < len(p) && s.sep(p[i]) {
		add(RootDir, s.Separator(), i, i+1)
		i++
	} else if pref.implicit() && !pref.IsVerbatim() {
		add(RootDir, s.Separator(), i, i)
	}
	for i < len(p) {
		start := i
		for i < len(p) && !sep(p[i]) {
			i++
		}
		text := p[start:i]
		switch text {
		case "":
		case ".":
			if start == 0 || pref.IsVerbatim() {
				add(CurDir, text, start, i)
			}
		case "..":
			add(ParentDir, text, start, i)
		default:
			add(Normal, text, start, i)
		}
		i++
	}
	it.trimBack()
	return it
}

// The initial dot of a drive-relative path belongs to the StartDir
// region. Rust trims skipped body components only beyond that region.
func (it *Components) trimBack() {
	it.hi = max(it.lo, it.driveDot)
	if n := len(it.parts); n > 0 {
		it.hi = max(it.hi, it.parts[n-1].end)
	}
}

func (it *Components) Next() (Component, bool) {
	if it.done {
		return Component{}, false
	}
	if len(it.parts) == 0 {
		// A forward scan skips any remaining dot (e.g. after C:).
		it.lo = it.hi
		it.done = true
		return Component{}, false
	}
	v := it.parts[0]
	it.parts = it.parts[1:]
	if v.Kind == PrefixComponent {
		// StartDir has not been visited yet. Keep C:.'s dot visible.
		it.lo = v.end
	} else {
		it.lo = it.hi
		if len(it.parts) > 0 {
			it.lo = it.parts[0].start
		}
	}
	return v.Component, true
}
func (it *Components) NextBack() (Component, bool) {
	n := len(it.parts)
	if it.done || n == 0 {
		it.done = true
		return Component{}, false
	}
	v := it.parts[n-1]
	it.parts = it.parts[:n-1]
	if v.Kind == PrefixComponent {
		// State::Prefix returns the residual bytes without consuming them.
		v.Text = it.Path()
		v.Prefix.Raw = v.Text
		it.done = true
	} else {
		it.trimBack()
	}
	return v.Component, true
}
func (it Components) Path() string { return it.raw[it.lo:it.hi] }
func (s System) HasRoot(p string) bool {
	pr := s.Prefix(p)
	i := len(pr.Raw)
	return pr.implicit() || i < len(p) && s.sep(p[i])
}
func (s System) IsAbsolute(p string) bool {
	return s.HasRoot(p) && (s == Unix || s.Prefix(p).Kind != NoPrefix)
}

func (s System) Push(base *string, path string) {
	left := *base
	prefix := s.Prefix(left)
	switch {
	case s.IsAbsolute(path) || s.Prefix(path).Kind != NoPrefix:
		*base = path
		return
	case prefix.IsVerbatim() && path != "":
		parts := s.Components(left).parts
		for _, c := range s.Components(path).parts {
			switch c.Kind {
			case RootDir:
				parts = append(parts[:1], c)
			case CurDir:
			case ParentDir:
				if parts[len(parts)-1].Kind == Normal {
					parts = parts[:len(parts)-1]
				}
			default:
				parts = append(parts, c)
			}
		}
		var b strings.Builder
		need := false
		for _, c := range parts {
			if need && c.Kind != RootDir {
				b.WriteString(s.Separator())
			}
			b.WriteString(c.Text)
			need = c.Kind != RootDir && (c.Kind != PrefixComponent || c.Prefix.Kind != Disk)
		}
		*base = b.String()
		return
	case s.HasRoot(path):
		left = prefix.Raw
	case left != "" && !s.sep(left[len(left)-1]) && !(prefix.Kind == Disk && len(left) == 2):
		left += s.Separator()
	}
	*base = left + path
}
func (s System) Join(base, tail string) string { s.Push(&base, tail); return base }
func (s System) Parent(p string) (string, bool) {
	it := s.Components(p)
	c, ok := it.NextBack()
	if !ok || c.Kind <= RootDir {
		return "", false
	}
	return it.Path(), true
}
func (s System) Pop(p *string) bool {
	v, ok := s.Parent(*p)
	if ok {
		*p = v
	}
	return ok
}
func (s System) Ancestors(p string) []string {
	out := []string{p}
	it := s.Components(p)
	for {
		c, ok := it.NextBack()
		if !ok || c.Kind <= RootDir {
			return out
		}
		out = append(out, it.Path())
	}
}
func (s System) FileName(p string) (string, bool) {
	it := s.Components(p)
	c, ok := it.NextBack()
	if !ok || c.Kind != Normal {
		return "", false
	}
	return c.Text, true
}
func (s System) SetFileName(p *string, name string) {
	if _, ok := s.FileName(*p); ok {
		s.Pop(p)
	}
	s.Push(p, name)
}
func stem(n string) int {
	if i := strings.LastIndexByte(n, '.'); i > 0 {
		return i
	}
	return len(n)
}
func (s System) FileStem(p string) (string, bool) { n, ok := s.FileName(p); return n[:stem(n)], ok }
func (s System) Extension(p string) (string, bool) {
	n, _ := s.FileName(p)
	i := stem(n)
	if i == len(n) {
		return "", false
	}
	return n[i+1:], true
}
func (s System) SetExtension(p *string, ext string) bool {
	for i := 0; i < len(ext); i++ {
		if s.sep(ext[i]) {
			panic("extension cannot contain path separators")
		}
	}
	parts := s.Components(*p).parts
	if len(parts) == 0 || parts[len(parts)-1].Kind != Normal {
		return false
	}
	last := parts[len(parts)-1]
	*p = (*p)[:last.start+stem(last.Text)]
	if ext != "" {
		*p += "." + ext
	}
	return true
}
func (s System) StripPrefix(p, base string) (string, bool) {
	it := s.Components(p)
	for _, x := range s.Components(base).parts {
		c, ok := it.Next()
		if !ok || !x.Equal(c) {
			return "", false
		}
	}
	return it.Path(), true
}
func (s System) StartsWith(p, base string) bool { _, ok := s.StripPrefix(p, base); return ok }
func (s System) EndsWith(p, end string) bool {
	a, b := s.Components(p), s.Components(end)
	for {
		d, ok := b.NextBack()
		if !ok {
			return true
		}
		c, ok := a.NextBack()
		if !ok || !c.Equal(d) {
			return false
		}
	}
}
func (s System) Equal(a, b string) bool {
	x, y := s.Components(a), s.Components(b)
	if len(x.parts) != len(y.parts) {
		return false
	}
	for i, c := range x.parts {
		if !c.Equal(y.parts[i].Component) {
			return false
		}
	}
	return true
}

// ComponentKey returns a Go map key with the equality of a Rust Path.
// The result is opaque. In particular it is not a path to pass to the OS.
func (s System) ComponentKey(p string) string {
	out := make([]byte, 0, len(p)+16)
	add := func(v string) {
		out = binary.AppendUvarint(out, uint64(len(v)))
		out = append(out, v...)
	}
	for _, c := range s.Components(p).parts {
		out = append(out, byte(c.Kind))
		if c.Kind == PrefixComponent {
			out = append(out, byte(c.Prefix.Kind))
			add(c.Prefix.Name)
			add(c.Prefix.Share)
		} else {
			add(c.Text)
		}
	}
	return string(out)
}

// Hash feeds Rust's 64-bit little-endian Path::hash stream into h.
// The caller chooses the algorithm, as with Rust's Hasher.
func (s System) Hash(p string, h hash.Hash) {
	word := func(n uint64) { var b [8]byte; binary.LittleEndian.PutUint64(b[:], n); h.Write(b[:]) }
	osstr := func(v string) { word(uint64(len(v))); h.Write([]byte(v)) }
	pre := s.Prefix(p)
	if pre.Kind != NoPrefix {
		word(uint64(pre.Kind))
		switch pre.Kind {
		case Disk, VerbatimDisk:
			h.Write([]byte(pre.Name))
		case UNC, VerbatimUNC:
			osstr(pre.Name)
			osstr(pre.Share)
		default:
			osstr(pre.Name)
		}
	}
	var chunks uint64
	p = p[len(pre.Raw):]
	start := 0
	emit := func(v string) {
		h.Write([]byte(v))
		chunks = bits.RotateLeft64(chunks+uint64(len(v)), -2)
	}
	for i := 0; i < len(p); i++ {
		if !s.sep(p[i]) || (pre.IsVerbatim() && p[i] == '/') {
			continue
		}
		if i > start {
			emit(p[start:i])
		}
		start = i + 1
		if !pre.IsVerbatim() && start < len(p) && p[start] == '.' && (start+1 == len(p) || s.sep(p[start+1])) {
			start++
		}
	}
	if start < len(p) {
		emit(p[start:])
	}
	word(chunks)
}
