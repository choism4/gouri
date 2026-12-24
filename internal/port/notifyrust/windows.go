// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/windows.rs. Only the call that shows the toast needs
// Windows; it is in platform_windows.go.

package notifyrust

import (
	"errors"
	"sync"

	"github.com/choism4/gouri/internal/port/notifyrust/winrtnotification"
)

// events is the channel of show_notification. Receiving fails once nobody can send any more: when
// Windows has let go of both handlers of the toast without an event.
type events struct {
	mu      sync.Mutex
	changed *sync.Cond
	queue   []NotificationResponse
	senders int
}

func newEvents(senders int) *events {
	e := &events{senders: senders}
	e.changed = sync.NewCond(&e.mu)
	return e
}

func (e *events) send(r NotificationResponse) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.queue = append(e.queue, r)
	e.changed.Signal()
}

func (e *events) dropSender() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.senders--
	e.changed.Signal()
}

func (e *events) recv() (NotificationResponse, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for len(e.queue) == 0 {
		if e.senders == 0 {
			return NotificationResponse{}, errors.New("receiving on a closed channel")
		}
		e.changed.Wait()
	}
	r := e.queue[0]
	e.queue = e.queue[1:]
	return r, nil
}

// prepareToast is show_notification up to the call that shows the toast.
func prepareToast(notification *Notification) (*winrtnotification.Toast, *events) {
	received := newEvents(2)
	toast := addButtons(buildToast(notification), notification.Actions)
	toast.OnActivated(func(action *string) {
		response := NotificationResponse{Kind: NotificationResponseDefault}
		if action != nil {
			response = NotificationResponse{Kind: NotificationResponseAction, Value: *action}
		}
		received.send(response)
	}, received.dropSender)
	toast.OnDismissed(func(reason *winrtnotification.ToastDismissalReason) {
		received.send(NotificationResponse{Kind: NotificationResponseClosed, Reason: closeReasonFromToast(reason)})
	}, received.dropSender)
	return toast, received
}

func addButtons(toast *winrtnotification.Toast, actions []string) *winrtnotification.Toast {
	for i := 0; i+1 < len(actions); i += 2 {
		identifier, label := actions[i], actions[i+1]
		toast.AddButton(label, identifier)
	}
	return toast
}

func buildToast(notification *Notification) *winrtnotification.Toast {
	// Without a sound, or with one that Windows does not have, the toast is silent.
	var sound *winrtnotification.Sound
	if notification.SoundNameVal != nil {
		if s, err := winrtnotification.ParseSound(*notification.SoundNameVal); err == nil {
			sound = &s
		}
	}

	duration := winrtnotification.DurationShort
	if t := notification.TimeoutVal; t.Kind == TimeoutNever || t.Kind == TimeoutMilliseconds && t.MS >= 25000 {
		duration = winrtnotification.DurationLong
	}

	appID := winrtnotification.PowershellAppID
	if notification.AppIDVal != nil {
		appID = *notification.AppIDVal
	}
	subtitle := ""
	if notification.SubtitleText != nil {
		subtitle = *notification.SubtitleText
	}

	toast := winrtnotification.New(appID).
		Title(notification.SummaryText).
		Text1(subtitle).
		Text2(notification.BodyText).
		Sound(sound).
		Duration(duration)

	// Critical stays on screen until it is dismissed. The other urgencies are the default scenario.
	if notification.UrgencyVal != nil && *notification.UrgencyVal == UrgencyCritical {
		toast.Scenario(winrtnotification.ScenarioReminder)
	}
	if notification.PathToImage != nil {
		toast.Image(*notification.PathToImage, "")
	}
	return toast
}

func closeReasonFromToast(reason *winrtnotification.ToastDismissalReason) CloseReason {
	if reason != nil {
		switch *reason {
		case winrtnotification.ToastDismissalReasonTimedOut:
			return CloseReasonExpired
		case winrtnotification.ToastDismissalReasonUserCanceled:
			return CloseReasonDismissed
		case winrtnotification.ToastDismissalReasonApplicationHidden:
			return CloseReasonCloseAction
		}
	}
	return CloseReasonOther
}

// toastHandle is the NotificationHandle of windows.rs.
type toastHandle struct {
	notification *Notification
	events       *events
}

// WaitForAction mirrors NotificationHandle::wait_for_action.
func (h *toastHandle) WaitForAction(invocationClosure func(string)) {
	if r, err := h.events.recv(); err == nil && r.Kind == NotificationResponseAction {
		invocationClosure(r.Value)
		return
	}
	invocationClosure("__closed")
}

// WaitForResponse mirrors NotificationHandle::wait_for_response.
func (h *toastHandle) WaitForResponse(handler func(NotificationResponse)) error {
	r, err := h.events.recv()
	if err != nil {
		return Error{Kind: ErrorKindMsg, Msg: "failed to get notification response: " + err.Error()}
	}
	handler(r)
	return nil
}

// OnClose mirrors NotificationHandle::on_close.
func (h *toastHandle) OnClose(handler func(CloseReason)) {
	for {
		r, err := h.events.recv()
		if err != nil {
			return
		}
		if r.Kind == NotificationResponseClosed {
			handler(r.Reason)
			return
		}
	}
}

// Close drops the handle. The toast stays on the screen, and what happens to it is not reported.
func (h *toastHandle) Close() {}
