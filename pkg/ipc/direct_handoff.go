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
//
// A finished call stays claimable for the same time, because no webview says
// whether the page received the answer. A page can give up its request while the
// answer is on its way (window.stop()) and then sends the call as a message,
// which must not run the command a second time. After that time only the name of
// the call is known, see [DirectInflightTracker.Started].
const DefaultDirectInflightGrace = 500 * time.Millisecond

// maxKeptAnswers limits the memory that the answers of finished calls hold.
// Calls stopped before they finished are not counted: their answers can hold
// more until the grace period ends.
const maxKeptAnswers = 64 << 20

// maxStartedNames limits the calls of one window that are remembered by name
// alone: after their grace period, after Claim, or because [DirectInflightTracker.Repeat]
// has let a fallback run them. One more pushes out the oldest, whose repeat would run the command
// again, or whose request would if it still waits. A page sends a repeat as soon
// as it hears of the failure, so it would have to finish that many other calls before.
const maxStartedNames = 1 << 12

// DirectInflightTracker coordinates in-flight single-hop /__ipc__/<cmd> calls
// with postMessage fallbacks on the same window so aborted direct fetches
// hand off cleanly to postMessage without double-executing commands.
type DirectInflightTracker struct {
	grace  time.Duration
	active atomic.Int64

	mu    sync.Mutex
	calls map[string]*DirectInflightCall
	kept  int // bytes of the answers in calls that were delivered

	names   map[string]*startedNames // by window label
	started atomic.Int64             // how many windows are in names
}

// startedNames are the calls of a window that were claimed, whose grace period is
// over, or which a fallback has run.
type startedNames struct {
	calls map[string]*startedName // by the key of the call
	order []*startedName          // the oldest first
}

type startedName struct {
	key, cmd, origin string
	fallback         bool // the command runs for a fallback, and no direct call has begun
}

func (n *startedName) is(cmd, origin string) bool {
	return n != nil && n.cmd == cmd && n.origin == origin
}

// DirectInflightCall represents a single tracked direct-scheme IPC execution.
type DirectInflightCall struct {
	key         string
	windowLabel string
	cmd         string
	origin      string
	kept        int
	cancel      context.CancelFunc
	done        chan struct{}
	overtaken   bool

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

// removeLocked takes call out of the list. t.mu is held.
func (t *DirectInflightTracker) removeLocked(call *DirectInflightCall) {
	if t.calls[call.key] == call {
		delete(t.calls, call.key)
		t.active.Add(-1)
		t.kept -= call.kept
	}
}

// Begin registers an in-flight direct IPC call for (windowLabel, reqID, cmd)
// from a page of origin.
// Returns nil when tracking is not applicable (nil tracker, empty reqID or cmd).
// If Repeat has let a fallback run the call already, the result is not tracked and
// Overtaken reports true.
func (t *DirectInflightTracker) Begin(windowLabel, reqID, cmd, origin string, cancel context.CancelFunc) *DirectInflightCall {
	if t == nil || reqID == "" || cmd == "" {
		return nil
	}
	key := directInflightKey(windowLabel, reqID)
	call := &DirectInflightCall{
		key:         key,
		windowLabel: windowLabel,
		cmd:         cmd,
		origin:      origin,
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
		t.removeLocked(prev)
	}
	if names := t.names[windowLabel]; names != nil {
		if name := names.calls[key]; name.is(cmd, origin) && name.fallback {
			t.mu.Unlock()
			call.overtaken = true
			return call
		}
		delete(names.calls, key) // the number belongs to this call now
	}
	t.active.Add(1)
	t.calls[key] = call
	t.mu.Unlock()
	return call
}

// Overtaken reports whether a fallback has run the command before this call
// began. The caller must then not run it, and must not call Complete.
func (c *DirectInflightCall) Overtaken() bool { return c != nil && c.overtaken }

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
	if !stopped && !claimed && t.calls[call.key] == call {
		if t.kept+len(entry.Data) > maxKeptAnswers {
			// Too much to keep. A fallback learns that the command ran.
			call.entry = ResponseEntry{Data: []byte(ErrCodeInternal + ": the command ran, but the page gave up the request for its answer")}
		} else {
			call.kept = len(entry.Data)
			t.kept += call.kept
		}
		call.graceTimer = time.AfterFunc(t.grace, func() { t.expire(call) })
	}
	call.mu.Unlock()
	t.mu.Unlock()
	return !stopped && !claimed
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
	if call.claimed || call.stopped || call.finished {
		call.mu.Unlock()
		t.mu.Unlock()
		return
	}
	call.stopped = true
	if t.grace <= 0 {
		t.removeLocked(call)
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
		t.rememberLocked(call, false) // before HasActive can say that there is nothing
	}
	t.removeLocked(call)
	cancelNow = call.cancel
	call.mu.Unlock()
	t.mu.Unlock()

	if cancelNow != nil {
		cancelNow()
	}
}

// rememberLocked keeps the name of a call that can no longer be claimed, or that a fallback runs. t.mu is held.
func (t *DirectInflightTracker) rememberLocked(call *DirectInflightCall, fallback bool) {
	names := t.names[call.windowLabel]
	if names == nil {
		names = &startedNames{calls: make(map[string]*startedName)}
		if t.names == nil {
			t.names = make(map[string]*startedNames)
		}
		t.names[call.windowLabel] = names
		t.started.Add(1)
	}
	if len(names.order) >= maxStartedNames {
		oldest := names.order[0]
		names.order[0] = nil
		names.order = names.order[1:]
		if names.calls[oldest.key] == oldest {
			delete(names.calls, oldest.key)
		}
	}
	name := &startedName{call.key, call.cmd, call.origin, fallback}
	names.calls[name.key] = name
	names.order = append(names.order, name)
}

// Started reports whether a direct call that Claim no longer finds has started
// its command, which may still run for the fallback that claimed it, or may have
// done a part of its work before it was cancelled. Another postMessage fallback
// that repeats the call must be rejected then.
//
// The names of a window stay until CancelWindow. A page numbers its calls from
// one again after a reload, so a caller must use another windowLabel for each
// document, or call CancelWindow when a document ends.
func (t *DirectInflightTracker) Started(windowLabel, reqID, cmd, origin string) bool {
	if t == nil || t.started.Load() == 0 || reqID == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	names := t.names[windowLabel]
	if names == nil {
		return false
	}
	name := names.calls[directInflightKey(windowLabel, reqID)]
	return name.is(cmd, origin) && !name.fallback
}

// Repeat is Claim and Started in one step for a postMessage fallback that is about
// to run its command, and it also covers a fallback that overtakes its direct
// request. If started is false, the fallback runs the command, and a later Begin
// for the same call returns one that is Overtaken. If started is true, the
// fallback must not run it: it waits for call, or is rejected if call is nil.
// Fallbacks do not stop each other. The remark about windowLabel at Started
// applies here too.
func (t *DirectInflightTracker) Repeat(windowLabel, reqID, cmd, origin string) (call *DirectInflightCall, started bool) {
	if t == nil || reqID == "" || cmd == "" {
		return nil, false
	}
	key := directInflightKey(windowLabel, reqID)
	t.mu.Lock()
	defer t.mu.Unlock()
	if call := t.claimLocked(key, cmd, origin); call != nil {
		return call, true
	}
	if t.calls[key] != nil {
		return nil, false // the number belongs to another call
	}
	if names := t.names[windowLabel]; names != nil && names.calls[key] != nil {
		name := names.calls[key]
		return nil, name.is(cmd, origin) && !name.fallback
	}
	t.rememberLocked(&DirectInflightCall{key: key, windowLabel: windowLabel, cmd: cmd, origin: origin}, true)
	return nil, false
}

// Claim hands off an in-flight, recently aborted or recently finished direct IPC
// call to a postMessage fallback matching the same windowLabel, reqID, cmd and
// origin of the page.
func (t *DirectInflightTracker) Claim(windowLabel, reqID, cmd, origin string) (*DirectInflightCall, bool) {
	if t == nil || reqID == "" || cmd == "" {
		return nil, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	call := t.claimLocked(directInflightKey(windowLabel, reqID), cmd, origin)
	return call, call != nil
}

// claimLocked returns nil if there is no such call. t.mu is held.
func (t *DirectInflightTracker) claimLocked(key, cmd, origin string) *DirectInflightCall {
	call := t.calls[key]
	if call == nil {
		return nil
	}
	call.mu.Lock()
	defer call.mu.Unlock()
	if call.cmd != cmd || call.origin != origin || call.claimed {
		return nil
	}
	call.claimed = true
	if call.graceTimer != nil {
		call.graceTimer.Stop()
		call.graceTimer = nil
	}
	t.rememberLocked(call, false) // one repeat gets the answer, and no other one may run the command
	t.removeLocked(call)
	return call
}

// CancelWindow immediately cancels and removes all tracked direct IPC calls
// belonging to windowLabel (for example when the window is closing), and
// forgets the names that Started knows.
func (t *DirectInflightTracker) CancelWindow(windowLabel string) {
	if t == nil {
		return
	}
	var cancels []context.CancelFunc
	t.mu.Lock()
	if t.names[windowLabel] != nil {
		delete(t.names, windowLabel)
		t.started.Add(-1)
	}
	for _, call := range t.calls {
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
		t.removeLocked(call)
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
