package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

// DefaultDirectInflightGrace is how long a direct custom-scheme IPC invocation
// remains claimable by a postMessage fallback after the webview aborts the
// underlying scheme task (for example when a concurrent download navigation
// interrupts subresource loads on the same page). If no fallback arrives before
// the grace window elapses, the invocation's context is cancelled.
const DefaultDirectInflightGrace = 500 * time.Millisecond

// DirectInflightTracker coordinates in-flight single-hop /__ipc__/<cmd> calls
// with postMessage fallbacks on the same window so aborted direct fetches
// hand off cleanly to postMessage without double-executing commands.
type DirectInflightTracker struct {
	grace  time.Duration
	active atomic.Int64

	mu    sync.Mutex
	calls map[string]*DirectInflightCall
}

// DirectInflightCall represents a single tracked direct-scheme IPC execution.
type DirectInflightCall struct {
	key         string
	windowLabel string
	cmd         string
	cancel      context.CancelFunc
	done        chan struct{}

	mu         sync.Mutex
	stopped    bool
	claimed    bool
	finished   bool
	entry      ResponseEntry
	graceTimer *time.Timer
}

// NewDirectInflightTracker constructs a DirectInflightTracker with the given
// abort grace duration (defaults to DefaultDirectInflightGrace when <= 0).
func NewDirectInflightTracker(grace time.Duration) *DirectInflightTracker {
	if grace <= 0 {
		grace = DefaultDirectInflightGrace
	}
	return &DirectInflightTracker{
		grace: grace,
		calls: make(map[string]*DirectInflightCall),
	}
}

// HasActive reports whether any direct IPC calls are currently tracked.
// Callers on the postMessage path can use this lock-free check to avoid
// extra JSON decoding when no direct calls are in flight.
func (t *DirectInflightTracker) HasActive() bool {
	return t != nil && t.active.Load() > 0
}

// Len returns the number of currently tracked calls.
func (t *DirectInflightTracker) Len() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	n := len(t.calls)
	t.mu.Unlock()
	return n
}

func directInflightKey(windowLabel, reqID string) string {
	return windowLabel + "\x00" + reqID
}

// Begin registers an in-flight direct IPC call for (windowLabel, reqID, cmd).
// Returns nil when tracking is not applicable (nil tracker, empty reqID or cmd).
func (t *DirectInflightTracker) Begin(windowLabel, reqID, cmd string, cancel context.CancelFunc) *DirectInflightCall {
	if t == nil || reqID == "" || cmd == "" {
		return nil
	}
	key := directInflightKey(windowLabel, reqID)
	call := &DirectInflightCall{
		key:         key,
		windowLabel: windowLabel,
		cmd:         cmd,
		cancel:      cancel,
		done:        make(chan struct{}),
	}
	t.mu.Lock()
	if prev, exists := t.calls[key]; exists {
		prev.mu.Lock()
		if prev.graceTimer != nil {
			prev.graceTimer.Stop()
			prev.graceTimer = nil
		}
		prev.mu.Unlock()
	} else {
		t.active.Add(1)
	}
	t.calls[key] = call
	t.mu.Unlock()
	return call
}

// Complete records the execution's ResponseEntry and signals any waiting
// postMessage claimer. It returns deliverDirect=true when the direct scheme
// task is still active and unclaimed and should write the HTTP response
// directly; it returns false when the task was aborted or already handed off
// to a postMessage fallback.
func (t *DirectInflightTracker) Complete(call *DirectInflightCall, entry ResponseEntry) (deliverDirect bool) {
	if t == nil || call == nil {
		return true
	}

	t.mu.Lock()
	call.mu.Lock()
	if !call.finished {
		call.entry = entry
		call.finished = true
		close(call.done)
	}
	stopped := call.stopped
	claimed := call.claimed
	if !stopped && !claimed {
		// Normal single-hop fast path: remove immediately and respond directly.
		if t.calls[call.key] == call {
			delete(t.calls, call.key)
			t.active.Add(-1)
		}
		call.mu.Unlock()
		t.mu.Unlock()
		return true
	}
	if claimed {
		// Already handed off to postMessage; Claim deleted the map entry.
		if t.calls[call.key] == call {
			delete(t.calls, call.key)
			t.active.Add(-1)
		}
		call.mu.Unlock()
		t.mu.Unlock()
		return false
	}
	// Stopped but not yet claimed: keep in t.calls until Claim arrives or
	// the abort grace timer expires so an imminent postMessage fallback can
	// still retrieve the completed entry without re-running the handler.
	call.mu.Unlock()
	t.mu.Unlock()
	return false
}

// Abort notifies the tracker that the webview aborted the underlying scheme
// task (e.g. WKURLSchemeHandler.stopURLSchemeTask). If the call has already
// been claimed by postMessage, Abort is a no-op. Otherwise it starts a short
// grace window for an imminent postMessage fallback before cancelling ctx.
func (t *DirectInflightTracker) Abort(call *DirectInflightCall) {
	if t == nil || call == nil {
		return
	}

	var cancelNow context.CancelFunc
	t.mu.Lock()
	call.mu.Lock()
	if call.claimed || call.stopped {
		call.mu.Unlock()
		t.mu.Unlock()
		return
	}
	call.stopped = true
	if call.finished && t.calls[call.key] == nil {
		// The response was on its way when the webview gave the request up. Keep
		// it for the fallback, or the command would run a second time.
		t.calls[call.key] = call
		t.active.Add(1)
	}
	if t.grace <= 0 {
		if t.calls[call.key] == call {
			delete(t.calls, call.key)
			t.active.Add(-1)
		}
		cancelNow = call.cancel
	} else {
		call.graceTimer = time.AfterFunc(t.grace, func() {
			t.expire(call)
		})
	}
	call.mu.Unlock()
	t.mu.Unlock()

	if cancelNow != nil {
		cancelNow()
	}
}

func (t *DirectInflightTracker) expire(call *DirectInflightCall) {
	if t == nil || call == nil {
		return
	}
	var cancelNow context.CancelFunc
	t.mu.Lock()
	call.mu.Lock()
	if call.claimed {
		call.mu.Unlock()
		t.mu.Unlock()
		return
	}
	call.graceTimer = nil
	if t.calls[call.key] == call {
		delete(t.calls, call.key)
		t.active.Add(-1)
	}
	cancelNow = call.cancel
	call.mu.Unlock()
	t.mu.Unlock()

	if cancelNow != nil {
		cancelNow()
	}
}

// Claim hands off an in-flight (or recently aborted) direct IPC call to a
// postMessage fallback matching the same windowLabel, reqID, and cmd.
func (t *DirectInflightTracker) Claim(windowLabel, reqID, cmd string) (*DirectInflightCall, bool) {
	if t == nil || reqID == "" || cmd == "" {
		return nil, false
	}
	key := directInflightKey(windowLabel, reqID)
	t.mu.Lock()
	call := t.calls[key]
	if call == nil {
		t.mu.Unlock()
		return nil, false
	}
	call.mu.Lock()
	if call.cmd != cmd || call.claimed {
		call.mu.Unlock()
		t.mu.Unlock()
		return nil, false
	}
	call.claimed = true
	if call.graceTimer != nil {
		call.graceTimer.Stop()
		call.graceTimer = nil
	}
	delete(t.calls, key)
	t.active.Add(-1)
	call.mu.Unlock()
	t.mu.Unlock()
	return call, true
}

// CancelWindow immediately cancels and removes all tracked direct IPC calls
// belonging to windowLabel (for example when the window is closing).
func (t *DirectInflightTracker) CancelWindow(windowLabel string) {
	if t == nil {
		return
	}
	var cancels []context.CancelFunc
	t.mu.Lock()
	for key, call := range t.calls {
		if call.windowLabel != windowLabel {
			continue
		}
		call.mu.Lock()
		if call.graceTimer != nil {
			call.graceTimer.Stop()
			call.graceTimer = nil
		}
		if !call.claimed && call.cancel != nil {
			cancels = append(cancels, call.cancel)
		}
		call.stopped = true
		call.mu.Unlock()
		delete(t.calls, key)
		t.active.Add(-1)
	}
	t.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
}

// Wait blocks until the tracked execution completes or ctx is cancelled.
func (c *DirectInflightCall) Wait(ctx context.Context) (ResponseEntry, bool) {
	if c == nil {
		return ResponseEntry{}, false
	}
	if ctx == nil {
		<-c.done
		c.mu.Lock()
		entry := c.entry
		c.mu.Unlock()
		return entry, true
	}
	select {
	case <-c.done:
		c.mu.Lock()
		entry := c.entry
		c.mu.Unlock()
		return entry, true
	case <-ctx.Done():
		return ResponseEntry{}, false
	}
}

// ExtractDirectIPCMeta quickly extracts the command name and request ID from a
// direct /__ipc__/<cmd> URL (and optional headers) without decoding arguments.
func ExtractDirectIPCMeta(rawURL string, headers map[string]string) (cmd, reqID string) {
	rawSeg, matched := extractDirectIPCPathSegment(rawURL)
	if !matched || rawSeg == "" {
		return "", ""
	}
	unescaped, err := url.PathUnescape(rawSeg)
	if err != nil {
		return "", ""
	}
	cmd = strings.TrimSpace(unescaped)
	if cmd == "" {
		return "", ""
	}
	if parsedURL, pErr := url.Parse(rawURL); pErr == nil {
		reqID = strings.TrimSpace(parsedURL.Query().Get("id"))
	}
	if reqID == "" && len(headers) > 0 {
		reqID = strings.TrimSpace(lookupHeaderCI(headers, HeaderIPCReqID))
	}
	return cmd, reqID
}

// FormatResolveEntryJSWithStore formats a pre-encoded ResponseEntry into a
// JS script suitable for w.Eval(...) on the postMessage resolution path,
// automatically offloading payloads larger than store.Threshold() via store.
func FormatResolveEntryJSWithStore(id string, entry ResponseEntry, store *ResponseStore) string {
	if !entry.OK {
		errMsg := strings.TrimSpace(string(entry.Data))
		if errMsg == "" {
			errMsg = "unknown error"
		}
		js, err := formatInlineInvokeResponse(core.InvokeResponse{
			ID:    id,
			OK:    false,
			Error: errMsg,
		})
		if err == nil {
			return js
		}
		b, _ := json.Marshal(core.InvokeResponse{ID: id, OK: false, Error: errMsg})
		var sb strings.Builder
		sb.WriteString(resolveJSPrefix)
		writeJSSafeBytes(&sb, b)
		sb.WriteString(resolveJSSuffix)
		return sb.String()
	}

	if entry.IsBinary {
		if store != nil && len(entry.Data) > store.Threshold() {
			if tok, stored := store.Put(entry); stored {
				return FormatFetchResolveJS(id, tok)
			}
		}
		js, err := formatInlineInvokeResponse(core.NewInvokeResponse(id, BinaryResponse(entry.Data)))
		if err == nil {
			return js
		}
	}

	if entry.IsEnvelope {
		if store != nil && len(entry.Data) > store.Threshold() {
			if tok, stored := store.Put(entry); stored {
				return FormatFetchResolveJS(id, tok)
			}
		}
		var sb strings.Builder
		sb.Grow(len(resolveJSPrefix) + len(entry.Data) + len(resolveJSSuffix))
		sb.WriteString(resolveJSPrefix)
		writeJSSafeBytes(&sb, entry.Data)
		sb.WriteString(resolveJSSuffix)
		return sb.String()
	}

	dataBytes := bytes.TrimSpace(entry.Data)
	if len(dataBytes) == 0 {
		dataBytes = []byte("null")
	}
	if store != nil && len(dataBytes) > store.Threshold() {
		if tok, stored := store.Put(ResponseEntry{
			Data:        dataBytes,
			ContentType: "application/json; charset=utf-8",
			OK:          true,
		}); stored {
			return FormatFetchResolveJS(id, tok)
		}
	}
	return formatInlineResolveDataBytes(id, dataBytes)
}
