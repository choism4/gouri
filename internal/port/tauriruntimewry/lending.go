// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not in upstream, where the opener of a new window has references of its own and the application
// clones them.

package tauriruntimewry

import (
	"log/slog"
	"sync"

	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// Lending is the call of a NewWindowHandler. Meanwhile the handler has borrowed the opener, and on the thread
// that calls it, it can make references of its own that stay valid.
type Lending struct {
	system  System
	thread  uint64
	onOwner func(func()) error

	mu    sync.Mutex
	ended bool
}

func lend(system System, onOwner func(func()) error) *Lending {
	return &Lending{system: system, thread: system.CurrentThread(), onOwner: onOwner}
}

func (l *Lending) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ended = true
}

// Clone returns a new reference to a borrowed object, made by retain. That is a closure instead of the object, so
// that nobody touches the object after the call or on another thread. Then the reference is empty.
func (l *Lending) Clone(retain func() (reference any, release func())) tauriruntime.NativeRef {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ended || l.system.CurrentThread() != l.thread {
		slog.Error("tauri-runtime-wry: the opener of a new window can only be cloned inside the handler, on its thread")
		return tauriruntime.NativeRef{}
	}
	reference, release := retain()
	if reference == nil {
		return tauriruntime.NativeRef{}
	}
	return tauriruntime.NewNativeRef(reference, l.onOwner, release)
}
