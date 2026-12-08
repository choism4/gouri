package plugin

import (
	"context"
	"encoding/json"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"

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

// normalizeScopeURL returns the URL with a lowercase scheme and host and
// without the scheme's default port, so scope entries cannot be sidestepped
// with "https://EVIL.example" or "https://evil.example:443". Upstream matches
// the raw string; normalizing is strictly safer for deny entries and does not
// widen allow entries beyond the same host.
func normalizeScopeURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return rawURL
	}
	u.Scheme = strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	u.Host = host
	return u.String()
}

// enforceOpenerURLScope applies the capability scope of plugin:opener|open_url.
func enforceOpenerURLScope(ctx context.Context, rawURL, with string) error {
	scope, ok := ipc.CommandScopeFromContext(ctx)
	if !ok {
		return nil
	}
	normalized := normalizeScopeURL(rawURL)
	for _, e := range decodeOpenerScope(scope.Deny) {
		if e.urlMatches(normalized, with) || e.urlMatches(rawURL, with) {
			return codedErrf(ErrCodePermissionDenied, "Not allowed to open url %s%s", rawURL, withSuffix(with))
		}
	}
	for _, e := range decodeOpenerScope(scope.Allow) {
		if e.urlMatches(normalized, with) {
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
	// Deny entries block the path whatever the application (like upstream).
	leadingDot := runtime.GOOS != "windows"
	forbidden := false
	for _, pat := range scopePathPatterns(resolver, scope.Deny) {
		if fsGlobMatch(pat, filepath.ToSlash(resolved), leadingDot) || fsGlobMatch(pat, filepath.ToSlash(filepath.Clean(abs)), leadingDot) {
			forbidden = true
		}
	}
	// The path and the application must be allowed by the same entry.
	// Upstream checks them independently (any path entry + any app entry),
	// which lets {"path": "$DOWNLOAD/**"} plus {"path": "help.pdf", "app":
	// "Terminal"} open any download with Terminal; pairing them is stricter.
	allowedPath, programOK := false, false
	for _, e := range decodeOpenerScope(scope.Allow) {
		if e.Path == nil || !e.appMatches(with) {
			continue
		}
		raw, err := json.Marshal(map[string]string{"path": *e.Path})
		if err != nil {
			continue
		}
		for _, pat := range scopePathPatterns(resolver, []json.RawMessage{raw}) {
			if fsGlobMatch(pat, filepath.ToSlash(resolved), leadingDot) {
				allowedPath, programOK = true, true
			}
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
