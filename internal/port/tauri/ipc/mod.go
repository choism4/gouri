// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ipc/mod.rs.
//
// Sibling modules not in this slice:
//   - src/ipc/authority.rs and src/ipc/protocol.rs are translated separately;
//     this file exposes the minimal Webview interface and Invoke / InvokeResponse /
//     InvokeBody / CallbackFn types they consume.
//   - CallbackFn and SerializeOptions already live in format_callback.go in this
//     package to avoid duplicating exported identifiers.
//   - InvokeMessage.State / StateRef return any because src/state.rs is not in
//     this branch yet.
//
// Departures per port/ARCHITECTURE.md (Panics rule):
//   - InvokeResolver.ReturnResult (and Respond/Resolve/Reject/InvokeError) returns
//     ErrResolverConsumed when the resolver was already consumed instead of
//     panicking with "resolver consumed". The lock is released before calling
//     the responder so a re-entrant responder cannot deadlock.
//   - InvokeBody.ToResponseBody returns an error if JSON validation or serialization
//     fails instead of panicking via unwrap().
//
// Unanswered invokes (matches upstream):
//   - If an InvokeResolver is dropped / abandoned without ever calling Respond,
//     Resolve, Reject, InvokeError, RespondAsync, RespondAsyncSerialized,
//     ReturnTask, ReturnClosure, or ReturnResult, no callback is sent to the
//     webview and the frontend promise remains pending until the page reloads
//     or closes (its JS callback entry stays registered on the page).

package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"

	"github.com/choism4/gouri/internal/port/serdejson"
	"sync"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// ErrResolverConsumed is returned when an InvokeResolver is answered more than once.
// Upstream panics with "resolver consumed" (mod.rs:485).
var ErrResolverConsumed = errors.New("resolver consumed")

// Webview is the minimal interface that ipc/{mod,command,channel}.rs need from
// tauri's Webview<R> / Manager<R>. Real Webview implementations supply this once
// window/webview/manager slices are integrated.
type Webview interface {
	// Label returns the webview label (used to scope ChannelDataIpcQueue).
	Label() string
	// IsRegistered reports whether this webview is still live/registered.
	// Closing or replacing a webview with the same label must make the old
	// instance return false.
	IsRegistered() bool
	// Eval evaluates JavaScript in this webview.
	Eval(js string) error
	// ChannelQueue returns the shared ChannelDataIpcQueue (nil only if unused).
	ChannelQueue() *ChannelDataIpcQueue
	// ChannelInterceptor returns an optional interceptor mirroring
	// Manager::channel_interceptor (nil when none is configured).
	ChannelInterceptor() ChannelInterceptorFn
	// StateManager returns the application state manager for deprecated
	// InvokeMessage.State / StateRef (nil when not attached).
	StateManager() any
}

// ChannelInterceptorFn mirrors Builder::channel_interceptor.
// Returning true suppresses default eval/fetch delivery for that message.
type ChannelInterceptorFn func(webview Webview, callback CallbackFn, index int, body InvokeResponseBody) bool

// InvokeHandler mirrors crate::ipc::InvokeHandler<R>.
type InvokeHandler func(invoke Invoke) bool

// InvokeResponder mirrors crate::ipc::InvokeResponder<R>.
type InvokeResponder func(webview Webview, cmd string, response InvokeResponse, successCallback, errorCallback CallbackFn)

// OwnedInvokeResponder mirrors crate::ipc::OwnedInvokeResponder<R>.
type OwnedInvokeResponder func(webview Webview, cmd string, response InvokeResponse, successCallback, errorCallback CallbackFn)

// InvokeBodyKind identifies the variant of InvokeBody.
type InvokeBodyKind uint8

const (
	InvokeBodyJSON InvokeBodyKind = iota
	InvokeBodyRaw
)

// InvokeBody mirrors crate::ipc::InvokeBody.
type InvokeBody struct {
	Kind InvokeBodyKind
	JSON json.RawMessage
	Raw  []byte
}

// DefaultInvokeBody mirrors InvokeBody::default() (InvokeBody::Json(Null)).
func DefaultInvokeBody() InvokeBody {
	return InvokeBody{Kind: InvokeBodyJSON, JSON: json.RawMessage("null")}
}

// NewInvokeBodyJSON mirrors From<JsonValue> for InvokeBody.
func NewInvokeBodyJSON(value json.RawMessage) InvokeBody {
	if len(bytes.TrimSpace(value)) == 0 {
		return DefaultInvokeBody()
	}
	return InvokeBody{Kind: InvokeBodyJSON, JSON: append(json.RawMessage(nil), value...)}
}

// NewInvokeBodyRaw mirrors From<Vec<u8>> for InvokeBody.
func NewInvokeBodyRaw(value []byte) InvokeBody {
	return InvokeBody{Kind: InvokeBodyRaw, Raw: append([]byte(nil), value...)}
}

// IntoJSON mirrors InvokeBody::into_json (used on mobile targets).
// Raw bytes become a JSON array of unsigned byte integers.
func (b InvokeBody) IntoJSON() json.RawMessage {
	if b.Kind == InvokeBodyRaw {
		return json.RawMessage(marshalBytesAsJSONArray(b.Raw))
	}
	if len(bytes.TrimSpace(b.JSON)) == 0 {
		return json.RawMessage("null")
	}
	return append(json.RawMessage(nil), b.JSON...)
}

// ToResponseBody mirrors From<InvokeBody> for InvokeResponseBody.
// Departure: returns an error on invalid JSON instead of panicking on unwrap().
func (b InvokeBody) ToResponseBody() (InvokeResponseBody, error) {
	if b.Kind == InvokeBodyRaw {
		return NewInvokeResponseBodyRaw(b.Raw), nil
	}
	raw := b.JSON
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("null")
	}
	tree, err := serdejson.Parse(raw)
	if err != nil {
		return InvokeResponseBody{}, err
	}
	text, err := serdejson.Marshal(serdejson.Generic(tree))
	if err != nil {
		return InvokeResponseBody{}, err
	}
	return NewInvokeResponseBodyJSON(text), nil
}

// InvokeResponseBodyKind identifies the variant of InvokeResponseBody.
type InvokeResponseBodyKind uint8

const (
	InvokeResponseBodyJSON InvokeResponseBodyKind = iota
	InvokeResponseBodyRaw
)

// InvokeResponseBody mirrors crate::ipc::InvokeResponseBody.
type InvokeResponseBody struct {
	Kind InvokeResponseBodyKind
	JSON string
	Raw  []byte
}

// NewInvokeResponseBodyJSON mirrors From<String> for InvokeResponseBody.
func NewInvokeResponseBodyJSON(value string) InvokeResponseBody {
	return InvokeResponseBody{Kind: InvokeResponseBodyJSON, JSON: value}
}

// NewInvokeResponseBodyRaw mirrors From<Vec<u8>> for InvokeResponseBody.
func NewInvokeResponseBodyRaw(value []byte) InvokeResponseBody {
	return InvokeResponseBody{Kind: InvokeResponseBodyRaw, Raw: append([]byte(nil), value...)}
}

// Body implements IpcResponse for InvokeResponseBody.
func (b InvokeResponseBody) Body() (InvokeResponseBody, error) {
	return b.normalized(), nil
}

// DeserializeInto mirrors InvokeResponseBody::deserialize.
//
// Direct JSON decoding keeps repeated keys until the destination type is
// known. Raw bodies are sequences of u8, including for wider integer targets.
func (b InvokeResponseBody) DeserializeInto(dst any) error {
	out := reflect.ValueOf(dst)
	if out.Kind() != reflect.Pointer || out.IsNil() {
		return errors.New("expected a destination pointer")
	}
	next := reflect.New(out.Elem().Type()).Elem()
	var v any
	var err error
	if b.Kind == InvokeResponseBodyRaw {
		if bytes, ok := dst.(*[]byte); ok {
			*bytes = append([]byte{}, b.Raw...)
			return nil
		}
		seq := make([]any, len(b.Raw))
		for i, x := range b.Raw {
			seq[i] = uint64(x)
		}
		v = seq
	} else {
		raw := []byte(b.normalized().JSON)
		v, err = serdejson.ParseSelected(raw, responseSelection(next.Type()))
		if err != nil {
			return err
		}
	}
	if err := decodeArg(v, next); err != nil {
		return err
	}
	out.Elem().Set(next)
	return nil
}

// Choose children lazily so recursive types need only the depth of the
// input. A custom visitor receives the entire object, including its tag.
func responseSelection(t reflect.Type) *serdejson.Selection {
	seen := make(map[reflect.Type]bool)
	for t.Kind() == reflect.Pointer {
		if seen[t] {
			return nil
		}
		seen[t] = true
		t = t.Elem()
	}
	if reflect.PointerTo(t).Implements(reflect.TypeFor[json.Unmarshaler]()) {
		return nil
	}
	switch t.Kind() {
	case reflect.Struct:
		fields, indices := structFields(t)
		if fields == nil {
			fields = []serdejson.Field{}
		}
		element := func(i int) *serdejson.Selection {
			if i >= len(indices) {
				return nil
			}
			return responseSelection(t.Field(indices[i]).Type)
		}
		return &serdejson.Selection{Fields: fields, Element: element, Member: func(name string) *serdejson.Selection {
			for i, f := range fields {
				if f.Name == name {
					return element(i)
				}
			}
			return nil
		}}
	case reflect.Slice, reflect.Array:
		return &serdejson.Selection{Element: func(int) *serdejson.Selection { return responseSelection(t.Elem()) }}
	case reflect.Map:
		return &serdejson.Selection{Member: func(string) *serdejson.Selection { return responseSelection(t.Elem()) }}
	}
	return nil
}

// Request mirrors crate::ipc::Request<'a>.
type Request struct {
	body    *InvokeBody
	headers http.Header
}

// Body returns the request body.
func (r Request) Body() *InvokeBody {
	return r.body
}

// Headers returns the request headers.
func (r Request) Headers() http.Header {
	return r.headers
}

// RequestFromCommand mirrors impl CommandArg for Request<'a>.
func RequestFromCommand(cmd CommandItem) (Request, error) {
	if cmd.Message == nil {
		return Request{}, fmt.Errorf("missing invoke message")
	}
	return Request{
		body:    cmd.Message.Payload(),
		headers: cmd.Message.Headers(),
	}, nil
}

// IpcResponse mirrors crate::ipc::IpcResponse.
type IpcResponse interface {
	Body() (InvokeResponseBody, error)
}

// MarshalIpcResponse mirrors the blanket impl<T: Serialize> IpcResponse for T.
func MarshalIpcResponse(v any) (InvokeResponseBody, error) {
	s, err := marshalSerdeCompatible(v)
	if err != nil {
		return InvokeResponseBody{}, err
	}
	return NewInvokeResponseBodyJSON(s), nil
}

// Response mirrors crate::ipc::Response.
type Response struct {
	body InvokeResponseBody
}

// NewResponse mirrors Response::new.
func NewResponse(body InvokeResponseBody) Response {
	return Response{body: body.snapshot()}
}

// Body implements IpcResponse for Response.
func (r Response) Body() (InvokeResponseBody, error) {
	return r.body.normalized(), nil
}

// Invoke mirrors crate::ipc::Invoke<R>.
type Invoke struct {
	// Context carries native request identity and scopes for a desktop adapter.
	Context context.Context
	// DocumentCurrent keeps Go plugin arguments and channels tied to the invoking page.
	DocumentCurrent func() bool
	Message         InvokeMessage
	Resolver        InvokeResolver
	ACL             []acl.ResolvedCommand
	HasACL          bool
}

// InvokeError mirrors crate::ipc::InvokeError(pub serde_json::Value).
type InvokeError struct {
	Value json.RawMessage
}

// Error implements the Go error interface.
func (e InvokeError) Error() string {
	var s string
	if err := json.Unmarshal(e.Value, &s); err == nil {
		return s
	}
	if len(e.Value) == 0 {
		return ""
	}
	return string(e.Value)
}

// InvokeErrorFromError mirrors InvokeError::from_error.
func InvokeErrorFromError(err error) InvokeError {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return InvokeErrorFromString(msg)
}

// InvokeErrorFromAnyhow mirrors InvokeError::from_anyhow.
// In Go errors are formatted with err.Error() because there is no separate
// anyhow alternate Display chain.
func InvokeErrorFromAnyhow(err error) InvokeError {
	return InvokeErrorFromError(err)
}

// InvokeErrorFromString constructs an InvokeError holding a JSON string value.
func InvokeErrorFromString(s string) InvokeError {
	raw, _ := marshalSerdeCompatible(s)
	return InvokeError{Value: json.RawMessage(raw)}
}

// InvokeErrorFromValue mirrors impl<T: Serialize> From<T> for InvokeError.
// If serialization fails, falls back to InvokeErrorFromError(err).
func InvokeErrorFromValue(v any) InvokeError {
	switch e := v.(type) {
	case InvokeError:
		return e.normalized()
	case *InvokeError:
		if e == nil {
			return InvokeError{}.normalized()
		}
		return e.normalized()
	case error:
		return InvokeErrorFromError(e)
	}
	raw, err := marshalSerdeCompatible(v)
	if err != nil {
		return InvokeErrorFromError(err)
	}
	return InvokeError{Value: json.RawMessage(raw)}
}

// snapshot gives a receiver its own bytes when Rust would move the body.
func (b InvokeResponseBody) snapshot() InvokeResponseBody {
	b.Raw = slices.Clone(b.Raw)
	return b
}

func (b InvokeResponseBody) normalized() InvokeResponseBody {
	if b.Kind == InvokeResponseBodyJSON && b.JSON == "" {
		b.JSON = "null"
	}
	return b.snapshot()
}

func (e InvokeError) normalized() InvokeError {
	if len(e.Value) == 0 {
		e.Value = json.RawMessage("null")
	}
	e.Value = slices.Clone(e.Value)
	return e
}

func (e InvokeError) MarshalJSON() ([]byte, error) { return e.normalized().Value, nil }

// InvokeResponse mirrors crate::ipc::InvokeResponse.
type InvokeResponse struct {
	IsErr bool
	Ok    InvokeResponseBody
	Err   InvokeError
}

// InvokeResponseFromResult mirrors From<Result<T, E>> for InvokeResponse
// when T implements IpcResponse.
func InvokeResponseFromResult(okVal IpcResponse, errVal *InvokeError) InvokeResponse {
	if errVal != nil {
		return InvokeResponse{IsErr: true, Err: errVal.normalized()}
	}
	if okVal == nil {
		return InvokeResponse{Ok: NewInvokeResponseBodyJSON("null")}
	}
	// The built-in bodies already provide a private, normalized snapshot.
	// Keep taking our own snapshot for user implementations of IpcResponse.
	switch value := okVal.(type) {
	case InvokeResponseBody:
		return InvokeResponse{Ok: value.normalized()}
	case Response:
		return InvokeResponse{Ok: value.body.normalized()}
	}
	body, err := okVal.Body()
	if err != nil {
		return InvokeResponse{IsErr: true, Err: InvokeErrorFromError(err)}
	}
	return InvokeResponse{Ok: body.normalized()}
}

// InvokeResponseFromAnyResult mirrors From<Result<T, E>> for InvokeResponse
// when T is a plain serializable value.
func InvokeResponseFromAnyResult(okVal any, errVal *InvokeError) InvokeResponse {
	if errVal != nil {
		return InvokeResponse{IsErr: true, Err: errVal.normalized()}
	}
	if resp, ok := okVal.(IpcResponse); ok {
		return InvokeResponseFromResult(resp, nil)
	}
	body, err := MarshalIpcResponse(okVal)
	if err != nil {
		return InvokeResponse{IsErr: true, Err: InvokeErrorFromError(err)}
	}
	return InvokeResponse{Ok: body.normalized()}
}

// InvokeResponseFromError mirrors From<InvokeError> for InvokeResponse.
func InvokeResponseFromError(err InvokeError) InvokeResponse {
	return InvokeResponse{IsErr: true, Err: err.normalized()}
}

type responderSlot struct {
	mu       sync.Mutex
	fn       OwnedInvokeResponder
	protocol func(ProtocolReply)
}

// Both transports consume the same slot, even across clones. Take the
// callbacks out of the lock before replying to a possibly reentrant caller.
func (s *responderSlot) take() (OwnedInvokeResponder, func(ProtocolReply)) {
	if s == nil {
		return nil, nil
	}
	s.mu.Lock()
	fn, protocol := s.fn, s.protocol
	s.fn, s.protocol = nil, nil
	s.mu.Unlock()
	return fn, protocol
}

// InvokeResolver mirrors crate::ipc::InvokeResolver<R>.
//
// An invoke can be answered at most once across all Clone copies because they
// share the same responderSlot. Calling any answer method a second time returns
// ErrResolverConsumed (departure from upstream panic "resolver consumed").
//
// If no answer method is ever called, no callback is sent to the webview and
// the frontend promise remains pending until the page reloads or closes.
type InvokeResolver struct {
	webview   Webview
	responder *responderSlot
	cmd       string
	Callback  CallbackFn
	Error     CallbackFn

	atOnce bool
}

// AtOnce returns a resolver whose RespondAsync runs the task before it returns. It is for a caller on the main thread,
// from desktop adoption, who needs the answer there: the task may want that thread.
func (r InvokeResolver) AtOnce() InvokeResolver {
	r.atOnce = true
	return r
}

// async starts a task.
func (r InvokeResolver) async(task func() error) {
	if r.atOnce {
		runAsync(task)
	} else {
		go runAsync(task)
	}
}

// NewInvokeResolver mirrors InvokeResolver::new.
func NewInvokeResolver(
	webview Webview,
	responder OwnedInvokeResponder,
	cmd string,
	callback CallbackFn,
	errCallback CallbackFn,
) InvokeResolver {
	return InvokeResolver{
		webview:   webview,
		responder: &responderSlot{fn: responder},
		cmd:       cmd,
		Callback:  callback,
		Error:     errCallback,
	}
}

// Clone mirrors Clone for InvokeResolver. The clone shares the underlying
// responder slot, so answering either clone consumes both.
func (r InvokeResolver) Clone() InvokeResolver {
	return InvokeResolver{
		webview:   r.webview,
		responder: r.responder,
		cmd:       r.cmd,
		Callback:  r.Callback,
		Error:     r.Error,
		atOnce:    r.atOnce,
	}
}

// A panicking task leaves its promise pending. Do not log payloads or panic values.
func runAsync(task func() error) {
	defer func() {
		if recover() != nil {
			slog.Error("tauri::ipc: async command panicked")
		}
	}()
	if err := task(); err != nil {
		slog.Error("tauri::ipc: async response failed", "error", err)
	}
}

// RespondAsync mirrors InvokeResolver::respond_async.
func (r InvokeResolver) RespondAsync(task func() (IpcResponse, *InvokeError)) {
	r.async(func() error { return ReturnTask(r.webview, r.responder, task, r.cmd, r.Callback, r.Error) })
}

// RespondBeside is RespondAsync for a task that waits for the event loop, so it never runs at once.
func (r InvokeResolver) RespondBeside(task func() (IpcResponse, *InvokeError)) {
	r.atOnce = false
	r.RespondAsync(task)
}

// RespondAsyncSerialized mirrors InvokeResolver::respond_async_serialized.
func (r InvokeResolver) RespondAsyncSerialized(task func() (InvokeResponseBody, *InvokeError)) {
	r.async(func() error {
		body, err := task()
		return ReturnResult(r.webview, r.responder, InvokeResponseFromResult(body, err), r.cmd, r.Callback, r.Error)
	})
}

// Respond mirrors InvokeResolver::respond.
func (r InvokeResolver) Respond(okVal IpcResponse, errVal *InvokeError) error {
	return ReturnResult(r.webview, r.responder, InvokeResponseFromResult(okVal, errVal), r.cmd, r.Callback, r.Error)
}

// Resolve mirrors InvokeResolver::resolve.
func (r InvokeResolver) Resolve(value IpcResponse) error {
	return r.Respond(value, nil)
}

// ResolveAny resolves with a JSON-serializable value (or IpcResponse).
func (r InvokeResolver) ResolveAny(value any) error {
	return ReturnResult(r.webview, r.responder, InvokeResponseFromAnyResult(value, nil), r.cmd, r.Callback, r.Error)
}

// Reject mirrors InvokeResolver::reject.
func (r InvokeResolver) Reject(value any) error {
	errVal := InvokeErrorFromValue(value)
	return ReturnResult(r.webview, r.responder, InvokeResponseFromError(errVal), r.cmd, r.Callback, r.Error)
}

// InvokeError mirrors InvokeResolver::invoke_error.
func (r InvokeResolver) InvokeError(err InvokeError) error {
	return ReturnResult(r.webview, r.responder, InvokeResponseFromError(err), r.cmd, r.Callback, r.Error)
}

// ReturnTask mirrors InvokeResolver::return_task.
func ReturnTask(
	webview Webview,
	responder *responderSlot,
	task func() (IpcResponse, *InvokeError),
	cmd string,
	successCallback CallbackFn,
	errorCallback CallbackFn,
) error {
	okVal, errVal := task()
	return ReturnClosure(webview, responder, func() (IpcResponse, *InvokeError) {
		return okVal, errVal
	}, cmd, successCallback, errorCallback)
}

// ReturnClosure mirrors InvokeResolver::return_closure.
func ReturnClosure(
	webview Webview,
	responder *responderSlot,
	f func() (IpcResponse, *InvokeError),
	cmd string,
	successCallback CallbackFn,
	errorCallback CallbackFn,
) error {
	okVal, errVal := f()
	return ReturnResult(webview, responder, InvokeResponseFromResult(okVal, errVal), cmd, successCallback, errorCallback)
}

// ReturnResult mirrors InvokeResolver::return_result.
// The slot mutex is released BEFORE calling the responder function so
// re-entrant calls cannot deadlock.
// Departure: returns ErrResolverConsumed instead of panicking when already consumed.
func ReturnResult(
	webview Webview,
	responder *responderSlot,
	response InvokeResponse,
	cmd string,
	successCallback CallbackFn,
	errorCallback CallbackFn,
) error {
	fn, protocol := responder.take()
	if protocol != nil {
		protocol(response.protocolReply())
		return nil
	}
	if fn == nil {
		return ErrResolverConsumed
	}
	fn(webview, cmd, response, successCallback, errorCallback)
	return nil
}

// InvokeMessage mirrors crate::ipc::InvokeMessage<R>.
type InvokeMessage struct {
	webview Webview
	command string
	payload InvokeBody
	headers http.Header
}

// NewInvokeMessage mirrors InvokeMessage::new.
func NewInvokeMessage(webview Webview, command string, payload InvokeBody, headers http.Header) InvokeMessage {
	if headers == nil {
		headers = make(http.Header)
	}
	return InvokeMessage{webview: webview, command: command, payload: payload, headers: headers}.Clone()
}

// Clone mirrors Clone for InvokeMessage.
func (m InvokeMessage) Clone() InvokeMessage {
	m.payload.JSON = slices.Clone(m.payload.JSON)
	m.payload.Raw = slices.Clone(m.payload.Raw)
	m.headers = m.headers.Clone()
	return m
}

// Command mirrors InvokeMessage::command.
func (m *InvokeMessage) Command() string {
	return m.command
}

// Webview mirrors InvokeMessage::webview.
func (m *InvokeMessage) Webview() Webview {
	return m.webview
}

// WebviewRef mirrors InvokeMessage::webview_ref.
func (m *InvokeMessage) WebviewRef() Webview {
	return m.webview
}

// Payload mirrors InvokeMessage::payload.
func (m *InvokeMessage) Payload() *InvokeBody {
	return &m.payload
}

// State mirrors deprecated InvokeMessage::state.
func (m *InvokeMessage) State() any {
	if m.webview == nil {
		return nil
	}
	return m.webview.StateManager()
}

// StateRef mirrors deprecated InvokeMessage::state_ref.
func (m *InvokeMessage) StateRef() any {
	if m.webview == nil {
		return nil
	}
	return m.webview.StateManager()
}

// Headers mirrors InvokeMessage::headers.
func (m *InvokeMessage) Headers() http.Header {
	return m.headers
}

// marshalBytesAsJSONArray formats raw bytes as a compact JSON array of unsigned
// decimal integers (e.g. [0,1,255]), matching serde_json::to_string::<Vec<u8>>.
func marshalBytesAsJSONArray(b []byte) string {
	if len(b) == 0 {
		return "[]"
	}
	var buf bytes.Buffer
	buf.Grow(len(b)*4 + 2)
	buf.WriteByte('[')
	for i, v := range b {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.WriteString(itoaSmall(v))
	}
	buf.WriteByte(']')
	return buf.String()
}

func itoaSmall(v byte) string {
	if v < 10 {
		return string('0' + v)
	}
	if v < 100 {
		return string([]byte{'0' + v/10, '0' + v%10})
	}
	return string([]byte{'0' + v/100, '0' + (v/10)%10, '0' + v%10})
}
