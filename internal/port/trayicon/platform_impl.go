// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/platform_impl/mod.rs, plus the
// reference-counted owner helper matching internal/port/muda/rc.go.
//
// Platform backends (Windows, macOS, Linux/BSD AppIndicator/KSNI) belong to
// separate slices and implement PlatformBackend and PlatformTrayIcon.

package trayicon

import (
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/muda"
)

// PlatformBackend constructs platform icons and tray icons.
// All returned handles belong to the owner thread that created them.
// Callers of TrayIconBuilder.WithIcon / WithMenu borrow handles until Build;
// Build refuses a handle that was closed before Build is called.
type PlatformBackend interface {
	IconBackend
	NewTrayIcon(id TrayIconId, attrs TrayIconAttributes) (PlatformTrayIcon, error)
}

// PlatformTrayIcon is the platform_impl::TrayIcon interface expected by TrayIcon.
//
// Ownership and reentrancy contract:
//   - Arguments passed to NewTrayIcon and the setters are borrowed for the call, also what the string
//     pointers point to. nil and an empty string are different.
//     A backend that retains an Icon or ContextMenu must clone its own owner
//     (icon.Clone(), menu.CloneContextMenu()) and close it on replacement or Close.
//   - A setter that returns an error has changed nothing. SetMenu returns muda.ErrBusy for a menu that is
//     shown or changed at that moment, where upstream panics.
//   - Close is Rust Drop: called once when the last TrayIcon owner closes, on the thread of that owner.
//   - Calls that go through TrayIcon (ShowMenu, Rect, WithPlatform, WithPlatformMut,
//     and setters) keep the PlatformTrayIcon alive until they return, so a Close
//     inside them runs afterwards. By contrast, Close CAN run synchronously inside
//     SendTrayIconEvent (matching upstream macOS on_tray_click after mouseDown
//     dispatches its event); backends must retain any native objects they still
//     need until their native callback returns.
//   - Platform-specific methods that are unsupported on a given backend
//     (SetTempDirPath outside Linux/BSD AppIndicator, SetIconAsTemplate /
//     SetIconWithAsTemplate outside macOS, SetShowMenuOnLeftClick /
//     SetShowMenuOnRightClick / ShowMenu on Linux) are no-ops returning nil.
type PlatformTrayIcon interface {
	SetIcon(icon *Icon) error
	SetNativeIcon(icon *muda.NativeIconValue) error
	SetMenu(menu muda.ContextMenu) error
	SetTooltip(tooltip *string) error
	SetTitle(title *string)
	SetVisible(visible bool) error
	SetTempDirPath(path *string)
	SetIconAsTemplate(isTemplate bool)
	SetIconWithAsTemplate(icon *Icon, isTemplate bool) error
	SetShowMenuOnLeftClick(enable bool)
	SetShowMenuOnRightClick(enable bool)
	ShowMenu()
	Rect() (Rect, bool)
	Close()
}

// ThreadChecker is implemented by a PlatformTrayIcon that works on one thread only. Rust has a type that is
// not Send for that. TrayIcon asks before every call but Close, on the thread of the caller, and returns the
// error without calling anything else. Close is not refused, because it is Drop: a platform tray icon brings
// itself to its thread there.
type ThreadChecker interface {
	CheckThread() error
}

// platformBorrow enforces Rust RefCell borrow/borrow_mut rules on a PlatformTrayIcon:
// shared borrows (WithPlatform, ShowMenu, Rect) may nest, while mutable borrows
// (WithPlatformMut and all setters) are exclusive. Conflicts return ErrBusy.
type platformBorrow struct {
	mu      sync.Mutex
	readers int
	mut     bool
}

func (b *platformBorrow) borrow() (func(), error) {
	b.mu.Lock()
	if b.mut {
		b.mu.Unlock()
		return nil, ErrBusy
	}
	b.readers++
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		b.readers--
		b.mu.Unlock()
	}, nil
}

func (b *platformBorrow) borrowMut() (func(), error) {
	b.mu.Lock()
	if b.mut || b.readers > 0 {
		b.mu.Unlock()
		return nil, ErrBusy
	}
	b.mut = true
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		b.mut = false
		b.mu.Unlock()
	}, nil
}

// shared is the allocation behind an Rc-style owner, matching internal/port/muda/rc.go.
type shared[T any] struct {
	owners atomic.Int64
	value  T
	drop   func(*T)
}

func (s *shared[T]) retain() bool {
	for {
		n := s.owners.Load()
		if n <= 0 {
			return false
		}
		if s.owners.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

func (s *shared[T]) release() {
	if s.owners.Add(-1) != 0 || s.drop == nil {
		return
	}
	s.drop(&s.value)
}

type owner[T any] struct {
	shared   *shared[T]
	released atomic.Bool
}

func newOwner[T any](value T, drop func(*T)) *owner[T] {
	s := &shared[T]{value: value, drop: drop}
	s.owners.Store(1)
	return &owner[T]{shared: s}
}

func (o *owner[T]) clone() *owner[T] {
	if o == nil || o.released.Load() || !o.shared.retain() {
		return nil
	}
	return &owner[T]{shared: o.shared}
}

func (o *owner[T]) with(fn func(*T)) bool {
	if o == nil || o.released.Load() || !o.shared.retain() {
		return false
	}
	defer o.shared.release()
	fn(&o.shared.value)
	return true
}

func (o *owner[T]) close() {
	if o == nil || o.released.Swap(true) {
		return
	}
	o.shared.release()
}
