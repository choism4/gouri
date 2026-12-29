package ipc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri/taurierr"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
)

const (
	// DirectIPCHost is the custom-scheme host used for cross-origin single-hop
	// direct IPC requests (gouri://__ipc__/<cmd>).
	DirectIPCHost = "__ipc__"

	// DirectIPCPathPrefix is the URL path prefix used for same-origin and
	// virtual-host single-hop direct IPC requests (/__ipc__/<cmd>).
	DirectIPCPathPrefix = "/__ipc__/"

	// HeaderIPCBinary indicates ("1") that a direct IPC response body carries
	// raw binary bytes for zero-base64 ArrayBuffer consumption.
	HeaderIPCBinary = "X-Gouri-IPC-Binary"

	// HeaderIPCWindow carries an advisory window label header on direct IPC
	// requests. Native runtime window identity always takes precedence.
	HeaderIPCWindow = "X-Gouri-Window"

	// HeaderIPCReqID carries an optional request identifier on direct IPC requests.
	HeaderIPCReqID = "X-Gouri-Req-Id"

	directIPCExposeHeaders = HeaderIPCStatus + ", " + HeaderIPCBinary + ", " + HeaderIPCEnvelope
	directIPCAllowHeaders  = HeaderIPCInvokeKey + ", " + HeaderIPCWindow + ", " + HeaderIPCReqID + ", Content-Type"
	fetchTriggerPrefix     = "window.__gouri_ipc_fetch("
	fetchTriggerSuffix     = ");"
)

// DirectIPCRequest holds the parsed command, arguments, and metadata of a
// single-hop custom-scheme IPC request (/__ipc__/<cmd>).
type DirectIPCRequest struct {
	ID          string
	Cmd         string
	Args        json.RawMessage
	WindowLabel string
	Headers     map[string]string
}

// DirectIPCHandler handles a parsed InvokeRequest and returns a core.InvokeResponse
// (whose Data may be json.RawMessage, RawBinary, or any JSON-serializable value).
// Registering a DirectIPCHandler avoids intermediate JSON envelope serialization
// and JS evaluation on the single-hop /__ipc__/<cmd> fast-path.
type DirectIPCHandler func(ctx context.Context, req core.InvokeRequest) core.InvokeResponse

// RawIPCResponse carries a pre-encoded direct IPC response produced by a custom
// host bridge (such as a native dispatcher that already holds raw JSON or binary
// bytes) without extra reflection or JSON re-marshaling.
type RawIPCResponse struct {
	Data        []byte
	ContentType string
	OK          bool
	IsBinary    bool
	Error       string
}

// RawIPCHandler handles a single-hop direct IPC command and returns pre-encoded
// response bytes directly.
type RawIPCHandler func(ctx context.Context, cmd string, args json.RawMessage) RawIPCResponse

// NewDirectIPCHandlerFromRaw adapts a RawIPCHandler into a DirectIPCHandler
// with zero intermediate JSON marshaling or copying.
func NewDirectIPCHandlerFromRaw(fn RawIPCHandler) DirectIPCHandler {
	if fn == nil {
		return nil
	}
	return func(ctx context.Context, req core.InvokeRequest) (resp core.InvokeResponse) {
		defer func() {
			if rec := recover(); rec != nil {
				resp = codedErrorResponse(req.ID, ErrCodeHandlerPanic, fmt.Sprintf("command %q panicked: %v", req.Cmd, rec))
			}
		}()
		rawResp := fn(ctx, req.Cmd, req.Args)
		if !rawResp.OK {
			msg := rawResp.Error
			if msg == "" {
				msg = ErrCodeInternal + ": raw IPC handler failed"
			}
			return core.InvokeResponse{
				ID:    req.ID,
				OK:    false,
				Error: msg,
			}
		}
		if rawResp.IsBinary {
			return core.NewInvokeResponse(req.ID, NewRawBinary(rawResp.Data, rawResp.ContentType))
		}
		if len(rawResp.Data) == 0 {
			return core.NewInvokeResponse(req.ID, json.RawMessage("null"))
		}
		return core.NewInvokeResponse(req.ID, json.RawMessage(rawResp.Data))
	}
}

// DirectIPCHandler returns a DirectIPCHandler backed by r.Handle, enforcing all
// registered command bindings, fallback handlers, IPCPolicy rules, and
// CapabilityChecker callbacks.
func (r *Router) DirectIPCHandler() DirectIPCHandler {
	if r == nil {
		return nil
	}
	return r.Handle
}

// ServeDirectHTTP parses and dispatches a single-hop custom-scheme IPC HTTP
// request against r. When rawURL does not address /__ipc__/<cmd>, handled is
// false and callers should forward the request to their normal scheme handler.
func (r *Router) ServeDirectHTTP(ctx context.Context, method, rawURL string, reqHeaders map[string]string, reqBody []byte) (statusCode int, headers map[string]string, body []byte, handled bool) {
	if r == nil {
		return 0, nil, nil, false
	}
	return ServeDirectIPCHTTP(ctx, r.Handle, method, rawURL, reqHeaders, reqBody)
}

type directResponseSink struct {
	set   bool
	entry ResponseEntry
}

type directResponseSinkKey struct{}

// WithDirectResponseCapture attaches an internal capture sink to ctx so
// FormatResolveJSContext can bypass JS string formatting and ResponseStore
// indirection when invoked inside a single-hop /__ipc__/<cmd> handler.
func WithDirectResponseCapture(ctx context.Context) (context.Context, func() (ResponseEntry, bool)) {
	if ctx == nil {
		ctx = context.Background()
	}
	sink := &directResponseSink{}
	ctx = context.WithValue(ctx, directResponseSinkKey{}, sink)
	return ctx, func() (ResponseEntry, bool) {
		return sink.entry, sink.set
	}
}

func directResponseSinkFromContext(ctx context.Context) *directResponseSink {
	if ctx == nil {
		return nil
	}
	sink, _ := ctx.Value(directResponseSinkKey{}).(*directResponseSink)
	return sink
}

// IsDirectIPCURL reports whether rawURL addresses the single-hop direct IPC
// custom-scheme endpoint (/__ipc__/<cmd>).
func IsDirectIPCURL(rawURL string) bool {
	_, matched := extractDirectIPCPathSegment(rawURL)
	return matched
}

func extractDirectIPCPathSegment(rawURL string) (rawSeg string, matched bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", false
	}

	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u == nil {
			return "", false
		}
		scheme := strings.ToLower(u.Scheme)
		host := strings.ToLower(u.Hostname())
		escPath := u.EscapedPath()
		switch {
		case scheme == "gouri":
			if host == DirectIPCHost {
				return strings.TrimPrefix(escPath, "/"), true
			}
			if strings.HasPrefix(escPath, DirectIPCPathPrefix) {
				return strings.TrimPrefix(escPath, DirectIPCPathPrefix), true
			}
			return "", false
		case (scheme == "http" || scheme == "https") && u.Port() == "" && host == "gouri.localhost":
			if strings.HasPrefix(escPath, DirectIPCPathPrefix) {
				return strings.TrimPrefix(escPath, DirectIPCPathPrefix), true
			}
			return "", false
		default:
			return "", false
		}
	}

	pathPart := trimmed
	if idx := strings.IndexAny(pathPart, "?#"); idx >= 0 {
		pathPart = pathPart[:idx]
	}
	if !strings.HasPrefix(pathPart, DirectIPCPathPrefix) {
		return "", false
	}
	return strings.TrimPrefix(pathPart, DirectIPCPathPrefix), true
}

// ParseDirectIPCRequest parses a single-hop direct IPC URL, headers, and
// request body, which holds the arguments. Returns (req, true, nil) on success, (zero, false, nil)
// when rawURL is not a direct IPC endpoint, or (req, true, err) when rawURL
// targets /__ipc__/ but is malformed.
func ParseDirectIPCRequest(rawURL string, reqHeaders map[string]string, reqBody []byte) (DirectIPCRequest, bool, error) {
	rawSeg, matched := extractDirectIPCPathSegment(rawURL)
	if !matched {
		return DirectIPCRequest{}, false, nil
	}

	var req DirectIPCRequest
	if rawSeg == "" || strings.Contains(rawSeg, "/") {
		return req, true, fmt.Errorf("%s: invalid direct IPC command path", ErrCodeInvalidArgs)
	}
	cmd, err := url.PathUnescape(rawSeg)
	if err != nil {
		return req, true, fmt.Errorf("%s: invalid direct IPC command encoding: %w", ErrCodeInvalidArgs, err)
	}
	if cmd == "" || cmd == "." || cmd == ".." || strings.ContainsRune(cmd, '\x00') || strings.ContainsRune(cmd, '/') {
		return req, true, fmt.Errorf("%s: invalid direct IPC command %q", ErrCodeInvalidArgs, cmd)
	}
	req.Cmd = cmd

	var query url.Values
	if qIdx := strings.IndexByte(rawURL, '?'); qIdx >= 0 {
		rawQ := rawURL[qIdx+1:]
		if hIdx := strings.IndexByte(rawQ, '#'); hIdx >= 0 {
			rawQ = rawQ[:hIdx]
		}
		if rawQ != "" {
			parsedQ, qErr := url.ParseQuery(rawQ)
			if qErr != nil {
				return req, true, fmt.Errorf("%s: invalid direct IPC query string: %w", ErrCodeInvalidArgs, qErr)
			}
			query = parsedQ
		}
	}

	if query != nil {
		req.ID = strings.TrimSpace(query.Get("id"))
		req.WindowLabel = strings.TrimSpace(query.Get("w"))
	}
	if req.ID == "" {
		req.ID = strings.TrimSpace(lookupHeaderCI(reqHeaders, HeaderIPCReqID))
	}
	if req.ID == "" {
		req.ID = "direct"
	}
	if req.WindowLabel == "" {
		req.WindowLabel = strings.TrimSpace(lookupHeaderCI(reqHeaders, HeaderIPCWindow))
	}

	if trimmed := bytes.TrimSpace(reqBody); len(trimmed) > 0 {
		if !json.Valid(trimmed) {
			return req, true, fmt.Errorf("%s: malformed direct IPC JSON arguments", ErrCodeInvalidJSON)
		}
		req.Args = json.RawMessage(trimmed)
	}

	return req, true, nil
}

// RequestHeader returns the value of a request header in any spelling.
func RequestHeader(headers map[string]string, name string) string {
	return lookupHeaderCI(headers, name)
}

func lookupHeaderCI(headers map[string]string, name string) string {
	if len(headers) == 0 {
		return ""
	}
	if v, ok := headers[name]; ok {
		return v
	}
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// EncodeDirectResponseEntry converts a core.InvokeResponse directly into a
// ResponseEntry for single-hop HTTP delivery with zero JS string escaping and
// zero redundant JSON marshaling for json.RawMessage and RawBinary payloads.
func EncodeDirectResponseEntry(resp core.InvokeResponse) (ResponseEntry, error) {
	return encodeDirectResponseEntry(resp, false)
}

// EncodeTauriResponseEntry preserves Tauri application command results on
// the direct transport, including serde's JSON representation of maps and
// floating point values. Explicit raw byte and JSON bodies pass through.
func EncodeTauriResponseEntry(resp core.InvokeResponse) (ResponseEntry, error) {
	return encodeDirectResponseEntry(resp, true)
}

func encodeDirectResponseEntry(resp core.InvokeResponse, tauri bool) (ResponseEntry, error) {
	if !resp.OK {
		if rejection, ok := resp.Data.(portcommand.Rejection); ok {
			return ResponseEntry{ContentType: "application/json", Data: rejection.RawMessage}, nil
		}
		msg := resp.Error
		if msg == "" {
			msg = "ERR_UNKNOWN: IPC call failed"
		}
		return ResponseEntry{
			Data:        []byte(msg),
			ContentType: "text/plain; charset=utf-8",
			OK:          false,
		}, nil
	}

	// Fast-path 1: RawBinary -> serve raw bytes directly with zero base64.
	if rawBin, ok := unwrapRawBinary(resp.Data); ok {
		ct := rawBin.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		return ResponseEntry{
			Data:        rawBin.Data,
			ContentType: ct,
			OK:          true,
			IsBinary:    true,
		}, nil
	}

	// Fast-path 2: Pre-encoded json.RawMessage -> zero marshal/unmarshal/copy.
	if raw, ok := unwrapRawMessage(resp.Data); ok {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			trimmed = []byte("null")
		}
		return ResponseEntry{
			Data:        trimmed,
			ContentType: "application/json; charset=utf-8",
			OK:          true,
		}, nil
	}

	// Only the Gouri bridge reserves BinaryResponseKey. The same key in
	// a Tauri command's JSON result is ordinary app data, even when the
	// string happens to be valid base64. RawBinary was handled above.
	if !tauri {
		if b64, ok := unwrapBinaryResponseMap(resp.Data); ok {
			if decoded, err := base64.StdEncoding.DecodeString(b64); err == nil {
				return ResponseEntry{
					Data:        decoded,
					ContentType: "application/octet-stream",
					OK:          true,
					IsBinary:    true,
				}, nil
			}
		}
	}

	if resp.Data == nil {
		return ResponseEntry{
			Data:        []byte("null"),
			ContentType: "application/json; charset=utf-8",
			OK:          true,
		}, nil
	}

	var dataBytes []byte
	var err error
	if tauri {
		dataBytes, err = MarshalTauriJSON(resp.Data)
	} else {
		dataBytes, err = json.Marshal(NormalizeNilSlices(resp.Data))
	}
	if err != nil {
		var rust *taurierr.Error
		if tauri && errors.As(err, &rust) && rust.Kind == taurierr.ErrKindJson {
			return ResponseEntry{}, rust
		}
		return ResponseEntry{}, errWrapMarshal(err)
	}
	return ResponseEntry{
		Data:        dataBytes,
		ContentType: "application/json; charset=utf-8",
		OK:          true,
	}, nil
}

// DecodeEvalJSResponse extracts a ResponseEntry from a legacy router's evalJS
// output (either window.__GOURI_INTERNALS__.resolve({...}); or
// window.__gouri_ipc_fetch("id","token");) so custom WithRouter callbacks also
// execute in a single custom-scheme fetch hop with zero evaluateJavaScript.
func DecodeEvalJSResponse(evalJS string, store *ResponseStore) (ResponseEntry, bool) {
	trimmed := strings.TrimSpace(evalJS)
	if trimmed == "" {
		return ResponseEntry{}, false
	}

	if strings.HasPrefix(trimmed, resolveJSPrefix) && strings.HasSuffix(trimmed, resolveJSSuffix) {
		inner := trimmed[len(resolveJSPrefix) : len(trimmed)-len(resolveJSSuffix)]
		return ResponseEntry{
			Data:        []byte(inner),
			ContentType: "application/json; charset=utf-8",
			OK:          true,
			IsEnvelope:  true,
		}, true
	}

	if store != nil && strings.HasPrefix(trimmed, fetchTriggerPrefix) && strings.HasSuffix(trimmed, fetchTriggerSuffix) {
		inner := trimmed[len(fetchTriggerPrefix) : len(trimmed)-len(fetchTriggerSuffix)]
		if tok, ok := extractSecondJSONString(inner); ok {
			return store.Take(tok)
		}
	}

	return ResponseEntry{}, false
}

func extractSecondJSONString(argsList string) (string, bool) {
	// Expected format: "<id>","<token>"
	var pair [2]string
	if err := json.Unmarshal([]byte("["+argsList+"]"), &pair); err != nil {
		return "", false
	}
	if pair[1] == "" {
		return "", false
	}
	return pair[1], true
}

// FormatDirectIPCOptions returns the HTTP 204 CORS preflight response for
// OPTIONS requests to /__ipc__/<cmd>. origin is the Origin header.
func FormatDirectIPCOptions(origin string) (statusCode int, headers map[string]string, body []byte) {
	return http.StatusNoContent, allowReader(origin, map[string]string{
		"Cache-Control":                 "no-store",
		"Access-Control-Allow-Methods":  "POST, OPTIONS",
		"Access-Control-Allow-Headers":  directIPCAllowHeaders,
		"Access-Control-Expose-Headers": directIPCExposeHeaders,
	}), nil
}

// FormatDirectIPCResponse formats a ResponseEntry as an HTTP response for the
// single-hop /__ipc__/<cmd> endpoint. origin is the origin of the caller, the
// only one that may read the response.
func FormatDirectIPCResponse(method, origin string, entry ResponseEntry) (statusCode int, headers map[string]string, body []byte) {
	ct := entry.ContentType
	if ct == "" {
		if !entry.OK {
			ct = "text/plain; charset=utf-8"
		} else if entry.IsBinary {
			ct = "application/octet-stream"
		} else {
			ct = "application/json; charset=utf-8"
		}
	}
	ipcStatus := "ok"
	if !entry.OK {
		ipcStatus = "err"
	}
	hdrs := allowReader(origin, map[string]string{
		"Content-Type":                  ct,
		"Content-Length":                strconv.Itoa(len(entry.Data)),
		"Cache-Control":                 "no-store",
		"Access-Control-Expose-Headers": directIPCExposeHeaders,
		HeaderIPCStatus:                 ipcStatus,
	})
	if entry.IsBinary {
		hdrs[HeaderIPCBinary] = "1"
	}
	if entry.IsEnvelope {
		hdrs[HeaderIPCEnvelope] = "1"
	}
	var respBody []byte
	if !strings.EqualFold(method, http.MethodHead) {
		respBody = entry.Data
	}
	return http.StatusOK, hdrs, respBody
}

// FormatDirectIPCError formats an IPC-level error message as a direct IPC HTTP
// response with X-Gouri-IPC-Status: err.
func FormatDirectIPCError(method, origin, errMsg string) (statusCode int, headers map[string]string, body []byte) {
	if errMsg == "" {
		errMsg = "ERR_UNKNOWN: IPC call failed"
	}
	return FormatDirectIPCResponse(method, origin, ResponseEntry{
		Data:        []byte(errMsg),
		ContentType: "text/plain; charset=utf-8",
		OK:          false,
	})
}

// BuildRawRequestEnvelope constructs a compact JSON InvokeRequest envelope
// without re-marshaling pre-encoded args bytes, used when bridging a single-hop
// direct IPC request to a legacy RouterFunc(ctx, raw).
func BuildRawRequestEnvelope(id, cmd string, args json.RawMessage, windowLabel string) []byte {
	var sb strings.Builder
	trimmedArgs := bytes.TrimSpace(args)
	sb.Grow(64 + len(id) + len(cmd) + len(windowLabel) + len(trimmedArgs))
	sb.WriteString(`{"id":`)
	writeJSONString(&sb, id)
	sb.WriteString(`,"cmd":`)
	writeJSONString(&sb, cmd)
	if windowLabel != "" {
		sb.WriteString(`,"windowLabel":`)
		writeJSONString(&sb, windowLabel)
	}
	if len(trimmedArgs) > 0 {
		sb.WriteString(`,"args":`)
		sb.Write(trimmedArgs)
	}
	sb.WriteByte('}')
	return []byte(sb.String())
}

// ServeDirectIPCHTTP handles a single-hop custom-scheme IPC HTTP request using
// handler. Returns handled=false when rawURL does not target /__ipc__/<cmd>.
func ServeDirectIPCHTTP(ctx context.Context, handler DirectIPCHandler, method, rawURL string, reqHeaders map[string]string, reqBody []byte) (statusCode int, headers map[string]string, body []byte, handled bool) {
	if !IsDirectIPCURL(rawURL) {
		return 0, nil, nil, false
	}
	if strings.EqualFold(method, http.MethodOptions) {
		status, hdrs, b := FormatDirectIPCOptions(lookupHeaderCI(reqHeaders, "Origin"))
		return status, hdrs, b, true
	}
	from, refusal := CheckDirectIPCCaller(method, rawURL, reqHeaders, reqBody)
	if refusal != nil {
		logDirectIPCRefusal(DirectIPCPathPrefix, refusal, reqHeaders)
		status, hdrs, b := refusal.Response(method)
		return status, hdrs, b, true
	}

	req, _, parseErr := ParseDirectIPCRequest(rawURL, reqHeaders, reqBody)
	if parseErr != nil {
		status, hdrs, b := FormatDirectIPCError(method, from.Origin, parseErr.Error())
		return status, hdrs, b, true
	}
	if handler == nil {
		status, hdrs, b := FormatDirectIPCError(method, from.Origin, ErrCodeInternal+": direct IPC handler is nil")
		return status, hdrs, b, true
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if !HasNativeWindowLabel(ctx) && !hasWindowLabel(ctx) && req.WindowLabel != "" {
		ctx = WithWindowLabel(ctx, req.WindowLabel)
	}
	ctx = WithPageURL(WithOrigin(ctx, from.Origin), from.PageURL)

	ctx = withPageCall(ctx)
	if rc, ok := ctx.Value(runtimeCallKey{}).(runtimeCall); ok {
		// The request came through a custom protocol of a runtime, whose own
		// check covers gouri:// only. The handler may be one without a router.
		guard := RuntimeGuard{Policy: rc.policy, Origins: rc.origins, Direct: handler}
		call := PageCall{Window: WindowLabelFromContext(ctx), Origin: OriginFromContext(ctx), PageURL: PageURLFromContext(ctx)}
		if err := guard.Authorize(call, req.Cmd); err != nil {
			status, hdrs, b := FormatDirectIPCError(method, from.Origin, ErrCodePermissionDenied+": "+err.Error())
			return status, hdrs, b, true
		}
	}
	resp := handler(ctx, core.InvokeRequest{
		ID:   req.ID,
		Cmd:  req.Cmd,
		Args: req.Args,
	})
	entry, encErr := EncodeDirectResponseEntry(resp)
	if encErr != nil {
		status, hdrs, b := FormatDirectIPCError(method, from.Origin, encErr.Error())
		return status, hdrs, b, true
	}
	status, hdrs, b := FormatDirectIPCResponse(method, from.Origin, entry)
	return status, hdrs, b, true
}
