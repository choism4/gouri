package protocol

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

const defaultProxyTimeout = 10 * time.Second

// ProxyOption configures a DevProxyProvider.
type ProxyOption func(*DevProxyProvider)

// DevProxyProvider proxies gouri:// asset requests to a live frontend dev server
// (such as Vite or webpack-dev-server) over HTTP/HTTPS.
type DevProxyProvider struct {
	baseURL *url.URL
	timeout time.Duration
	client  *http.Client
	headers map[string]string
}

// NewDevProxyProvider creates a DevProxyProvider targeting devURL.
func NewDevProxyProvider(devURL string, opts ...ProxyOption) (*DevProxyProvider, error) {
	trimmed := strings.TrimSpace(devURL)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: dev URL must not be empty", ErrInvalidDevURL)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidDevURL, err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("%w: expected http(s) URL with host, got %q", ErrInvalidDevURL, devURL)
	}

	p := &DevProxyProvider{
		baseURL: parsed,
		timeout: defaultProxyTimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	if p.timeout <= 0 {
		p.timeout = defaultProxyTimeout
	}
	if p.client == nil {
		p.client = &http.Client{Timeout: p.timeout}
	}
	return p, nil
}

// WithProxyTimeout sets the bounded HTTP request timeout for upstream dev requests.
func WithProxyTimeout(d time.Duration) ProxyOption {
	return func(p *DevProxyProvider) {
		if d > 0 {
			p.timeout = d
		}
	}
}

// WithHTTPClient overrides the underlying *http.Client used to reach the dev server.
func WithHTTPClient(client *http.Client) ProxyOption {
	return func(p *DevProxyProvider) {
		if client != nil {
			p.client = client
		}
	}
}

// WithProxyHeaders sets extra headers forwarded to the upstream dev server.
func WithProxyHeaders(headers map[string]string) ProxyOption {
	return func(p *DevProxyProvider) {
		if len(headers) == 0 {
			return
		}
		if p.headers == nil {
			p.headers = make(map[string]string, len(headers))
		}
		for k, v := range headers {
			if k != "" {
				p.headers[k] = v
			}
		}
	}
}

// DevURL returns the configured upstream dev server base URL string.
func (p *DevProxyProvider) DevURL() string {
	if p == nil || p.baseURL == nil {
		return ""
	}
	return p.baseURL.String()
}

// ServeAsset implements core.AssetProvider by proxying a GET request for assetPath.
func (p *DevProxyProvider) ServeAsset(assetPath string) ([]byte, string, error) {
	resp, err := p.ServeRequest(context.Background(), http.MethodGet, assetPath, nil, nil)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, "", fmt.Errorf("%w: upstream dev server returned 404 for %q", fs.ErrNotExist, assetPath)
	}
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("protocol: upstream dev server returned HTTP %d for %q", resp.StatusCode, assetPath)
	}
	return resp.Data, resp.MimeType, nil
}

func (p *DevProxyProvider) isDevProxySelf(self any) bool {
	// Comparing the pointer against the interface value distinguishes a direct
	// *DevProxyProvider from a foreign struct that embeds *DevProxyProvider.
	return p == self
}

func (p *DevProxyProvider) serveDevRequest(ctx context.Context, method, rawURL string, reqHeaders map[string]string, reqBody []byte) (*SchemeResponse, error) {
	return p.ServeRequest(ctx, method, rawURL, reqHeaders, reqBody)
}

// ServeRequest proxies an HTTP-like scheme request to the upstream dev server,
// preserving upstream status code, Content-Type, and response headers.
func (p *DevProxyProvider) ServeRequest(ctx context.Context, method, rawURL string, reqHeaders map[string]string, reqBody []byte) (*SchemeResponse, error) {
	if p == nil || p.baseURL == nil {
		return nil, fmt.Errorf("%w: DevProxyProvider is nil", ErrInvalidDevURL)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	rawPath, rawQuery, err := extractURLPath(rawURL)
	if err != nil {
		return nil, err
	}
	clean, err := cleanRelativePath(rawPath)
	if err != nil {
		return nil, err
	}

	target := *p.baseURL
	basePath := strings.TrimSuffix(p.baseURL.Path, "/")
	if clean == "" {
		if basePath == "" {
			target.Path = "/"
		} else {
			target.Path = basePath + "/"
		}
	} else {
		target.Path = basePath + "/" + clean
	}
	target.RawQuery = rawQuery

	if method == "" {
		method = http.MethodGet
	}

	reqCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && p.timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, p.timeout)
		defer cancel()
	}

	var bodyReader io.Reader
	if len(reqBody) > 0 {
		bodyReader = bytes.NewReader(reqBody)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, target.String(), bodyReader)
	if err != nil {
		return nil, fmt.Errorf("%w: build upstream request: %v", ErrInvalidPath, err)
	}

	for k, v := range reqHeaders {
		if isHopByHopHeader(k) || strings.EqualFold(k, "Host") {
			continue
		}
		req.Header.Set(k, v)
	}
	for k, v := range p.headers {
		req.Header.Set(k, v)
	}

	httpResp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstreamUnavailable, err)
	}
	defer httpResp.Body.Close()

	data, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: read upstream body: %v", ErrUpstreamUnavailable, err)
	}

	respHeaders := make(map[string]string, len(httpResp.Header)+1)
	for k, vals := range httpResp.Header {
		if isHopByHopHeader(k) || len(vals) == 0 {
			continue
		}
		respHeaders[k] = strings.Join(vals, ", ")
	}

	contentType := httpResp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = DetectMIME(path.Base(target.Path), data)
		respHeaders["Content-Type"] = contentType
	}

	return &SchemeResponse{
		Data:       data,
		MimeType:   contentType,
		StatusCode: httpResp.StatusCode,
		Headers:    respHeaders,
	}, nil
}

func isHopByHopHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
		"te", "trailers", "transfer-encoding", "upgrade", "content-length":
		return true
	default:
		return false
	}
}
