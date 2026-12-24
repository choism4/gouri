// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from mac-notification-sys 0.6.16, src/pending_guard.rs.

package macnotificationsys

import (
	"sync"
	"sync/atomic"
)

type pendingEntry struct {
	mu     sync.Mutex
	result NotificationResponse
	done   atomic.Bool
	doneCh chan struct{}

	deliveredMu sync.Mutex
	delivered   bool
	deliveredCh chan struct{}
}

func newPendingEntry(initiallyDone bool) *pendingEntry {
	e := &pendingEntry{
		result:      NotificationResponse{Kind: ResponseNone},
		doneCh:      make(chan struct{}),
		deliveredCh: make(chan struct{}),
	}
	e.done.Store(initiallyDone)
	if initiallyDone {
		close(e.doneCh)
	}
	return e
}

var (
	pendingMu  sync.Mutex
	pendingMap = make(map[[16]byte]*pendingEntry)
)

func insertPending(id [16]byte, e *pendingEntry) {
	pendingMu.Lock()
	pendingMap[id] = e
	pendingMu.Unlock()
}

func getPending(id [16]byte) *pendingEntry {
	pendingMu.Lock()
	e := pendingMap[id]
	pendingMu.Unlock()
	return e
}

func removePending(id [16]byte) *pendingEntry {
	pendingMu.Lock()
	e := pendingMap[id]
	delete(pendingMap, id)
	pendingMu.Unlock()
	return e
}
