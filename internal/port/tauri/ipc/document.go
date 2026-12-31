// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/url"
)

// Not part of Tauri. No system names, with public functions, the frame that sends a request to a custom
// scheme. So the key script, which runs in the main frame alone, makes a random value for its document
// and keeps it in its closure. It announces the value over the message route, where the system names
// the sender, and adds it to its own requests in DocumentHeader. See port/ARCHITECTURE.md.

// DocumentHeader carries the value of the document. Whoever answers the request takes it out of the
// headers before anybody else sees them.
const DocumentHeader = "Gouri-Document"

// DocumentRefused is the status for a request whose document is not known. Nothing has run for it, so the
// key script makes a new value and sends the request once more. No other refusal may have this status.
var DocumentRefused = http.StatusPreconditionFailed

// A request can overtake the announcement of its document. It waits this long for it.
var documentPatience = 10 * time.Second

const (
	documentWaiters = 1024
	documentsOwed   = 16 // a system that never tells about some commits must not fill the memory
)

// Documents knows the live document of one webview. The methods may be called from every goroutine. No
// lock is held while a callback runs.
type Documents struct {
	// WebKitGTK lets a document announce itself although the system does not name its frame. Set it before
	// the first use. No other engine may leave the frame open.
	WebKitGTK bool

	label  string
	prefix string

	mu      sync.Mutex
	live    *liveDocument
	ending  int             // how many are running the functions in ended
	told    string          // the address of a commit whose document has not announced itself
	owed    []string        // addresses of documents whose commit has not been told
	used    map[string]bool // every value that was accepted once
	waiting map[string][]*documentWaiter
	count   int
	ended   []func()
	closed  bool
}

type liveDocument struct {
	value, url string
	native     func() bool
	ready      bool // nothing of an earlier document is left, so its requests can begin
	calls      startedCalls
}

// end is for the document that is no longer live. There may be none.
func (l *liveDocument) end() {
	if l != nil {
		l.calls.end()
	}
}

type documentWaiter struct {
	timer *time.Timer // nil if it only waits for the end of the last document
	next  func(CommittedSender)
}

// NewDocuments is for one webview, not for its label: the next one with that label has its own.
func NewDocuments(label string) *Documents {
	return &Documents{label: label, prefix: randomDocument(), used: map[string]bool{}, waiting: map[string][]*documentWaiter{}}
}

func randomDocument() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // never fails
	return hex.EncodeToString(b[:])
}

// Prefix marks the announcements for this webview. Only the key script knows it.
func (d *Documents) Prefix() string { return d.prefix }

// OnEnd registers f for the moment after which nothing can be asked by an earlier document. It also
// runs when a document begins, before its first request.
func (d *Documents) OnEnd(f func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ended = append(d.ended, f)
}

// finish runs the functions of OnEnd. The caller has raised ending together with its change. A document
// that has begun gets its requests when the last of these functions has returned, because it could store
// what they remove.
func (d *Documents) finish() {
	d.mu.Lock()
	ended := d.ended[:len(d.ended):len(d.ended)]
	d.mu.Unlock()
	for _, f := range ended {
		f()
	}
	d.mu.Lock()
	if d.ending--; d.ending != 0 {
		d.mu.Unlock()
		return
	}
	if d.live != nil {
		d.live.ready = true
	}
	waiting := map[string][]*documentWaiter{}
	for value, w := range d.waiting {
		if d.used[value] {
			waiting[value] = w
			delete(d.waiting, value)
			d.count -= len(w)
		}
	}
	d.mu.Unlock()
	for value, w := range waiting {
		d.answer(w, d.sender(value))
	}
}

// Commit says that the webview shows another document. The value of the last one ends here.
//
// Some systems tell about a commit after the first message of the document. Such a commit is known by
// its address: a document has announced itself with it and has waited for the commit since. Every other
// commit ends the live document, also if that is wrong because an even older one is told so late; the
// key script gets over that, see DocumentRefused.
func (d *Documents) Commit(address *url.URL) {
	page := pageOf(address)
	d.mu.Lock()
	if i := slices.Index(d.owed, page); i >= 0 {
		d.owed = slices.Delete(d.owed, 0, i+1)
		d.mu.Unlock()
		return
	}
	last := d.live
	d.live, d.owed, d.told = nil, nil, page
	d.ending++
	d.mu.Unlock()
	last.end()
	d.finish()
}

// pageOf is the address without the part that names a place in the document.
func pageOf(u *url.URL) string {
	page, _, _ := strings.Cut(u.String(), "#")
	return page
}

// Announce takes a message if it is an announcement, and says whether it was one. sender is what the
// system says about the message. It alone makes the document live: the main frame, or on WebKitGTK the
// last committed address, which the document must then have exactly.
func (d *Documents) Announce(sender CommittedSender, body string) bool {
	rest, ok := strings.CutPrefix(body, d.prefix)
	if !ok {
		return false
	}
	value, href, ok := strings.Cut(rest, ":")
	if !ok || !validDocument(value) || sender.Label != d.label || sender.IsCurrent != nil && !sender.IsCurrent() {
		return true
	}
	address, err := url.Parse(sender.URL)
	if err != nil {
		return true
	}
	if sender.FrameUnknown {
		if !d.WebKitGTK || sender.MainFrame || !sender.TopFrameOnly || sender.IsCurrent == nil || href != sender.URL {
			return true
		}
	}
	page, err := url.Parse(href)
	if err != nil || !sender.FrameUnknown && (!sender.MainFrame || !sameDocument(page, address)) {
		return true
	}

	d.mu.Lock()
	// WebKitGTK cannot tell an old document at the same address, so only the first value of a commit counts.
	taken := sender.FrameUnknown && d.live != nil && d.live.current()
	if d.closed || d.used[value] || taken {
		d.mu.Unlock()
		return true
	}
	value = strings.Clone(value) // and not the whole address
	d.used[value] = true
	last := d.live
	d.live = &liveDocument{value: value, url: sender.URL, native: sender.IsCurrent}
	if at := pageOf(page); d.told != at {
		d.owed = append(d.owed, at)
		if len(d.owed) > documentsOwed {
			d.owed = d.owed[1:]
		}
	}
	d.told = ""
	d.ending++
	d.mu.Unlock()
	last.end()
	d.finish()
	return true
}

func (l *liveDocument) current() bool { return l.native == nil || l.native() }

func (d *Documents) answer(waiting []*documentWaiter, sender CommittedSender) {
	for _, w := range waiting {
		if w.timer != nil {
			w.timer.Stop()
		}
		w.next(sender)
	}
}

// is says whether value belongs to the live document. The native function runs without the lock.
func (d *Documents) is(value string) (*liveDocument, bool) {
	d.mu.Lock()
	live := d.live
	d.mu.Unlock()
	if live == nil || subtle.ConstantTimeCompare([]byte(live.value), []byte(value)) != 1 || !live.current() {
		return nil, false
	}
	return live, true
}

// IsSchemeSender distinguishes a document returned by SchemeSender from
// a refusal. An empty label on its own says nothing about document identity.
func IsSchemeSender(sender CommittedSender, label string) bool {
	return sender.Label == label && sender.MainFrame && !sender.FrameUnknown &&
		sender.URL != "" && sender.IsCurrent != nil && sender.IsCurrent()
}

// startedCalls returns the calls of the live document that has this value, or nil.
func (p Protocol) startedCalls(view ProtocolView, value string) *startedCalls {
	if value == "" || p.Documents == nil {
		return nil
	}
	if d := p.Documents(view); d != nil {
		if live, ok := d.is(value); ok {
			return &live.calls
		}
	}
	return nil
}

func (d *Documents) sender(value string) CommittedSender {
	live, ok := d.is(value)
	if !ok {
		return CommittedSender{}
	}
	return CommittedSender{Label: d.label, URL: live.url, MainFrame: true, IsCurrent: func() bool { _, ok := d.is(value); return ok }}
}

// Sender gives the document that owns value to next, or nothing if there is none. The announcement can
// still be on its way: then next is called later, on the goroutine that brings it.
func (d *Documents) Sender(value string, next func(CommittedSender)) {
	d.mu.Lock()
	begins := d.begins(value)
	if !validDocument(value) || d.used[value] && !begins || d.closed || d.count >= documentWaiters {
		d.mu.Unlock()
		if begins { // too many wait, and it must not go before them
			next(CommittedSender{})
			return
		}
		next(d.sender(value))
		return
	}
	w := &documentWaiter{next: next}
	d.waiting[value] = append(d.waiting[value], w)
	d.count++
	w.timer = time.AfterFunc(documentPatience, func() { d.giveUp(value, w) })
	d.mu.Unlock()
}

func (d *Documents) giveUp(value string, w *documentWaiter) {
	d.mu.Lock()
	for i, o := range d.waiting[value] {
		if o != w {
			continue
		}
		if len(d.waiting[value]) == 1 {
			delete(d.waiting, value)
		} else {
			d.waiting[value] = append(d.waiting[value][:i:i], d.waiting[value][i+1:]...)
		}
		d.count--
		d.mu.Unlock()
		w.next(CommittedSender{})
		return
	}
	d.mu.Unlock()
}

// Close ends the last document with its webview.
func (d *Documents) Close() {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	last := d.live
	d.closed, d.live, d.owed = true, nil, nil
	d.ending++
	waiting := d.waiting
	d.waiting, d.count = nil, 0
	d.mu.Unlock()
	last.end()
	for _, w := range waiting {
		d.answer(w, CommittedSender{})
	}
	d.finish()
}

func validDocument(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, c := range []byte(value) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Message ties a message with this value to its document and gives the sender to next. Where the system
// names no frame, only the value of the live document counts. Elsewhere the system has the last word: the
// message is as good as an announcement, which may have been lost, and one with an old value is judged
// without it. Like Sender, it lets the first messages of a document wait until nothing of the last one is
// left; then next is called on the goroutine that has removed it.
func (d *Documents) Message(sender CommittedSender, value string, next func(CommittedSender)) {
	if !sender.FrameUnknown && validDocument(value) && sender.MainFrame {
		d.Announce(sender, d.prefix+value+":"+sender.URL)
	}
	d.mu.Lock()
	if d.begins(value) {
		w := &documentWaiter{next: func(CommittedSender) { next(d.message(sender, value)) }}
		d.waiting[value] = append(d.waiting[value], w)
		d.count++
		d.mu.Unlock()
		return
	}
	d.mu.Unlock()
	next(d.message(sender, value))
}

func (d *Documents) message(sender CommittedSender, value string) CommittedSender {
	_, live := d.is(value)
	if sender.FrameUnknown {
		if !live {
			return CommittedSender{}
		}
		return sender
	}
	if live && sender.MainFrame {
		native := sender.IsCurrent
		sender.IsCurrent = func() bool { _, ok := d.is(value); return ok && (native == nil || native()) }
	}
	return sender
}

// begins says whether value is the document that waits for the end of the last one. The caller holds the
// lock.
func (d *Documents) begins(value string) bool {
	return d.live != nil && !d.live.ready && d.live.value == value
}

// SchemeSender finds the document that sent a request to a custom scheme, for next. It is empty if the
// invoke key is wrong, or if the value is missing, old, or of another webview; such a request must be
// refused before anything runs, with the status DocumentRefused. It removes the value from r.
func (p Protocol) SchemeSender(view ProtocolView, r http.Request[[]byte], next func(CommittedSender)) {
	var value string
	if h, ok := r.Headers.RemoveStr(DocumentHeader); ok {
		value, _ = h.ToStr()
	}
	key, err := readHeader(r.Headers, invokeKeyHeader, "")
	var documents *Documents
	if p.Documents != nil && view != nil {
		documents = p.Documents(view)
	}
	if err != nil || !validInvokeKey(p.InvokeKey, key) || documents == nil {
		next(CommittedSender{})
		return
	}
	documents.Sender(value, next)
}
