// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/desktop.rs.

package tauripluginnotification

import (
	"slices"
	"strings"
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
	channel ipc.Channel // owned by the listener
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

// retainListeners closes the channels of the listeners that go, where Rust drops them. The page then
// forgets its callback.
func (s *shared) retainListeners(keep func(listener) bool) {
	s.mu.Lock()
	var kept, gone []listener
	for _, l := range s.listeners {
		if keep(l) {
			kept = append(kept, l)
		} else {
			gone = append(gone, l)
		}
	}
	s.listeners = kept
	s.mu.Unlock()
	for _, l := range gone {
		l.channel.Close()
	}
}

// dispatch hands an action to the Go handlers and the JavaScript listeners. All of them run without
// the lock, so they may register handlers or remove listeners themselves. Upstream sends to the
// listeners with the lock held; here clones keep the channels open meanwhile.
func (s *shared) dispatch(payload any) {
	body, err := ipc.MarshalIpcResponse(payload)
	if err != nil {
		return
	}
	var performed ActionPerformed
	if performed.UnmarshalJSON([]byte(body.JSON)) == nil {
		s.mu.Lock()
		handlers := slices.Clone(s.handlers)
		s.mu.Unlock()
		for _, h := range handlers {
			h(&performed)
		}
	}
	s.mu.Lock()
	var channels []ipc.Channel
	for _, l := range s.listeners {
		if l.event == actionPerformedEvent {
			channels = append(channels, l.channel.Clone())
		}
	}
	s.mu.Unlock()
	for _, c := range channels {
		_ = c.Send(body)
		c.Close()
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
	notificationAPI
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
		notificationAPI: n.notificationAPI,
		app:             n.app,
		shared:          n.shared,
		data:            DefaultNotificationData(),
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
	closeTracked(n.shared, func(id int32) bool { return slices.Contains(ids, id) })
	return nil
}

// RemoveAllActive mirrors Notification::remove_all_active.
func (n *Notification) RemoveAllActive() error {
	closeTracked(n.shared, func(int32) bool { return true })
	return nil
}

// OnAction mirrors Notification::on_action.
func (n *Notification) OnAction(handler ActionHandler) error {
	n.shared.mu.Lock()
	n.shared.handlers = append(n.shared.handlers, handler)
	n.shared.mu.Unlock()
	return nil
}

func (n *Notification) registerListener(event string, ch ipc.Channel, webviewLabel, windowLabel string) {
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
		return !(l.event == event && l.channel.ID() == channelID)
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
	notificationAPI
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

	id     int32
	data   any  // what an action reports as its notification
	report bool // somebody listens to actions
}

// ID sets the notification identifier.
func (b *NotificationBuilder) ID(id int32) *NotificationBuilder { b.data.ID = id; return b }

// ChannelID sets the notification channel that delivers this notification. Only used on Android.
func (b *NotificationBuilder) ChannelID(id string) *NotificationBuilder {
	b.data.ChannelID = &id
	return b
}

// Title sets the notification title.
func (b *NotificationBuilder) Title(title string) *NotificationBuilder {
	b.data.Title = &title
	return b
}

// Body sets the notification body.
func (b *NotificationBuilder) Body(body string) *NotificationBuilder { b.data.Body = &body; return b }

// Schedule sets when the notification fires. Ignored on desktop.
func (b *NotificationBuilder) Schedule(schedule Schedule) *NotificationBuilder {
	b.data.Schedule = &schedule
	return b
}

// LargeBody sets multiline text. Ignored on desktop.
func (b *NotificationBuilder) LargeBody(largeBody string) *NotificationBuilder {
	b.data.LargeBody = &largeBody
	return b
}

// Summary sets the detail text for LargeBody, InboxLine or GroupSummary. Ignored on desktop.
func (b *NotificationBuilder) Summary(summary string) *NotificationBuilder {
	b.data.Summary = &summary
	return b
}

// ActionTypeID chooses the action type of this notification.
func (b *NotificationBuilder) ActionTypeID(id string) *NotificationBuilder {
	b.data.ActionTypeID = &id
	return b
}

// Group sets the identifier that groups notifications. Ignored on desktop.
func (b *NotificationBuilder) Group(group string) *NotificationBuilder {
	b.data.Group = &group
	return b
}

// GroupSummary makes this notification the summary of its group on Android.
func (b *NotificationBuilder) GroupSummary() *NotificationBuilder {
	b.data.GroupSummary = true
	return b
}

// Sound sets the sound resource name.
func (b *NotificationBuilder) Sound(sound string) *NotificationBuilder {
	b.data.Sound = &sound
	return b
}

// InboxLine appends an inbox line. Ignored on desktop.
func (b *NotificationBuilder) InboxLine(line string) *NotificationBuilder {
	b.data.InboxLines = append(b.data.InboxLines, line)
	return b
}

// Icon sets the notification icon.
func (b *NotificationBuilder) Icon(icon string) *NotificationBuilder { b.data.Icon = &icon; return b }

// LargeIcon sets the large icon on Android.
func (b *NotificationBuilder) LargeIcon(largeIcon string) *NotificationBuilder {
	b.data.LargeIcon = &largeIcon
	return b
}

// IconColor sets the icon color on Android.
func (b *NotificationBuilder) IconColor(iconColor string) *NotificationBuilder {
	b.data.IconColor = &iconColor
	return b
}

// Attachment appends an attachment. Ignored on desktop.
func (b *NotificationBuilder) Attachment(attachment Attachment) *NotificationBuilder {
	b.data.Attachments = append(b.data.Attachments, attachment)
	return b
}

// Extra stores a payload in the notification. Like upstream it panics on a value without a JSON form.
func (b *NotificationBuilder) Extra(key string, value any) *NotificationBuilder {
	v, err := toValue(value)
	if err != nil {
		panic(err)
	}
	b.data.Extra[key] = v
	return b
}

// Ongoing keeps the user from dismissing the notification on Android.
func (b *NotificationBuilder) Ongoing() *NotificationBuilder { b.data.Ongoing = true; return b }

// AutoCancel cancels the notification when the user clicks it. Ignored on desktop.
func (b *NotificationBuilder) AutoCancel() *NotificationBuilder { b.data.AutoCancel = true; return b }

// Silent presents the notification silently on iOS.
func (b *NotificationBuilder) Silent() *NotificationBuilder { b.data.Silent = true; return b }

// When sets the time of the event, in milliseconds since 1970. Only used on Android.
func (b *NotificationBuilder) When(when int64) *NotificationBuilder { b.data.When = &when; return b }

// UsesChronometer shows When as a stopwatch on Android.
func (b *NotificationBuilder) UsesChronometer() *NotificationBuilder {
	b.data.UsesChronometer = true
	return b
}

// ChronometerCountDown makes the chronometer count down on Android.
func (b *NotificationBuilder) ChronometerCountDown() *NotificationBuilder {
	b.data.ChronometerCountDown = true
	return b
}

// Show mirrors NotificationBuilder::show on desktop.
func (b *NotificationBuilder) Show() error {
	return b.prepare().showOrTrack(b.shared, b.onClose)
}

// prepare is Show up to the call that shows the notification.
func (b *NotificationBuilder) prepare() impNotification {
	imp := impNotification{id: b.data.ID, title: b.data.Title, body: b.data.Body, icon: b.data.Icon, sound: b.data.Sound}
	if b.app != nil {
		imp.isDev = b.app.IsDev()
		if config := b.app.Config(); config != nil {
			imp.identifier = config.Identifier
			if imp.title == nil {
				imp.title = config.ProductName
			}
		}
	}
	if b.ignoreSound {
		imp.sound = nil
	}
	imp.report = b.shared.hasListeners()
	if imp.report && b.data.ActionTypeID != nil {
		b.shared.mu.Lock()
		at := b.shared.actionTypes[*b.data.ActionTypeID]
		b.shared.mu.Unlock()
		for _, a := range at.Actions {
			imp.actions = append(imp.actions, [2]string{a.ID, a.Title})
		}
	}
	// A notification without a JSON form, with a date before the year 0, is null.
	imp.data, _ = toValue(&b.data)
	if data, ok := imp.data.(map[string]any); ok && b.beforeChronometer {
		delete(data, "when")
		delete(data, "usesChronometer")
		delete(data, "chronometerCountDown")
	}
	return imp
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

// isInstalled tells, on Windows, whether the notification gets the AppUserModelID of the application.
// Only the installer registers that, so an executable in the output directory of cargo has none.
func isInstalled(exeDir string) bool {
	return !strings.HasSuffix(exeDir, `\target\debug`) && !strings.HasSuffix(exeDir, `\target\release`)
}
