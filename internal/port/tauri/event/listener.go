// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/event/listener.rs.
//
// Locking and ownership quirks preserved verbatim:
// - `handlersMu` IS held while callbacks run inside EmitFilter; re-entrant or
//   concurrent Listen, Unlisten, RemoveListenersForTarget, and EmitFilter calls
//   use TryLock and enqueue Pending actions on `pendingMu` instead of blocking.
// - Pending::Emit drops the filter argument (queued emits replay with filter=nil).
// - `maybePending` is set only when at least one matching handler runs; if zero
//   handlers match, FlushPending is not called.
// - Once uses a one-shot guard so a queued Emit replayed before the queued Unlisten
//   still invokes the callback at most once (matching tauri#16214).
// - EmitJSFilter releases `jsMu` BEFORE invoking webview.EmitJS to avoid deadlocking
//   when eval blocks on the main thread.
// - matchAnyOrFilter returns true whenever target == TargetAny, even if filter
//   would return false for TargetAny.
// - Unlisten removes IDs from inner maps without pruning empty event maps, whereas
//   RemoveListenersForTarget prunes empty event maps.
// - UnlistenJS removes empty event maps from a webview entry without removing the
//   empty webview entry itself.
// - NextEventID uses atomic fetch-add starting at 0 (never reuses IDs until uint32 wrap).

package event

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"
)

const (
	DefaultFunctionName        = "__internal_unstable_listeners_function_id__"
	DefaultListenersObjectName = "__internal_unstable_listeners_object_id__"
)

// WebviewEmitter is the minimal interface for delivering JS events to a webview
// (owned by the webview translation slice).
type WebviewEmitter interface {
	Label() string
	EmitJS(args EmitArgs, ids []EventId) error
}

type pendingKind int

const (
	pendingUnlisten pendingKind = iota
	pendingListen
	pendingEmit
	pendingRemoveForTarget
)

type pendingAction struct {
	kind    pendingKind
	id      EventId
	event   EventName
	handler handler
	emit    EmitArgs
	target  EventTarget
}

type handler struct {
	target   EventTarget
	callback func(Event)
}

type jsHandler struct {
	target EventTarget
	id     EventId
}

// Listeners mirrors tauri::event::Listeners.
type Listeners struct {
	pendingMu sync.Mutex
	pending   []pendingAction

	handlersMu sync.Mutex
	handlers   map[EventName]map[EventId]handler

	jsMu        sync.Mutex
	jsListeners map[string]map[EventName]map[jsHandler]struct{}

	functionName        string
	listenersObjectName string
	nextEventID         atomic.Uint32
}

// NewListeners mirrors Listeners::default().
func NewListeners() *Listeners {
	return &Listeners{
		handlers:            make(map[EventName]map[EventId]handler),
		jsListeners:         make(map[string]map[EventName]map[jsHandler]struct{}),
		functionName:        DefaultFunctionName,
		listenersObjectName: DefaultListenersObjectName,
	}
}

// NextEventID mirrors Listeners::next_event_id (returns 0, 1, 2, ...).
func (l *Listeners) NextEventID() EventId {
	return l.nextEventID.Add(1) - 1
}

// FunctionName mirrors Listeners::function_name.
func (l *Listeners) FunctionName() string { return l.functionName }

// ListenersObjectName mirrors Listeners::listeners_object_name.
func (l *Listeners) ListenersObjectName() string { return l.listenersObjectName }

func (l *Listeners) insertPending(action pendingAction) {
	l.pendingMu.Lock()
	l.pending = append(l.pending, action)
	l.pendingMu.Unlock()
}

func (l *Listeners) flushPending() error {
	l.pendingMu.Lock()
	pending := l.pending
	l.pending = nil
	l.pendingMu.Unlock()

	for _, action := range pending {
		switch action.kind {
		case pendingUnlisten:
			l.Unlisten(action.id)
		case pendingListen:
			l.listenWithID(action.id, action.event, action.handler)
		case pendingEmit:
			if err := l.Emit(action.emit); err != nil {
				return err
			}
		case pendingRemoveForTarget:
			l.removeListenersForTarget(action.target)
		}
	}
	return nil
}

func (l *Listeners) listenWithID(id EventId, event EventName, h handler) {
	if !l.handlersMu.TryLock() {
		l.insertPending(pendingAction{
			kind:    pendingListen,
			id:      id,
			event:   event,
			handler: h,
		})
		return
	}
	defer l.handlersMu.Unlock()
	m := l.handlers[event]
	if m == nil {
		m = make(map[EventId]handler)
		l.handlers[event] = m
	}
	m[id] = h
}

// Listen mirrors Listeners::listen.
func (l *Listeners) Listen(event EventName, target EventTarget, cb func(Event)) EventId {
	id := l.NextEventID()
	l.listenWithID(id, event, handler{target: target, callback: cb})
	return id
}

// Once mirrors Listeners::once. Guarded so a queued Emit replayed before the
// queued Unlisten still runs cb at most once.
func (l *Listeners) Once(event EventName, target EventTarget, cb func(Event)) EventId {
	var onceMu sync.Mutex
	taken := false
	return l.Listen(event, target, func(ev Event) {
		onceMu.Lock()
		if taken {
			onceMu.Unlock()
			return
		}
		taken = true
		onceMu.Unlock()
		l.Unlisten(ev.id)
		cb(ev)
	})
}

// Unlisten mirrors Listeners::unlisten.
func (l *Listeners) Unlisten(id EventId) {
	if !l.handlersMu.TryLock() {
		l.insertPending(pendingAction{kind: pendingUnlisten, id: id})
		return
	}
	defer l.handlersMu.Unlock()
	for _, m := range l.handlers {
		delete(m, id)
	}
}

func (l *Listeners) removeListenersForTarget(target EventTarget) {
	if !l.handlersMu.TryLock() {
		l.insertPending(pendingAction{kind: pendingRemoveForTarget, target: target})
		return
	}
	defer l.handlersMu.Unlock()
	for ev, m := range l.handlers {
		for id, h := range m {
			if h.target == target {
				delete(m, id)
			}
		}
		if len(m) == 0 {
			delete(l.handlers, ev)
		}
	}
}

// EmitFilter mirrors Listeners::emit_filter.
// Holds handlersMu while running callbacks; queues re-entrant or concurrent
// actions on pendingMu (note: Pending::Emit drops filter).
func (l *Listeners) EmitFilter(emitArgs EmitArgs, filter func(EventTarget) bool) error {
	maybePending := false
	if !l.handlersMu.TryLock() {
		l.insertPending(pendingAction{kind: pendingEmit, emit: emitArgs})
	} else {
		func() {
			defer l.handlersMu.Unlock()
			if m, ok := l.handlers[emitArgs.Event]; ok {
				for _, id := range slices.Sorted(maps.Keys(m)) { // HashMap has no order, but keeps the one it has
					if h := m[id]; matchAnyOrFilter(h.target, filter) {
						maybePending = true
						h.callback(newEvent(id, emitArgs.Payload))
					}
				}
			}
		}()
	}
	if maybePending {
		if err := l.flushPending(); err != nil {
			return err
		}
	}
	return nil
}

// Emit mirrors Listeners::emit.
func (l *Listeners) Emit(emitArgs EmitArgs) error {
	return l.EmitFilter(emitArgs, nil)
}

// ListenJS mirrors Listeners::listen_js.
func (l *Listeners) ListenJS(event EventName, sourceWebviewLabel string, target EventTarget, id EventId) {
	l.jsMu.Lock()
	defer l.jsMu.Unlock()
	byEvent := l.jsListeners[sourceWebviewLabel]
	if byEvent == nil {
		byEvent = make(map[EventName]map[jsHandler]struct{})
		l.jsListeners[sourceWebviewLabel] = byEvent
	}
	set := byEvent[event]
	if set == nil {
		set = make(map[jsHandler]struct{})
		byEvent[event] = set
	}
	set[jsHandler{target: target, id: id}] = struct{}{}
}

// UnlistenJS mirrors Listeners::unlisten_js.
func (l *Listeners) UnlistenJS(event EventName, id EventId) {
	l.jsMu.Lock()
	defer l.jsMu.Unlock()
	for _, byEvent := range l.jsListeners {
		if set, ok := byEvent[event]; ok {
			for h := range set {
				if h.id == id {
					delete(set, h)
				}
			}
			if len(set) == 0 {
				delete(byEvent, event)
			}
		}
	}
}

// RemoveWebviewJSListeners drops page subscriptions without removing native listeners.
func (l *Listeners) RemoveWebviewJSListeners(webviewLabel string) {
	l.jsMu.Lock()
	delete(l.jsListeners, webviewLabel)
	l.jsMu.Unlock()
}

// RemoveWebviewListeners mirrors Listeners::remove_webview_listeners.
func (l *Listeners) RemoveWebviewListeners(label string) {
	l.RemoveWebviewJSListeners(label)
	l.removeListenersForTarget(TargetOfWebview(label))
}

// RemoveWindowListeners mirrors Listeners::remove_window_listeners.
func (l *Listeners) RemoveWindowListeners(label string) {
	l.removeListenersForTarget(TargetOfWindow(label))
	l.removeListenersForTarget(TargetOfWebviewWindow(label))
}

// HasJSListener mirrors Listeners::has_js_listener.
func (l *Listeners) HasJSListener(event EventName, filter func(EventTarget) bool) bool {
	l.jsMu.Lock()
	defer l.jsMu.Unlock()
	for _, byEvent := range l.jsListeners {
		if set, ok := byEvent[event]; ok {
			for h := range set {
				if filter(h.target) {
					return true
				}
			}
		}
	}
	return false
}

// EmitJSFilter mirrors Listeners::emit_js_filter.
// Releases jsMu via defer when collecting deliveries (including on panic inside
// filter or WebviewEmitter.Label), and before invoking WebviewEmitter.EmitJS so
// blocking eval cannot deadlock.
//
// Inherited restriction (matching upstream src/event/listener.rs:309-339):
// jsMu is held while filter runs, so a filter must NOT call back into the same
// Listeners methods that lock jsMu (e.g. UnlistenJS, ListenJS, EmitJSFilter)
// or it will deadlock. Go also invokes WebviewEmitter.Label() under jsMu.
func (l *Listeners) EmitJSFilter(webviews []WebviewEmitter, emitArgs EmitArgs, filter func(EventTarget) bool) error {
	type delivery struct {
		wv  WebviewEmitter
		ids []EventId
	}
	var targets []delivery
	func() {
		l.jsMu.Lock()
		defer l.jsMu.Unlock()
		for _, wv := range webviews {
			byEvent := l.jsListeners[wv.Label()]
			if byEvent == nil {
				continue
			}
			set := byEvent[emitArgs.Event]
			if set == nil {
				continue
			}
			ids := make([]EventId, 0, len(set))
			for h := range set {
				if matchAnyOrFilter(h.target, filter) {
					ids = append(ids, h.id)
				}
			}
			slices.Sort(ids) // HashSet has no order, but it does not change from one event to the next
			targets = append(targets, delivery{wv: wv, ids: ids})
		}
	}()

	for _, d := range targets {
		if err := d.wv.EmitJS(emitArgs, d.ids); err != nil {
			return err
		}
	}
	return nil
}

// EmitJS mirrors Listeners::emit_js.
func (l *Listeners) EmitJS(webviews []WebviewEmitter, emitArgs EmitArgs) error {
	return l.EmitJSFilter(webviews, emitArgs, nil)
}

func matchAnyOrFilter(target EventTarget, filter func(EventTarget) bool) bool {
	if target.Kind == TargetAny {
		return true
	}
	if filter == nil {
		return true
	}
	return filter(target)
}
