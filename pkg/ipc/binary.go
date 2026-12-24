package ipc

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/choism4/gouri/pkg/core"
)

const defaultBinaryMIMEType = "application/octet-stream"

// Compile-time check ensuring BinaryRegistry implements core.AssetProvider.
var _ core.AssetProvider = (*BinaryRegistry)(nil)

// BinaryHandler serves raw binary payloads for high-throughput IPC without JSON/base64 overhead.
//
// When a runtime serves it for a gouri://binary/<name> request (macOS, Windows
// and Linux, including Linux media fetched through the loopback), the handler
// is called synchronously on the UI thread, so it must return quickly; do slow
// work ahead of time or in another goroutine and return the result.
//
// Only the application's own pages may call a handler, in windows that may use
// IPC, and only they can read the answer. An image or a media element names no
// caller, so a frame of another site inside an own page can make a handler run
// without reading the result. A handler must therefore only read; put everything
// that changes something into a command.
type BinaryHandler func(ctx context.Context, query map[string]string) (data []byte, mimeType string, err error)

// BinaryRegistry manages named binary endpoints and implements core.AssetProvider
// for direct mounting on gouri://binary/... custom protocol handlers.
type BinaryRegistry struct {
	mu       sync.RWMutex
	handlers map[string]BinaryHandler
}

// NewBinaryRegistry creates a thread-safe BinaryRegistry.
func NewBinaryRegistry() *BinaryRegistry {
	return &BinaryRegistry{
		handlers: make(map[string]BinaryHandler),
	}
}

// Register binds a dynamic binary handler under name.
func (r *BinaryRegistry) Register(name string, handler BinaryHandler) {
	if r == nil || handler == nil {
		return
	}
	key := normalizeBinaryName(name)
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.handlers == nil {
		r.handlers = make(map[string]BinaryHandler)
	}
	r.handlers[key] = handler
}

// RegisterStatic binds an immutable byte slice under name with zero-copy serving.
func (r *BinaryRegistry) RegisterStatic(name string, data []byte, mimeType string) {
	if mimeType == "" {
		mimeType = defaultBinaryMIMEType
	}
	r.Register(name, func(_ context.Context, _ map[string]string) ([]byte, string, error) {
		return data, mimeType, nil
	})
}

// Unregister removes a registered binary resource.
func (r *BinaryRegistry) Unregister(name string) {
	if r == nil {
		return
	}
	key := normalizeBinaryName(name)
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.handlers, key)
}

// Has reports whether a binary resource is registered under name.
func (r *BinaryRegistry) Has(name string) bool {
	if r == nil {
		return false
	}
	key := normalizeBinaryName(name)
	if key == "" {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.handlers[key]
	return ok
}

// Names returns all registered binary resource names in sorted order.
func (r *BinaryRegistry) Names() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.handlers))
	for k := range r.handlers {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// Serve invokes the registered binary handler for name with optional query parameters.
func (r *BinaryRegistry) Serve(ctx context.Context, name string, query map[string]string) (data []byte, mimeType string, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return nil, "", fmt.Errorf("%s: binary registry is nil", ErrCodeInternal)
	}
	key := normalizeBinaryName(name)
	if key == "" {
		return nil, "", fmt.Errorf("%s: binary resource name must not be empty", ErrCodeInvalidArgs)
	}

	r.mu.RLock()
	handler, ok := r.handlers[key]
	r.mu.RUnlock()

	if !ok || handler == nil {
		return nil, "", fmt.Errorf("%s: binary resource %q not found", ErrCodeNotFound, key)
	}

	defer func() {
		if rec := recover(); rec != nil {
			data = nil
			mimeType = ""
			err = fmt.Errorf("%s: binary handler %q panicked: %v", ErrCodeHandlerPanic, key, rec)
		}
	}()

	data, mimeType, err = handler(ctx, query)
	if err != nil {
		return nil, "", err
	}
	if mimeType == "" {
		mimeType = defaultBinaryMIMEType
	}
	return data, mimeType, nil
}

// ServeAsset implements core.AssetProvider for paths like "/binary/<name>",
// "<name>", or full "gouri://.../binary/<name>?k=v" URLs.
func (r *BinaryRegistry) ServeAsset(path string) ([]byte, string, error) {
	name, query := parseBinaryAssetPath(path)
	return r.Serve(context.Background(), name, query)
}

func normalizeBinaryName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimPrefix(name, "/")
	return name
}

func parseBinaryAssetPath(rawPath string) (string, map[string]string) {
	rawPath = strings.TrimSpace(rawPath)
	var pathPart, rawQuery string

	if strings.Contains(rawPath, "://") {
		if u, err := url.Parse(rawPath); err == nil {
			rawQuery = u.RawQuery
			if u.Host == "binary" {
				pathPart = strings.TrimPrefix(u.Path, "/")
			} else {
				pathPart = strings.TrimPrefix(u.Path, "/")
				pathPart = stripBinaryPrefix(pathPart)
			}
		}
	}

	if pathPart == "" && !strings.Contains(rawPath, "://") {
		pathPart, rawQuery, _ = strings.Cut(rawPath, "?")
		pathPart = strings.TrimPrefix(pathPart, "/")
		pathPart = stripBinaryPrefix(pathPart)
	}

	var query map[string]string
	if rawQuery != "" {
		if vals, err := url.ParseQuery(rawQuery); err == nil && len(vals) > 0 {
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

	return pathPart, query
}

func stripBinaryPrefix(p string) string {
	if p == "binary" {
		return ""
	}
	return strings.TrimPrefix(p, "binary/")
}
