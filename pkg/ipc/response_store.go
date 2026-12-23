package ipc

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	mathrand "math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/invokekey"
	"github.com/choism4/gouri/pkg/core"
)

const (
	// LargePayloadThreshold is the response byte size above which IPC responses
	// use the one-shot custom-scheme fetch fast-path instead of inline JS eval.
	LargePayloadThreshold = 16 * 1024 // 16 KiB

	// DefaultResponseStoreTTL is how long an unread one-shot IPC response stays
	// resident before eviction (prevents leaks if a webview reloads mid-call).
	DefaultResponseStoreTTL = 30 * time.Second

	// DefaultResponseStoreMaxEntries caps the number of concurrently stored
	// in-flight one-shot IPC responses.
	DefaultResponseStoreMaxEntries = 512

	// DefaultResponseStoreMaxBytes caps total resident payload bytes in a
	// ResponseStore (256 MiB).
	DefaultResponseStoreMaxBytes = 256 << 20

	// IPCResponseHost is the custom-scheme host used for cross-origin one-shot
	// IPC response fetches (gouri://__ipc_res__/<token>).
	IPCResponseHost = "__ipc_res__"

	// IPCResponsePathPrefix is the URL path prefix used for same-origin and
	// virtual-host one-shot IPC response fetches (/__ipc_res__/<token>).
	IPCResponsePathPrefix = "/__ipc_res__/"

	// HeaderIPCStatus reports whether a fetched IPC response succeeded ("ok")
	// or failed ("err").
	HeaderIPCStatus = "X-Gouri-IPC-Status"

	// HeaderIPCEnvelope indicates ("1") that the response body is a full
	// InvokeResponse JSON envelope rather than a bare payload value.
	HeaderIPCEnvelope = "X-Gouri-IPC-Envelope"

	resolveJSPrefix = "window.__GOURI_INTERNALS__.resolve("
	resolveJSSuffix = ");"
)

type responseStoreContextKey struct{}

// WithResponseStore attaches store to ctx so FormatResolveJSContext can offload
// large or binary IPC responses onto the runtime's one-shot custom-scheme store.
func WithResponseStore(ctx context.Context, store *ResponseStore) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if store == nil {
		return ctx
	}
	return context.WithValue(ctx, responseStoreContextKey{}, store)
}

// ResponseStoreFromContext returns the ResponseStore attached to ctx, or nil.
func ResponseStoreFromContext(ctx context.Context) *ResponseStore {
	if ctx == nil {
		return nil
	}
	store, _ := ctx.Value(responseStoreContextKey{}).(*ResponseStore)
	return store
}

// RawBinary wraps raw binary bytes returned by an IPC handler.
// When a ResponseStore is available, Data is served directly over the custom
// scheme with zero base64 encoding and resolved as an ArrayBuffer via fetch().
// When falling back to inline JS eval, MarshalJSON encodes it as
// {"__gouri_binary_b64__":"..."} so bridge.js still resolves an ArrayBuffer.
type RawBinary struct {
	Data        []byte
	ContentType string
}

// NewRawBinary wraps raw binary bytes for zero-base64 IPC delivery.
func NewRawBinary(data []byte, contentType string) RawBinary {
	return RawBinary{
		Data:        data,
		ContentType: contentType,
	}
}

// MarshalJSON implements json.Marshaler for inline JS fallback compatibility.
func (r RawBinary) MarshalJSON() ([]byte, error) {
	return json.Marshal(BinaryResponse(r.Data))
}

// ResponseEntry holds a single one-shot IPC response payload stored for
// custom-scheme fetch retrieval.
type ResponseEntry struct {
	Data        []byte
	ContentType string
	OK          bool
	IsBinary    bool
	IsEnvelope  bool
}

// ResponseStoreConfig customizes a ResponseStore's threshold, TTL, and capacity bounds.
type ResponseStoreConfig struct {
	Threshold  int
	TTL        time.Duration
	MaxEntries int
	MaxBytes   int64
	Now        func() time.Time
}

type responseNode struct {
	token     string
	entry     ResponseEntry
	createdAt time.Time
	prev      *responseNode
	next      *responseNode
}

// ResponseStore is a bounded, thread-safe, one-shot slab for large and binary
// IPC responses fetched over the app's custom URL scheme.
type ResponseStore struct {
	mu         sync.Mutex
	entries    map[string]*responseNode
	head       *responseNode // oldest entry
	tail       *responseNode // newest entry
	totalBytes int64
	threshold  int
	ttl        time.Duration
	maxEntries int
	maxBytes   int64
	nowFn      func() time.Time
	rng        *mathrand.ChaCha8
}

// NewResponseStore constructs a ResponseStore with default bounds and TTL.
func NewResponseStore(cfgs ...ResponseStoreConfig) *ResponseStore {
	var cfg ResponseStoreConfig
	if len(cfgs) > 0 {
		cfg = cfgs[0]
	}
	if cfg.Threshold <= 0 {
		cfg.Threshold = LargePayloadThreshold
	}
	if cfg.TTL <= 0 {
		cfg.TTL = DefaultResponseStoreTTL
	}
	if cfg.MaxEntries <= 0 {
		cfg.MaxEntries = DefaultResponseStoreMaxEntries
	}
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = DefaultResponseStoreMaxBytes
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	var seed [32]byte
	if _, err := rand.Read(seed[:]); err != nil {
		now := uint64(time.Now().UnixNano())
		for i := 0; i < 4; i++ {
			v := now ^ uint64(i+1)*0x9e3779b97f4a7c15
			for j := 0; j < 8; j++ {
				seed[i*8+j] = byte(v >> (j * 8))
			}
		}
	}

	return &ResponseStore{
		entries:    make(map[string]*responseNode),
		threshold:  cfg.Threshold,
		ttl:        cfg.TTL,
		maxEntries: cfg.MaxEntries,
		maxBytes:   cfg.MaxBytes,
		nowFn:      cfg.Now,
		rng:        mathrand.NewChaCha8(seed),
	}
}

// Threshold returns the byte size threshold above which responses offload to this store.
func (s *ResponseStore) Threshold() int {
	if s == nil {
		return LargePayloadThreshold
	}
	return s.threshold
}

// Len returns the number of currently stored unread responses.
func (s *ResponseStore) Len() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	n := len(s.entries)
	s.mu.Unlock()
	return n
}

// TotalBytes returns the total resident payload bytes across unread responses.
func (s *ResponseStore) TotalBytes() int64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	n := s.totalBytes
	s.mu.Unlock()
	return n
}

// Put stores entry under a freshly generated unguessable token and returns it.
// Expired entries are evicted lazily, and oldest entries are evicted if bounds
// would be exceeded. Returns ("", false) if entry exceeds MaxBytes.
func (s *ResponseStore) Put(entry ResponseEntry) (string, bool) {
	if s == nil {
		return "", false
	}
	size := int64(len(entry.Data))
	if size > s.maxBytes {
		return "", false
	}

	s.mu.Lock()
	now := s.nowFn()
	s.evictExpiredLocked(now)

	for (len(s.entries) >= s.maxEntries || s.totalBytes+size > s.maxBytes) && s.head != nil {
		s.removeNodeLocked(s.head)
	}

	token := s.nextTokenLocked()
	node := &responseNode{
		token:     token,
		entry:     entry,
		createdAt: now,
	}
	s.appendNodeLocked(node)
	s.entries[token] = node
	s.totalBytes += size
	s.mu.Unlock()
	return token, true
}

// Take atomically retrieves and deletes the response for token.
// Returns (zero, false) if token does not exist, was already consumed, or expired.
func (s *ResponseStore) Take(token string) (ResponseEntry, bool) {
	if s == nil || token == "" {
		return ResponseEntry{}, false
	}

	s.mu.Lock()
	now := s.nowFn()
	node, ok := s.entries[token]
	if ok {
		s.removeNodeLocked(node)
	}
	s.evictExpiredLocked(now)
	s.mu.Unlock()

	if !ok {
		return ResponseEntry{}, false
	}
	if now.Sub(node.createdAt) > s.ttl {
		return ResponseEntry{}, false
	}
	return node.entry, true
}

// EvictExpired removes all expired entries and returns the count evicted.
func (s *ResponseStore) EvictExpired() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	before := len(s.entries)
	s.evictExpiredLocked(s.nowFn())
	evicted := before - len(s.entries)
	s.mu.Unlock()
	return evicted
}

// Clear drops all stored responses immediately.
func (s *ResponseStore) Clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	clear(s.entries)
	s.head = nil
	s.tail = nil
	s.totalBytes = 0
	s.mu.Unlock()
}

// ServeHTTPResponse checks whether rawURL targets the one-shot IPC response
// endpoint and, if so, consumes and formats the HTTP status, headers, and body.
// The request must pass CheckDirectIPCCaller; one that does not leaves the
// response in the store.
// When rawURL is not an IPC response URL, handled is false and callers should
// forward the request to their normal scheme handler.
func (s *ResponseStore) ServeHTTPResponse(method, rawURL string, reqHeaders map[string]string) (statusCode int, headers map[string]string, body []byte, handled bool) {
	token, ok := ParseIPCResponseToken(rawURL)
	if !ok {
		return 0, nil, nil, false
	}
	if strings.EqualFold(method, http.MethodOptions) {
		status, hdrs, b := FormatDirectIPCOptions(lookupHeaderCI(reqHeaders, "Origin"))
		return status, hdrs, b, true
	}
	from, refusal := CheckDirectIPCCaller(method, rawURL, reqHeaders, nil)
	if refusal == nil && !CanUseIPCResponseScheme(from.Origin, "") {
		refusal = &DirectIPCRefusal{Status: http.StatusForbidden, Err: fmt.Errorf("origin %q receives no responses here", from.Origin)}
	}
	if refusal != nil {
		logDirectIPCRefusal(IPCResponsePathPrefix, refusal, reqHeaders)
		status, hdrs, b := refusal.Response(method)
		return status, hdrs, b, true
	}

	entry, found := s.Take(token)
	if !found {
		_, hdrs, b := FormatDirectIPCError(method, from.Origin, "ERR_NOT_FOUND: the response was already read or has expired")
		return http.StatusNotFound, hdrs, b, true
	}
	status, hdrs, b := FormatDirectIPCResponse(method, from.Origin, entry)
	return status, hdrs, b, true
}

func (s *ResponseStore) evictExpiredLocked(now time.Time) {
	for s.head != nil && now.Sub(s.head.createdAt) > s.ttl {
		s.removeNodeLocked(s.head)
	}
}

func (s *ResponseStore) appendNodeLocked(node *responseNode) {
	node.prev = s.tail
	node.next = nil
	if s.tail != nil {
		s.tail.next = node
	} else {
		s.head = node
	}
	s.tail = node
}

func (s *ResponseStore) removeNodeLocked(node *responseNode) {
	if node == nil {
		return
	}
	if node.prev != nil {
		node.prev.next = node.next
	} else {
		s.head = node.next
	}
	if node.next != nil {
		node.next.prev = node.prev
	} else {
		s.tail = node.prev
	}
	node.prev = nil
	node.next = nil
	if _, ok := s.entries[node.token]; ok {
		delete(s.entries, node.token)
		s.totalBytes -= int64(len(node.entry.Data))
		if s.totalBytes < 0 {
			s.totalBytes = 0
		}
	}
}

func (s *ResponseStore) nextTokenLocked() string {
	var raw [16]byte
	var enc [32]byte
	for {
		_, _ = s.rng.Read(raw[:])
		hex.Encode(enc[:], raw[:])
		tok := string(enc[:])
		if _, exists := s.entries[tok]; !exists {
			return tok
		}
	}
}

// IsIPCResponseURL reports whether rawURL addresses the one-shot IPC response endpoint.
func IsIPCResponseURL(rawURL string) bool {
	_, ok := ParseIPCResponseToken(rawURL)
	return ok
}

// ParseIPCResponseToken extracts the one-shot response token from supported
// custom-scheme and virtual-host URLs:
//   - gouri://__ipc_res__/<token>
//   - gouri://localhost/__ipc_res__/<token>
//   - http(s)://gouri.localhost/__ipc_res__/<token>
//   - /__ipc_res__/<token>
func ParseIPCResponseToken(rawURL string) (string, bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", false
	}

	var token string
	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u == nil {
			return "", false
		}
		scheme := strings.ToLower(u.Scheme)
		host := strings.ToLower(u.Hostname())
		switch {
		case scheme == "gouri":
			if host == IPCResponseHost {
				token = strings.TrimPrefix(u.Path, "/")
			} else if strings.HasPrefix(u.Path, IPCResponsePathPrefix) {
				token = strings.TrimPrefix(u.Path, IPCResponsePathPrefix)
			} else {
				return "", false
			}
		case (scheme == "http" || scheme == "https") && u.Port() == "" && host == "gouri.localhost":
			if strings.HasPrefix(u.Path, IPCResponsePathPrefix) {
				token = strings.TrimPrefix(u.Path, IPCResponsePathPrefix)
			} else {
				return "", false
			}
		default:
			return "", false
		}
	} else {
		pathPart := trimmed
		if idx := strings.IndexAny(pathPart, "?#"); idx >= 0 {
			pathPart = pathPart[:idx]
		}
		if !strings.HasPrefix(pathPart, IPCResponsePathPrefix) {
			return "", false
		}
		token = strings.TrimPrefix(pathPart, IPCResponsePathPrefix)
	}

	if !isValidResponseToken(token) {
		return "", false
	}
	return token, true
}

func isValidResponseToken(tok string) bool {
	if len(tok) == 0 || len(tok) > 128 {
		return false
	}
	for i := 0; i < len(tok); i++ {
		c := tok[i]
		isAlphaNum := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !isAlphaNum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// CanUseIPCResponseScheme reports whether a page with the given caller origin
// and document URL can safely fetch one-shot responses over the app's custom
// scheme. Opaque or headless contexts (empty, "null", about:, data:, file:,
// blob:) return false so delivery falls back automatically to inline JS.
func CanUseIPCResponseScheme(origin, pageURL string) bool {
	candidate := strings.TrimSpace(origin)
	if candidate == "" || strings.EqualFold(candidate, "null") {
		candidate = strings.TrimSpace(pageURL)
	}
	if candidate == "" || strings.EqualFold(candidate, "null") {
		return false
	}
	u, err := url.Parse(candidate)
	if err != nil || u == nil {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	switch scheme {
	case "gouri", "http", "https":
		return strings.TrimSpace(u.Hostname()) != ""
	default:
		return false
	}
}

// ServeMessage answers a message in which the page asks again for a stored
// response it could not fetch, for example because its Content-Security-Policy
// blocks the address. The message needs the invoke key and the token, which only
// the page of the call received. handled is false for every other message.
func (s *ResponseStore) ServeMessage(raw []byte) (evalJS string, handled bool) {
	if s == nil || !bytes.Contains(raw, []byte(responseField)) {
		return "", false
	}
	var message struct {
		ID    string `json:"id"`
		Token string `json:"__GOURI_RESPONSE__"`
	}
	if json.Unmarshal(raw, &message) != nil || message.Token == "" {
		return "", false
	}
	entry := ResponseEntry{Data: []byte(ErrCodeNotFound + ": the response is gone"), ContentType: "text/plain; charset=utf-8"}
	if err := invokekey.CheckMessage(raw); err != nil {
		entry.Data = []byte(ErrCodePermissionDenied + ": " + err.Error())
	} else if stored, ok := s.Take(message.Token); ok {
		entry = stored
	}
	return FormatResolveEntryJSWithStore(message.ID, entry, nil), true
}

const responseField = "__GOURI_RESPONSE__"

// FormatFetchResolveJS formats the compact JS trigger that fetches a stored
// one-shot IPC response by token instead of embedding large JSON in eval().
func FormatFetchResolveJS(id, token string) string {
	var b strings.Builder
	b.Grow(len(`window.__gouri_ipc_fetch("","");`) + len(id) + len(token) + 8)
	b.WriteString("window.__gouri_ipc_fetch(")
	writeJSONString(&b, id)
	b.WriteByte(',')
	writeJSONString(&b, token)
	b.WriteString(");")
	return b.String()
}

// FormatResolveJSContext formats resp using the direct custom-scheme capture
// sink (when invoked on the single-hop /__ipc__/<cmd> fast-path) or the
// ResponseStore attached to ctx for large/binary payloads, automatically
// falling back to inline JS when neither is attached or the payload is small.
func FormatResolveJSContext(ctx context.Context, resp core.InvokeResponse) (string, error) {
	if sink := directResponseSinkFromContext(ctx); sink != nil {
		entry, err := EncodeDirectResponseEntry(resp)
		if err != nil {
			return "", err
		}
		sink.entry = entry
		sink.set = true
		return "", nil
	}
	return FormatResolveJSWithStore(resp, ResponseStoreFromContext(ctx))
}

// FormatResolveJSWithStore formats resp for webview evaluation.
// Small JSON responses (<= store.Threshold()) or calls with store == nil stay
// on the direct inline path. Large responses (> store.Threshold()) and
// RawBinary responses are stored in store with zero string escaping and
// delivered via the compact window.__gouri_ipc_fetch(id, token) trigger.
func FormatResolveJSWithStore(resp core.InvokeResponse, store *ResponseStore) (string, error) {
	if !resp.OK {
		if store != nil && len(resp.Error) > store.Threshold() {
			if tok, ok := store.Put(ResponseEntry{
				Data:        []byte(resp.Error),
				ContentType: "text/plain; charset=utf-8",
				OK:          false,
			}); ok {
				return FormatFetchResolveJS(resp.ID, tok), nil
			}
		}
		return formatInlineInvokeResponse(resp)
	}

	// Fast-path 1: RawBinary (zero base64 when store is available).
	if rawBin, ok := unwrapRawBinary(resp.Data); ok {
		if store != nil {
			ct := rawBin.ContentType
			if ct == "" {
				ct = "application/octet-stream"
			}
			if tok, stored := store.Put(ResponseEntry{
				Data:        rawBin.Data,
				ContentType: ct,
				OK:          true,
				IsBinary:    true,
			}); stored {
				return FormatFetchResolveJS(resp.ID, tok), nil
			}
		}
		return formatInlineInvokeResponse(resp)
	}

	// Fast-path 2: Pre-encoded json.RawMessage (zero unmarshal/re-marshal).
	if raw, ok := unwrapRawMessage(resp.Data); ok {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			trimmed = []byte("null")
		}
		if store != nil && len(trimmed) > store.Threshold() {
			if tok, stored := store.Put(ResponseEntry{
				Data:        trimmed,
				ContentType: "application/json; charset=utf-8",
				OK:          true,
			}); stored {
				return FormatFetchResolveJS(resp.ID, tok), nil
			}
		}
		if !json.Valid(trimmed) {
			return "", formatMarshalErr(resp.Data)
		}
		return formatInlineResolveDataBytes(resp.ID, trimmed), nil
	}

	// Fast-path 3: Legacy BinaryResponse(map[string]string{"__gouri_binary_b64__": ...})
	// over threshold -> decode once in Go and serve raw bytes to skip JS atob loop.
	if store != nil {
		if b64, ok := unwrapBinaryResponseMap(resp.Data); ok && len(b64) > store.Threshold() {
			if decoded, err := base64.StdEncoding.DecodeString(b64); err == nil {
				if tok, stored := store.Put(ResponseEntry{
					Data:        decoded,
					ContentType: "application/octet-stream",
					OK:          true,
					IsBinary:    true,
				}); stored {
					return FormatFetchResolveJS(resp.ID, tok), nil
				}
			}
		}
	}

	// General Go value: normalize nil slices and marshal data once.
	var dataBytes []byte
	if resp.Data == nil {
		dataBytes = []byte("null")
	} else {
		normalized := NormalizeNilSlices(resp.Data)
		var err error
		dataBytes, err = json.Marshal(normalized)
		if err != nil {
			return "", errWrapMarshal(err)
		}
	}

	if store != nil && len(dataBytes) > store.Threshold() {
		if tok, stored := store.Put(ResponseEntry{
			Data:        dataBytes,
			ContentType: "application/json; charset=utf-8",
			OK:          true,
		}); stored {
			return FormatFetchResolveJS(resp.ID, tok), nil
		}
	}

	return formatInlineResolveDataBytes(resp.ID, dataBytes), nil
}

// MaybeOffloadResolveJS upgrades a pre-formatted large
// window.__GOURI_INTERNALS__.resolve({...}); script (for example from a caller
// using legacy FormatResolveJS inside WithRouter) into a compact
// window.__gouri_ipc_fetch(id, token); trigger backed by store.
// Returns evalJS unchanged when small, store is nil, or the format does not match.
func MaybeOffloadResolveJS(evalJS string, store *ResponseStore) string {
	if store == nil || len(evalJS) <= store.Threshold() {
		return evalJS
	}
	if !strings.HasPrefix(evalJS, resolveJSPrefix) || !strings.HasSuffix(evalJS, resolveJSSuffix) {
		return evalJS
	}
	inner := evalJS[len(resolveJSPrefix) : len(evalJS)-len(resolveJSSuffix)]
	id, ok := extractLeadingJSONID(inner)
	if !ok || id == "" {
		return evalJS
	}
	tok, stored := store.Put(ResponseEntry{
		Data:        []byte(inner),
		ContentType: "application/json; charset=utf-8",
		OK:          true,
		IsEnvelope:  true,
	})
	if !stored {
		return evalJS
	}
	return FormatFetchResolveJS(id, tok)
}

func extractLeadingJSONID(raw string) (string, bool) {
	s := strings.TrimLeft(raw, " \t\r\n")
	const prefix = `{"id":`
	if !strings.HasPrefix(s, prefix) {
		return "", false
	}
	rest := strings.TrimLeft(s[len(prefix):], " \t\r\n")
	if len(rest) == 0 || rest[0] != '"' {
		return "", false
	}
	// Scan to the closing unescaped quote (bounded to keep this O(1)).
	limit := len(rest)
	if limit > 512 {
		limit = 512
	}
	escaped := false
	end := -1
	for i := 1; i < limit; i++ {
		if escaped {
			escaped = false
			continue
		}
		if rest[i] == '\\' {
			escaped = true
			continue
		}
		if rest[i] == '"' {
			end = i + 1
			break
		}
	}
	if end < 0 {
		return "", false
	}
	var id string
	if err := json.Unmarshal([]byte(rest[:end]), &id); err != nil {
		return "", false
	}
	return id, true
}

func unwrapRawMessage(v any) (json.RawMessage, bool) {
	switch x := v.(type) {
	case json.RawMessage:
		return x, true
	case *json.RawMessage:
		if x == nil {
			return nil, false
		}
		return *x, true
	default:
		return nil, false
	}
}

func unwrapRawBinary(v any) (RawBinary, bool) {
	switch x := v.(type) {
	case RawBinary:
		return x, true
	case *RawBinary:
		if x == nil {
			return RawBinary{}, false
		}
		return *x, true
	default:
		return RawBinary{}, false
	}
}

func unwrapBinaryResponseMap(v any) (string, bool) {
	switch m := v.(type) {
	case map[string]string:
		if len(m) == 1 {
			if b64, ok := m[BinaryResponseKey]; ok {
				return b64, true
			}
		}
	case map[string]any:
		if len(m) == 1 {
			if b64, ok := m[BinaryResponseKey].(string); ok {
				return b64, true
			}
		}
	}
	return "", false
}

func formatInlineInvokeResponse(resp core.InvokeResponse) (string, error) {
	b, err := json.Marshal(resp)
	if err != nil {
		return "", errWrapMarshal(err)
	}
	var sb strings.Builder
	sb.Grow(len(resolveJSPrefix) + len(b) + len(resolveJSSuffix))
	sb.WriteString(resolveJSPrefix)
	writeJSSafeBytes(&sb, b)
	sb.WriteString(resolveJSSuffix)
	return sb.String(), nil
}

func formatInlineResolveDataBytes(id string, dataBytes []byte) string {
	var sb strings.Builder
	sb.Grow(len(resolveJSPrefix) + len(`{"id":"","ok":true,"data":}`) + len(id) + len(dataBytes) + len(resolveJSSuffix) + 8)
	sb.WriteString(resolveJSPrefix)
	sb.WriteString(`{"id":`)
	writeJSONString(&sb, id)
	sb.WriteString(`,"ok":true,"data":`)
	writeJSSafeBytes(&sb, dataBytes)
	sb.WriteByte('}')
	sb.WriteString(resolveJSSuffix)
	return sb.String()
}

// writeJSSafeBytes writes JSON bytes to sb, escaping UTF-8 U+2028 (E2 80 A8)
// and U+2029 (E2 80 A9) in a single pass with zero intermediate allocations.
func writeJSSafeBytes(sb *strings.Builder, b []byte) {
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] == 0xe2 && i+2 < len(b) && b[i+1] == 0x80 && (b[i+2] == 0xa8 || b[i+2] == 0xa9) {
			if i > start {
				sb.Write(b[start:i])
			}
			if b[i+2] == 0xa8 {
				sb.WriteString(`\u2028`)
			} else {
				sb.WriteString(`\u2029`)
			}
			i += 2
			start = i + 1
		}
	}
	if start < len(b) {
		sb.Write(b[start:])
	}
}

// writeJSONString writes a JSON-quoted JS-safe string literal to sb without
// extra allocations in the common ASCII case.
func writeJSONString(sb *strings.Builder, s string) {
	fast := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == '"' || c == '\\' || c >= 0x80 || c == '<' || c == '>' || c == '&' {
			fast = false
			break
		}
	}
	if fast {
		sb.WriteByte('"')
		sb.WriteString(s)
		sb.WriteByte('"')
		return
	}
	b, _ := json.Marshal(s)
	writeJSSafeBytes(sb, b)
}

func formatMarshalErr(v any) error {
	_, err := json.Marshal(v)
	return errWrapMarshal(err)
}

func errWrapMarshal(err error) error {
	if err == nil {
		return nil
	}
	return &marshalInvokeError{err: err}
}

type marshalInvokeError struct {
	err error
}

func (e *marshalInvokeError) Error() string {
	return ErrCodeInternal + ": marshal invoke response: " + e.err.Error()
}

func (e *marshalInvokeError) Unwrap() error {
	return e.err
}
