package event

import (
	"encoding/json"
	"sync"
	"sync/atomic"
)

type jsHandler struct {
	target Target
	id     ID
}

// Webview is what the listeners need of a web view.
type Webview struct {
	Label string
	Eval  func(js string) error
}

// Listeners is the JavaScript half of tauri::event::Listeners. The zero value
// is ready to use.
type Listeners struct {
	mu sync.Mutex
	// by label of the web view that listens, then by event, in the order of registration
	js     map[string]map[Name][]jsHandler
	nextID atomic.Uint32
}

// Listen is Webview::listen_js: it makes the page remember handler, then
// registers it for w under a new id.
func (l *Listeners) Listen(w Webview, event Name, target Target, handler uint64) (ID, error) {
	id := l.nextID.Add(1) - 1
	t, err := json.Marshal(target)
	if err != nil {
		return 0, err
	}
	if err := w.Eval(listenScript(t, event, id, handler)); err != nil {
		return 0, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.js == nil {
		l.js = make(map[string]map[Name][]jsHandler)
	}
	if l.js[w.Label] == nil {
		l.js[w.Label] = make(map[Name][]jsHandler)
	}
	l.js[w.Label][event] = append(l.js[w.Label][event], jsHandler{target, id})
	return id, nil
}

// Unlisten is unlisten_js: the id is removed whichever web view registered it.
func (l *Listeners) Unlisten(event Name, id ID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, events := range l.js {
		var kept []jsHandler
		for _, h := range events[event] {
			if h.id != id {
				kept = append(kept, h)
			}
		}
		if len(kept) == 0 {
			delete(events, event)
		} else {
			events[event] = kept
		}
	}
}

// RemoveWebview is remove_webview_js_listeners, called when a web view is gone.
func (l *Listeners) RemoveWebview(label string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.js, label)
}

// HasJSListener is has_js_listener.
func (l *Listeners) HasJSListener(event Name, filter Filter) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, events := range l.js {
		for _, h := range events[event] {
			if filter(h.target) {
				return true
			}
		}
	}
	return false
}

// EmitJS is emit_js_filter: only web views with a matching listener run a
// script, and none runs while the lock is held. As upstream it stops at the
// first web view that fails.
func (l *Listeners) EmitJS(webviews []Webview, args EmitArgs, filter Filter) error {
	type call struct {
		eval func(string) error
		ids  []ID
	}
	var calls []call
	l.mu.Lock()
	for _, w := range webviews {
		var ids []ID
		for _, h := range l.js[w.Label][args.Event] {
			if matchAnyOrFilter(h.target, filter) {
				ids = append(ids, h.id)
			}
		}
		if len(ids) > 0 {
			calls = append(calls, call{w.Eval, ids})
		}
	}
	l.mu.Unlock()
	for _, c := range calls {
		if err := c.eval(emitScript(args, c.ids)); err != nil {
			return err
		}
	}
	return nil
}
