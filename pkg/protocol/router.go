package protocol

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/csp"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

var _ core.AssetProvider = (*Router)(nil)

// SchemeResponse represents the complete response produced by the gouri://
// scheme router for a custom URL scheme request.
type SchemeResponse struct {
	Data       []byte
	MimeType   string
	StatusCode int
	Headers    map[string]string
}

// RouterOption configures a Router.
type RouterOption func(*Router)

const defaultLocalAssetPrefix = "asset"

type localRoot struct {
	abs  string
	real string
}

// Router unifies gouri:// custom scheme routing across static/embedded assets,
// local filesystem roots (convertFileSrc), live dev-server proxying, and
// high-throughput zero-JSON binary fast-paths.
type Router struct {
	binaryAssetFallback bool
	assets              core.AssetProvider
	binaries            *ipc.BinaryRegistry
	ipcResponses        *ipc.ResponseStore
	directIPC           ipc.DirectIPCHandler
	localRoots          []localRoot
	localAssetPrefix    string
	csp                 string
	rangeCfg            RangeConfig
}

// NewRouter constructs a Router configured with the given options.
func NewRouter(opts ...RouterOption) *Router {
	r := &Router{
		binaries:         ipc.NewBinaryRegistry(),
		localAssetPrefix: defaultLocalAssetPrefix,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	if r.binaries == nil {
		r.binaries = ipc.NewBinaryRegistry()
	}
	if r.localAssetPrefix == "" {
		r.localAssetPrefix = defaultLocalAssetPrefix
	}
	return r
}

// NewStaticFromConfig builds a Router for static assets without linking the development proxy.
func NewStaticFromConfig(cfg core.Config, binaries *ipc.BinaryRegistry, opts ...RouterOption) (*Router, error) {
	if binaries == nil {
		binaries = ipc.NewBinaryRegistry()
	}

	var assets core.AssetProvider
	policy := strings.TrimSpace(cfg.App.Security.CSP)
	if cfg.Assets != nil {
		var fsOpts []FSOption
		if policy != "" {
			fsOpts = append(fsOpts, WithHeaders(map[string]string{
				"Content-Security-Policy": csp.AllowCommands(policy),
			}))
		}
		assets = NewFSAssetProvider(cfg.Assets, fsOpts...)
	}

	baseOpts := make([]RouterOption, 0, 3+len(opts))
	baseOpts = append(baseOpts, WithBinaryRegistry(binaries))
	if policy != "" {
		baseOpts = append(baseOpts, WithCSP(policy))
	}
	if assets != nil {
		baseOpts = append(baseOpts, WithAssetProvider(assets))
	}
	baseOpts = append(baseOpts, opts...)
	return NewRouter(baseOpts...), nil
}

// NewFromConfig builds a Router from core.Config, routing non-binary requests to
// DevProxyProvider when devMode is true or FSAssetProvider when devMode is false.
// A program made by gouri build ignores devMode.
func NewFromConfig(cfg core.Config, devMode bool, binaries *ipc.BinaryRegistry, opts ...RouterOption) (*Router, error) {
	if !buildmode.DevMode(devMode) {
		return NewStaticFromConfig(cfg, binaries, opts...)
	}
	if binaries == nil {
		binaries = ipc.NewBinaryRegistry()
	}

	// Keep proxy responses unchanged unless the project supplied a development policy.
	policy := strings.TrimSpace(cfg.App.Security.DevCSP)
	if strings.TrimSpace(cfg.Build.DevURL) == "" {
		return nil, fmt.Errorf("%w: devMode enabled but build.devUrl is empty", ErrInvalidDevURL)
	}
	proxy, err := NewDevProxyProvider(cfg.Build.DevURL)
	if err != nil {
		return nil, err
	}

	baseOpts := make([]RouterOption, 0, 3+len(opts))
	baseOpts = append(baseOpts, WithBinaryRegistry(binaries))
	if policy != "" {
		baseOpts = append(baseOpts, WithCSP(policy))
	}
	baseOpts = append(baseOpts, WithAssetProvider(proxy))
	baseOpts = append(baseOpts, opts...)
	return NewRouter(baseOpts...), nil
}

// WithBinaryAssetFallback lets ordinary files under /binary/ coexist with
// registered binary resources. The binary host remains reserved.
func WithBinaryAssetFallback() RouterOption {
	return func(r *Router) { r.binaryAssetFallback = true }
}

func (r *Router) binaryRoute(raw string) (string, map[string]string, bool, error) {
	name, query, binary, err := parseBinaryRoute(raw)
	if err == nil && binary && r.binaryAssetFallback && (r.binaries == nil || !r.binaries.Has(name)) {
		u, parseErr := url.Parse(strings.TrimSpace(raw))
		if parseErr == nil && !strings.EqualFold(u.Host, "binary") {
			return "", nil, false, nil
		}
	}
	return name, query, binary, err
}

// WithAssetProvider sets the fallback core.AssetProvider (FSAssetProvider or DevProxyProvider).
func WithAssetProvider(provider core.AssetProvider) RouterOption {
	return func(r *Router) {
		r.assets = provider
	}
}

// WithCSP configures a fallback Content-Security-Policy header automatically attached to
// HTML responses when the underlying asset provider did not already set one. A policy that lets the page connect to
// gouri: gets the addresses of the commands, ipc: and http://ipc.localhost, too.
func WithCSP(policy string) RouterOption {
	return func(r *Router) {
		r.csp = csp.AllowCommands(strings.TrimSpace(policy))
	}
}

// WithBinaryRegistry mounts an existing *ipc.BinaryRegistry on the binary fast-path.
func WithBinaryRegistry(binaries *ipc.BinaryRegistry) RouterOption {
	return func(r *Router) {
		if binaries != nil {
			r.binaries = binaries
		}
	}
}

// WithIPCResponseStore mounts an *ipc.ResponseStore to serve one-shot large
// IPC responses on gouri://__ipc_res__/<token> and /__ipc_res__/<token>.
func WithIPCResponseStore(store *ipc.ResponseStore) RouterOption {
	return func(r *Router) {
		r.ipcResponses = store
	}
}

// WithDirectIPCHandler mounts a direct single-hop IPC handler on
// gouri://__ipc__/<cmd> and /__ipc__/<cmd>.
func WithDirectIPCHandler(handler ipc.DirectIPCHandler) RouterOption {
	return func(r *Router) {
		r.directIPC = handler
	}
}

// WithRawIPCHandler mounts a pre-encoded raw-byte IPC handler on
// gouri://__ipc__/<cmd> and /__ipc__/<cmd> with zero intermediate marshaling.
func WithRawIPCHandler(handler ipc.RawIPCHandler) RouterOption {
	return func(r *Router) {
		r.directIPC = ipc.NewDirectIPCHandlerFromRaw(handler)
	}
}

// WithIPCRouter mounts an *ipc.Router to serve single-hop direct IPC requests
// on gouri://__ipc__/<cmd> and /__ipc__/<cmd>.
func WithIPCRouter(router *ipc.Router) RouterOption {
	return func(r *Router) {
		if router != nil {
			r.directIPC = router.DirectIPCHandler()
		}
	}
}

// WithBinaryHandler registers a dynamic binary endpoint on the router's BinaryRegistry.
func WithBinaryHandler(name string, handler ipc.BinaryHandler) RouterOption {
	return func(r *Router) {
		r.RegisterBinary(name, handler)
	}
}

// WithStaticBinary registers an immutable byte slice on the router's BinaryRegistry.
func WithStaticBinary(name string, data []byte, mimeType string) RouterOption {
	return func(r *Router) {
		r.RegisterStaticBinary(name, data, mimeType)
	}
}

// WithLocalFileRoot authorizes one or more local filesystem root directories for
// serving convertFileSrc(...) URLs (both direct gouri://localhost/<abs-path> and
// gouri://localhost/<prefix>/<path>) with strict path cleaning and symlink containment.
func WithLocalFileRoot(roots ...string) RouterOption {
	return func(r *Router) {
		for _, root := range roots {
			trimmed := strings.TrimSpace(root)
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
			r.localRoots = append(r.localRoots, localRoot{
				abs:  abs,
				real: realPath,
			})
		}
	}
}

// WithLocalAssetPrefix overrides the URL prefix (default "asset") under which
// local file roots may also be addressed (e.g. gouri://localhost/<prefix>/...).
func WithLocalAssetPrefix(prefix string) RouterOption {
	return func(r *Router) {
		cleaned := strings.Trim(strings.TrimSpace(prefix), "/")
		if cleaned != "" && !hasUnsafePathTokens(cleaned) {
			r.localAssetPrefix = cleaned
		}
	}
}

// WithRangeConfig configures byte-range chunk caps and read buffering for
// local file responses served by the router.
func WithRangeConfig(cfg RangeConfig) RouterOption {
	return func(r *Router) {
		r.rangeCfg = cfg
	}
}

// Binaries returns the mounted BinaryRegistry.
func (r *Router) Binaries() *ipc.BinaryRegistry {
	if r == nil {
		return nil
	}
	return r.binaries
}

// IPCResponses returns the mounted IPC ResponseStore, or nil if unset.
func (r *Router) IPCResponses() *ipc.ResponseStore {
	if r == nil {
		return nil
	}
	return r.ipcResponses
}

// Assets returns the mounted fallback AssetProvider.
func (r *Router) Assets() core.AssetProvider {
	if r == nil {
		return nil
	}
	return r.assets
}

// RegisterBinary mounts a dynamic binary handler at gouri://localhost/binary/<name>
// and gouri://binary/<name>.
func (r *Router) RegisterBinary(name string, handler ipc.BinaryHandler) {
	if r == nil {
		return
	}
	if r.binaries == nil {
		r.binaries = ipc.NewBinaryRegistry()
	}
	r.binaries.Register(name, handler)
}

// RegisterStaticBinary mounts a static byte slice at gouri://localhost/binary/<name>
// and gouri://binary/<name>.
func (r *Router) RegisterStaticBinary(name string, data []byte, mimeType string) {
	if r == nil {
		return
	}
	if r.binaries == nil {
		r.binaries = ipc.NewBinaryRegistry()
	}
	r.binaries.RegisterStatic(name, data, mimeType)
}

// ServeAsset implements core.AssetProvider, supporting binary fast-path routes,
// configured local file roots (convertFileSrc), and asset/dev fallback routes.
func (r *Router) ServeAsset(assetPath string) ([]byte, string, error) {
	if r == nil {
		return nil, "", fs.ErrNotExist
	}

	if name, query, isBinary, err := r.binaryRoute(assetPath); err != nil {
		return nil, "", err
	} else if isBinary {
		if r.binaries == nil {
			return nil, "", fmt.Errorf("%w: binary registry not configured", fs.ErrNotExist)
		}
		if name == "" {
			return nil, "", fmt.Errorf("%s: binary resource name must not be empty", ipc.ErrCodeInvalidArgs)
		}
		return r.binaries.Serve(context.Background(), name, query)
	}

	if data, mimeType, handled, err := r.resolveLocalAsset(assetPath); handled {
		return data, mimeType, err
	}

	if r.assets == nil {
		return nil, "", fs.ErrNotExist
	}
	return r.assets.ServeAsset(assetPath)
}

// ServeLocalAsset serves assetPath strictly from the Router's configured
// WithLocalFileRoot directories (supporting both direct convertFileSrc URLs
// and /<prefix>/... URLs), rejecting traversal and outside-root paths.
func (r *Router) ServeLocalAsset(assetPath string) ([]byte, string, error) {
	if r == nil {
		return nil, "", fs.ErrNotExist
	}
	cleanRel, err := cleanRelativePath(assetPath)
	if err != nil {
		return nil, "", err
	}
	if len(r.localRoots) == 0 {
		return nil, "", ErrForbidden
	}
	if cleanRel == "" {
		return nil, "", fs.ErrNotExist
	}
	data, mimeType, handled, resolveErr := r.resolveLocalAsset(assetPath)
	if handled {
		return data, mimeType, resolveErr
	}

	// Also allow relative paths within configured local roots even when an
	// embedded asset provider is also mounted.
	if realPath, _, found, relErr := r.findRelativeInLocalRoots(cleanRel); relErr != nil {
		return nil, "", relErr
	} else if found {
		return readFullLocalFile(realPath)
	}

	absCandidate := cleanRelToAbsPath(cleanRel)
	if _, statErr := os.Lstat(absCandidate); statErr == nil {
		return nil, "", ErrForbidden
	}
	return nil, "", fs.ErrNotExist
}

// HandleURL dispatches a GET request for rawURL through the router.
func (r *Router) HandleURL(ctx context.Context, rawURL string) *SchemeResponse {
	return r.Handle(ctx, http.MethodGet, rawURL, nil, nil)
}

// HandleURLWithHeaders dispatches a GET request for rawURL with request headers
// (such as HTTP Range) through the router.
func (r *Router) HandleURLWithHeaders(ctx context.Context, rawURL string, reqHeaders map[string]string) *SchemeResponse {
	return r.Handle(ctx, http.MethodGet, rawURL, reqHeaders, nil)
}

// Handle dispatches a full custom-scheme request through the binary fast-path,
// configured local file roots, or the configured asset/dev provider.
func (r *Router) Handle(ctx context.Context, method, rawURL string, reqHeaders map[string]string, reqBody []byte) *SchemeResponse {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return textResponse(http.StatusInternalServerError, "protocol router is nil")
	}

	if r.ipcResponses != nil {
		if status, hdrs, body, handled := r.ipcResponses.ServeHTTPResponse(method, rawURL, reqHeaders); handled {
			return &SchemeResponse{
				Data:       body,
				MimeType:   hdrs["Content-Type"],
				StatusCode: status,
				Headers:    hdrs,
			}
		}
	}

	if r.directIPC != nil {
		if status, hdrs, body, handled := ipc.ServeDirectIPCHTTP(ctx, r.directIPC, method, rawURL, reqHeaders, reqBody); handled {
			return &SchemeResponse{
				Data:       body,
				MimeType:   hdrs["Content-Type"],
				StatusCode: status,
				Headers:    hdrs,
			}
		}
	}

	resp := r.handleContent(ctx, method, rawURL, reqHeaders, reqBody)
	if resp == nil {
		return nil
	}
	if r.devProxy() == nil {
		for name, v := range resp.Headers {
			if strings.EqualFold(name, "Access-Control-Allow-Origin") && v != "" {
				// The application set it with WithExtraHeaders.
				return resp
			}
		}
	}
	resp.Headers = ipc.AllowAppReader(ctx, reqHeaders, resp.Headers)
	return resp
}

type devProxy interface {
	isDevProxySelf(self any) bool
	serveDevRequest(ctx context.Context, method, rawURL string, reqHeaders map[string]string, reqBody []byte) (*SchemeResponse, error)
}

func (r *Router) devProxy() devProxy {
	if p, ok := r.assets.(devProxy); ok && p != nil && p.isDevProxySelf(r.assets) {
		return p
	}
	return nil
}

// handleContent answers everything but commands. Handle adds who may read it.
func (r *Router) handleContent(ctx context.Context, method, rawURL string, reqHeaders map[string]string, reqBody []byte) *SchemeResponse {
	name, query, isBinary, parseErr := r.binaryRoute(rawURL)
	if parseErr != nil {
		return textResponse(http.StatusBadRequest, parseErr.Error())
	}
	if isBinary {
		if err := ipc.CheckBinaryRequest(ctx, reqHeaders); err != nil {
			return refusedResponse(method, err)
		}
		resp := r.handleBinary(ctx, method, name, query)
		if resp != nil && resp.StatusCode == http.StatusOK {
			return applyMethodAndRangeToResponse(resp, method, reqHeaders)
		}
		if resp != nil && strings.EqualFold(method, http.MethodHead) {
			resp.Data = nil
		}
		return resp
	}

	if filePath, totalSize, handled, err := r.resolveLocalAssetFile(rawURL); handled {
		if refused := ipc.CheckAppResource(ctx, reqHeaders); refused != nil {
			return refusedResponse(method, refused)
		}
		if err != nil {
			resp := errorResponse(err)
			if strings.EqualFold(method, http.MethodHead) {
				resp.Data = nil
			}
			return resp
		}
		return ServeLocalFileRange(filePath, totalSize, method, reqHeaders, r.rangeCfg)
	}

	if r.assets == nil {
		resp := textResponse(http.StatusNotFound, "not found")
		if strings.EqualFold(method, http.MethodHead) {
			resp.Data = nil
		}
		return resp
	}

	if p := r.devProxy(); p != nil {
		resp, err := p.serveDevRequest(ctx, method, rawURL, reqHeaders, reqBody)
		if err != nil {
			resp = errorResponse(err)
		}
		if resp != nil && strings.EqualFold(method, http.MethodHead) {
			resp.Data = nil
		}
		attachCSPHeader(resp, r.csp)
		return resp
	}
	switch p := r.assets.(type) {
	case *FSAssetProvider:
		resp, err := p.ServeResponse(rawURL)
		if err != nil {
			resp = errorResponse(err)
			if strings.EqualFold(method, http.MethodHead) {
				resp.Data = nil
			}
			return resp
		}
		out := applyMethodAndRangeToResponse(resp, method, reqHeaders)
		attachCSPHeader(out, r.csp)
		return out
	default:
		clean, err := cleanRelativePath(rawURL)
		if err != nil {
			resp := errorResponse(err)
			if strings.EqualFold(method, http.MethodHead) {
				resp.Data = nil
			}
			return resp
		}
		if clean == "" {
			clean = defaultIndexFile
		}
		data, mimeType, err := p.ServeAsset(clean)
		if err != nil {
			resp := errorResponse(err)
			if strings.EqualFold(method, http.MethodHead) {
				resp.Data = nil
			}
			return resp
		}
		if mimeType == "" {
			mimeType = DetectMIME(clean, data)
		}
		resp := &SchemeResponse{
			Data:       data,
			MimeType:   mimeType,
			StatusCode: http.StatusOK,
			Headers: map[string]string{
				"Content-Type":           mimeType,
				"Content-Length":         strconv.Itoa(len(data)),
				"Accept-Ranges":          "bytes",
				"Cache-Control":          defaultCacheControl,
				"X-Content-Type-Options": "nosniff",
			},
		}
		attachCSPHeader(resp, r.csp)
		return applyMethodAndRangeToResponse(resp, method, reqHeaders)
	}
}

func attachCSPHeader(resp *SchemeResponse, csp string) {
	if resp == nil || csp == "" {
		return
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(resp.MimeType)), "text/html") {
		return
	}
	if resp.Headers == nil {
		resp.Headers = make(map[string]string)
	}
	for k := range resp.Headers {
		if strings.EqualFold(k, "Content-Security-Policy") {
			return
		}
	}
	resp.Headers["Content-Security-Policy"] = csp
}

// LocalFile finds the file under a WithLocalFileRoot directory that a URL stands for, for a server that streams it.
// handled is false if the URL is for something else, such as an asset or a binary route. The error of a URL that is
// handled says why there is no file.
func (r *Router) LocalFile(rawURL string) (path string, handled bool, err error) {
	if _, _, isBinary, parseErr := r.binaryRoute(rawURL); isBinary || parseErr != nil {
		return "", false, nil
	}
	path, _, handled, err = r.resolveLocalAssetFile(rawURL)
	return path, handled, err
}

func (r *Router) resolveLocalAsset(rawURL string) ([]byte, string, bool, error) {
	realPath, _, handled, err := r.resolveLocalAssetFile(rawURL)
	if !handled || err != nil {
		return nil, "", handled, err
	}
	data, mimeType, readErr := readFullLocalFile(realPath)
	return data, mimeType, true, readErr
}

func (r *Router) resolveLocalAssetFile(rawURL string) (string, int64, bool, error) {
	cleanRel, err := cleanRelativePath(rawURL)
	if err != nil {
		return "", 0, true, err
	}
	if len(r.localRoots) == 0 || cleanRel == "" {
		return "", 0, false, nil
	}

	absCandidate := cleanRelToAbsPath(cleanRel)
	for _, lr := range r.localRoots {
		if lr.matchesCandidate(absCandidate) {
			realPath, size, valErr := validateLocalFileUnderRoot(absCandidate, lr)
			return realPath, size, true, valErr
		}
	}

	prefix := r.localAssetPrefix
	if prefix == "" {
		prefix = defaultLocalAssetPrefix
	}
	if cleanRel == prefix || strings.HasPrefix(cleanRel, prefix+"/") {
		if r.hasExactEmbeddedAsset(cleanRel) {
			return "", 0, false, nil
		}
		if cleanRel == prefix {
			return "", 0, true, ErrForbidden
		}
		rest := strings.TrimPrefix(cleanRel, prefix+"/")
		if rest == "" {
			return "", 0, true, ErrForbidden
		}
		prefixedAbs := cleanRelToAbsPath(rest)
		for _, lr := range r.localRoots {
			if lr.matchesCandidate(prefixedAbs) {
				realPath, size, valErr := validateLocalFileUnderRoot(prefixedAbs, lr)
				return realPath, size, true, valErr
			}
		}
		if realPath, size, found, relErr := r.findRelativeInLocalRoots(rest); relErr != nil {
			return "", 0, true, relErr
		} else if found {
			return realPath, size, true, nil
		}
		if _, statErr := os.Lstat(prefixedAbs); statErr == nil {
			return "", 0, true, ErrForbidden
		}
		return "", 0, true, fs.ErrNotExist
	}

	if r.assets == nil {
		if realPath, size, found, relErr := r.findRelativeInLocalRoots(cleanRel); relErr != nil {
			return "", 0, true, relErr
		} else if found {
			return realPath, size, true, nil
		}
		if _, statErr := os.Lstat(absCandidate); statErr == nil {
			return "", 0, true, ErrForbidden
		}
	}

	return "", 0, false, nil
}

func (r *Router) hasExactEmbeddedAsset(cleanRel string) bool {
	provider, ok := r.assets.(core.FSAssetProvider)
	if !ok {
		return false
	}
	files := provider.FS()
	if files == nil {
		return false
	}
	info, err := fs.Stat(files, cleanRel)
	return err == nil && info.Mode().IsRegular()
}

func (r *Router) findRelativeInLocalRoots(relSlash string) (string, int64, bool, error) {
	nativeRel := filepath.FromSlash(relSlash)
	for _, lr := range r.localRoots {
		candidate := filepath.Join(lr.abs, nativeRel)
		realPath, size, err := validateLocalFileUnderRoot(candidate, lr)
		if err == nil {
			return realPath, size, true, nil
		}
		if errors.Is(err, ErrForbidden) {
			return "", 0, true, err
		}
	}
	return "", 0, false, nil
}

func (lr localRoot) matchesCandidate(absCandidate string) bool {
	if isStrictChildPath(absCandidate, lr.abs) {
		return true
	}
	return lr.real != "" && isStrictChildPath(absCandidate, lr.real)
}

func validateLocalFileUnderRoot(candidate string, lr localRoot) (string, int64, error) {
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

	if !lr.matchesCandidate(candidate) {
		return "", 0, ErrForbidden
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
		return "", 0, ErrForbidden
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

func readFullLocalFile(realPath string) ([]byte, string, error) {
	data, err := os.ReadFile(realPath)
	if err != nil {
		return nil, "", err
	}
	return data, DetectMIME(realPath, data), nil
}

func detectLocalFileMIME(f *os.File) string {
	realPath := f.Name()
	if ext := strings.ToLower(filepath.Ext(realPath)); ext != "" {
		if mt := DetectMIME(realPath, nil); mt != defaultMIMEType {
			return mt
		}
	}
	var buf [512]byte
	n, _ := f.ReadAt(buf[:], 0)
	return DetectMIME(realPath, buf[:n])
}

func serveLocalFileResponse(filePath string, totalSize int64, method string, reqHeaders map[string]string) *SchemeResponse {
	return ServeLocalFileRange(filePath, totalSize, method, reqHeaders, DefaultRangeConfig())
}

func cleanRelToAbsPath(cleanRel string) string {
	native := filepath.FromSlash(cleanRel)
	if filepath.IsAbs(native) {
		return filepath.Clean(native)
	}
	return filepath.Clean(string(filepath.Separator) + native)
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

// refusedResponse answers a request of a page that is not the application's.
func refusedResponse(method string, err error) *SchemeResponse {
	slog.Default().Warn("app_resource_refused", "error", err.Error())
	resp := textResponse(http.StatusForbidden, err.Error())
	resp.Headers["Vary"] = "Origin"
	if strings.EqualFold(method, http.MethodHead) {
		resp.Data = nil
	}
	return resp
}

func (r *Router) handleBinary(ctx context.Context, method, name string, query map[string]string) *SchemeResponse {
	if strings.EqualFold(method, http.MethodOptions) {
		return &SchemeResponse{
			StatusCode: http.StatusNoContent,
			Headers: map[string]string{
				"Cache-Control":                "no-store",
				"Access-Control-Allow-Methods": "GET, POST, OPTIONS",
				"Access-Control-Allow-Headers": "*",
			},
		}
	}
	if name == "" {
		return textResponse(http.StatusBadRequest, "binary resource name must not be empty")
	}
	if r.binaries == nil {
		return textResponse(http.StatusNotFound, "binary resource not found")
	}

	data, mimeType, err := r.binaries.Serve(ctx, name, query)
	if err != nil {
		msg := err.Error()
		switch {
		case strings.HasPrefix(msg, ipc.ErrCodeNotFound+":"):
			return textResponse(http.StatusNotFound, msg)
		case strings.HasPrefix(msg, ipc.ErrCodeInvalidArgs+":"):
			return textResponse(http.StatusBadRequest, msg)
		default:
			return textResponse(http.StatusInternalServerError, msg)
		}
	}

	if mimeType == "" {
		mimeType = defaultMIMEType
	}
	return &SchemeResponse{
		Data:       data,
		MimeType:   mimeType,
		StatusCode: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":   mimeType,
			"Content-Length": strconv.Itoa(len(data)),
			// A frame of another site must not load the answer as a script.
			"X-Content-Type-Options": "nosniff",
			"Cache-Control":          "no-store",
		},
	}
}

func (r *Router) isAsyncAsset(rawURL string) bool {
	if r == nil {
		return false
	}
	if ipc.IsIPCResponseURL(rawURL) {
		return false
	}
	if r.directIPC != nil && ipc.IsDirectIPCURL(rawURL) {
		return true
	}
	if _, _, isBinary, err := r.binaryRoute(rawURL); err == nil && isBinary {
		return false
	}
	return r.devProxy() != nil
}

// parseBinaryRoute recognizes both "gouri://binary/<name>?..." and
// "gouri://localhost/binary/<name>?..." (as well as relative "/binary/<name>?...").
func parseBinaryRoute(rawURL string) (name string, query map[string]string, isBinary bool, err error) {
	trimmed := strings.TrimSpace(rawURL)
	var host, p, rawQuery string

	if strings.Contains(trimmed, "://") {
		u, parseErr := url.Parse(trimmed)
		if parseErr != nil {
			return "", nil, false, fmt.Errorf("%w: %v", ErrInvalidPath, parseErr)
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
		return "", nil, true, fmt.Errorf("%w: path traversal rejected in binary route", ErrInvalidPath)
	}
	if name != "" {
		unescaped, unescapeErr := url.PathUnescape(name)
		if unescapeErr != nil {
			return "", nil, true, fmt.Errorf("%w: %v", ErrInvalidPath, unescapeErr)
		}
		if hasUnsafePathTokens(unescaped) {
			return "", nil, true, fmt.Errorf("%w: path traversal rejected in binary route", ErrInvalidPath)
		}
		name = strings.TrimPrefix(unescaped, "/")
	}

	if rawQuery != "" {
		vals, qErr := url.ParseQuery(rawQuery)
		if qErr == nil && len(vals) > 0 {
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

func errorResponse(err error) *SchemeResponse {
	switch {
	case errors.Is(err, ErrInvalidPath), errors.Is(err, fs.ErrInvalid):
		return textResponse(http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrForbidden), errors.Is(err, fs.ErrPermission):
		return textResponse(http.StatusForbidden, err.Error())
	case errors.Is(err, fs.ErrNotExist):
		return textResponse(http.StatusNotFound, "not found")
	case errors.Is(err, ErrUpstreamUnavailable):
		return textResponse(http.StatusBadGateway, err.Error())
	default:
		return textResponse(http.StatusInternalServerError, err.Error())
	}
}

func textResponse(statusCode int, body string) *SchemeResponse {
	data := []byte(body)
	mimeType := "text/plain; charset=utf-8"
	return &SchemeResponse{
		Data:       data,
		MimeType:   mimeType,
		StatusCode: statusCode,
		Headers: map[string]string{
			"Content-Type":   mimeType,
			"Content-Length": strconv.Itoa(len(data)),
			"Cache-Control":  "no-store",
		},
	}
}
