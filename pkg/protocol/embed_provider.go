package protocol

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

const (
	defaultIndexFile    = "index.html"
	defaultCacheControl = "no-cache"
)

var (
	_ core.AssetProvider   = (*FSAssetProvider)(nil)
	_ core.FSAssetProvider = (*FSAssetProvider)(nil)
)

// FSOption configures an FSAssetProvider.
type FSOption func(*FSAssetProvider)

// FSAssetProvider serves embedded or filesystem-backed frontend assets over the
// gouri:// custom protocol and implements core.AssetProvider and core.FSAssetProvider.
type FSAssetProvider struct {
	fsys            fs.FS
	subDir          string
	subErr          error
	indexFile       string
	spaFallback     bool
	cacheControl    string
	securityHeaders bool
	extraHeaders    map[string]string
}

// NewFSAssetProvider wraps fsys into a safe, MIME-aware core.AssetProvider.
func NewFSAssetProvider(fsys fs.FS, opts ...FSOption) *FSAssetProvider {
	p := &FSAssetProvider{
		fsys:            fsys,
		indexFile:       defaultIndexFile,
		cacheControl:    defaultCacheControl,
		securityHeaders: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}

	if p.indexFile == "" {
		p.indexFile = defaultIndexFile
	}

	if p.subDir != "" {
		cleanSub, err := cleanRelativePath(p.subDir)
		if err != nil {
			p.subErr = fmt.Errorf("protocol: invalid subDir %q: %w", p.subDir, err)
			return p
		}
		if cleanSub != "" {
			if p.fsys == nil {
				p.subErr = fmt.Errorf("protocol: asset filesystem is nil")
				return p
			}
			subFS, err := fs.Sub(p.fsys, cleanSub)
			if err != nil {
				p.subErr = fmt.Errorf("protocol: subDir %q: %w", cleanSub, err)
				return p
			}
			p.fsys = subFS
		}
	}

	return p
}

// WithSPAFallback enables or disables falling back to index.html when an
// extensionless route (such as "/settings/profile") is not found in the fs.FS.
// Missing paths with a file extension (such as "/app.js" or "/style.css") still
// return fs.ErrNotExist.
func WithSPAFallback(enabled bool) FSOption {
	return func(p *FSAssetProvider) {
		p.spaFallback = enabled
	}
}

// WithSubDir scopes the FSAssetProvider to a subdirectory within the root fs.FS
// (for example, "dist").
func WithSubDir(dir string) FSOption {
	return func(p *FSAssetProvider) {
		p.subDir = strings.TrimSpace(dir)
	}
}

// WithIndexFile overrides the default directory index file ("index.html").
func WithIndexFile(name string) FSOption {
	return func(p *FSAssetProvider) {
		trimmed := strings.TrimSpace(name)
		trimmed = strings.TrimPrefix(trimmed, "/")
		if trimmed != "" {
			p.indexFile = trimmed
		}
	}
}

// WithCacheControl sets the Cache-Control header returned in SchemeResponse.
func WithCacheControl(value string) FSOption {
	return func(p *FSAssetProvider) {
		p.cacheControl = value
	}
}

// WithSecurityHeaders enables or disables default security headers
// (X-Content-Type-Options: nosniff). Enabled by default.
func WithSecurityHeaders(enabled bool) FSOption {
	return func(p *FSAssetProvider) {
		p.securityHeaders = enabled
	}
}

// WithHeaders attaches custom response headers (e.g. Content-Security-Policy)
// to responses produced by ServeResponse.
func WithHeaders(headers map[string]string) FSOption {
	return func(p *FSAssetProvider) {
		if len(headers) == 0 {
			return
		}
		if p.extraHeaders == nil {
			p.extraHeaders = make(map[string]string, len(headers))
		}
		for k, v := range headers {
			if k != "" {
				p.extraHeaders[k] = v
			}
		}
	}
}

// FS returns the underlying fs.FS (implementing core.FSAssetProvider).
func (p *FSAssetProvider) FS() fs.FS {
	if p == nil {
		return nil
	}
	return p.fsys
}

// ServeAsset implements core.AssetProvider.
func (p *FSAssetProvider) ServeAsset(assetPath string) ([]byte, string, error) {
	resp, err := p.ServeResponse(assetPath)
	if err != nil {
		return nil, "", err
	}
	return resp.Data, resp.MimeType, nil
}

// ServeResponse resolves assetPath against the underlying fs.FS and returns a full
// SchemeResponse including MIME type and configured security/cache headers.
func (p *FSAssetProvider) ServeResponse(assetPath string) (*SchemeResponse, error) {
	if p == nil {
		return nil, fmt.Errorf("%w: FSAssetProvider is nil", fs.ErrInvalid)
	}
	if p.subErr != nil {
		return nil, p.subErr
	}
	if p.fsys == nil {
		return nil, fmt.Errorf("%w: asset filesystem is nil", fs.ErrInvalid)
	}

	clean, err := cleanRelativePath(assetPath)
	if err != nil {
		return nil, err
	}
	if clean == "" {
		clean = p.indexFile
	}

	resolvedPath, data, err := p.readResolved(clean)
	if err != nil {
		return nil, err
	}

	mimeType := DetectMIME(resolvedPath, data)
	headers := p.buildHeaders(mimeType, len(data))

	return &SchemeResponse{
		Data:       data,
		MimeType:   mimeType,
		StatusCode: http.StatusOK,
		Headers:    headers,
	}, nil
}

func (p *FSAssetProvider) readResolved(clean string) (string, []byte, error) {
	info, err := fs.Stat(p.fsys, clean)
	if err == nil && info.IsDir() {
		dirIndex := path.Join(clean, p.indexFile)
		if data, readErr := fs.ReadFile(p.fsys, dirIndex); readErr == nil {
			return dirIndex, data, nil
		}
		err = fs.ErrNotExist
	}

	if err == nil {
		data, readErr := fs.ReadFile(p.fsys, clean)
		if readErr == nil {
			return clean, data, nil
		}
		err = readErr
	}

	if errors.Is(err, fs.ErrNotExist) && p.spaFallback && path.Ext(path.Base(clean)) == "" && clean != p.indexFile {
		if data, fallbackErr := fs.ReadFile(p.fsys, p.indexFile); fallbackErr == nil {
			return p.indexFile, data, nil
		}
	}

	return "", nil, err
}

func (p *FSAssetProvider) buildHeaders(mimeType string, length int) map[string]string {
	headers := make(map[string]string, 6+len(p.extraHeaders))
	headers["Content-Type"] = mimeType
	headers["Content-Length"] = strconv.Itoa(length)
	headers["Accept-Ranges"] = "bytes"
	headers["Access-Control-Allow-Origin"] = "*"
	if p.cacheControl != "" {
		headers["Cache-Control"] = p.cacheControl
	}
	if p.securityHeaders {
		headers["X-Content-Type-Options"] = "nosniff"
	}
	for k, v := range p.extraHeaders {
		headers[k] = v
	}
	return headers
}
