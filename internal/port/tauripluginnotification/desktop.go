// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/desktop.rs.

package tauripluginnotification

import (
	"encoding/json"
	"sync"

	"github.com/choism4/gouri/internal/port/notifyrust"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

const actionPerformedEvent = "actionPerformed"

// ActionHandler mirrors ActionHandler in desktop.rs.
type ActionHandler func(*ActionPerformed)

type listener struct {
	event   string
	channel *ipc.Channel
	webview string
	window  string
}

type shared struct {
	mu          sync.Mutex
	actionTypes map[string]ActionType
	handlers    []ActionHandler
	listeners   []listener
	tracker     platformTracker
}

func newShared() *shared {
	return &shared{
		actionTypes: make(map[string]ActionType),
	}
}

func (s *shared) hasListeners() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.handlers) > 0 {
		return true
	}
	for _, l := range s.listeners {
		if l.event == actionPerformedEvent {
			return true
		}
	}
	return false
}

func (s *shared) retainListeners(keep func(listener) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.listeners[:0]
	for _, l := range s.listeners {
		if keep(l) {
			out = append(out, l)
		}
	}
	s.listeners = out
}

func (s *shared) dispatch(payload map[string]any) {
	raw, err := json.Marshal(payload)
	if err == nil {
		var performed ActionPerformed
		if json.Unmarshal(raw, &performed) == nil {
			s.mu.Lock()
			handlers := append([]ActionHandler(nil), s.handlers...)
			s.mu.Unlock()
			for _, h := range handlers {
				h(&performed)
			}
		}
	}
	s.mu.Lock()
	listeners := append([]listener(nil), s.listeners...)
	s.mu.Unlock()
	for _, l := range listeners {
		if l.event == actionPerformedEvent && l.channel != nil {
			body, merr := ipc.MarshalIpcResponse(payload)
			if merr == nil {
				_ = l.channel.Send(body)
			}
		}
	}
}

func performedPayload(actionID string, notification any) map[string]any {
	return map[string]any{
		"actionId":     actionID,
		"inputValue":   nil,
		"notification": notification,
	}
}

// Notification mirrors crate::desktop::Notification.
type Notification struct {
	app    *tauri.AppHandle
	shared *shared
}

func initDesktop(app *tauri.AppHandle) *Notification {
	return &Notification{
		app:    app,
		shared: newShared(),
	}
}

// Builder mirrors Notification::builder.
func (n *Notification) Builder() *NotificationBuilder {
	return &NotificationBuilder{
		app:    n.app,
		shared: n.shared,
		data:   DefaultNotificationData(),
	}
}

// RequestPermission mirrors Notification::request_permission.
// Desktop apps always resolve to PermissionStateGranted without prompting.
func (n *Notification) RequestPermission() (PermissionState, error) {
	return PermissionStateGranted, nil
}

// PermissionState mirrors Notification::permission_state.
// Desktop apps always resolve to PermissionStateGranted.
func (n *Notification) PermissionState() (PermissionState, error) {
	return PermissionStateGranted, nil
}

// RegisterActionTypes mirrors Notification::register_action_types.
func (n *Notification) RegisterActionTypes(types []ActionType) error {
	n.shared.mu.Lock()
	for _, t := range types {
		n.shared.actionTypes[t.ID] = t
	}
	n.shared.mu.Unlock()
	return nil
}

// RemoveActive mirrors Notification::remove_active.
func (n *Notification) RemoveActive(ids []int32) error {
	closeTracked(n.shared, ids)
	return nil
}

// RemoveAllActive mirrors Notification::remove_all_active.
func (n *Notification) RemoveAllActive() error {
	closeTracked(n.shared, nil)
	return nil
}

// OnAction mirrors Notification::on_action.
func (n *Notification) OnAction(handler ActionHandler) error {
	n.shared.mu.Lock()
	n.shared.handlers = append(n.shared.handlers, handler)
	n.shared.mu.Unlock()
	return nil
}

func (n *Notification) registerListener(event string, ch *ipc.Channel, webviewLabel, windowLabel string) {
	n.shared.mu.Lock()
	n.shared.listeners = append(n.shared.listeners, listener{
		event:   event,
		channel: ch,
		webview: webviewLabel,
		window:  windowLabel,
	})
	n.shared.mu.Unlock()
}

func (n *Notification) removeListener(event string, channelID uint32) {
	n.shared.retainListeners(func(l listener) bool {
		return !(l.event == event && l.channel != nil && l.channel.ID() == channelID)
	})
}

func (n *Notification) removeWebviewListeners(webviewLabel string) {
	n.shared.retainListeners(func(l listener) bool {
		return l.webview != webviewLabel
	})
}

func (n *Notification) removeWindowListeners(windowLabel string) {
	n.shared.retainListeners(func(l listener) bool {
		return l.window != windowLabel
	})
}

// NotificationBuilder mirrors crate::NotificationBuilder.
type NotificationBuilder struct {
	app     *tauri.AppHandle
	shared  *shared
	data    NotificationData
	onClose func()
}

type impNotification struct {
	body       *string
	title      *string
	icon       *string
	sound      *string
	identifier string
	isDev      bool
	actions    [][2]string
}

func (b *NotificationBuilder) Title(title string) *NotificationBuilder {
	b.data.Title = &title
	return b
}

func (b *NotificationBuilder) Body(body string) *NotificationBuilder {
	b.data.Body = &body
	return b
}

func (b *NotificationBuilder) Icon(icon string) *NotificationBuilder {
	b.data.Icon = &icon
	return b
}

func (b *NotificationBuilder) Sound(sound string) *NotificationBuilder {
	b.data.Sound = &sound
	return b
}

func (b *NotificationBuilder) ActionTypeID(id string) *NotificationBuilder {
	b.data.ActionTypeID = &id
	return b
}

// Show mirrors NotificationBuilder::show on desktop.
func (b *NotificationBuilder) Show() error {
	var identifier string
	var productName string
	var isDev bool
	if b.app != nil {
		isDev = b.app.IsDev()
		if b.app.Config() != nil {
			identifier = b.app.Config().Identifier
			if b.app.Config().ProductName != nil {
				productName = *b.app.Config().ProductName
			}
		}
	}
	imp := impNotification{identifier: identifier, isDev: isDev}
	if b.data.Title != nil {
		v := *b.data.Title
		imp.title = &v
	} else if productName != "" {
		v := productName
		imp.title = &v
	}
	if b.data.Body != nil {
		v := *b.data.Body
		imp.body = &v
	}
	if b.data.Icon != nil {
		v := *b.data.Icon
		imp.icon = &v
	}
	if b.data.Sound != nil {
		v := *b.data.Sound
		imp.sound = &v
	}
	report := b.shared.hasListeners()
	if report && b.data.ActionTypeID != nil {
		b.shared.mu.Lock()
		at, ok := b.shared.actionTypes[*b.data.ActionTypeID]
		b.shared.mu.Unlock()
		if ok {
			for _, a := range at.Actions {
				imp.actions = append(imp.actions, [2]string{a.ID, a.Title})
			}
		}
	}

	var dataMap any
	if raw, err := json.Marshal(&b.data); err == nil {
		_ = json.Unmarshal(raw, &dataMap)
	}
	return imp.showOrTrack(b.shared, b.data.ID, dataMap, report, b.onClose)
}

func (imp impNotification) build() (*notifyrust.Notification, error) {
	n := notifyrust.New()
	for _, a := range imp.actions {
		n.Action(a[0], a[1])
	}
	if imp.body != nil {
		n.Body(*imp.body)
	}
	if imp.title != nil {
		n.Summary(*imp.title)
	}
	if imp.icon != nil {
		n.Icon(*imp.icon)
	} else {
		n.AutoIcon()
	}
	if imp.sound != nil {
		n.SoundName(*imp.sound)
	}
	if err := configurePlatformNotification(n, imp.identifier, imp.isDev); err != nil {
		return nil, err
	}
	return n, nil
}
