package plugin

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// fsScopeVariables maps Tauri scope path variables onto BaseDirectory values
// (tauri::path::BaseDirectory::from_variable).
var fsScopeVariables = map[string]BaseDirectory{
	"$AUDIO":        BaseDirAudio,
	"$CACHE":        BaseDirCache,
	"$CONFIG":       BaseDirConfig,
	"$DATA":         BaseDirData,
	"$LOCALDATA":    BaseDirLocalData,
	"$DOCUMENT":     BaseDirDocument,
	"$DOWNLOAD":     BaseDirDownload,
	"$PICTURE":      BaseDirPicture,
	"$PUBLIC":       BaseDirPublic,
	"$VIDEO":        BaseDirVideo,
	"$RESOURCE":     BaseDirResource,
	"$TEMP":         BaseDirTemp,
	"$APPCONFIG":    BaseDirAppConfig,
	"$APPDATA":      BaseDirAppData,
	"$APPLOCALDATA": BaseDirAppLocalData,
	"$APPCACHE":     BaseDirAppCache,
	"$APPLOG":       BaseDirAppLog,
	"$HOME":         BaseDirHome,
	"$DESKTOP":      BaseDirDesktop,
	"$EXE":          BaseDirExecutable,
	"$FONT":         BaseDirFont,
	"$RUNTIME":      BaseDirRuntime,
	"$TEMPLATE":     BaseDirTemplate,
}

// fsScopePatterns turns raw scope entries ({"path": "..."} objects or bare
// strings) into absolute glob patterns. Entries that reference a base
// directory which cannot be resolved on this system are dropped, matching
// Tauri where such scopes simply never match.
func (p *FSPlugin) fsScopePatterns(entries []json.RawMessage) []string {
	return scopePathPatterns(p.baseDirResolver, entries)
}

// scopePathPatterns is fsScopePatterns for any plugin resolving variables
// with resolver (nil selects the default resolver). Entries without a "path"
// key (for example opener {"url": ...} entries) are ignored.
func scopePathPatterns(resolver BaseDirResolver, entries []json.RawMessage) []string {
	var out []string
	for _, raw := range entries {
		var path string
		var obj struct {
			Path *string `json:"path"`
		}
		if json.Unmarshal(raw, &obj) == nil && obj.Path != nil {
			path = *obj.Path
		} else if json.Unmarshal(raw, &path) != nil {
			continue
		}
		if path == "" {
			continue
		}
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		expanded, ok := expandScopeVariable(resolver, path)
		if !ok {
			continue
		}
		pat := normalizeScopePattern(expanded)
		out = append(out, pat)
		if real := resolvePatternLiteralPrefix(pat); real != pat {
			out = append(out, real)
		}
	}
	return out
}

func expandScopeVariable(resolver BaseDirResolver, path string) (string, bool) {
	if !strings.HasPrefix(path, "$") {
		return path, true
	}
	head, rest, _ := strings.Cut(filepath.ToSlash(path), "/")
	dir, known := fsScopeVariables[head]
	if !known {
		return path, true
	}
	if resolver == nil {
		resolver = defaultBaseDirResolver
	}
	base, err := resolver(dir)
	if err != nil || base == "" {
		return "", false
	}
	if rest == "" {
		return base, true
	}
	return filepath.Join(base, filepath.FromSlash(rest)), true
}

// normalizeScopePattern rebuilds the pattern from its components like
// tauri::path::PathResolver::parse: separators are normalized and ".."
// components are dropped.
func normalizeScopePattern(pat string) string {
	slash := filepath.ToSlash(pat)
	abs := strings.HasPrefix(slash, "/")
	var parts []string
	for _, c := range strings.Split(slash, "/") {
		switch c {
		case "", ".", "..":
			continue
		}
		parts = append(parts, c)
	}
	joined := strings.Join(parts, "/")
	if runtime.GOOS == "windows" && strings.HasPrefix(slash, "//") {
		return "//" + joined
	}
	if abs {
		joined = "/" + joined
	}
	return joined
}

// resolvePatternLiteralPrefix resolves symlinks in the glob-free leading part
// of pat so a scope like "$TEMP/**" also matches canonical paths when $TEMP
// itself sits behind a symlink (e.g. /var -> /private/var on macOS).
func resolvePatternLiteralPrefix(pat string) string {
	parts := strings.Split(pat, "/")
	n := 0
	for n < len(parts) && !strings.ContainsAny(parts[n], "*?[") {
		n++
	}
	if n == 0 {
		return pat
	}
	prefix := strings.Join(parts[:n], "/")
	if prefix == "" {
		return pat
	}
	if runtime.GOOS == "windows" && len(prefix) == 2 && prefix[1] == ':' && n < len(parts) {
		prefix += "/"
	}
	real, err := resolvePathWithSymlinks(filepath.FromSlash(prefix))
	if err != nil {
		return pat
	}
	out := filepath.ToSlash(real)
	if n < len(parts) {
		out += "/" + strings.Join(parts[n:], "/")
	}
	return out
}

// enforceACLScope applies the capability scope resolved by the IPC router.
// rawPath is the path as sent by the frontend, lexical is its absolute form
// before symlink resolution and resolved the canonical target.
func (p *FSPlugin) enforceACLScope(ctx context.Context, rawPath, lexical, resolved string) error {
	scope, ok := ipc.CommandScopeFromContext(ctx)
	if !ok {
		return nil
	}
	if hasParentDirComponent(rawPath) {
		return codedErrf(ErrCodePermissionDenied, "cannot traverse directory, rewrite the path without the use of `../`: %q", rawPath)
	}
	deny := p.fsScopePatterns(scope.Deny)
	for _, candidate := range []string{lexical, resolved} {
		if fsScopeMatchesAny(deny, candidate, false) {
			return codedErrf(ErrCodePermissionDenied, "forbidden path: %s", rawPath)
		}
	}
	if !fsScopeMatchesAny(p.fsScopePatterns(scope.Allow), resolved, true) {
		return codedErrf(ErrCodePermissionDenied, "forbidden path: %s, maybe it is not allowed on the scope for `allow-*` permissions in your capability file", rawPath)
	}
	return nil
}

func hasParentDirComponent(p string) bool {
	for _, c := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if c == ".." {
			return true
		}
	}
	return false
}

func fsScopeMatchesAny(patterns []string, path string, allow bool) bool {
	if path == "" {
		return false
	}
	target := filepath.ToSlash(filepath.Clean(path))
	for _, pat := range patterns {
		if (scopeGlob{allow: allow}).match(pat, target, runtime.GOOS != "windows") {
			return true
		}
	}
	return false
}

// fsGlobMatch matches a slash-separated path against a glob pattern with the
// options Tauri's fs scope uses (rust glob::MatchOptions with
// require_literal_separator = true and require_literal_leading_dot on Unix):
//   - "*", "?" and "[...]" never match "/";
//   - a "**" component matches zero or more whole components;
//   - with leadingDot, wildcards never match a leading "." of a component.
func fsGlobMatch(pattern, path string, leadingDot bool) bool {
	return (scopeGlob{}).match(pattern, path, leadingDot)
}

type scopeGlob struct{ allow bool }

func (g scopeGlob) fold(c rune) rune {
	if g.allow && runtime.GOOS == "linux" {
		return c
	}
	return asciiLower(c)
}

func (g scopeGlob) match(pattern, path string, leadingDot bool) bool {
	pc := splitGlobComponents(pattern)
	tc := splitGlobComponents(path)
	if strings.HasPrefix(pattern, "/") != strings.HasPrefix(path, "/") {
		return false
	}
	return g.matchGlobComponents(pc, tc, leadingDot)
}

func splitGlobComponents(s string) []string {
	var out []string
	for _, c := range strings.Split(s, "/") {
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

func (g scopeGlob) matchGlobComponents(pc, tc []string, leadingDot bool) bool {
	if len(pc) == 0 {
		return len(tc) == 0
	}
	if pc[0] == "**" {
		// A trailing recursive grant covers descendants only. Denies also
		// include the folder itself.
		if g.allow && len(pc) == 1 && len(tc) == 0 {
			return false
		}
		// "**" matches zero or more components (never hidden ones when
		// leadingDot is required).
		for i := 0; i <= len(tc); i++ {
			if g.matchGlobComponents(pc[1:], tc[i:], leadingDot) {
				return true
			}
			if i < len(tc) && leadingDot && strings.HasPrefix(tc[i], ".") {
				return false
			}
		}
		return false
	}
	if len(tc) == 0 {
		return false
	}
	if !g.matchGlobComponent(pc[0], tc[0], leadingDot) {
		return false
	}
	return g.matchGlobComponents(pc[1:], tc[1:], leadingDot)
}

func (g scopeGlob) matchGlobComponent(pat, s string, leadingDot bool) bool {
	pr := []rune(pat)
	sr := []rune(s)
	var rec func(pi, si int) bool
	rec = func(pi, si int) bool {
		for pi < len(pr) {
			switch pr[pi] {
			case '*':
				if si == 0 && leadingDot && len(sr) > 0 && sr[0] == '.' {
					return false
				}
				for k := si; k <= len(sr); k++ {
					if rec(pi+1, k) {
						return true
					}
				}
				return false
			case '?':
				if si >= len(sr) || (si == 0 && leadingDot && sr[0] == '.') {
					return false
				}
				pi++
				si++
			case '[':
				end := pi + 1
				if end < len(pr) && (pr[end] == '!') {
					end++
				}
				if end < len(pr) && pr[end] == ']' {
					end++
				}
				for end < len(pr) && pr[end] != ']' {
					end++
				}
				if end >= len(pr) {
					// Unterminated class: treat "[" literally.
					if si >= len(sr) || sr[si] != '[' {
						return false
					}
					pi++
					si++
					continue
				}
				if si >= len(sr) || (si == 0 && leadingDot && sr[0] == '.') {
					return false
				}
				if !g.matchCharClass(pr[pi+1:end], sr[si]) {
					return false
				}
				pi = end + 1
				si++
			default:
				if si >= len(sr) || g.fold(sr[si]) != g.fold(pr[pi]) {
					return false
				}
				pi++
				si++
			}
		}
		return si == len(sr)
	}
	return rec(0, 0)
}

// glob::MatchOptions::default folds ASCII letters only.
func asciiLower(c rune) rune {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func (g scopeGlob) matchCharClass(class []rune, c rune) bool {
	negate := false
	if len(class) > 0 && class[0] == '!' {
		negate = true
		class = class[1:]
	}
	matched := false
	for i := 0; i < len(class); i++ {
		if i+2 < len(class) && class[i+1] == '-' {
			lo, hi := asciiLower(class[i]), asciiLower(class[i+2])
			letters := lo >= 'a' && lo <= 'z' && hi >= 'a' && hi <= 'z'
			foldRange := letters && !(g.allow && runtime.GOOS == "linux")
			if (c >= class[i] && c <= class[i+2]) || (foldRange && asciiLower(c) >= lo && asciiLower(c) <= hi) {
				matched = true
			}
			i += 2
			continue
		}
		if g.fold(class[i]) == g.fold(c) {
			matched = true
		}
	}
	return matched != negate
}

// FSScope is a Tauri fs scope (tauri::scope::fs::Scope) built from an
// FsScopeConfig such as app.security.assetProtocol.scope.
type FSScope struct {
	allow      []string
	deny       []string
	leadingDot bool
}

// NewFSScope expands the scope's base-directory variables with resolver (nil
// selects Tauri semantics without an app identifier).
func NewFSScope(cfg core.FsScopeConfig, resolver BaseDirResolver) *FSScope {
	toRaw := func(paths []string) []json.RawMessage {
		out := make([]json.RawMessage, 0, len(paths))
		for _, p := range paths {
			b, err := json.Marshal(map[string]string{"path": p})
			if err == nil {
				out = append(out, b)
			}
		}
		return out
	}
	leadingDot := runtime.GOOS != "windows"
	if cfg.RequireLiteralLeadingDot != nil {
		leadingDot = *cfg.RequireLiteralLeadingDot
	}
	return &FSScope{
		allow:      scopePathPatterns(resolver, toRaw(cfg.Allow)),
		deny:       scopePathPatterns(resolver, toRaw(cfg.Deny)),
		leadingDot: leadingDot,
	}
}

// IsAllowed reports whether path is allowed: it must be absolute, free of ".."
// components, match an allow pattern after symlink resolution, and match no
// deny pattern (checked on the lexical and the resolved path).
func (s *FSScope) IsAllowed(path string) bool {
	_, ok := s.ResolveAllowedPath(path)
	return ok
}

// ResolveAllowedPath returns the path checked against the scope for use by
// consumers that would otherwise have to look up the original name again.
func (s *FSScope) ResolveAllowedPath(path string) (string, bool) {
	if s == nil || !validFSPath(path) || !filepath.IsAbs(path) || hasParentDirComponent(path) {
		return "", false
	}
	lexical := filepath.Clean(path)
	resolved, err := resolvePathWithSymlinks(lexical)
	if err != nil {
		return "", false
	}
	for _, candidate := range []string{lexical, resolved} {
		for _, pat := range s.deny {
			if fsGlobMatch(pat, filepath.ToSlash(candidate), s.leadingDot) {
				return "", false
			}
		}
	}
	for _, pat := range s.allow {
		if (scopeGlob{allow: true}).match(pat, filepath.ToSlash(resolved), s.leadingDot) {
			return resolved, true
		}
	}
	return "", false
}
