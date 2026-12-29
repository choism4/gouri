package ipc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// ChannelPrefix is the Tauri v2 / Gouri wire prefix for IPC streaming channel tokens.
const ChannelPrefix = "__CHANNEL__:"

// ChannelSender evaluates JavaScript inside the target webview window.
// Any core.Window satisfies ChannelSender directly.
type ChannelSender interface {
	Eval(js string) error
}

// Native Tauri webviews can deliver large messages through their channel queue.
type channelTransport interface {
	SendChannelMessage(callback, index uint32, data []byte, raw bool) error
}

type channelSenderKey struct{}

// WithChannelSender associates callbacks with the actual invoking document.
// Runtimes should pass a sender that stops delivering after navigation.
func WithChannelSender(ctx context.Context, sender ChannelSender) context.Context {
	return context.WithValue(ctx, channelSenderKey{}, sender)
}

// ChannelSenderFromContext returns the invoking webview's callback target.
// It stays with that webview when it moves to a different window.
func ChannelSenderFromContext(ctx context.Context) ChannelSender {
	if ctx == nil {
		return nil
	}
	sender, _ := ctx.Value(channelSenderKey{}).(ChannelSender)
	return sender
}

// ChannelSenderFunc adapts a plain function into a ChannelSender.
type ChannelSenderFunc func(js string) error

// Eval implements ChannelSender.
func (f ChannelSenderFunc) Eval(js string) error {
	if f == nil {
		return fmt.Errorf("%s: channel sender is nil", ErrCodeInvalidTarget)
	}
	return f(js)
}

// ParseChannelID extracts the numeric callback ID from a "__CHANNEL__:<id>" wire token.
func ParseChannelID(token string) (uint64, error) {
	trimmed := strings.TrimSpace(token)
	if !strings.HasPrefix(trimmed, ChannelPrefix) {
		return 0, fmt.Errorf("%s: channel token %q must start with %q", ErrCodeInvalidArgs, token, ChannelPrefix)
	}
	rawID := strings.TrimPrefix(trimmed, ChannelPrefix)
	if rawID == "" {
		return 0, fmt.Errorf("%s: channel token %q has empty ID", ErrCodeInvalidArgs, token)
	}
	id, err := strconv.ParseUint(rawID, 10, 64)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("%s: channel token %q has invalid positive integer ID", ErrCodeInvalidArgs, token)
	}
	return id, nil
}

// runCallbackJS calls window.__TAURI_INTERNALS__.runCallback(id, <expr>), the
// function Tauri uses to deliver callback and channel messages.
func runCallbackJS(id uint64, expr string) string {
	return fmt.Sprintf(`(function(){var t=window.__TAURI_INTERNALS__;if(t&&typeof t.runCallback==="function"){t.runCallback(%d,%s);}})();`, id, expr)
}

// FormatChannelCallJS formats a safe JavaScript snippet that passes payload to
// the frontend callback id via window.__TAURI_INTERNALS__.runCallback (a raw
// callback, like tauri's Channel::from_callback_fn). Channel.Send wraps
// messages in Tauri's ordered {message, index} envelope instead.
func FormatChannelCallJS(id uint64, payload any) (string, error) {
	if id == 0 {
		return "", fmt.Errorf("%s: channel ID must be positive", ErrCodeInvalidArgs)
	}
	if payload != nil {
		payload = NormalizeNilSlices(payload)
	}
	encoded, err := marshalSafeJSJSON(payload)
	if err != nil {
		return "", fmt.Errorf("%s: marshal channel payload: %w", ErrCodeInternal, err)
	}
	return runCallbackJS(id, encoded), nil
}

// FormatChannelBinaryCallJS formats a safe JavaScript snippet that decodes raw
// bytes into an ArrayBuffer and passes it to the frontend callback id.
func FormatChannelBinaryCallJS(id uint64, data []byte) (string, error) {
	if id == 0 {
		return "", fmt.Errorf("%s: channel ID must be positive", ErrCodeInvalidArgs)
	}
	b64JSON, err := marshalSafeJSJSON(base64.StdEncoding.EncodeToString(data))
	if err != nil {
		return "", fmt.Errorf("%s: marshal binary channel payload: %w", ErrCodeInternal, err)
	}
	return runCallbackJS(id, binaryExpr(b64JSON)), nil
}

func binaryExpr(b64JSON string) string {
	return fmt.Sprintf(`(function(b){var d=window.__GOURI_INTERNALS__&&window.__GOURI_INTERNALS__.decodeBinary;if(typeof d==="function"){return d(b);}var s=atob(b),u=new Uint8Array(s.length);for(var i=0;i<s.length;i++){u[i]=s.charCodeAt(i);}return u.buffer;})(%s)`, b64JSON)
}

// FormatChannelMessageJS formats message number index of channel id in
// Tauri's wire format: runCallback(id, {message, index}). The frontend
// Channel delivers messages in index order.
func FormatChannelMessageJS(id uint64, index uint32, payload any) (string, error) {
	if id == 0 {
		return "", fmt.Errorf("%s: channel ID must be positive", ErrCodeInvalidArgs)
	}
	return formatChannelMessage(id, index, payload, false)
}

func formatChannelMessage(id uint64, index uint32, payload any, tauri bool) (string, error) {
	if raw, ok := unwrapRawBinary(payload); ok {
		return formatChannelBinaryMessage(id, index, raw.Data)
	}
	encoded, err := encodeChannelJSON(payload, tauri)
	if err != nil {
		return "", err
	}
	return runCallbackJS(id, fmt.Sprintf("{message:%s,index:%d}", encoded, index)), nil
}

func encodeChannelJSON(payload any, tauri bool) (string, error) {
	marshal := json.Marshal
	if tauri {
		marshal = tauriChannelJSON
	} else if payload != nil {
		payload = NormalizeNilSlices(payload)
	}
	encoded, err := marshalSafeJSJSONWith(payload, marshal)
	if err != nil {
		return "", fmt.Errorf("%s: marshal channel payload: %w", ErrCodeInternal, err)
	}
	return encoded, nil
}

// Match Channel::send before choosing inline or queued delivery. Interceptors
// observe the serialized body, including its byte length. Escaping the body as
// JavaScript here can move a message across Tauri's 8192-byte boundary.
func tauriChannelJSON(payload any) ([]byte, error) {
	if raw, ok := unwrapRawMessage(payload); ok {
		data := bytes.TrimSpace(raw)
		if len(data) == 0 {
			return []byte("null"), nil
		}
		if !json.Valid(data) {
			return nil, fmt.Errorf("invalid JSON")
		}
		return data, nil
	}
	if s, ok := payload.(string); ok {
		return serdejson.QuoteBytes(s), nil
	}
	text, err := serdejson.Marshal(NormalizeTauriCollections(payload))
	return []byte(text), err
}

// FormatChannelBinaryMessageJS is FormatChannelMessageJS for raw bytes, which
// arrive as an ArrayBuffer like tauri's InvokeResponseBody::Raw.
func FormatChannelBinaryMessageJS(id uint64, index uint32, data []byte) (string, error) {
	if id == 0 {
		return "", fmt.Errorf("%s: channel ID must be positive", ErrCodeInvalidArgs)
	}
	return formatChannelBinaryMessage(id, index, data)
}

func formatChannelBinaryMessage(id uint64, index uint32, data []byte) (string, error) {
	b64JSON, err := marshalSafeJSJSON(base64.StdEncoding.EncodeToString(data))
	if err != nil {
		return "", fmt.Errorf("%s: marshal binary channel payload: %w", ErrCodeInternal, err)
	}
	return runCallbackJS(id, fmt.Sprintf("{message:%s,index:%d}", binaryExpr(b64JSON), index)), nil
}

// FormatChannelEndJS formats Tauri's end-of-channel message, sent when the
// backend drops the channel after index messages; the frontend Channel then
// unregisters its callback.
func FormatChannelEndJS(id uint64, index uint32) (string, error) {
	if id == 0 {
		return "", fmt.Errorf("%s: channel ID must be positive", ErrCodeInvalidArgs)
	}
	return formatChannelEnd(id, index), nil
}

func formatChannelEnd(id uint64, index uint32) string {
	return runCallbackJS(id, fmt.Sprintf("{end:true,index:%d}", index))
}

// SendChannel pushes a single JSON-encoded payload (or json.RawMessage passed
// straight through) to a frontend callback/Channel ID via win.Eval.
// For ordered multi-chunk streams with end-of-stream cleanup, prefer
// ChannelEmitter or Channel[T].
func SendChannel(win ChannelSender, channelID uint64, payload any) error {
	if win == nil {
		return fmt.Errorf("%s: channel sender is nil", ErrCodeInvalidTarget)
	}
	js, err := FormatChannelCallJS(channelID, payload)
	if err != nil {
		return err
	}
	return win.Eval(js)
}

// SendChannelRaw pushes pre-encoded raw JSON bytes directly to a frontend
// callback/Channel ID without redundant JSON unmarshal/re-marshal.
func SendChannelRaw(win ChannelSender, channelID uint64, rawJSON []byte) error {
	return SendChannel(win, channelID, json.RawMessage(rawJSON))
}

// SendChannelBinary pushes raw binary bytes as an ArrayBuffer to a frontend
// callback/Channel ID via win.Eval.
func SendChannelBinary(win ChannelSender, channelID uint64, data []byte) error {
	if win == nil {
		return fmt.Errorf("%s: channel sender is nil", ErrCodeInvalidTarget)
	}
	js, err := FormatChannelBinaryCallJS(channelID, data)
	if err != nil {
		return err
	}
	return win.Eval(js)
}

// ChannelEmitter pushes untyped JSON, raw JSON, or binary chunks to a frontend
// Tauri v2 Channel<T> in ordered {message, index} wire format, with Close()
// emitting {end:true, index} so the frontend callback unregisters cleanly.
// Ideal for dynamic handlers and native bridges that stream heterogeneous or
// pre-serialized JSON chunks without a fixed Go generic type.
type ChannelEmitter struct {
	id     uint64
	sender ChannelSender
	mu     sync.Mutex
	next   uint32
	closed bool
}

// NewChannelEmitter constructs a ChannelEmitter bound to win and channelID.
func NewChannelEmitter(win ChannelSender, channelID uint64) *ChannelEmitter {
	return &ChannelEmitter{
		id:     channelID,
		sender: win,
	}
}

// ParseChannelEmitter parses a "__CHANNEL__:<id>" wire token and returns a
// ChannelEmitter bound to win.
func ParseChannelEmitter(win ChannelSender, token string) (*ChannelEmitter, error) {
	id, err := ParseChannelID(token)
	if err != nil {
		return nil, err
	}
	return NewChannelEmitter(win, id), nil
}

// ID returns the numeric frontend callback identifier.
func (e *ChannelEmitter) ID() uint64 {
	if e == nil {
		return 0
	}
	return e.id
}

// Token returns the wire token representation ("__CHANNEL__:<id>").
func (e *ChannelEmitter) Token() string {
	if e == nil || e.id == 0 {
		return ""
	}
	return ChannelPrefix + strconv.FormatUint(e.id, 10)
}

// Send pushes payload (including json.RawMessage passed straight through) as
// the next ordered {message, index} chunk.
func (e *ChannelEmitter) Send(payload any) error {
	if e == nil || e.id == 0 {
		return fmt.Errorf("%s: channel emitter is uninitialized", ErrCodeInvalidArgs)
	}
	if e.sender == nil {
		return fmt.Errorf("%s: channel %d has no bound sender", ErrCodeInvalidTarget, e.id)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return fmt.Errorf("%s: channel %d is closed", ErrCodeInvalidTarget, e.id)
	}
	js, err := FormatChannelMessageJS(e.id, e.next, payload)
	if err != nil {
		return err
	}
	e.next++
	return e.sender.Eval(js)
}

// SendRaw pushes pre-encoded raw JSON bytes as the next ordered {message, index}
// chunk without redundant JSON unmarshal/re-marshal.
func (e *ChannelEmitter) SendRaw(rawJSON []byte) error {
	return e.Send(json.RawMessage(rawJSON))
}

// SendBinary pushes raw binary bytes as an ArrayBuffer in the next ordered
// {message, index} chunk.
func (e *ChannelEmitter) SendBinary(data []byte) error {
	if e == nil || e.id == 0 {
		return fmt.Errorf("%s: channel emitter is uninitialized", ErrCodeInvalidArgs)
	}
	if e.sender == nil {
		return fmt.Errorf("%s: channel %d has no bound sender", ErrCodeInvalidTarget, e.id)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return fmt.Errorf("%s: channel %d is closed", ErrCodeInvalidTarget, e.id)
	}
	js, err := FormatChannelBinaryMessageJS(e.id, e.next, data)
	if err != nil {
		return err
	}
	e.next++
	return e.sender.Eval(js)
}

// Close sends Tauri's end-of-channel marker ({end:true, index}) so the frontend
// Channel unregisters its callback. Closing twice is a no-op; subsequent Sends fail.
func (e *ChannelEmitter) Close() error {
	if e == nil || e.id == 0 {
		return fmt.Errorf("%s: channel emitter is uninitialized", ErrCodeInvalidArgs)
	}
	if e.sender == nil {
		return fmt.Errorf("%s: channel %d has no bound sender", ErrCodeInvalidTarget, e.id)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	js, err := FormatChannelEndJS(e.id, e.next)
	if err != nil {
		return err
	}
	return e.sender.Eval(js)
}

// Channel pushes typed streaming messages to a frontend "__CHANNEL__:<id>"
// Channel in Tauri's ordered wire format ({message, index}, then {end, index}
// on Close).
type Channel[T any] struct {
	id     uint64
	sender ChannelSender
	state  *channelState
	tauri  bool
}

type channelState struct {
	mu        sync.Mutex
	active    int
	endSender ChannelSender
	next      uint32
	closed    bool
}

// NewChannel constructs a typed Channel for callback ID id backed by sender.
func NewChannel[T any](id uint64, sender ChannelSender) *Channel[T] {
	return &Channel[T]{
		id:     id,
		sender: sender,
		state:  &channelState{},
	}
}

// NewTauriChannel binds a JavaScriptChannelId, including callback zero.
// Native Go channels continue to reserve zero for an uninitialized channel.
func NewTauriChannel[T any](id uint32, sender ChannelSender) *Channel[T] {
	c := NewChannel[T](uint64(id), sender)
	c.tauri = true
	return c
}

func (c *Channel[T]) initialized() bool { return c != nil && (c.tauri || c.id != 0) }

// ParseChannel parses a "__CHANNEL__:<id>" wire token and binds it to sender.
func ParseChannel[T any](token string, sender ChannelSender) (*Channel[T], error) {
	id, err := ParseChannelID(token)
	if err != nil {
		return nil, err
	}
	return NewChannel[T](id, sender), nil
}

// ID returns the numeric frontend callback identifier.
func (c *Channel[T]) ID() uint64 {
	if c == nil {
		return 0
	}
	return c.id
}

// Token returns the wire token representation ("__CHANNEL__:<id>").
func (c *Channel[T]) Token() string {
	if !c.initialized() {
		return ""
	}
	return ChannelPrefix + strconv.FormatUint(c.id, 10)
}

// Bind attaches or replaces the ChannelSender used by Send.
func (c *Channel[T]) Bind(sender ChannelSender) {
	if c == nil {
		return
	}
	st := c.stateOrInit()
	st.mu.Lock()
	defer st.mu.Unlock()
	c.sender = sender
}

// FormatJS formats chunk as the channel's next message without sending it.
// It does not advance the message index; use Send to deliver.
func (c *Channel[T]) FormatJS(chunk T) (string, error) {
	if !c.initialized() {
		return "", fmt.Errorf("%s: channel is uninitialized", ErrCodeInvalidArgs)
	}
	st := c.stateOrInit()
	st.mu.Lock()
	idx := st.next
	st.mu.Unlock()
	return formatChannelMessage(c.id, idx, chunk, c.tauri)
}

func (c *Channel[T]) stateOrInit() *channelState {
	if c.state == nil {
		c.state = &channelState{}
	}
	return c.state
}

// Send pushes chunk as the next {message, index} message via the bound
// ChannelSender. Messages are numbered in Send order, so the frontend
// observes them in that order even if evaluations are reordered.
func (c *Channel[T]) Send(chunk T) error {
	if !c.initialized() {
		return fmt.Errorf("%s: channel is uninitialized", ErrCodeInvalidArgs)
	}
	st := c.stateOrInit()
	st.mu.Lock()
	if c.sender == nil {
		st.mu.Unlock()
		return fmt.Errorf("%s: channel %d has no bound sender", ErrCodeInvalidTarget, c.id)
	}
	if st.closed {
		st.mu.Unlock()
		return fmt.Errorf("%s: channel %d is closed", ErrCodeInvalidTarget, c.id)
	}
	if transport, ok := c.sender.(channelTransport); ok && c.tauri {
		// Like the hold in Channel::send, let an interceptor send again or
		// close the channel without moving the end marker ahead of us.
		st.active++
		st.mu.Unlock()
		return c.sendNative(st, transport, chunk)
	}
	defer st.mu.Unlock()
	js, err := formatChannelMessage(c.id, st.next, chunk, c.tauri)
	if err != nil {
		return err
	}
	st.next++
	return c.sender.Eval(js)
}

func (c *Channel[T]) sendNative(st *channelState, transport channelTransport, chunk T) (err error) {
	defer func() {
		st.mu.Lock()
		st.active--
		var sender ChannelSender
		if st.active == 0 {
			sender, st.endSender = st.endSender, nil
		}
		count := st.next
		st.mu.Unlock()
		if sender != nil {
			if endErr := c.sendEnd(sender, count); err == nil {
				err = endErr
			}
		}
	}()

	raw, binary := unwrapRawBinary(chunk)
	data := raw.Data
	if !binary {
		data, err = tauriChannelJSON(chunk)
		if err != nil {
			return fmt.Errorf("%s: marshal channel payload: %w", ErrCodeInternal, err)
		}
	}
	st.mu.Lock()
	index := st.next
	st.next++
	st.mu.Unlock()
	return transport.SendChannelMessage(uint32(c.id), index, data, binary)
}

// Close sends Tauri's end-of-channel message so the frontend Channel
// unregisters its callback once every earlier message was delivered. With
// native sends in progress, the last Send delivers the marker. Further
// Sends fail. Closing twice is a no-op.
func (c *Channel[T]) Close() error {
	if !c.initialized() {
		return fmt.Errorf("%s: channel is uninitialized", ErrCodeInvalidArgs)
	}
	st := c.stateOrInit()
	st.mu.Lock()
	sender := c.sender
	if sender == nil {
		st.mu.Unlock()
		return fmt.Errorf("%s: channel %d has no bound sender", ErrCodeInvalidTarget, c.id)
	}
	if st.closed {
		st.mu.Unlock()
		return nil
	}
	st.closed = true
	if st.active > 0 {
		st.endSender = sender
		st.mu.Unlock()
		return nil
	}
	count := st.next
	st.mu.Unlock()
	return c.sendEnd(sender, count)
}

func (c *Channel[T]) sendEnd(sender ChannelSender, count uint32) error {
	// Tauri before 2.5 has no end marker. A callback with id zero is
	// valid in both protocols.
	if transport, ok := sender.(interface{ OmitsChannelEnd() bool }); ok && c.tauri && transport.OmitsChannelEnd() {
		return nil
	}
	return sender.Eval(formatChannelEnd(c.id, count))
}

// UnmarshalJSON decodes a Tauri/Gouri "__CHANNEL__:<id>" string token or positive numeric ID.
func (c *Channel[T]) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("%s: channel value must not be null", ErrCodeInvalidArgs)
	}
	if trimmed[0] == '"' {
		var token string
		if err := json.Unmarshal(trimmed, &token); err != nil {
			return fmt.Errorf("%s: decode channel string: %w", ErrCodeInvalidArgs, err)
		}
		id, err := ParseChannelID(token)
		if err != nil {
			return err
		}
		c.id = id
		c.tauri = false
		c.state = &channelState{}
		return nil
	}
	var id uint64
	if err := json.Unmarshal(trimmed, &id); err != nil || id == 0 {
		return fmt.Errorf("%s: channel must be \"__CHANNEL__:<id>\" or positive integer ID", ErrCodeInvalidArgs)
	}
	c.id = id
	c.tauri = false
	c.state = &channelState{}
	return nil
}

// MarshalJSON encodes the channel in the Tauri v2 "__CHANNEL__:<id>" wire format.
func (c Channel[T]) MarshalJSON() ([]byte, error) {
	if !c.initialized() {
		return []byte("null"), nil
	}
	return json.Marshal(c.Token())
}
