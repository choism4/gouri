package ipc

import "sync"

// WebviewResetRegistrar is implemented by runtime apps that report when a
// webview's page state goes away: when it starts loading a new page and when
// its window is destroyed. Plugins that keep per-webview state, like Tauri's
// per-webview resource table, subscribe through it.
type WebviewResetRegistrar interface {
	AddWebviewResetListener(fn func(label string))
}

// WebviewResetListeners is the listener list a runtime embeds to implement
// WebviewResetRegistrar.
type WebviewResetListeners struct {
	mu  sync.Mutex
	fns []func(label string)
}

// Add registers fn. A nil fn is ignored.
func (l *WebviewResetListeners) Add(fn func(label string)) {
	if fn == nil {
		return
	}
	l.mu.Lock()
	l.fns = append(l.fns, fn)
	l.mu.Unlock()
}

// Empty reports whether no listener is registered.
func (l *WebviewResetListeners) Empty() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.fns) == 0
}

// Notify calls every listener with label. A panicking listener does not stop
// the others.
func (l *WebviewResetListeners) Notify(label string) {
	l.mu.Lock()
	fns := append([]func(string){}, l.fns...)
	l.mu.Unlock()
	for _, fn := range fns {
		func() {
			defer func() { _ = recover() }()
			fn(label)
		}()
	}
}
