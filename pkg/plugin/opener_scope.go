package plugin

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"

	"github.com/choism4/gouri/pkg/ipc"
)

// openerScopeEntry mirrors tauri-plugin-opener's scope entry: either
// {"url": "<glob>", "app": ...} or {"path": "<glob>", "app": ...}, where app
// is absent (default application only), a boolean (any application when
// true) or a program name.
type openerScopeEntry struct {
	URL  *string         `json:"url"`
	Path *string         `json:"path"`
	App  json.RawMessage `json:"app"`
}

func decodeOpenerScope(entries []json.RawMessage) []openerScopeEntry {
	out := make([]openerScopeEntry, 0, len(entries))
	for _, raw := range entries {
		var e openerScopeEntry
		if json.Unmarshal(raw, &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

func (e openerScopeEntry) appMatches(with string) bool {
	if len(e.App) == 0 || string(e.App) == "null" {
		return with == ""
	}
	var enable bool
	if json.Unmarshal(e.App, &enable) == nil {
		return enable
	}
	var program string
	if json.Unmarshal(e.App, &program) == nil {
		return with != "" && program == with
	}
	return false
}

func (e openerScopeEntry) urlMatches(rawURL, with string) bool {
	// glob::Pattern with default MatchOptions: "*" also matches "/".
	return e.URL != nil && matchGlobComponent(*e.URL, rawURL, false) && e.appMatches(with)
}

// enforceOpenerURLScope applies the capability scope of plugin:opener|open_url.
func enforceOpenerURLScope(ctx context.Context, rawURL, with string) error {
	scope, ok := ipc.CommandScopeFromContext(ctx)
	if !ok {
		return nil
	}
	for _, e := range decodeOpenerScope(scope.Deny) {
		if e.urlMatches(rawURL, with) {
			return codedErrf(ErrCodePermissionDenied, "Not allowed to open url %s%s", rawURL, withSuffix(with))
		}
	}
	for _, e := range decodeOpenerScope(scope.Allow) {
		if e.urlMatches(rawURL, with) {
			return nil
		}
	}
	return codedErrf(ErrCodePermissionDenied, "Not allowed to open url %s%s", rawURL, withSuffix(with))
}

// enforceOpenerPathScope applies the capability scope of plugin:opener|open_path.
func enforceOpenerPathScope(ctx context.Context, resolver BaseDirResolver, path, with string) error {
	scope, ok := ipc.CommandScopeFromContext(ctx)
	if !ok {
		return nil
	}
	if hasParentDirComponent(path) {
		return codedErrf(ErrCodePermissionDenied, "Not allowed to open path %s%s", path, withSuffix(with))
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return codedErrf(ErrCodeInvalidArgs, "invalid path %q: %v", path, err)
	}
	resolved, err := resolvePathWithSymlinks(abs)
	if err != nil {
		return codedErrf(ErrCodeInvalidArgs, "resolve path %q: %v", path, err)
	}
	deny := scopePathPatterns(resolver, scope.Deny)
	allow := scopePathPatterns(resolver, scope.Allow)
	leadingDot := runtime.GOOS != "windows"
	forbidden := false
	for _, pat := range deny {
		if fsGlobMatch(pat, filepath.ToSlash(resolved), leadingDot) || fsGlobMatch(pat, filepath.ToSlash(filepath.Clean(abs)), leadingDot) {
			forbidden = true
		}
	}
	allowedPath := false
	for _, pat := range allow {
		if fsGlobMatch(pat, filepath.ToSlash(resolved), leadingDot) {
			allowedPath = true
		}
	}
	programOK := false
	for _, e := range decodeOpenerScope(scope.Allow) {
		if e.Path != nil && e.appMatches(with) {
			programOK = true
		}
	}
	if forbidden || !allowedPath || !programOK {
		return codedErrf(ErrCodePermissionDenied, "Not allowed to open path %s%s", path, withSuffix(with))
	}
	return nil
}

func withSuffix(with string) string {
	if with == "" {
		return ""
	}
	return " with " + with
}
