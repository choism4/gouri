package windows

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// SchemeTask represents an active custom URL scheme request intercepted via
// WebView2's WebResourceRequested event.
type SchemeTask interface {
	URL() string
	Method() string
	Headers() map[string]string
	Body() []byte
	WindowLabel() string
	Respond(statusCode int, headers map[string]string, body []byte) error
	Fail(err error)
}

// SchemeTaskContext returns the context for the handler of a custom protocol
// request: the window that sent it with the page it shows, the installed IPC
// policy and the application's own origins.
func SchemeTaskContext(task SchemeTask) context.Context {
	ctx := context.Background()
	if task == nil {
		return ctx
	}
	if label := task.WindowLabel(); label != "" {
		ctx = ipc.WithWindowLabel(ctx, label)
	}
	if t, ok := task.(interface {
		windowContext(context.Context) context.Context
	}); ok {
		ctx = t.windowContext(ctx)
	}
	return ctx
}

// SchemeHandler handles custom URL scheme requests registered with a Windows App
// (e.g., "gouri").
type SchemeHandler interface {
	StartURLSchemeTask(task SchemeTask)
	StopURLSchemeTask(task SchemeTask)
}

// SchemeHandlerFunc adapts a function into a SchemeHandler with a no-op StopURLSchemeTask.
type SchemeHandlerFunc func(task SchemeTask)

// StartURLSchemeTask implements SchemeHandler.
func (f SchemeHandlerFunc) StartURLSchemeTask(task SchemeTask) {
	f(task)
}

// StopURLSchemeTask implements SchemeHandler.
func (f SchemeHandlerFunc) StopURLSchemeTask(SchemeTask) {}

// ResolveCustomScheme resolves the registered custom scheme name for rawURL.
// It matches both direct custom-scheme URLs (<scheme>://...) and the Tauri/Wry
// Windows virtual-host convention (http(s)://<scheme>.localhost/...) when no
// explicit port is specified.
func ResolveCustomScheme(rawURL string, hasScheme func(string) bool) (string, bool) {
	if hasScheme == nil {
		return "", false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u == nil {
		return "", false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "" && hasScheme(scheme) {
		return scheme, true
	}
	if (scheme == "http" || scheme == "https") && u.Port() == "" {
		host := strings.ToLower(strings.TrimSpace(u.Hostname()))
		if strings.HasSuffix(host, ".localhost") {
			cand := strings.TrimSuffix(host, ".localhost")
			if cand != "" && !strings.Contains(cand, ".") && hasScheme(cand) {
				return cand, true
			}
		}
	}
	return "", false
}

// SchemeResponseData holds a fully computed HTTP response ready for WebView2's
// CreateWebResourceResponse.
type SchemeResponseData struct {
	StatusCode   int
	ReasonPhrase string
	Headers      map[string]string
	Body         []byte
}

var schemeMIMETable = map[string]string{
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".cjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".map":   "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".wasm":  "application/wasm",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".avif":  "image/avif",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".ico":   "image/x-icon",
	".txt":   "text/plain; charset=utf-8",
	".xml":   "application/xml; charset=utf-8",
	".pdf":   "application/pdf",
	".mp4":   "video/mp4",
	".m4v":   "video/mp4",
	".mov":   "video/quicktime",
	".webm":  "video/webm",
	".mp3":   "audio/mpeg",
	".m4a":   "audio/mp4",
	".aac":   "audio/aac",
	".ogg":   "audio/ogg",
	".flac":  "audio/flac",
	".wav":   "audio/wav",
}

// DetectSchemeMIME resolves the MIME type for assetPath, preferring an explicit
// providerMIME if non-empty.
func DetectSchemeMIME(assetPath, providerMIME string) string {
	if providerMIME != "" {
		return providerMIME
	}
	ext := strings.ToLower(path.Ext(assetPath))
	if ext != "" {
		if mt, ok := schemeMIMETable[ext]; ok {
			return mt
		}
		if mt := mime.TypeByExtension(ext); mt != "" {
			return mt
		}
	}
	return "application/octet-stream"
}

// ReasonPhraseForStatus returns the standard HTTP reason phrase for statusCode.
func ReasonPhraseForStatus(statusCode int) string {
	if text := http.StatusText(statusCode); text != "" {
		return text
	}
	return "OK"
}

// FormatWebView2Headers serializes response headers into the deterministic
// CRLF-delimited format expected by ICoreWebView2Environment::CreateWebResourceResponse.
func FormatWebView2Headers(headers map[string]string) string {
	if len(headers) == 0 {
		return ""
	}
	keys := make([]string, 0, len(headers))
	for k := range headers {
		cleanKey := sanitizeHeaderToken(k)
		if cleanKey != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteString("\r\n")
		}
		b.WriteString(sanitizeHeaderToken(k))
		b.WriteString(": ")
		b.WriteString(sanitizeHeaderToken(headers[k]))
	}
	return b.String()
}

func sanitizeHeaderToken(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	return strings.TrimSpace(s)
}

// FindRangeHeader locates an HTTP Range header case-insensitively.
func FindRangeHeader(headers map[string]string) (string, bool) {
	for k, v := range headers {
		if strings.EqualFold(k, "Range") {
			trimmed := strings.TrimSpace(v)
			if trimmed != "" {
				return trimmed, true
			}
		}
	}
	return "", false
}

// ParseByteRange parses a single RFC 7233 byte range specifier against total bytes.
func ParseByteRange(header string, total int64) (int64, int64, bool) {
	if total <= 0 {
		return 0, 0, false
	}
	trimmed := strings.TrimSpace(header)
	eqIdx := strings.IndexByte(trimmed, '=')
	if eqIdx <= 0 || !strings.EqualFold(strings.TrimSpace(trimmed[:eqIdx]), "bytes") {
		return 0, 0, false
	}
	spec := strings.TrimSpace(trimmed[eqIdx+1:])
	if spec == "" || strings.ContainsRune(spec, ',') {
		return 0, 0, false
	}
	dashIdx := strings.IndexByte(spec, '-')
	if dashIdx < 0 {
		return 0, 0, false
	}
	startStr := strings.TrimSpace(spec[:dashIdx])
	endStr := strings.TrimSpace(spec[dashIdx+1:])
	if startStr == "" && endStr == "" {
		return 0, 0, false
	}
	if startStr == "" {
		suffixLen, valid := parseNonNegDigits(endStr)
		if !valid || suffixLen <= 0 {
			return 0, 0, false
		}
		if suffixLen >= total {
			return 0, total - 1, true
		}
		return total - suffixLen, total - 1, true
	}
	startVal, valid := parseNonNegDigits(startStr)
	if !valid || startVal >= total {
		return 0, 0, false
	}
	if endStr == "" {
		return startVal, total - 1, true
	}
	endVal, valid := parseNonNegDigits(endStr)
	if !valid || endVal < startVal {
		return 0, 0, false
	}
	if endVal >= total {
		endVal = total - 1
	}
	return startVal, endVal, true
}

func parseNonNegDigits(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

// BuildAssetResponse constructs an HTTP 200/206/416/400/404/500 SchemeResponseData
// with HEAD and RFC 7233 byte-Range support matching darwin's scheme handler.
func BuildAssetResponse(provider core.AssetProvider, method, rawURL string, reqHeaders map[string]string) SchemeResponseData {
	return BuildAssetResponseWithCSP(provider, method, rawURL, reqHeaders, "")
}

// BuildAssetResponseWithCSP constructs an asset response and attaches csp as
// Content-Security-Policy on HTML responses when non-empty.
func BuildAssetResponseWithCSP(provider core.AssetProvider, method, rawURL string, reqHeaders map[string]string, csp string) SchemeResponseData {
	isHead := strings.EqualFold(method, http.MethodHead)
	u, err := url.Parse(rawURL)
	if err != nil || u == nil {
		var body []byte
		if !isHead {
			body = []byte("bad request")
		}
		return SchemeResponseData{
			StatusCode:   http.StatusBadRequest,
			ReasonPhrase: ReasonPhraseForStatus(http.StatusBadRequest),
			Headers: map[string]string{
				"Content-Type":   "text/plain; charset=utf-8",
				"Content-Length": "11",
			},
			Body: body,
		}
	}

	if provider == nil {
		var body []byte
		if !isHead {
			body = []byte("not found")
		}
		return SchemeResponseData{
			StatusCode:   http.StatusNotFound,
			ReasonPhrase: ReasonPhraseForStatus(http.StatusNotFound),
			Headers: map[string]string{
				"Content-Type":   "text/plain; charset=utf-8",
				"Content-Length": "9",
			},
			Body: body,
		}
	}

	assetPath := strings.TrimPrefix(u.Path, "/")
	if assetPath == "" {
		assetPath = "index.html"
	}

	data, mimeType, err := provider.ServeAsset(assetPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			var body []byte
			if !isHead {
				body = []byte("not found")
			}
			return SchemeResponseData{
				StatusCode:   http.StatusNotFound,
				ReasonPhrase: ReasonPhraseForStatus(http.StatusNotFound),
				Headers: map[string]string{
					"Content-Type":   "text/plain; charset=utf-8",
					"Content-Length": "9",
				},
				Body: body,
			}
		}
		errBody := []byte(err.Error())
		var body []byte
		if !isHead {
			body = errBody
		}
		return SchemeResponseData{
			StatusCode:   http.StatusInternalServerError,
			ReasonPhrase: ReasonPhraseForStatus(http.StatusInternalServerError),
			Headers: map[string]string{
				"Content-Type":   "text/plain; charset=utf-8",
				"Content-Length": strconv.Itoa(len(errBody)),
			},
			Body: body,
		}
	}

	mimeType = DetectSchemeMIME(assetPath, mimeType)
	total := int64(len(data))

	if rangeHeader, hasRange := FindRangeHeader(reqHeaders); hasRange {
		start, end, ok := ParseByteRange(rangeHeader, total)
		if !ok {
			return SchemeResponseData{
				StatusCode:   http.StatusRequestedRangeNotSatisfiable,
				ReasonPhrase: ReasonPhraseForStatus(http.StatusRequestedRangeNotSatisfiable),
				Headers: map[string]string{
					"Content-Type":   "text/plain; charset=utf-8",
					"Accept-Ranges":  "bytes",
					"Content-Range":  fmt.Sprintf("bytes */%d", total),
					"Content-Length": "0",
					"Cache-Control":  "no-store",
				},
			}
		}
		chunkLen := end - start + 1
		var chunk []byte
		if !isHead {
			chunk = data[start : end+1]
		}
		return SchemeResponseData{
			StatusCode:   http.StatusPartialContent,
			ReasonPhrase: ReasonPhraseForStatus(http.StatusPartialContent),
			Headers: map[string]string{
				"Content-Type":   mimeType,
				"Accept-Ranges":  "bytes",
				"Content-Range":  fmt.Sprintf("bytes %d-%d/%d", start, end, total),
				"Content-Length": strconv.FormatInt(chunkLen, 10),
				"Cache-Control":  "no-cache",
			},
			Body: chunk,
		}
	}

	var respBody []byte
	if !isHead {
		respBody = data
	}
	headers := map[string]string{
		"Content-Type":   mimeType,
		"Content-Length": strconv.FormatInt(total, 10),
		"Accept-Ranges":  "bytes",
		"Cache-Control":  "no-cache",
	}
	if trimmedCSP := strings.TrimSpace(csp); trimmedCSP != "" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(mimeType)), "text/html") {
		headers["Content-Security-Policy"] = trimmedCSP
	}
	return SchemeResponseData{
		StatusCode:   http.StatusOK,
		ReasonPhrase: ReasonPhraseForStatus(http.StatusOK),
		Headers:      headers,
		Body:         respBody,
	}
}

// AssetProviderSchemeHandler adapts a core.AssetProvider into a Windows SchemeHandler.
type AssetProviderSchemeHandler struct {
	Provider core.AssetProvider
	CSP      string
}

// StartURLSchemeTask implements SchemeHandler.
func (h *AssetProviderSchemeHandler) StartURLSchemeTask(task SchemeTask) {
	if task == nil {
		return
	}
	resp := BuildAssetResponseWithCSP(h.Provider, task.Method(), task.URL(), task.Headers(), h.CSP)
	headers := task.Headers()
	_ = task.Respond(resp.StatusCode, ipc.AllowAppReader(SchemeTaskContext(task), headers, resp.Headers), resp.Body)
}

// StopURLSchemeTask implements SchemeHandler.
func (h *AssetProviderSchemeHandler) StopURLSchemeTask(SchemeTask) {}

type fsAssetProvider struct {
	fsys fs.FS
}

func (p *fsAssetProvider) ServeAsset(assetPath string) ([]byte, string, error) {
	clean := path.Clean("/" + assetPath)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" {
		clean = "index.html"
	}
	data, err := fs.ReadFile(p.fsys, clean)
	if err != nil {
		return nil, "", err
	}
	return data, mime.TypeByExtension(path.Ext(clean)), nil
}

func (p *fsAssetProvider) FS() fs.FS {
	return p.fsys
}

// BuildWebView2LoaderCandidates returns the ordered search list of candidate paths
// for WebView2Loader.dll: explicit GOURI_WEBVIEW2_LOADER, next to exe, cwd subdirs,
// and standard system DLL search fallback.
func BuildWebView2LoaderCandidates(envLoader, exePath, cwd string, envLookup func(string) string) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return
		}
		key := strings.ToLower(trimmed)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}

	if envLoader != "" {
		add(envLoader)
	}
	if exePath != "" {
		exeDir := filepath.Dir(exePath)
		add(filepath.Join(exeDir, "WebView2Loader.dll"))
		add(filepath.Join(exeDir, "lib", "WebView2Loader.dll"))
	}
	if cwd != "" {
		add(filepath.Join(cwd, "WebView2Loader.dll"))
		add(filepath.Join(cwd, "lib", "WebView2Loader.dll"))
		add(filepath.Join(cwd, "bin", "WebView2Loader.dll"))
	}
	if envLookup != nil {
		if sysRoot := strings.TrimSpace(envLookup("SystemRoot")); sysRoot != "" {
			add(filepath.Join(sysRoot, "System32", "WebView2Loader.dll"))
		}
	}
	// Bare filename delegates to Windows' default DLL search path (PATH / KnownDLLs).
	add("WebView2Loader.dll")
	return out
}

// BuildEmbeddedWebViewRoots returns standard Evergreen Microsoft Edge WebView2 Runtime
// application root directories where EmbeddedBrowserWebView.dll can be discovered when
// no standalone WebView2Loader.dll is bundled.
func BuildEmbeddedWebViewRoots(envLookup func(string) string) []string {
	if envLookup == nil {
		return nil
	}
	var roots []string
	seen := make(map[string]struct{})
	addRoot := func(base string) {
		trimmed := strings.TrimSpace(base)
		if trimmed == "" {
			return
		}
		p := filepath.Join(trimmed, "Microsoft", "EdgeWebView", "Application")
		key := strings.ToLower(p)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		roots = append(roots, p)
	}
	addRoot(envLookup("ProgramFiles(x86)"))
	addRoot(envLookup("ProgramFiles"))
	addRoot(envLookup("LOCALAPPDATA"))
	return roots
}
