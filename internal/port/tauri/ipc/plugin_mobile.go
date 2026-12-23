// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/plugin/mobile.rs.
// Only channel registration and lookup live here to avoid a plugin import cycle.
// JNI and iOS response entry points belong to the mobile plugin adapter.

package ipc

import "sync"

type mobileChannelRegistry struct {
	mu       sync.Mutex
	channels map[uint32]Channel
}

var mobileChannels mobileChannelRegistry

func (r *mobileChannelRegistry) register(c Channel) {
	r.mu.Lock()
	if r.channels == nil {
		r.channels = make(map[uint32]Channel)
	}
	old := r.channels[c.ID()]
	r.channels[c.ID()] = c.Clone()
	r.mu.Unlock()
	// Releasing the previous ID may evaluate JS and reenter registration.
	old.Close()
}

func (r *mobileChannelRegistry) lookup(id uint32) Channel {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.channels[id].Clone()
}

// MobileChannel returns an owned clone for a mobile plugin callback. The caller
// closes the clone after delivery. A missing ID returns a zero handle.
func MobileChannel(id uint32) Channel { return mobileChannels.lookup(id) }
