// SPDX-License-Identifier: Apache-2.0
package x11

import (
	"log/slog"
	"sync"
	"sync/atomic"
)

type librarySpec struct{ names, symbols []string }

// Cache only complete tables, one handle per x11-dl interface.
type libraryCache struct {
	mu      sync.Mutex
	handles map[*librarySpec]uintptr
	open    func(string) (uintptr, error)
	lookup  func(uintptr, string) (uintptr, error)
	close   func(uintptr) error
}

func (c *libraryCache) load(spec *librarySpec) (uintptr, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if h := c.handles[spec]; h != 0 {
		return h, nil
	}
	var last error
	for _, name := range spec.names {
		h, err := c.open(name)
		if err != nil || h == 0 {
			last = &OpenError{Library: name, Cause: err}
			continue
		}
		for _, sym := range spec.symbols {
			if addr, err := c.lookup(h, sym); err != nil || addr == 0 {
				_ = c.close(h)
				return 0, &OpenError{Library: name, Symbol: sym, Cause: err}
			}
		}
		if c.handles == nil {
			c.handles = make(map[*librarySpec]uintptr)
		}
		c.handles[spec] = h
		return h, nil
	}
	return 0, last
}

// Xlib has one global error slot. Serialize replacement but never hold the
// registration lock while invoking a handler. No panic crosses the C frame.
type handlerRegistry struct {
	mu         sync.Mutex
	trampoline uintptr
	current    atomic.Pointer[XErrorHandler]
}

func (r *handlerRegistry) dispatch(d Display, e *XErrorEvent) (result int32) {
	defer func() {
		if recover() != nil {
			slog.Error("tao: panic in X11 error callback")
			result = 0
		}
	}()
	if h := r.current.Load(); h != nil {
		return (*h)(d, e)
	}
	return 0
}
func (r *handlerRegistry) install(h XErrorHandler, set func(uintptr) uintptr, makeCallback func(XErrorHandler) uintptr) XErrorHandler {
	r.mu.Lock()
	defer r.mu.Unlock()
	var next *XErrorHandler
	var addr uintptr
	if h != nil {
		if r.trampoline == 0 {
			r.trampoline = makeCallback(r.dispatch)
		}
		addr = r.trampoline
		next = &h
	}
	prev := r.current.Swap(next)
	set(addr)
	if prev != nil {
		return *prev
	}
	return nil
}
