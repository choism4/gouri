// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not in tauri-runtime: the ownership that Retained, the COM interfaces and the GObject types of
// Rust have by themselves, for the fields of WebviewAttributes that hold a native object.

package tauriruntime

import (
	"log/slog"
	"sync"
)

// NativeRef is one owned reference to a native object. Its zero value is Rust's None.
//
// Copies are the same reference, not further ones: whoever releases first releases it for all, and
// every later Release or Take does nothing. So a copy of WebviewAttributes, which every With… method
// makes, can be closed as well as the original.
type NativeRef struct{ r *nativeRef }

type nativeRef struct {
	mu      sync.Mutex
	object  any
	release func()
	onOwner func(f func()) error
}

// NewNativeRef takes over a reference to object. release gives it back and runs at most once. onOwner
// runs it on the thread the object belongs to: RuntimeHandle.ReleaseOnMainThread, not RunOnMainThread,
// which does nothing any more once the loop has ended. nil stands for an object that every thread may
// release.
func NewNativeRef(object any, onOwner func(f func()) error, release func()) NativeRef {
	return NativeRef{&nativeRef{object: object, release: release, onOwner: onOwner}}
}

// Get returns the object, borrowed, or nil if there is none or it has been taken or released.
func (r NativeRef) Get() any {
	if r.r == nil {
		return nil
	}
	r.r.mu.Lock()
	defer r.r.mu.Unlock()
	return r.r.object
}

// Take moves the reference out: the caller owns the object from now on, and release will not run. It
// returns nil if there is nothing left to take.
func (r NativeRef) Take() any {
	object, _, _ := r.empty()
	return object
}

// Release gives the reference back, on the thread of the object, which may be later. Only on another
// thread, once the loop has ended, there is no way there any more: then the object stays until the
// process ends, as releasing it on the wrong thread is not safe.
func (r NativeRef) Release() {
	_, release, onOwner := r.empty()
	switch {
	case release == nil:
	case onOwner == nil:
		release()
	default:
		if err := onOwner(release); err != nil {
			slog.Warn("tauri-runtime: a native object is not released, its thread takes no more work", "err", err)
		}
	}
}

func (r NativeRef) empty() (object any, release func(), onOwner func(f func()) error) {
	if r.r == nil {
		return nil, nil, nil
	}
	r.r.mu.Lock()
	defer r.r.mu.Unlock()
	object, release, onOwner = r.r.object, r.r.release, r.r.onOwner
	r.r.object, r.r.release, r.r.onOwner = nil, nil, nil
	return object, release, onOwner
}
