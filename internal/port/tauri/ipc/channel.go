// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ipc/channel.rs.
//
// Ownership and Close contract (replaces Rust Drop; no finalizers):
//   - Channel is a value handle holding a shared *channelInner and a per-handle
//     heap-allocated closed *atomic.Bool flag (following port/ARCHITECTURE.md).
//   - Plain Go copy (=) shares the same handle and closed flag: closing any copy
//     closes that handle once and never double-decrements the reference count.
//   - Only Clone() creates a new handle with its own closed flag and increments
//     refCount using a CAS loop that never raises refCount from 0. If the
//     channel has already been closed, Clone() returns a zero Channel (IsZero()).
//   - Close() is safe to call twice and from any goroutine. The last live
//     handle whose Close() decrements refCount to 0 runs onDrop exactly once
//     (sending `{ end: true, index: <currentIndex> }` for channels created with
//     JavaScriptChannelID.ChannelOn, ignoring any eval error).
//   - Send() on a zero or closed handle returns ErrChannelClosed.
//     A send holds a temporary reference through serialization and delivery.
//     The last release runs onDrop even when Close races with Send.
//
// Mobile plugins retain a clone by ID until replacement, as in plugin/mobile.rs.
//
// Unfetched channel data retention (matches upstream):
//   - ChannelDataIpcQueue has NO TTL, NO eviction policy, and NO size limit.
//   - Inserted payloads remain in memory until either the owning webview calls
//     Fetch (command "plugin:__TAURI_CHANNEL__|fetch" with header
//     "Tauri-Channel-Id") which removes and returns the entry once, or the
//     owning webview closes and calls RemoveWebviewEntries(webviewLabel).
//   - Inserts for a closed or replaced webview fail isAlive() under the queue
//     lock, store nothing, and return nil from Send (no eval, no error).
//
// Departures per port/ARCHITECTURE.md (Panics rule):
//   - Closed handles return ErrChannelClosed. Missing large-message queues return an error.
//   - plugin() helper and #[cfg(feature = "specta")] are omitted because the
//     plugin builder is not translated in this slice (Fetch itself is exported).

package ipc

import (
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/serdejson"
)

const (
	// IPCPayloadPrefix mirrors IPC_PAYLOAD_PREFIX.
	IPCPayloadPrefix = "__CHANNEL__:"
	// ChannelPluginName mirrors CHANNEL_PLUGIN_NAME.
	ChannelPluginName = "__TAURI_CHANNEL__"
	// FetchChannelDataCommand mirrors FETCH_CHANNEL_DATA_COMMAND.
	FetchChannelDataCommand = "plugin:__TAURI_CHANNEL__|fetch"
	// ChannelIDHeaderName mirrors CHANNEL_ID_HEADER_NAME.
	ChannelIDHeaderName = "Tauri-Channel-Id"

	// MaxJSONDirectExecuteThreshold mirrors MAX_JSON_DIRECT_EXECUTE_THRESHOLD.
	// JSON payloads strictly smaller than 8192 bytes go through eval; >= 8192 use fetch.
	MaxJSONDirectExecuteThreshold = 8192
	// MaxRawDirectExecuteThreshold mirrors MAX_RAW_DIRECT_EXECUTE_THRESHOLD.
	// Raw payloads strictly smaller than 1024 bytes go through eval; >= 1024 use fetch.
	MaxRawDirectExecuteThreshold = 1024
)

// ErrChannelClosed is returned when Send is called on a zero or closed Channel handle.
var ErrChannelClosed = errors.New("channel closed")

var ErrMissingChannelQueue = errors.New("missing channel data queue")

var channelCounter atomic.Uint32

// ChannelDataIpcQueue mirrors crate::ipc::channel::ChannelDataIpcQueue.
// Scoped per webview label; each webview has its own wrapping u32 id sequence.
// Unfetched entries stay in memory until Fetch removes them or
// RemoveWebviewEntries runs on webview close (no TTL or size limit, matching upstream).
type ChannelDataIpcQueue struct {
	mu     sync.Mutex
	queues map[string]*webviewChannelDataQueue
}

type webviewChannelDataQueue struct {
	nextID  uint32
	entries map[uint32]InvokeResponseBody
}

// NewChannelDataIpcQueue returns an initialized empty queue.
func NewChannelDataIpcQueue() *ChannelDataIpcQueue {
	return &ChannelDataIpcQueue{
		queues: make(map[string]*webviewChannelDataQueue),
	}
}

func (q *ChannelDataIpcQueue) ensureInit() {
	if q.queues == nil {
		q.queues = make(map[string]*webviewChannelDataQueue)
	}
}

// Insert stores body for webviewLabel and returns its id (test helper matching #[cfg(test)] insert).
func (q *ChannelDataIpcQueue) Insert(webviewLabel string, body InvokeResponseBody) uint32 {
	id, _ := q.InsertIf(webviewLabel, body, func() bool { return true })
	return id
}

// InsertIf mirrors ChannelDataIpcQueue::insert_if.
// isAlive runs while the queue mutex is held, so a closing webview either fails
// the check or has the entry purged by RemoveWebviewEntries right afterward.
func (q *ChannelDataIpcQueue) InsertIf(webviewLabel string, body InvokeResponseBody, isAlive func() bool) (uint32, bool) {
	return q.insertOwned(webviewLabel, body.snapshot(), isAlive)
}

// Send and SendValue have already taken a snapshot before calling onMessage.
func (q *ChannelDataIpcQueue) insertOwned(webviewLabel string, body InvokeResponseBody, isAlive func() bool) (uint32, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if isAlive != nil && !isAlive() {
		return 0, false
	}
	q.ensureInit()
	wv, ok := q.queues[webviewLabel]
	if !ok {
		wv = &webviewChannelDataQueue{
			entries: make(map[uint32]InvokeResponseBody),
		}
		q.queues[webviewLabel] = wv
	}
	var dataID uint32
	for {
		candidate := wv.nextID
		wv.nextID++
		if _, exists := wv.entries[candidate]; !exists {
			dataID = candidate
			break
		}
	}
	wv.entries[dataID] = body
	return dataID, true
}

// Remove mirrors ChannelDataIpcQueue::remove.
func (q *ChannelDataIpcQueue) Remove(webviewLabel string, dataID uint32) (InvokeResponseBody, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.queues == nil {
		return InvokeResponseBody{}, false
	}
	wv, ok := q.queues[webviewLabel]
	if !ok {
		return InvokeResponseBody{}, false
	}
	body, ok := wv.entries[dataID]
	if !ok {
		return InvokeResponseBody{}, false
	}
	delete(wv.entries, dataID)
	return body, true
}

// RemoveWebviewEntries mirrors ChannelDataIpcQueue::remove_webview_entries.
func (q *ChannelDataIpcQueue) RemoveWebviewEntries(webviewLabel string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.queues == nil {
		return
	}
	delete(q.queues, webviewLabel)
}

// DropWebviewEntries removes the entries of a document that has ended. Unlike RemoveWebviewEntries it
// goes on counting, so what is still told to the old document never names an entry of the next one. Not
// in upstream, which keeps them until the webview closes.
func (q *ChannelDataIpcQueue) DropWebviewEntries(webviewLabel string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if wv := q.queues[webviewLabel]; wv != nil {
		clear(wv.entries)
	}
}

// Len returns the number of pending entries currently stored for webviewLabel.
func (q *ChannelDataIpcQueue) Len(webviewLabel string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.queues == nil {
		return 0
	}
	wv, ok := q.queues[webviewLabel]
	if !ok {
		return 0
	}
	return len(wv.entries)
}

// TotalWebviews returns the number of webview labels currently in the map.
func (q *ChannelDataIpcQueue) TotalWebviews() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.queues)
}

type channelInner struct {
	id        uint32
	refCount  atomic.Int64
	onMessage func(InvokeResponseBody) error
	onDrop    func()
}

// Channel mirrors crate::ipc::Channel<TSend>.
// See file header for the explicit Clone / Close ownership contract.
type Channel struct {
	inner  *channelInner
	closed *atomic.Bool
}

// IsZero reports whether c is an empty/uninitialized handle (e.g. returned by
// Clone on an already-closed channel).
func (c Channel) IsZero() bool {
	return c.inner == nil || c.closed == nil
}

// NewChannel mirrors Channel::new.
func NewChannel(onMessage func(InvokeResponseBody) error) Channel {
	id := channelCounter.Add(1) - 1
	return newChannelWithID(id, onMessage, nil)
}

func newChannelWithID(id uint32, onMessage func(InvokeResponseBody) error, onDrop func()) Channel {
	inner := &channelInner{
		id:        id,
		onMessage: onMessage,
		onDrop:    onDrop,
	}
	inner.refCount.Store(1)
	c := Channel{
		inner:  inner,
		closed: new(atomic.Bool),
	}
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		mobileChannels.register(c)
	}
	return c
}

// Clone mirrors Clone for Channel.
// Returns a new handle with its own closed flag and increments refCount via CAS.
// Never resurrects a channel whose refCount already reached 0; returns Channel{}
// in that case.
func (c Channel) Clone() Channel {
	if c.IsZero() || c.closed.Load() {
		return Channel{}
	}
	for {
		cur := c.inner.refCount.Load()
		if cur <= 0 {
			return Channel{}
		}
		if c.inner.refCount.CompareAndSwap(cur, cur+1) {
			return Channel{
				inner:  c.inner,
				closed: new(atomic.Bool),
			}
		}
	}
}

// Close releases this handle. Safe to call twice and from any goroutine.
// Plain copies (=) share the same closed flag and release once.
// When the last live handle closes (refCount reaches 0), onDrop runs once.
func (c Channel) Close() {
	if c.inner == nil || c.closed == nil {
		return
	}
	if !c.closed.CompareAndSwap(false, true) {
		return
	}
	if c.inner.refCount.Add(-1) == 0 && c.inner.onDrop != nil {
		c.inner.onDrop()
	}
}

// ID mirrors Channel::id.
func (c Channel) ID() uint32 {
	if c.inner == nil {
		return 0
	}
	return c.inner.id
}

// Send mirrors Channel::send for an already-converted InvokeResponseBody.
func (c Channel) Send(body InvokeResponseBody) error {
	hold := c.Clone()
	if hold.IsZero() {
		return ErrChannelClosed
	}
	defer hold.Close()
	return hold.inner.onMessage(body.normalized())
}

// SendValue mirrors Channel::send for any IpcResponse or JSON-serializable value.
func (c Channel) SendValue(data any) error {
	hold := c.Clone()
	if hold.IsZero() {
		return ErrChannelClosed
	}
	defer hold.Close()
	if resp, ok := data.(IpcResponse); ok {
		body, err := resp.Body()
		if err != nil {
			return err
		}
		return hold.inner.onMessage(body.normalized())
	}
	body, err := MarshalIpcResponse(data)
	if err != nil {
		return err
	}
	return hold.inner.onMessage(body.normalized())
}

// MarshalJSON mirrors Serialize for Channel ("__CHANNEL__:<id>").
func (c Channel) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf("%q", fmt.Sprintf("%s%d", IPCPayloadPrefix, c.ID()))), nil
}

// JavaScriptChannelID mirrors crate::ipc::JavaScriptChannelId(CallbackFn).
type JavaScriptChannelID struct {
	Callback CallbackFn
}

// ParseJavaScriptChannelID mirrors FromStr for JavaScriptChannelId.
// Uses Rust u32::from_str semantics (accepts optional leading '+' and decimal digits).
func ParseJavaScriptChannelID(s string) (JavaScriptChannelID, error) {
	rest, ok := strings.CutPrefix(s, IPCPayloadPrefix)
	if !ok {
		return JavaScriptChannelID{}, errors.New("invalid channel string")
	}
	id, err := parseRustU32(rest)
	if err != nil {
		return JavaScriptChannelID{}, errors.New("invalid channel ID")
	}
	return JavaScriptChannelID{Callback: CallbackFn(id)}, nil
}

// parseRustU32 matches Rust's u32::from_str: optional leading '+', then 1+ ASCII
// digits, fitting in uint32. Rejects '-', whitespace, hex, underscores.
func parseRustU32(s string) (uint32, error) {
	if len(s) == 0 {
		return 0, errors.New("empty integer")
	}
	digits := s
	if s[0] == '+' {
		digits = s[1:]
		if len(digits) == 0 {
			return 0, errors.New("empty integer")
		}
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, errors.New("invalid digit")
		}
	}
	v, err := strconv.ParseUint(digits, 10, 32)
	if err != nil {
		return 0, err
	}
	return uint32(v), nil
}

// UnmarshalJSON mirrors Deserialize for JavaScriptChannelId.
func (id *JavaScriptChannelID) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	var value string
	if err := DecodeValue(v, &value); err != nil {
		return err
	}
	parsed, err := ParseJavaScriptChannelID(value)
	if err != nil {
		return fmt.Errorf("invalid channel value `%s`, expected a string in the `%sID` format", value, IPCPayloadPrefix)
	}
	*id = parsed
	return nil
}

// ChannelFormat is the message shape understood by the guest that ships
// with the application's Tauri crate. Zero is the current protocol.
type ChannelFormat uint8

const (
	ChannelBuffers ChannelFormat = iota
	ChannelIDs                   // through 2.4: queue every message, use id and omit end
	ChannelArrays                // 2.5.0: short binary messages are JSON number arrays
)

// ChannelFormatOf also supports wrappers that pin a channel to a document.
func ChannelFormatOf(view Webview) ChannelFormat {
	if v, ok := view.(interface{ ChannelFormat() ChannelFormat }); ok {
		return v.ChannelFormat()
	}
	return ChannelBuffers
}

// ChannelOn mirrors JavaScriptChannelId::channel_on (channel.rs:273-334).
func (id JavaScriptChannelID) ChannelOn(webview Webview) Channel {
	callbackID := uint32(id.Callback)
	var counter atomic.Uint64

	return newChannelWithID(
		callbackID,
		func(body InvokeResponseBody) error {
			currentIndex := counter.Add(1) - 1
			return id.SendMessage(webview, currentIndex, body)
		},
		func() {
			if ChannelFormatOf(webview) == ChannelIDs {
				return
			}
			currentIndex := counter.Load()
			_ = webview.Eval(FormatRawJS(
				callbackID,
				fmt.Sprintf("{ end: true, index: %d }", currentIndex),
			))
		},
	)
}

// SendMessage shares Tauri's inline and queued paths with migrated commands
// that already assign the channel index in their own Send method.
func (id JavaScriptChannelID) SendMessage(webview Webview, currentIndex uint64, body InvokeResponseBody) error {
	callbackFn := id.Callback
	callbackID := uint32(callbackFn)
	if interceptor := webview.ChannelInterceptor(); interceptor != nil {
		if interceptor(webview, callbackFn, int(currentIndex), body.snapshot()) {
			return nil
		}
	}

	format := ChannelFormatOf(webview)
	switch {
	case format != ChannelIDs && body.Kind == InvokeResponseBodyJSON && len(body.JSON) < MaxJSONDirectExecuteThreshold:
		return webview.Eval(FormatRawJS(
			callbackID,
			fmt.Sprintf("{ message: %s, index: %d }", body.JSON, currentIndex),
		))
	case format != ChannelIDs && body.Kind == InvokeResponseBodyRaw && len(body.Raw) < MaxRawDirectExecuteThreshold:
		return webview.Eval(FormatRawJS(
			callbackID,
			fmt.Sprintf("{ message: %s, index: %d }", inlineBinary(format, body.Raw), currentIndex),
		))
	default:
		queue := webview.ChannelQueue()
		if queue == nil {
			return ErrMissingChannelQueue
		}
		dataID, ok := queue.insertOwned(webview.Label(), body, webview.IsRegistered)
		if !ok {
			return nil
		}
		key := "index"
		if format == ChannelIDs {
			key = "id"
		}
		return webview.Eval(fmt.Sprintf(
			"window.__TAURI_INTERNALS__.invoke('%s', null, { headers: { '%s': '%d' } }).then((response) => window.__TAURI_INTERNALS__.runCallback(%d, { message: response, %s: %d })).catch(console.error)",
			FetchChannelDataCommand,
			ChannelIDHeaderName,
			dataID,
			callbackID,
			key,
			currentIndex,
		))
	}
}

func inlineBinary(format ChannelFormat, data []byte) string {
	s := marshalBytesAsJSONArray(data)
	if format == ChannelArrays {
		return s
	}
	return "new Uint8Array(" + s + ").buffer"
}

// ChannelFromCallbackFn mirrors Channel::from_callback_fn (channel.rs:409-450).
// Unlike ChannelOn, it emits raw values without { message, index }, has no
// channel interceptor, and sends no { end: true } message on Close.
func ChannelFromCallbackFn(webview Webview, callback CallbackFn) Channel {
	callbackID := uint32(callback)
	return newChannelWithID(
		callbackID,
		func(body InvokeResponseBody) error {
			format := ChannelFormatOf(webview)
			switch {
			case format != ChannelIDs && body.Kind == InvokeResponseBodyJSON && len(body.JSON) < MaxJSONDirectExecuteThreshold:
				return webview.Eval(FormatRawJS(callbackID, body.JSON))
			case format != ChannelIDs && body.Kind == InvokeResponseBodyRaw && len(body.Raw) < MaxRawDirectExecuteThreshold:
				return webview.Eval(FormatRawJS(callbackID, inlineBinary(format, body.Raw)))
			default:
				queue := webview.ChannelQueue()
				if queue == nil {
					return ErrMissingChannelQueue
				}
				dataID, ok := queue.insertOwned(webview.Label(), body, webview.IsRegistered)
				if !ok {
					return nil
				}
				return webview.Eval(fmt.Sprintf(
					"window.__TAURI_INTERNALS__.invoke('%s', null, { headers: { '%s': '%d' } }).then((response) => window.__TAURI_INTERNALS__.runCallback(%d, response)).catch(console.error)",
					FetchChannelDataCommand,
					ChannelIDHeaderName,
					dataID,
					callbackID,
				))
			}
		},
		nil,
	)
}

// ChannelFromCommand mirrors impl<R, TSend> CommandArg for Channel<TSend>
// (channel.rs:466-481).
func ChannelFromCommand(cmd CommandItem) (Channel, *InvokeError) {
	value, ie := cmd.DeserializeString()
	if ie != nil {
		return Channel{}, ie
	}
	id, err := ParseJavaScriptChannelID(value)
	if err != nil {
		msg := InvokeErrorFromString(fmt.Sprintf(
			"invalid channel value `%s`, expected a string in the `%sID` format",
			value,
			IPCPayloadPrefix,
		))
		return Channel{}, &msg
	}
	return id.ChannelOn(cmd.Message.Webview()), nil
}

// isHeaderValueToStr mirrors http::HeaderValue::to_str: only HTAB (0x09) and
// visible ASCII (0x20..=0x7E) are allowed.
func isHeaderValueToStr(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b != 0x09 && (b < 0x20 || b > 0x7e) {
			return false
		}
	}
	return true
}

// Check HeaderValue::to_str before numeric parsing, including invalid UTF-8.
func channelHeader(headers http.Header) (string, bool) {
	raw := headers.Get(ChannelIDHeaderName)
	return raw, raw != "" && isHeaderValueToStr(raw)
}

// Fetch mirrors the `fetch` command in src/ipc/channel.rs:485-504.
func Fetch(webview Webview, headers http.Header, cache *ChannelDataIpcQueue) (Response, error) {
	if raw, ok := channelHeader(headers); ok {
		if id, err := parseRustU32(raw); err == nil {
			if cache != nil {
				if data, ok := cache.Remove(webview.Label(), id); ok {
					return Response{body: data}, nil
				}
			}
			return Response{}, errors.New("data not found")
		}
	}
	return Response{}, errors.New("missing channel id header")
}
