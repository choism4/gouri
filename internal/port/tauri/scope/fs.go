// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/scope/fs.rs.

package scope

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/glob"
)

// FsScopeConfig abstracts tauri_utils::config::FsScope so this package does not
// depend directly on the config translation package.
type FsScopeConfig interface {
	AllowedPaths() []string
	ForbiddenPaths() []string
	RequireLiteralLeadingDot() *bool
}

// PathParser abstracts tauri::path::PathResolver::parse.
type PathParser interface {
	Parse(path string) (string, error)
}

// EventKind identifies a scope change event.
type EventKind uint8

const (
	// EventPathAllowed indicates a path has been allowed.
	EventPathAllowed EventKind = iota
	// EventPathForbidden indicates a path has been forbidden.
	EventPathForbidden
)

// Event represents a scope change event matching tauri::scope::fs::Event.
type Event struct {
	Kind EventKind
	Path string
}

type pendingKind uint8

const (
	pendingUnlisten pendingKind = iota
	pendingListen
	pendingEmit
)

type pendingAction struct {
	kind    pendingKind
	id      ScopeEventID
	handler func(Event)
	event   Event
}

// Scope is a mutable filesystem access scope matching tauri::scope::fs::Scope.
// Scope contains mutexes and must not be copied after first use; pass *Scope.
type Scope struct {
	allowedMu   sync.Mutex
	allowed     map[string]*glob.Pattern
	forbiddenMu sync.Mutex
	forbidden   map[string]*glob.Pattern
	matchOpts   glob.MatchOptions
	isWindows   bool
	resolveFn   func(string, bool) (string, error) // test seam; nil uses tryResolveSymlinkAndCanonicalize

	listenersMu sync.Mutex
	listeners   map[ScopeEventID]func(Event)
	pendingMu   sync.Mutex
	pending     []pendingAction
	emitting    atomic.Bool
	nextID      atomic.Uint32
}

// New creates a new Scope from config using parser (matching Scope::new).
// If parser returns an error for a configured path, that path is skipped,
// matching `if let Ok(path) = manager.path().parse(path)`.
// A nil parser treats config entries as already pre-parsed strings and passes
// them through verbatim: it does NOT expand base directory variables (such as
// $APPDATA) or strip ParentDir components as tauri::path::PathResolver::parse
// (src/path/mod.rs:290) does.
func New(parser PathParser, config FsScopeConfig) (*Scope, error) {
	return newForOS(parser, config, runtime.GOOS == "windows")
}

func newForOS(parser PathParser, config FsScopeConfig, isWindows bool) (*Scope, error) {
	s := newEmptyForOS(isWindows)
	if config == nil {
		return s, nil
	}
	for _, raw := range config.AllowedPaths() {
		p := raw
		if parser != nil {
			var err error
			p, err = parser.Parse(raw)
			if err != nil {
				continue
			}
		}
		if err := pushPattern(s.allowed, p, func(str string) (*glob.Pattern, error) {
			return glob.New(str)
		}, isWindows); err != nil {
			return nil, err
		}
	}
	for _, raw := range config.ForbiddenPaths() {
		p := raw
		if parser != nil {
			var err error
			p, err = parser.Parse(raw)
			if err != nil {
				continue
			}
		}
		if err := pushPattern(s.forbidden, p, func(str string) (*glob.Pattern, error) {
			return glob.New(str)
		}, isWindows); err != nil {
			return nil, err
		}
	}
	if req := config.RequireLiteralLeadingDot(); req != nil {
		s.matchOpts.RequireLiteralLeadingDot = *req
	} else {
		// Dotfiles are not exposed by default on Unix; allowed by default on Windows.
		s.matchOpts.RequireLiteralLeadingDot = !isWindows
	}
	return s, nil
}

func newEmptyForOS(isWindows bool) *Scope {
	return &Scope{
		allowed:   make(map[string]*glob.Pattern),
		forbidden: make(map[string]*glob.Pattern),
		listeners: make(map[ScopeEventID]func(Event)),
		isWindows: isWindows,
		matchOpts: glob.MatchOptions{
			// CaseSensitive: false matches glob::MatchOptions::default().
			CaseSensitive: false,
			// Needed so /dir/* does not match /dir/subdir/file.txt (GHSA-6mv3-wm7j-h4w5).
			RequireLiteralSeparator:  true,
			RequireLiteralLeadingDot: !isWindows,
		},
	}
}

func (s *Scope) nextEventID() ScopeEventID {
	// Match fetch_add(1, Relaxed) which returns the previous value starting at 0.
	return s.nextID.Add(1) - 1
}

// String implements fmt.Stringer matching Scope's Debug format.
func (s *Scope) String() string {
	return fmt.Sprintf("Scope{allowed_patterns: %v, forbidden_patterns: %v}", s.AllowedPatternStrings(), s.ForbiddenPatternStrings())
}

// AllowedPatterns returns independent clones of the allowed patterns so
// callers cannot mutate live scope state (matching Rust HashSet::clone).
func (s *Scope) AllowedPatterns() []*glob.Pattern {
	s.allowedMu.Lock()
	defer s.allowedMu.Unlock()
	out := make([]*glob.Pattern, 0, len(s.allowed))
	for _, p := range s.allowed {
		if cloned, err := glob.New(p.AsStr()); err == nil {
			out = append(out, cloned)
		}
	}
	return out
}

// AllowedPatternStrings returns sorted allowed pattern strings.
func (s *Scope) AllowedPatternStrings() []string {
	s.allowedMu.Lock()
	defer s.allowedMu.Unlock()
	out := make([]string, 0, len(s.allowed))
	for k := range s.allowed {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ForbiddenPatterns returns independent clones of the forbidden patterns so
// callers cannot mutate live scope state (matching Rust HashSet::clone).
func (s *Scope) ForbiddenPatterns() []*glob.Pattern {
	s.forbiddenMu.Lock()
	defer s.forbiddenMu.Unlock()
	out := make([]*glob.Pattern, 0, len(s.forbidden))
	for _, p := range s.forbidden {
		if cloned, err := glob.New(p.AsStr()); err == nil {
			out = append(out, cloned)
		}
	}
	return out
}

// ForbiddenPatternStrings returns sorted forbidden pattern strings.
func (s *Scope) ForbiddenPatternStrings() []string {
	s.forbiddenMu.Lock()
	defer s.forbiddenMu.Unlock()
	out := make([]string, 0, len(s.forbidden))
	for k := range s.forbidden {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Listen registers an event listener on this scope.
func (s *Scope) Listen(f func(Event)) ScopeEventID {
	id := s.nextEventID()
	s.listenWithID(id, f)
	return id
}

func (s *Scope) listenWithID(id ScopeEventID, handler func(Event)) {
	if s.emitting.Load() {
		s.pendingMu.Lock()
		s.pending = append(s.pending, pendingAction{kind: pendingListen, id: id, handler: handler})
		s.pendingMu.Unlock()
		return
	}
	s.listenersMu.Lock()
	s.listeners[id] = handler
	s.listenersMu.Unlock()
}

// Once registers a listener that fires once and immediately unlistens itself.
func (s *Scope) Once(f func(Event)) ScopeEventID {
	id := s.nextEventID()
	var once sync.Once
	s.listenWithID(id, func(ev Event) {
		s.Unlisten(id)
		once.Do(func() {
			if f != nil {
				f(ev)
			}
		})
	})
	return id
}

// Unlisten removes a previously registered listener.
func (s *Scope) Unlisten(id ScopeEventID) {
	if s.emitting.Load() {
		s.pendingMu.Lock()
		s.pending = append(s.pending, pendingAction{kind: pendingUnlisten, id: id})
		s.pendingMu.Unlock()
		return
	}
	s.listenersMu.Lock()
	delete(s.listeners, id)
	s.listenersMu.Unlock()
}

// emit notifies listeners of ev. If a listener panics, the defer resets
// emitting, releases listenersMu, and drains all pending removals,
// registrations, and queued events (preserving FIFO order even across nested
// panics) before the panic continues unwinding.
func (s *Scope) emit(ev Event) {
	if s.emitting.Swap(true) {
		s.pendingMu.Lock()
		s.pending = append(s.pending, pendingAction{kind: pendingEmit, event: ev})
		s.pendingMu.Unlock()
		return
	}

	func() {
		s.listenersMu.Lock()
		defer func() {
			s.emitting.Store(false)
			s.listenersMu.Unlock()
			s.drainPending()
		}()
		for _, fn := range s.listeners {
			if fn != nil {
				fn(ev)
			}
		}
	}()
}

func (s *Scope) drainPending() {
	s.pendingMu.Lock()
	pending := s.pending
	s.pending = nil
	s.pendingMu.Unlock()

	for i, action := range pending {
		if i+1 < len(pending) && action.kind == pendingEmit {
			rest := append([]pendingAction(nil), pending[i+1:]...)
			defer func() {
				s.pendingMu.Lock()
				s.pending = append(rest, s.pending...)
				s.pendingMu.Unlock()
				s.drainPending()
			}()
			s.emit(action.event)
			return
		}
		switch action.kind {
		case pendingUnlisten:
			s.Unlisten(action.id)
		case pendingListen:
			s.listenWithID(action.id, action.handler)
		case pendingEmit:
			s.emit(action.event)
		}
	}
}

// AllowDirectory extends the allowed patterns with path (and its immediate or recursive children).
func (s *Scope) AllowDirectory(path string, recursive bool) error {
	s.allowedMu.Lock()
	err := pushPattern(s.allowed, path, func(p string) (*glob.Pattern, error) {
		return escapedPattern(p)
	}, s.isWindows)
	if err == nil {
		suffix := "*"
		if recursive {
			suffix = "**"
		}
		err = pushPattern(s.allowed, path, func(p string) (*glob.Pattern, error) {
			return escapedPatternWith(p, suffix, s.isWindows)
		}, s.isWindows)
	}
	s.allowedMu.Unlock()
	if err != nil {
		return err
	}
	s.emit(Event{Kind: EventPathAllowed, Path: path})
	return nil
}

// AllowFile extends the allowed patterns with path.
func (s *Scope) AllowFile(path string) error {
	s.allowedMu.Lock()
	err := pushPattern(s.allowed, path, escapedPattern, s.isWindows)
	s.allowedMu.Unlock()
	if err != nil {
		return err
	}
	s.emit(Event{Kind: EventPathAllowed, Path: path})
	return nil
}

// ForbidDirectory extends the forbidden patterns with path (and its immediate or recursive children).
func (s *Scope) ForbidDirectory(path string, recursive bool) error {
	s.forbiddenMu.Lock()
	err := pushPattern(s.forbidden, path, escapedPattern, s.isWindows)
	if err == nil {
		suffix := "*"
		if recursive {
			suffix = "**"
		}
		err = pushPattern(s.forbidden, path, func(p string) (*glob.Pattern, error) {
			return escapedPatternWith(p, suffix, s.isWindows)
		}, s.isWindows)
	}
	s.forbiddenMu.Unlock()
	if err != nil {
		return err
	}
	s.emit(Event{Kind: EventPathForbidden, Path: path})
	return nil
}

// ForbidFile extends the forbidden patterns with path.
func (s *Scope) ForbidFile(path string) error {
	s.forbiddenMu.Lock()
	err := pushPattern(s.forbidden, path, escapedPattern, s.isWindows)
	s.forbiddenMu.Unlock()
	if err != nil {
		return err
	}
	s.emit(Event{Kind: EventPathForbidden, Path: path})
	return nil
}

func (s *Scope) resolvePath(path string) (string, error) {
	if s.resolveFn != nil {
		return s.resolveFn(path, s.isWindows)
	}
	return tryResolveSymlinkAndCanonicalize(path, s.isWindows)
}

// IsAllowed reports whether path is allowed by this scope.
// Returns false if path is explicitly forbidden, neither allowed nor forbidden,
// or if symlink resolution/canonicalization fails.
func (s *Scope) IsAllowed(path string) bool {
	resolved, err := s.resolvePath(path)
	if err != nil {
		return false
	}
	norm := collectPathComponents(resolved, s.isWindows)
	if s.anyMatch(s.forbidden, &s.forbiddenMu, norm) {
		return false
	}
	return s.anyMatch(s.allowed, &s.allowedMu, norm)
}

// IsForbidden reports whether path is explicitly forbidden by this scope.
// Returns true if symlink resolution/canonicalization fails (e.g., unreadable link).
func (s *Scope) IsForbidden(path string) bool {
	resolved, err := s.resolvePath(path)
	if err != nil {
		return true
	}
	norm := collectPathComponents(resolved, s.isWindows)
	return s.anyMatch(s.forbidden, &s.forbiddenMu, norm)
}

func (s *Scope) anyMatch(m map[string]*glob.Pattern, mu *sync.Mutex, path string) bool {
	mu.Lock()
	defer mu.Unlock()
	for _, p := range m {
		if p.MatchesWith(path, s.matchOpts) {
			return true
		}
	}
	return false
}

func pushPattern(list map[string]*glob.Pattern, pattern string, build func(string) (*glob.Pattern, error), isWindows bool) error {
	pathStr := collectPathComponents(pattern, isWindows)
	pat, err := build(pathStr)
	if err != nil {
		return err
	}
	list[pat.AsStr()] = pat

	// On Windows, strip \\?\ prefix from verbatim disk paths manually (not dunce::simplified,
	// because pattern may contain '*' which is invalid on Windows).
	if isWindows {
		if simplified, ok := stripVerbatimDisk(pathStr); ok && simplified != pathStr {
			spat, err := build(simplified)
			if err != nil {
				return err
			}
			list[spat.AsStr()] = spat
		}
	}

	if canon, ok := canonicalizeParent(pathStr, isWindows); ok {
		cpat, err := build(canon)
		if err != nil {
			return err
		}
		list[cpat.AsStr()] = cpat
	}
	return nil
}

// canonicalizeParent attempts to canonicalize path or its existing parent
// directory, re-attaching trailing non-existent components (such as glob tokens).
func canonicalizeParent(path string, isWindows bool) (string, bool) {
	cur := path
	var failedComponents string
	for {
		if canon, err := canonicalizePath(cur, isWindows); err == nil {
			if failedComponents != "" {
				return collectPathComponents(joinComponents(canon, failedComponents, isWindows), isWindows), true
			}
			return canon, true
		}
		parent, last, ok := splitLastComponent(cur, isWindows)
		if !ok {
			return "", false
		}
		if failedComponents != "" {
			failedComponents = joinComponents(last, failedComponents, isWindows)
		} else {
			failedComponents = last
		}
		cur = parent
	}
}

const (
	winFileAttrReparsePoint    uint32 = 0x00000400
	winReparseTagNameSurrogate uint32 = 0x20000000
)

// isNameSurrogateReparsePoint matches Rust std::fs::FileType::is_symlink on
// Windows (library/std/src/sys/fs/windows.rs:1181-1188): a reparse point counts
// as a symlink iff its reparse tag has the name-surrogate bit set (covering
// symlinks and NTFS junctions / mount points, while excluding cloud placeholders
// and other non-surrogate reparse points).
func isNameSurrogateReparsePoint(fileAttributes, reparseTag uint32) bool {
	return fileAttributes&winFileAttrReparsePoint != 0 &&
		reparseTag&winReparseTagNameSurrogate != 0
}

// hasWildcardOutsideVerbatimPrefix reports whether p contains Win32 FindFirstFile
// wildcard characters after skipping an initial `\\?\` or `\\.\` prefix so
// verbatim paths are never rejected because of their leading `?`.
func hasWildcardOutsideVerbatimPrefix(p string) bool {
	rest := p
	if strings.HasPrefix(rest, `\\?\`) || strings.HasPrefix(rest, `\\.\`) {
		rest = rest[4:]
	}
	return strings.ContainsAny(rest, `*?<>"`)
}

// tryResolveSymlinkAndCanonicalize matches tauri 2.12.7 src/scope/fs.rs:463-474:
// performs a single read_link when path is a symlink (including Windows NTFS
// junctions, which Rust's is_symlink reports via the name-surrogate reparse
// tag), then canonicalizes only if the resulting path exists.
func tryResolveSymlinkAndCanonicalize(path string, isWindows bool) (string, error) {
	p := path
	if isSymlink(p) {
		target, err := os.Readlink(p)
		if err != nil {
			return "", err
		}
		p = target
	}
	if isWindows {
		return tryCanonicalizeIfExistsWindows(p)
	}
	// Rust path.exists() returns false on any metadata error (ENOENT, ELOOP, etc.).
	if _, err := os.Stat(p); err != nil {
		return p, nil
	}
	return canonicalizePath(p, isWindows)
}

// Canonicalize is std::fs::canonicalize.
func Canonicalize(path string) (string, error) {
	return canonicalizePath(path, runtime.GOOS == "windows")
}

// IsSymlink is Path::is_symlink. On Windows a junction is one too.
func IsSymlink(path string) bool { return isSymlink(path) }

func canonicalizePath(path string, isWindows bool) (string, error) {
	if isWindows {
		return canonicalizeWindowsPath(path)
	}
	// On Unix, require path to exist first, then resolve symlinks (and on-disk casing on Darwin) and make absolute.
	if _, err := os.Lstat(path); err != nil {
		return "", err
	}
	return canonicalizeUnixPath(path)
}

func ensureWindowsVerbatim(p string) string {
	p = strings.ReplaceAll(p, "/", `\`)
	if strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`) {
		return p
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + p[2:]
	}
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		return `\\?\` + p
	}
	return p
}

func stripVerbatimDisk(p string) (string, bool) {
	// Only an exact drive prefix (\\?\C: or \\?\C:\...) is Prefix::VerbatimDisk;
	// \\?\C:foo is Prefix::Verbatim("C:foo") per rustc windows_prefix.rs:94.
	if len(p) >= 6 && strings.HasPrefix(p, `\\?\`) && isASCIIAlpha(p[4]) && p[5] == ':' && (len(p) == 6 || p[6] == '\\') {
		return p[4:], true
	}
	return p, false
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func escapedPattern(p string) (*glob.Pattern, error) {
	return glob.New(glob.Escape(p))
}

func escapedPatternWith(p, appendStr string, isWindows bool) (*glob.Pattern, error) {
	sep := "/"
	if isWindows {
		sep = `\`
	}
	if strings.HasSuffix(p, sep) {
		return glob.New(glob.Escape(p) + appendStr)
	}
	return glob.New(glob.Escape(p) + sep + appendStr)
}

// collectPathComponents reproduces Rust's Path::components().collect::<PathBuf>()
// (and PathBuf::push), translated from rust-lang/rust 1.100.1 (commit 20ddd0171):
//   - library/std/src/path.rs:1370-1408 (PathBuf::_push for verbatim prefixes)
//   - library/std/src/path.rs:237-240 (Prefix::is_verbatim)
//   - library/std/src/path.rs:710-775 (verbatim separator and component rules)
//   - library/std/src/sys/path/windows_prefix.rs:62-120 (parse_prefix)
//
// On Windows verbatim paths (\\?\..., \\?\X:, \\?\UNC\server\share — NOT \\.\
// DeviceNS, NOT //?/, NOT plain X: or \\server\share):
//   - Outer Components splits on '\' only (is_verbatim_sep); PathBuf::_push
//     (path.rs:1373) then re-parses each chunk via path.components() without a
//     verbatim prefix, so '/' also splits inside a chunk and triggers '.'/'..'/RootDir.
//   - '.' (CurDir) is removed.
//   - '..' (ParentDir) pops the previous Normal component if present; otherwise
//     it is dropped (never pushed).
//   - Normal components are preserved byte-for-byte (including trailing dots,
//     trailing spaces, and names like "a..b " or "..double").
//
// On Unix and non-verbatim Windows paths, '..' is NOT collapsed.
// Note: this behavior depends on Rust's standard library (verified on rustc 1.100.1,
// with identical _push logic in rustc 1.98.1).
func collectPathComponents(raw string, isWindows bool) string {
	if isWindows {
		return collectWindowsPathComponents(raw)
	}
	if raw == "" {
		return ""
	}
	hasRoot := strings.HasPrefix(raw, "/")
	parts := strings.Split(raw, "/")
	var kept []string
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		if seg == "." {
			// Rust keeps CurDir only if it is the sole leading component of a relative path.
			if !hasRoot && len(kept) == 0 {
				kept = append(kept, ".")
			}
			continue
		}
		kept = append(kept, seg)
	}
	if hasRoot {
		if len(kept) == 0 {
			return "/"
		}
		return "/" + strings.Join(kept, "/")
	}
	return strings.Join(kept, "/")
}

func collectWindowsPathComponents(raw string) string {
	if raw == "" {
		return ""
	}
	prefix, isVerbatim, hasRoot, rest := splitWindowsPrefixVerbatim(raw)
	if isVerbatim {
		// Outer Components splits on '\' only (is_verbatim_sep), yielding each
		// chunk as a Component::Normal; then PathBuf::_push (path.rs:1373)
		// re-parses each chunk via path.components() without a verbatim prefix,
		// so both '\' and '/' act as separators inside the chunk.
		parts := strings.Split(rest, `\`)
		var kept []string
		for _, chunk := range parts {
			if chunk == "" || chunk == "." {
				continue
			}
			if chunk == ".." {
				if len(kept) > 0 {
					kept = kept[:len(kept)-1]
				}
				continue
			}
			if strings.HasPrefix(chunk, "/") {
				// Inner Component::RootDir triggers buf.truncate(1); buf.push(RootDir).
				kept = kept[:0]
				hasRoot = true
			}
			for _, seg := range strings.Split(chunk, "/") {
				switch seg {
				case "", ".":
					continue
				case "..":
					if len(kept) > 0 {
						kept = kept[:len(kept)-1]
					}
				default:
					kept = append(kept, seg)
				}
			}
		}
		var b strings.Builder
		b.WriteString(prefix)
		if hasRoot {
			b.WriteByte('\\')
		} else if len(kept) > 0 {
			// PathBuf::_push sets need_sep = !is_drive() && len() > 0.
			b.WriteByte('\\')
		}
		b.WriteString(strings.Join(kept, `\`))
		return b.String()
	}

	// Non-verbatim Windows paths accept both '\' and '/' as separators and do NOT collapse '..'.
	s := strings.ReplaceAll(raw, "/", `\`)
	prefix, hasRoot, rest = splitWindowsPrefix(s)
	parts := strings.Split(rest, `\`)
	var kept []string
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		if seg == "." {
			if prefix == "" && !hasRoot && len(kept) == 0 {
				kept = append(kept, ".")
			}
			continue
		}
		kept = append(kept, seg)
	}
	var b strings.Builder
	b.WriteString(prefix)
	if hasRoot {
		b.WriteByte('\\')
	}
	b.WriteString(strings.Join(kept, `\`))
	return b.String()
}

// splitWindowsPrefixVerbatim matches rust-lang/rust 1.100.1
// library/std/src/sys/path/windows_prefix.rs:62-120 for verbatim prefixes.
// A prefix is verbatim only when it begins with literal "\\?\" (no '/' in the
// first 4 bytes).
func splitWindowsPrefixVerbatim(s string) (prefix string, isVerbatim bool, hasRoot bool, rest string) {
	if strings.HasPrefix(s, `\\?\`) {
		// Verbatim UNC: \\?\UNC\server\share (case-sensitive "UNC\" per windows_prefix.rs:82)
		if strings.HasPrefix(s, `\\?\UNC\`) {
			after := s[8:]
			idx1 := strings.IndexByte(after, '\\')
			if idx1 < 0 {
				return s, true, false, ""
			}
			afterShare := after[idx1+1:]
			idx2 := strings.IndexByte(afterShare, '\\')
			if idx2 < 0 {
				return s, true, false, ""
			}
			pEnd := 8 + idx1 + 1 + idx2
			return s[:pEnd], true, true, s[pEnd+1:]
		}
		// Verbatim disk: \\?\C: (exact drive prefix followed by end or '\')
		if len(s) >= 6 && isASCIIAlpha(s[4]) && s[5] == ':' {
			if len(s) == 6 {
				return s[:6], true, false, ""
			}
			if s[6] == '\\' {
				return s[:6], true, true, s[7:]
			}
		}
		// Generic verbatim: \\?\name
		after := s[4:]
		idx := strings.IndexByte(after, '\\')
		if idx < 0 {
			return s, true, false, ""
		}
		return s[:4+idx], true, true, s[4+idx+1:]
	}
	prefix, hasRoot, rest = splitWindowsPrefix(strings.ReplaceAll(s, "/", `\`))
	return prefix, false, hasRoot, rest
}

func splitWindowsPrefix(s string) (prefix string, hasRoot bool, rest string) {
	// Verbatim UNC: \\?\UNC\server\share (case-sensitive "UNC\" per rustc windows_prefix.rs:82)
	if strings.HasPrefix(s, `\\?\UNC\`) {
		after := s[8:]
		idx1 := strings.IndexByte(after, '\\')
		if idx1 < 0 {
			return s, false, ""
		}
		afterShare := after[idx1+1:]
		idx2 := strings.IndexByte(afterShare, '\\')
		if idx2 < 0 {
			return s, false, ""
		}
		pEnd := 8 + idx1 + 1 + idx2
		return s[:pEnd], true, s[pEnd+1:]
	}
	// Verbatim disk: \\?\C:
	if len(s) >= 6 && strings.HasPrefix(s, `\\?\`) && isASCIIAlpha(s[4]) && s[5] == ':' {
		if len(s) > 6 && s[6] == '\\' {
			return s[:6], true, s[7:]
		}
		return s[:6], false, s[6:]
	}
	// Verbatim generic or device namespace: \\?\name or \\.\name
	if strings.HasPrefix(s, `\\?\`) || strings.HasPrefix(s, `\\.\`) {
		after := s[4:]
		idx := strings.IndexByte(after, '\\')
		if idx < 0 {
			return s, false, ""
		}
		return s[:4+idx], true, s[4+idx+1:]
	}
	// Regular UNC: \\server\share
	if strings.HasPrefix(s, `\\`) {
		after := s[2:]
		idx1 := strings.IndexByte(after, '\\')
		if idx1 >= 0 {
			afterShare := after[idx1+1:]
			idx2 := strings.IndexByte(afterShare, '\\')
			if idx2 < 0 {
				return s, false, ""
			}
			pEnd := 2 + idx1 + 1 + idx2
			return s[:pEnd], true, s[pEnd+1:]
		}
	}
	// Drive disk: C:
	if len(s) >= 2 && isASCIIAlpha(s[0]) && s[1] == ':' {
		if len(s) > 2 && s[2] == '\\' {
			return s[:2], true, s[3:]
		}
		return s[:2], false, s[2:]
	}
	if strings.HasPrefix(s, `\`) {
		return "", true, s[1:]
	}
	return "", false, s
}

func splitLastComponent(path string, isWindows bool) (parent, last string, ok bool) {
	if isWindows {
		prefix, hasRoot, rest := splitWindowsPrefix(path)
		if rest == "" {
			return "", "", false
		}
		idx := strings.LastIndexByte(rest, '\\')
		if idx < 0 {
			parent = prefix
			if hasRoot {
				parent += `\`
			}
			return parent, rest, true
		}
		parent = prefix
		if hasRoot {
			parent += `\`
		}
		parent += rest[:idx]
		return parent, rest[idx+1:], true
	}
	if path == "" || path == "/" {
		return "", "", false
	}
	idx := strings.LastIndexByte(path, '/')
	if idx < 0 {
		return "", path, true
	}
	if idx == 0 {
		return "/", path[1:], true
	}
	return path[:idx], path[idx+1:], true
}

func joinComponents(base, tail string, isWindows bool) string {
	sep := "/"
	if isWindows {
		sep = `\`
	}
	if base == "" {
		return tail
	}
	if strings.HasSuffix(base, sep) {
		return base + tail
	}
	return base + sep + tail
}
