// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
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

// A request can overtake the announcement of its document. It waits this long for it.
var documentPatience = 10 * time.Second

const documentWaiters = 1024

// Documents knows the live document of one webview. The methods may be called from every goroutine. No
// lock is held while a callback runs.
type Documents struct {
	label  string
	prefix string

	mu      sync.Mutex
	live    *liveDocument
	early   *url.URL        // of a live document whose commit has not been told yet
	used    map[string]bool // every value that was accepted once
	waiting map[string][]*documentWaiter
	count   int
	ended   []func()
	closed  bool
}

type liveDocument struct {
	value, url string
	native     func() bool
}

type documentWaiter struct {
	timer *time.Timer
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

func (d *Documents) end() {
	d.mu.Lock()
	ended := d.ended[:len(d.ended):len(d.ended)]
	d.mu.Unlock()
	for _, f := range ended {
		f()
	}
}

// Commit says that the webview shows another document. The value of the last one ends here.
//
// Some systems tell about a commit after the first message of the document. Then the announcement
// has replaced the last document already, and the late commit is only ticked off.
func (d *Documents) Commit(address *url.URL) {
	d.mu.Lock()
	if d.early != nil {
		if sameSenderOrigin(d.early, address) {
			d.early = nil
		}
		d.mu.Unlock()
		return
	}
	d.live = nil
	d.mu.Unlock()
	d.end()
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
		if sender.MainFrame || !sender.TopFrameOnly || sender.IsCurrent == nil || href != sender.URL {
			return true
		}
	} else if page, err := url.Parse(href); err != nil || !sender.MainFrame || !sameSenderOrigin(page, address) {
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
	early := d.live != nil
	d.live = nil
	d.mu.Unlock()

	// Before its first request, which could store something that these functions remove.
	d.end()

	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return true
	}
	d.live = &liveDocument{value, sender.URL, sender.IsCurrent}
	if d.early = nil; early {
		d.early = address
	}
	waiting := d.waiting[value]
	delete(d.waiting, value)
	d.count -= len(waiting)
	d.mu.Unlock()
	d.answer(waiting, d.sender(value))
	return true
}

func (l *liveDocument) current() bool { return l.native == nil || l.native() }

func (d *Documents) answer(waiting []*documentWaiter, sender CommittedSender) {
	for _, w := range waiting {
		w.timer.Stop()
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
	if !validDocument(value) || d.used[value] || d.closed || d.count >= documentWaiters {
		d.mu.Unlock()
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
	d.closed, d.live = true, nil
	waiting := d.waiting
	d.waiting, d.count = nil, 0
	d.mu.Unlock()
	for _, w := range waiting {
		d.answer(w, CommittedSender{})
	}
	d.end()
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

// Message ties a message with this value to its document. Where the system names no frame, only the
// value of the live document counts. Elsewhere the system has the last word: the message is as good as
// an announcement, which may have been lost, and one with an old value is judged without it.
func (d *Documents) Message(sender CommittedSender, value string) CommittedSender {
	if sender.FrameUnknown {
		if _, ok := d.is(value); !ok {
			return CommittedSender{}
		}
		return sender
	}
	if validDocument(value) && sender.MainFrame {
		d.Announce(sender, d.prefix+value+":"+sender.URL)
		if _, ok := d.is(value); ok {
			native := sender.IsCurrent
			sender.IsCurrent = func() bool { _, ok := d.is(value); return ok && (native == nil || native()) }
		}
	}
	return sender
}

// SchemeSender finds the document that sent a request to a custom scheme, for next. It is empty if the
// invoke key is wrong, or if the value is missing, old, or of another webview; such a request must be
// refused, with an answer. It removes the value from r.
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
