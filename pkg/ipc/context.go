package ipc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

type windowLabelContextKey struct{}
type nativeWindowLabelContextKey struct{}
type originContextKey struct{}
type pageURLContextKey struct{}
type headersContextKey struct{}

// BinaryResponseKey is the envelope key recognized by bridge.js to decode a base64 payload into an ArrayBuffer.
const BinaryResponseKey = "__gouri_binary_b64__"

// RawBodyKey is the envelope key emitted by bridge.js when invoke() receives an ArrayBuffer or TypedArray.
const RawBodyKey = "__gouri_raw_b64__"

// WithWindowLabel returns a derived context carrying the originating window label.
// Blank labels normalize to core.DefaultWindowLabel.
func WithWindowLabel(ctx context.Context, label string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		trimmed = core.DefaultWindowLabel
	}
	return context.WithValue(ctx, windowLabelContextKey{}, trimmed)
}

// WindowLabelFromContext returns the originating window label stored on ctx,
// defaulting to core.DefaultWindowLabel when absent. Native Tauri labels may be empty.
func WindowLabelFromContext(ctx context.Context) string {
	if ctx == nil {
		return core.DefaultWindowLabel
	}
	if label, ok := ctx.Value(windowLabelContextKey{}).(string); ok {
		return label
	}
	return core.DefaultWindowLabel
}

func hasWindowLabel(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	_, ok := ctx.Value(windowLabelContextKey{}).(string)
	return ok
}

// WithNativeWindowLabel stores the runtime-verified window label verbatim.
// A registered Tauri window may have an empty label. Client-supplied fields
// must never override this value.
func WithNativeWindowLabel(ctx context.Context, label string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = context.WithValue(ctx, nativeWindowLabelContextKey{}, label)
	return context.WithValue(ctx, windowLabelContextKey{}, label)
}

// HasNativeWindowLabel distinguishes a native Tauri window named "" from a
// call with no window. A client-supplied label never sets this context key.
func HasNativeWindowLabel(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	_, ok := ctx.Value(nativeWindowLabelContextKey{}).(string)
	return ok
}

// NativeWindowLabelFromContext returns the runtime-verified window label if set, or "".
func NativeWindowLabelFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if label, ok := ctx.Value(nativeWindowLabelContextKey{}).(string); ok {
		return strings.TrimSpace(label)
	}
	return ""
}

// WithOrigin returns a derived context carrying the normalized caller origin (e.g. "gouri://localhost").
func WithOrigin(ctx context.Context, origin string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(origin)
	return context.WithValue(ctx, originContextKey{}, trimmed)
}

// OriginFromContext returns the caller origin stored on ctx, or "".
func OriginFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if origin, ok := ctx.Value(originContextKey{}).(string); ok {
		return strings.TrimSpace(origin)
	}
	return ""
}

// WithPageURL returns a derived context carrying the full caller document URL captured natively.
func WithPageURL(ctx context.Context, pageURL string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(pageURL)
	return context.WithValue(ctx, pageURLContextKey{}, trimmed)
}

// PageURLFromContext returns the caller document URL stored on ctx, or "".
func PageURLFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if rawURL, ok := ctx.Value(pageURLContextKey{}).(string); ok {
		return strings.TrimSpace(rawURL)
	}
	return ""
}

// OriginFromURL extracts a canonical origin string ("scheme://host[:port]", "file://", or "about:blank")
// from a full document URL. Returns "" when rawURL cannot be parsed or has no scheme.
func OriginFromURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "file" {
		return "file://"
	}
	if scheme == "about" || scheme == "data" || scheme == "blob" {
		if scheme == "about" {
			return "about:" + strings.ToLower(u.Opaque)
		}
		return scheme + ":"
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + host + ":" + port
	}
	return scheme + "://" + host
}

// WithHeaders returns a derived context carrying normalized IPC request headers.
func WithHeaders(ctx context.Context, headers map[string]string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(headers) == 0 {
		return ctx
	}
	copied := make(map[string]string, len(headers))
	for k, v := range headers {
		trimmed := strings.TrimSpace(k)
		if trimmed != "" {
			copied[strings.ToLower(trimmed)] = v
		}
	}
	if len(copied) == 0 {
		return ctx
	}
	return context.WithValue(ctx, headersContextKey{}, copied)
}

// HeadersFromContext returns a copy of the lowercase-keyed IPC request headers stored on ctx.
func HeadersFromContext(ctx context.Context) map[string]string {
	if ctx == nil {
		return nil
	}
	headers, ok := ctx.Value(headersContextKey{}).(map[string]string)
	if !ok || len(headers) == 0 {
		return nil
	}
	copied := make(map[string]string, len(headers))
	for k, v := range headers {
		copied[k] = v
	}
	return copied
}

// HeaderFromContext looks up a single IPC request header case-insensitively.
func HeaderFromContext(ctx context.Context, name string) (string, bool) {
	if ctx == nil {
		return "", false
	}
	headers, ok := ctx.Value(headersContextKey{}).(map[string]string)
	if !ok || len(headers) == 0 {
		return "", false
	}
	val, exists := headers[strings.ToLower(strings.TrimSpace(name))]
	return val, exists
}

// BinaryResponse wraps raw bytes so bridge.js resolves the JS invoke() promise to an ArrayBuffer.
func BinaryResponse(data []byte) map[string]string {
	return map[string]string{
		BinaryResponseKey: base64.StdEncoding.EncodeToString(data),
	}
}

// DecodeRawBody extracts raw binary bytes from an invoke() payload sent as an ArrayBuffer/TypedArray
// (encoded as {"__gouri_raw_b64__": "..."} by bridge.js) or as a JSON byte array ([0..255]).
func DecodeRawBody(args json.RawMessage) ([]byte, bool) {
	trimmed := bytes.TrimSpace(args)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, false
	}
	if trimmed[0] == '{' {
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &envelope); err == nil && len(envelope) == 1 {
			if rawB64, ok := envelope[RawBodyKey]; ok {
				var encoded string
				if err := json.Unmarshal(rawB64, &encoded); err == nil {
					decoded, err := base64.StdEncoding.DecodeString(encoded)
					if err == nil {
						return decoded, true
					}
				}
			}
		}
		return nil, false
	}
	if trimmed[0] == '[' {
		var vals []uint8
		if err := json.Unmarshal(trimmed, &vals); err == nil {
			return vals, true
		}
	}
	return nil, false
}

// NativeWebviewLabelFromContext returns the native view that invoked the
// command. A single-view window uses the window label. Calls without a
// native window return the empty string.
func NativeWebviewLabelFromContext(ctx context.Context) string {
	window := NativeWindowLabelFromContext(ctx)
	if HasNativeWindowLabel(ctx) {
		if rc := runtimeCallFrom(ctx); rc.exactLabels || rc.webview != "" {
			return rc.webview
		}
	}
	return window
}
