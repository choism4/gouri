package protocol

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/choism4/gouri/internal/scopedfile"
	"github.com/choism4/gouri/pkg/ipc"
)

// AssetScope decides whether the asset protocol may serve an absolute path.
// plugin.FSScope implements it with Tauri's fs scope semantics.
type AssetScope interface {
	IsAllowed(path string) bool
}

// AssetHandler serves Tauri's asset protocol (convertFileSrc URLs such as
// asset://localhost/%2Fhome%2Fuser%2Fimage.png): the URL path, minus its
// leading slash, is the percent-decoded absolute file path. Paths containing
// ".." components or not allowed by the scope get 403, like
// tauri::protocol::asset.
type AssetHandler struct {
	scope    AssetScope
	rangeCfg RangeConfig
}

// NewAssetHandler returns an asset protocol handler restricted to scope.
func NewAssetHandler(scope AssetScope) *AssetHandler {
	return &AssetHandler{scope: scope}
}

// WithRangeConfig configures byte-range chunk caps and read buffering on h.
func (h *AssetHandler) WithRangeConfig(cfg RangeConfig) *AssetHandler {
	if h != nil {
		h.rangeCfg = cfg
	}
	return h
}

// Handle serves one asset protocol request (GET/HEAD with Range support).
func (h *AssetHandler) Handle(_ context.Context, method, rawURL string, reqHeaders map[string]string, _ []byte) *SchemeResponse {
	resp := h.handle(method, rawURL, reqHeaders)
	if resp.Headers == nil {
		resp.Headers = map[string]string{}
	}
	delete(resp.Headers, "Access-Control-Allow-Origin")
	if origin := localCORSOrigin(reqHeaders); origin != "" {
		resp.Headers["Access-Control-Allow-Origin"] = origin
		// The page origin differs from asset://, so range metadata must be
		// exposed explicitly for range-aware loaders to read it.
		resp.Headers["Access-Control-Expose-Headers"] = "Accept-Ranges, Content-Range, Content-Length"
	}
	if strings.EqualFold(method, http.MethodHead) {
		resp.Data = nil
	}
	return resp
}

func (h *AssetHandler) handle(method, rawURL string, reqHeaders map[string]string) *SchemeResponse {
	if !strings.EqualFold(method, http.MethodGet) && !strings.EqualFold(method, http.MethodHead) && method != "" {
		return textResponse(http.StatusMethodNotAllowed, "method not allowed")
	}
	path, err := assetPathFromURL(rawURL)
	if err != nil {
		return textResponse(http.StatusBadRequest, err.Error())
	}
	if path == "" || hasDotDotComponent(path) {
		return textResponse(http.StatusForbidden, "")
	}
	if h == nil || h.scope == nil {
		return textResponse(http.StatusForbidden, "")
	}
	openFile := os.Open
	if resolver, ok := h.scope.(interface{ ResolveAllowedPath(string) (string, bool) }); ok {
		openFile = func(name string) (*os.File, error) { return scopedfile.Open(name, os.O_RDONLY, 0) }
		var allowed bool
		path, allowed = resolver.ResolveAllowedPath(path)
		if !allowed {
			return textResponse(http.StatusForbidden, "")
		}
	} else if !h.scope.IsAllowed(path) {
		return textResponse(http.StatusForbidden, "")
	}
	info, statErr := os.Stat(path)
	if statErr != nil {
		if errors.Is(statErr, fs.ErrNotExist) {
			return textResponse(http.StatusNotFound, "")
		}
		if errors.Is(statErr, fs.ErrPermission) {
			return textResponse(http.StatusForbidden, "")
		}
		return errorResponse(statErr)
	}
	if !info.Mode().IsRegular() {
		return textResponse(http.StatusNotFound, "")
	}
	f, err := openFile(path)
	if err != nil {
		return errorResponse(err)
	}
	defer f.Close()
	return h.serveCheckedFile(f, info, method, reqHeaders)
}

func (h *AssetHandler) serveCheckedFile(f *os.File, info os.FileInfo, method string, reqHeaders map[string]string) *SchemeResponse {
	opened, err := f.Stat()
	if err != nil {
		return errorResponse(err)
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return textResponse(http.StatusForbidden, "")
	}
	return serveOpenFileRange(f, opened.Size(), method, reqHeaders, h.rangeCfg)
}

// assetPathFromURL extracts the file path of an asset protocol URL. Both the
// custom-scheme form (asset://localhost/<path>) and the Windows/Android form
// (http(s)://asset.localhost/<path>) are accepted.
func assetPathFromURL(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	escaped := u.EscapedPath()
	escaped = strings.TrimPrefix(escaped, "/")
	decoded, err := url.PathUnescape(escaped)
	if err != nil {
		return "", err
	}
	return decoded, nil
}

func hasDotDotComponent(p string) bool {
	for _, c := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if c == ".." {
			return true
		}
	}
	return false
}

// localCORSOrigin returns the request Origin when it is one of the
// application's own origins, so app pages (including a dev server) can fetch
// local files while remote origins get no CORS grant.
func localCORSOrigin(reqHeaders map[string]string) string {
	for k, v := range reqHeaders {
		if strings.EqualFold(k, "Origin") {
			origin := strings.TrimSpace(v)
			if origin == "" || origin == "null" {
				return ""
			}
			var pol *ipc.IPCPolicy
			if pol.IsLocalOrigin(origin, "") {
				return origin
			}
			return ""
		}
	}
	return ""
}
