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
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/muda"
)

// PlatformBackend constructs platform icons and tray icons.
// All returned handles belong to the owner thread that created them.
type PlatformBackend interface {
	IconBackend
	NewTrayIcon(id TrayIconId, attrs TrayIconAttributes) (PlatformTrayIcon, error)
}

// PlatformTrayIcon is the platform_impl::TrayIcon interface expected by TrayIcon.
//
// Ownership contract:
//   - Arguments passed to NewTrayIcon / SetIcon / SetMenu are borrowed for the call.
//     A backend that retains an Icon or ContextMenu must clone its own owner
//     (icon.Clone(), menu.CloneContextMenu()) and close it on replacement or Close.
//   - Close is Rust Drop: called once when the last TrayIcon owner closes.
//   - Platform-specific methods that are unsupported on a given backend
//     (SetTempDirPath outside Linux/BSD AppIndicator, SetIconAsTemplate /
//     SetIconWithAsTemplate outside macOS, SetShowMenuOnLeftClick /
//     SetShowMenuOnRightClick / ShowMenu on Linux) are no-ops returning nil.
type PlatformTrayIcon interface {
	SetIcon(icon *Icon) error
	SetMenu(menu muda.ContextMenu)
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
