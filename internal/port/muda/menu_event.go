// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/menu_event.rs.
//
// Note on SetMenuEventHandler: upstream uses OnceCell::set (so only the first
// call wins, and subsequent calls are ignored). That exact quirk is preserved
// here; resetMenuEventStateForTest is internal for unit tests only.

package muda

import "sync"

// MenuEvent describes a menu event emitted when a menu item is activated.
type MenuEvent struct {
	// Id is the identifier of the menu item which triggered this event.
	Id MenuId
}

// MenuEventHandler is the callback registered via SetMenuEventHandler.
type MenuEventHandler func(event MenuEvent)

var (
	menuEventCh      = make(chan MenuEvent, 256)
	menuEventMu      sync.Mutex
	menuEventInit    bool
	menuEventHandler MenuEventHandler
)

// ID returns the MenuId of the menu item which triggered this event.
func (e MenuEvent) ID() MenuId { return e.Id }

// MenuEventReceiver returns the process-wide menu event channel.
// Events are sent here only if SetMenuEventHandler has not been set to a
// non-nil handler.
func MenuEventReceiver() <-chan MenuEvent {
	return menuEventCh
}

// SetMenuEventHandler sets a custom handler for new menu events.
// Matching upstream OnceCell::set semantics, only the first call takes effect;
// subsequent calls are ignored.
func SetMenuEventHandler(handler MenuEventHandler) {
	menuEventMu.Lock()
	defer menuEventMu.Unlock()
	if menuEventInit {
		return
	}
	menuEventInit = true
	menuEventHandler = handler
}

// SendMenuEvent dispatches event to the registered handler if one was set, or
// otherwise to MenuEventReceiver.
func SendMenuEvent(event MenuEvent) {
	menuEventMu.Lock()
	if !menuEventInit {
		menuEventInit = true
		menuEventHandler = nil
	}
	h := menuEventHandler
	menuEventMu.Unlock()
	if h != nil {
		h(event)
		return
	}
	select {
	case menuEventCh <- event:
	default:
	}
}
