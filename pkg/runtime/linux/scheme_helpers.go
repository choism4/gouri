package linux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	defaultGouriBaseURL  = "gouri://localhost/"
	defaultGouriEntryURL = "gouri://localhost/"
)

// SchemeTask represents an active custom URL scheme request from WebKitGTK
// (WebKitURISchemeRequest) that can be responded to synchronously or asynchronously.
type SchemeTask interface {
	URL() string
	Method() string
	Headers() map[string]string
	Body() []byte
	WindowLabel() string
	Respond(statusCode int, headers map[string]string, body []byte) error
	Fail(err error)
	Raw() uintptr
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

// SchemeHandler handles custom URL scheme requests registered with an App
// before WebKitWebView instantiation.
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
	".oga":   "audio/ogg",
	".opus":  "audio/ogg",
	".ogv":   "video/ogg",
	".mkv":   "video/x-matroska",
}

func detectSchemeMIME(assetPath, providerMIME string) string {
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

func findSchemeRangeHeader(headers map[string]string) (string, bool) {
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

func parseSchemeByteRange(header string, total int64) (int64, int64, bool) {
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
		suffixLen, valid := parseSchemeNonNegDigits(endStr)
		if !valid || suffixLen <= 0 {
			return 0, 0, false
		}
		if suffixLen >= total {
			return 0, total - 1, true
		}
		return total - suffixLen, total - 1, true
	}
	startVal, valid := parseSchemeNonNegDigits(startStr)
	if !valid || startVal >= total {
		return 0, 0, false
	}
	if endStr == "" {
		return startVal, total - 1, true
	}
	endVal, valid := parseSchemeNonNegDigits(endStr)
	if !valid || endVal < startVal {
		return 0, 0, false
	}
	if endVal >= total {
		endVal = total - 1
	}
	return startVal, endVal, true
}

func parseSchemeNonNegDigits(s string) (int64, bool) {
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

func statusReasonPhrase(statusCode int) string {
	if text := http.StatusText(statusCode); text != "" {
		return text
	}
	return "OK"
}

type localFileRoot struct {
	abs  string
	real string
}

func makeLocalFileRoots(roots []string) []localFileRoot {
	var out []localFileRoot
	for _, r := range roots {
		trimmed := strings.TrimSpace(r)
		if trimmed == "" {
			continue
		}
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			continue
		}
		abs = filepath.Clean(abs)
		realPath := ""
		if resolved, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
			realPath = filepath.Clean(resolved)
		}
		out = append(out, localFileRoot{abs: abs, real: realPath})
	}
	return out
}

func (lr localFileRoot) matchesCandidate(absCandidate string) bool {
	if isStrictChildPath(absCandidate, lr.abs) {
		return true
	}
	return lr.real != "" && isStrictChildPath(absCandidate, lr.real)
}

func isStrictChildPath(target, root string) bool {
	if target == "" || root == "" {
		return false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func hasUnsafePathTokens(raw string) bool {
	if strings.ContainsRune(raw, '\x00') || strings.ContainsRune(raw, '\\') {
		return true
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

type ipcResponseSchemeHandler struct {
	store  *ipc.ResponseStore
	direct func(task SchemeTask) bool
	stop   func(task SchemeTask)
	next   SchemeHandler
}

func (h *ipcResponseSchemeHandler) StartURLSchemeTask(task SchemeTask) {
	if task == nil {
		return
	}
	if h.store != nil {
		if status, headers, body, handled := h.store.ServeHTTPResponse(task.Method(), task.URL(), task.Headers()); handled {
			_ = task.Respond(status, headers, body)
			return
		}
	}
	if h.direct != nil && h.direct(task) {
		return
	}
	if h.next != nil {
		h.next.StartURLSchemeTask(task)
		return
	}
	respondText(task, http.StatusNotFound, "not found", strings.EqualFold(task.Method(), http.MethodHead))
}

func (h *ipcResponseSchemeHandler) StopURLSchemeTask(task SchemeTask) {
	if h.stop != nil {
		h.stop(task)
	}
	if h.next != nil {
		h.next.StopURLSchemeTask(task)
	}
}

// assetProviderSchemeHandler serves gouri:// custom scheme requests supporting:
//  1. Binary fast-path routes (gouri://localhost/binary/<name> and gouri://binary/<name>)
//  2. Local file root serving (with symlink containment & path traversal rejection)
//  3. Embedded/custom core.AssetProvider serving
//  4. Full HTTP 200 / 206 Partial Content / 416 Range Not Satisfiable / HEAD support
type assetProviderSchemeHandler struct {
	provider   core.AssetProvider
	binaries   *ipc.BinaryRegistry
	localRoots []localFileRoot
	csp        string
}

func (h *assetProviderSchemeHandler) StartURLSchemeTask(task SchemeTask) {
	if task == nil {
		return
	}
	ctx := SchemeTaskContext(task)
	reqHeaders := task.Headers()
	task = readableTask{SchemeTask: task, ctx: ctx, reqHeaders: reqHeaders}
	isHead := strings.EqualFold(task.Method(), http.MethodHead)
	rawURL := task.URL()

	// 1. Binary fast-path: gouri://localhost/binary/<name> or gouri://binary/<name>.
	if name, query, isBinary, parseErr := parseBinarySchemeRoute(rawURL); parseErr != nil {
		respondText(task, http.StatusBadRequest, parseErr.Error(), isHead)
		return
	} else if isBinary {
		if err := ipc.CheckBinaryRequest(ctx, reqHeaders); err != nil {
			refuseTask(task, err, isHead)
			return
		}
		h.serveBinary(ctx, task, name, query, isHead)
		return
	}

	// 2. Local file roots (if configured) for convertFileSrc URLs.
	if len(h.localRoots) > 0 {
		if filePath, totalSize, handled, err := h.resolveLocalFile(rawURL); handled {
			if refused := ipc.CheckAppResource(ctx, reqHeaders); refused != nil {
				refuseTask(task, refused, isHead)
				return
			}
			if err != nil {
				respondError(task, err, isHead)
				return
			}
			serveLocalFileTask(task, filePath, totalSize, isHead)
			return
		}
	}

	// 3. Static / embedded AssetProvider.
	if h.provider == nil {
		respondText(task, http.StatusNotFound, "not found", isHead)
		return
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		respondText(task, http.StatusBadRequest, "bad request", isHead)
		return
	}
	assetPath := strings.TrimPrefix(u.Path, "/")
	if assetPath == "" {
		assetPath = "index.html"
	}
	if hasUnsafePathTokens(assetPath) {
		respondText(task, http.StatusBadRequest, "invalid asset path", isHead)
		return
	}

	data, mimeType, err := h.provider.ServeAsset(assetPath)
	if err != nil {
		respondError(task, err, isHead)
		return
	}

	mimeType = detectSchemeMIME(assetPath, mimeType)
	respondBytesWithRange(task, data, mimeType, "no-cache", isHead, h.csp)
}

// readableTask answers so that only the application's own pages can read it.
type readableTask struct {
	SchemeTask
	ctx        context.Context
	reqHeaders map[string]string
}

func (t readableTask) Respond(statusCode int, headers map[string]string, body []byte) error {
	return t.SchemeTask.Respond(statusCode, ipc.AllowAppReader(t.ctx, t.reqHeaders, headers), body)
}

func refuseTask(task SchemeTask, err error, isHead bool) {
	slog.Default().Warn("app_resource_refused", "url", task.URL(), "error", err.Error())
	respondText(task, http.StatusForbidden, err.Error(), isHead)
}

func (h *assetProviderSchemeHandler) StopURLSchemeTask(SchemeTask) {}

func (h *assetProviderSchemeHandler) serveBinary(ctx context.Context, task SchemeTask, name string, query map[string]string, isHead bool) {
	if strings.EqualFold(task.Method(), http.MethodOptions) {
		_ = task.Respond(http.StatusNoContent, map[string]string{
			"Cache-Control":                "no-store",
			"Access-Control-Allow-Methods": "GET, POST, OPTIONS",
			"Access-Control-Allow-Headers": "*",
		}, nil)
		return
	}
	if name == "" {
		respondText(task, http.StatusBadRequest, "binary resource name must not be empty", isHead)
		return
	}
	if h.binaries == nil {
		respondText(task, http.StatusNotFound, "binary resource not found", isHead)
		return
	}
	data, mimeType, err := h.binaries.Serve(ctx, name, query)
	if err != nil {
		msg := err.Error()
		switch {
		case strings.HasPrefix(msg, ipc.ErrCodeNotFound+":"):
			respondText(task, http.StatusNotFound, msg, isHead)
		case strings.HasPrefix(msg, ipc.ErrCodeInvalidArgs+":"):
			respondText(task, http.StatusBadRequest, msg, isHead)
		default:
			respondText(task, http.StatusInternalServerError, msg, isHead)
		}
		return
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	respondBytesWithRange(task, data, mimeType, "no-store", isHead)
}

func (h *assetProviderSchemeHandler) resolveLocalFile(rawURL string) (string, int64, bool, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", 0, true, err
	}
	rel := strings.TrimPrefix(u.Path, "/")
	if rel == "" {
		return "", 0, false, nil
	}
	if hasUnsafePathTokens(rel) {
		return "", 0, true, fs.ErrInvalid
	}
	unescaped, err := url.PathUnescape(rel)
	if err != nil {
		return "", 0, true, fs.ErrInvalid
	}
	if hasUnsafePathTokens(unescaped) {
		return "", 0, true, fs.ErrInvalid
	}

	fromSlash := filepath.FromSlash(unescaped)
	var absCandidate string
	if filepath.IsAbs(fromSlash) {
		absCandidate = filepath.Clean(fromSlash)
	} else {
		absCandidate = filepath.Clean(string(filepath.Separator) + fromSlash)
	}
	for _, lr := range h.localRoots {
		if lr.matchesCandidate(absCandidate) {
			realPath, size, valErr := validateLocalFile(absCandidate, lr)
			return realPath, size, true, valErr
		}
	}
	return "", 0, false, nil
}

func validateLocalFile(candidate string, lr localFileRoot) (string, int64, error) {
	effectiveRoot := lr.real
	if effectiveRoot == "" {
		resolved, err := filepath.EvalSymlinks(lr.abs)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return "", 0, fs.ErrNotExist
			}
			return "", 0, err
		}
		effectiveRoot = filepath.Clean(resolved)
	}
	realCandidate, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", 0, fs.ErrNotExist
		}
		return "", 0, err
	}
	realCandidate = filepath.Clean(realCandidate)
	if !isStrictChildPath(realCandidate, effectiveRoot) {
		return "", 0, fs.ErrPermission
	}
	info, err := os.Stat(realCandidate)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, fs.ErrNotExist
	}
	return realCandidate, info.Size(), nil
}

func serveLocalFileTask(task SchemeTask, filePath string, totalSize int64, isHead bool) {
	mimeType := detectSchemeMIME(filePath, "")

	if rangeHeader, hasRange := findSchemeRangeHeader(task.Headers()); hasRange {
		start, end, ok := parseSchemeByteRange(rangeHeader, totalSize)
		if !ok {
			respond416(task, totalSize)
			return
		}
		chunkLen := end - start + 1
		var chunk []byte
		if !isHead {
			var err error
			chunk, err = readFileSlice(filePath, start, chunkLen)
			if err != nil {
				respondError(task, err, isHead)
				return
			}
			chunkLen = int64(len(chunk))
			end = start + chunkLen - 1
		}
		_ = task.Respond(http.StatusPartialContent, map[string]string{
			"Content-Type":   mimeType,
			"Accept-Ranges":  "bytes",
			"Content-Range":  fmt.Sprintf("bytes %d-%d/%d", start, end, totalSize),
			"Content-Length": strconv.FormatInt(chunkLen, 10),
			"Cache-Control":  "no-cache",
		}, chunk)
		return
	}

	var body []byte
	if !isHead {
		var err error
		body, err = os.ReadFile(filePath)
		if err != nil {
			respondError(task, err, isHead)
			return
		}
		totalSize = int64(len(body))
	}
	_ = task.Respond(http.StatusOK, map[string]string{
		"Content-Type":   mimeType,
		"Content-Length": strconv.FormatInt(totalSize, 10),
		"Accept-Ranges":  "bytes",
		"Cache-Control":  "no-cache",
	}, body)
}

func readFileSlice(filePath string, start, length int64) ([]byte, error) {
	if length <= 0 {
		return []byte{}, nil
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	buf := make([]byte, length)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:n], nil
}

func respondBytesWithRange(task SchemeTask, data []byte, mimeType, cacheControl string, isHead bool, cspOpt ...string) {
	csp := ""
	if len(cspOpt) > 0 {
		csp = strings.TrimSpace(cspOpt[0])
	}
	total := int64(len(data))
	if rangeHeader, hasRange := findSchemeRangeHeader(task.Headers()); hasRange {
		start, end, ok := parseSchemeByteRange(rangeHeader, total)
		if !ok {
			respond416(task, total)
			return
		}
		chunkLen := end - start + 1
		var chunk []byte
		if !isHead {
			chunk = data[start : end+1]
		}
		_ = task.Respond(http.StatusPartialContent, map[string]string{
			"Content-Type":           mimeType,
			"Accept-Ranges":          "bytes",
			"Content-Range":          fmt.Sprintf("bytes %d-%d/%d", start, end, total),
			"Content-Length":         strconv.FormatInt(chunkLen, 10),
			"Cache-Control":          cacheControl,
			"X-Content-Type-Options": "nosniff",
		}, chunk)
		return
	}

	var respBody []byte
	if !isHead {
		respBody = data
	}
	headers := map[string]string{
		"Content-Type":           mimeType,
		"Content-Length":         strconv.FormatInt(total, 10),
		"Accept-Ranges":          "bytes",
		"Cache-Control":          cacheControl,
		"X-Content-Type-Options": "nosniff",
	}
	if csp != "" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(mimeType)), "text/html") {
		headers["Content-Security-Policy"] = csp
	}
	_ = task.Respond(http.StatusOK, headers, respBody)
}

func respond416(task SchemeTask, total int64) {
	_ = task.Respond(http.StatusRequestedRangeNotSatisfiable, map[string]string{
		"Content-Type":   "text/plain; charset=utf-8",
		"Accept-Ranges":  "bytes",
		"Content-Range":  fmt.Sprintf("bytes */%d", total),
		"Content-Length": "0",
		"Cache-Control":  "no-store",
	}, nil)
}

func respondText(task SchemeTask, statusCode int, msg string, isHead bool) {
	raw := []byte(msg)
	var body []byte
	if !isHead {
		body = raw
	}
	_ = task.Respond(statusCode, map[string]string{
		"Content-Type":   "text/plain; charset=utf-8",
		"Content-Length": strconv.Itoa(len(raw)),
	}, body)
}

func respondError(task SchemeTask, err error, isHead bool) {
	switch {
	case errors.Is(err, fs.ErrInvalid):
		respondText(task, http.StatusBadRequest, err.Error(), isHead)
	case errors.Is(err, fs.ErrPermission):
		respondText(task, http.StatusForbidden, err.Error(), isHead)
	case errors.Is(err, fs.ErrNotExist):
		respondText(task, http.StatusNotFound, "not found", isHead)
	default:
		respondText(task, http.StatusInternalServerError, err.Error(), isHead)
	}
}

func parseBinarySchemeRoute(rawURL string) (name string, query map[string]string, isBinary bool, err error) {
	trimmed := strings.TrimSpace(rawURL)
	var host, p, rawQuery string

	if strings.Contains(trimmed, "://") {
		u, parseErr := url.Parse(trimmed)
		if parseErr != nil {
			return "", nil, false, fmt.Errorf("invalid URL: %w", parseErr)
		}
		host = strings.ToLower(u.Host)
		p = u.Path
		rawQuery = u.RawQuery
	} else {
		if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
			trimmed = trimmed[:idx]
		}
		p, rawQuery, _ = strings.Cut(trimmed, "?")
	}

	if host == "binary" {
		isBinary = true
		name = strings.TrimPrefix(p, "/")
	} else {
		rel := strings.TrimPrefix(p, "/")
		switch {
		case rel == "binary":
			isBinary = true
			name = ""
		case strings.HasPrefix(rel, "binary/"):
			isBinary = true
			name = strings.TrimPrefix(rel, "binary/")
		}
	}

	if !isBinary {
		return "", nil, false, nil
	}
	if hasUnsafePathTokens(name) {
		return "", nil, true, errors.New("path traversal rejected in binary route")
	}
	if name != "" {
		unescaped, unescapeErr := url.PathUnescape(name)
		if unescapeErr != nil {
			return "", nil, true, fmt.Errorf("invalid binary path: %w", unescapeErr)
		}
		if hasUnsafePathTokens(unescaped) {
			return "", nil, true, errors.New("path traversal rejected in binary route")
		}
		name = strings.TrimPrefix(unescaped, "/")
	}
	if rawQuery != "" {
		if vals, qErr := url.ParseQuery(rawQuery); qErr == nil && len(vals) > 0 {
			query = make(map[string]string, len(vals))
			for k, v := range vals {
				if len(v) > 0 {
					query[k] = v[0]
				} else {
					query[k] = ""
				}
			}
		}
	}
	return name, query, true, nil
}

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

// resolveWindowInitialURL determines the initial URL to load for a newly
// created window, matching darwin's exact precedence rules.
func resolveWindowInitialURL(
	opts core.WindowOptions,
	cfg core.Config,
	hasCfg bool,
	smokeTest bool,
	devMode bool,
	hasGouriScheme bool,
	envDevURL string,
	envDev string,
) string {
	baseURL, hasBase := resolveWindowBaseURL(cfg, hasCfg, smokeTest, devMode, hasGouriScheme, envDevURL, envDev)

	if explicit := strings.TrimSpace(opts.URL); explicit != "" {
		lower := strings.ToLower(explicit)
		if strings.Contains(explicit, "://") || strings.HasPrefix(lower, "about:") {
			return explicit
		}
		if baseURL == "" {
			baseURL = defaultGouriBaseURL
		}
		return resolveRelativeURL(baseURL, explicit)
	}

	if baseURL != "" {
		if strings.EqualFold(baseURL, defaultGouriBaseURL) {
			return defaultGouriEntryURL
		}
		return baseURL
	}
	if hasBase {
		return defaultGouriEntryURL
	}
	return ""
}

func resolveWindowBaseURL(
	cfg core.Config,
	hasCfg bool,
	smokeTest bool,
	devMode bool,
	hasGouriScheme bool,
	envDevURL string,
	envDev string,
) (string, bool) {
	if trimmed := strings.TrimSpace(envDevURL); trimmed != "" {
		return trimmed, true
	}
	if !smokeTest && (devMode || isTruthy(envDev)) && hasCfg {
		if devURL := strings.TrimSpace(cfg.Build.DevURL); devURL != "" {
			return devURL, true
		}
	}
	if hasGouriScheme || hasCfg {
		return defaultGouriBaseURL, true
	}
	return "", false
}

func resolveRelativeURL(baseURL, rel string) string {
	baseParsed, baseErr := url.Parse(baseURL)
	relParsed, relErr := url.Parse(rel)
	if baseErr == nil && relErr == nil {
		if baseParsed.Path == "" {
			baseParsed.Path = "/"
		}
		return baseParsed.ResolveReference(relParsed).String()
	}
	if strings.HasPrefix(rel, "?") || strings.HasPrefix(rel, "#") {
		return strings.TrimRight(baseURL, "/") + "/" + rel
	}
	return strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(rel, "/")
}

func extractWindowLabelFromIPC(raw []byte, fallbackID string) string {
	var envelope struct {
		WindowLabel string `json:"windowLabel"`
	}
	if json.Unmarshal(raw, &envelope) == nil {
		if trimmed := strings.TrimSpace(envelope.WindowLabel); trimmed != "" {
			return trimmed
		}
	}
	if trimmed := strings.TrimSpace(fallbackID); trimmed != "" {
		return trimmed
	}
	return core.DefaultWindowLabel
}
