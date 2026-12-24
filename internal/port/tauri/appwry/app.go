// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/app.rs: the methods of AppHandle<Wry> and App<Wry> behind the feature "wry".

// Package appwry has what an application of the crate tauri can do only with the runtime of
// tauri-runtime-wry. It is a package of its own, as upstream has it behind a feature: tauri does not import the
// runtime. So the methods are functions here, and as the runtime of an application is not part of its type, one
// with another runtime gets UnsupportedError.
package appwry

import (
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauri/taurierr"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
)

// Manager is an *tauri.AppHandle, or whatever else knows the handle of the runtime.
type Manager interface{ RuntimeHandle() rt.RuntimeHandle }

// handle is what tauriruntimewry.WryHandle has.
type handle interface {
	CreateTaoWindow(f func() (label string, builder tauriruntimewry.TaoWindowBuilder)) (tauriruntimewry.WeakWindow, error)
	WindowID(windowID tao.WindowId) (rt.WindowID, bool)
	SendEvent(message tauriruntimewry.Message) error
	Plugin(plugin tauriruntimewry.PluginBuilder)
}

var _ handle = tauriruntimewry.WryHandle{}

func wryHandle(app Manager) (handle, error) {
	if h, ok := app.RuntimeHandle().(handle); ok {
		return h, nil
	}
	return nil, runtimeError(rt.UnsupportedError{})
}

// runtimeError is From<tauri_runtime::Error>.
func runtimeError(err error) error {
	if err == nil {
		return nil
	}
	return &taurierr.Error{Kind: taurierr.ErrKindRuntime, Cause: err}
}

// CreateTaoWindow is AppHandle::create_tao_window. It creates a new tao window using a callback. The event loop
// must be running at this point.
func CreateTaoWindow(app Manager, f func() (label string, builder tauriruntimewry.TaoWindowBuilder)) (tauriruntimewry.WeakWindow, error) {
	h, err := wryHandle(app)
	if err != nil {
		return tauriruntimewry.WeakWindow{}, err
	}
	window, err := h.CreateTaoWindow(f)
	return window, runtimeError(err)
}

// SendTaoWindowEvent is AppHandle::send_tao_window_event. It sends a window message to the event loop, and takes
// the message, also when it fails. For a window that the runtime does not know upstream panics, and here it is
// WindowNotFoundError.
func SendTaoWindowEvent(app Manager, windowID tao.WindowId, message tauriruntimewry.WindowMessage) error {
	h, err := wryHandle(app)
	if err != nil {
		tauriruntimewry.DropMessage(tauriruntimewry.MessageWindow{Message: message})
		return err
	}
	id, ok := h.WindowID(windowID)
	if !ok {
		tauriruntimewry.DropMessage(tauriruntimewry.MessageWindow{Message: message})
		return runtimeError(rt.WindowNotFoundError{})
	}
	return runtimeError(h.SendEvent(tauriruntimewry.MessageWindow{WindowID: id, Message: message}))
}

// WryPlugin is App::wry_plugin. It adds a plugin of tauri-runtime-wry using its builder.
//
// This API is unstable upstream.
func WryPlugin(app Manager, plugin tauriruntimewry.PluginBuilder) error {
	h, err := wryHandle(app)
	if err != nil {
		return err
	}
	h.Plugin(plugin)
	return nil
}
