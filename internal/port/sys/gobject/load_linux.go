//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT
package gobject

import (
	"fmt"
	"github.com/ebitengine/purego"
	"sync"
)

// Symbol holds a native address for a typed wrapper using purego.SyscallN.
// Use a regular Go function pointer in Bind for other signatures.
type Symbol uintptr

// Bind retains a successful library for the process. On a missing symbol
// discard the entire private table and close this attempt.
func Bind(name string, funcs map[string]any) error {
	h, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for sym, fn := range funcs {
		p, e := purego.Dlsym(h, sym)
		if e != nil || p == 0 {
			_ = purego.Dlclose(h)
			return fmt.Errorf("%s: missing %s", name, sym)
		}
		if addr, ok := fn.(*Symbol); ok {
			*addr = Symbol(p)
		} else {
			purego.RegisterFunc(fn, p)
		}
	}
	return nil
}

var Load = sync.OnceValues(func() (*API, error) {
	a := new(API)
	err := Bind("libgobject-2.0.so.0", map[string]any{"g_object_ref": &a.Ref, "g_object_ref_sink": &a.RefSink, "g_object_unref": &a.Unref, "g_signal_handler_disconnect": &a.Disconnect, "g_signal_connect_data": &a.connect, "g_idle_add_full": &a.idle, "g_source_remove": &a.remove})
	if err != nil {
		return nil, err
	}
	a.simple = purego.NewCallback(simple)
	a.pointer = purego.NewCallback(pointer)
	a.event = purego.NewCallback(event)
	a.childEvent = purego.NewCallback(childEvent)
	a.source = purego.NewCallback(source)
	a.destroy = purego.NewCallback(destroy)
	a.closure = purego.NewCallback(closure)
	return a, nil
})
