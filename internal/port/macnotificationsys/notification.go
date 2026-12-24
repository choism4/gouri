// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from mac-notification-sys 0.6.16, src/notification.rs.

package macnotificationsys

import (
	"strconv"
	"strings"
)

// MainButtonKind mirrors mac_notification_sys::MainButton variants.
type MainButtonKind int

const (
	MainButtonSingleAction MainButtonKind = iota
	MainButtonDropdownActions
	MainButtonResponse
)

// MainButton mirrors mac_notification_sys::MainButton.
type MainButton struct {
	Kind    MainButtonKind
	Label   string
	Actions []string
}

// SingleAction constructs MainButton::SingleAction.
func SingleAction(label string) MainButton {
	return MainButton{Kind: MainButtonSingleAction, Label: label}
}

// DropdownActions constructs MainButton::DropdownActions.
func DropdownActions(label string, actions []string) MainButton {
	return MainButton{Kind: MainButtonDropdownActions, Label: label, Actions: actions}
}

// ResponseButton constructs MainButton::Response.
func ResponseButton(placeholder string) MainButton {
	return MainButton{Kind: MainButtonResponse, Label: placeholder}
}

// Sound mirrors mac_notification_sys::Sound.
type Sound struct {
	Default bool
	Custom  string
}

// DefaultSound returns Sound::Default.
func DefaultSound() Sound {
	return Sound{Default: true}
}

// CustomSound returns Sound::Custom(name).
func CustomSound(name string) Sound {
	return Sound{Custom: name}
}

// Notification mirrors mac_notification_sys::Notification.
type Notification struct {
	TitleText    string
	SubtitleText *string
	MessageText  string
	MainBtn      *MainButton
	CloseBtn     *string
	AppIcon      *string
	ContentImg   *string
	DeliveryUnix *float64
	SoundOpt     *Sound
	Async        *bool
	WaitClick    bool
}

// NewNotification mirrors Notification::new / Default::default.
func NewNotification() *Notification {
	return &Notification{}
}

func (n *Notification) Title(title string) *Notification {
	n.TitleText = title
	return n
}

func (n *Notification) Subtitle(subtitle string) *Notification {
	s := subtitle
	n.SubtitleText = &s
	return n
}

func (n *Notification) MaybeSubtitle(subtitle *string) *Notification {
	n.SubtitleText = subtitle
	return n
}

func (n *Notification) Message(message string) *Notification {
	n.MessageText = message
	return n
}

func (n *Notification) MainButton(btn MainButton) *Notification {
	b := btn
	n.MainBtn = &b
	return n
}

func (n *Notification) CloseButton(label string) *Notification {
	s := label
	n.CloseBtn = &s
	return n
}

func (n *Notification) AppIconPath(path string) *Notification {
	s := path
	n.AppIcon = &s
	return n
}

func (n *Notification) ContentImage(path string) *Notification {
	s := path
	n.ContentImg = &s
	return n
}

func (n *Notification) DeliveryDate(unix float64) *Notification {
	v := unix
	n.DeliveryUnix = &v
	return n
}

func (n *Notification) DefaultSound() *Notification {
	s := DefaultSound()
	n.SoundOpt = &s
	return n
}

func (n *Notification) Sound(name string) *Notification {
	s := CustomSound(name)
	n.SoundOpt = &s
	return n
}

func (n *Notification) MaybeSound(name *string) *Notification {
	if name == nil {
		n.SoundOpt = nil
	} else {
		s := CustomSound(*name)
		n.SoundOpt = &s
	}
	return n
}

func (n *Notification) Asynchronous(async bool) *Notification {
	v := async
	n.Async = &v
	return n
}

func (n *Notification) WaitForClick(click bool) *Notification {
	n.WaitClick = click
	return n
}

// toDictionaryMap mirrors Notification::to_dictionary.
func (n *Notification) toDictionaryMap() map[string]string {
	var mainButtonLabel string
	var actions []string
	var isResponse bool
	if n.MainBtn != nil {
		switch n.MainBtn.Kind {
		case MainButtonSingleAction:
			mainButtonLabel = n.MainBtn.Label
		case MainButtonDropdownActions:
			mainButtonLabel = n.MainBtn.Label
			actions = n.MainBtn.Actions
		case MainButtonResponse:
			mainButtonLabel = n.MainBtn.Label
			isResponse = true
		}
	}

	sound := ""
	if n.SoundOpt != nil {
		if n.SoundOpt.Default {
			sound = "NSUserNotificationDefaultSoundName"
		} else {
			sound = n.SoundOpt.Custom
		}
	}

	closeLabel := ""
	if n.CloseBtn != nil {
		closeLabel = *n.CloseBtn
	}
	appIcon := ""
	if n.AppIcon != nil {
		appIcon = *n.AppIcon
	}
	contentImage := ""
	if n.ContentImg != nil {
		contentImage = *n.ContentImg
	}
	response := ""
	if isResponse {
		response = "yes"
	}
	deliveryDate := ""
	if n.DeliveryUnix != nil {
		deliveryDate = strconv.FormatFloat(*n.DeliveryUnix, 'f', -1, 64)
	}
	asyncStr := "no"
	if n.Async != nil && *n.Async {
		asyncStr = "yes"
	}
	clickStr := "no"
	if n.WaitClick {
		clickStr = "yes"
	}

	return map[string]string{
		"mainButtonLabel":  mainButtonLabel,
		"actions":          strings.Join(actions, ","),
		"closeButtonLabel": closeLabel,
		"appIcon":          appIcon,
		"contentImage":     contentImage,
		"response":         response,
		"deliveryDate":     deliveryDate,
		"asynchronous":     asyncStr,
		"sound":            sound,
		"click":            clickStr,
	}
}

// needsResponse mirrors Notification::needs_response.
func (n *Notification) needsResponse() bool {
	if n.Async != nil && *n.Async {
		return false
	}
	return n.MainBtn != nil || n.CloseBtn != nil || n.WaitClick
}

// Send mirrors Notification::send.
func (n *Notification) Send() (NotificationResponse, error) {
	return SendNotification(n.TitleText, n.SubtitleText, n.MessageText, n)
}

// NotificationResponseKind mirrors mac_notification_sys::NotificationResponse variants.
type NotificationResponseKind int

const (
	ResponseNone NotificationResponseKind = iota
	ResponseActionButton
	ResponseCloseButton
	ResponseClick
	ResponseReply
)

// NotificationResponse mirrors mac_notification_sys::NotificationResponse.
type NotificationResponse struct {
	Kind    NotificationResponseKind
	Content string
}

// AsActionButton mirrors NotificationResponse::as_action_button.
func (r NotificationResponse) AsActionButton() (string, bool) {
	if r.Kind == ResponseActionButton {
		return r.Content, true
	}
	return "", false
}

// AsCloseButton mirrors NotificationResponse::as_close_button.
func (r NotificationResponse) AsCloseButton() (string, bool) {
	if r.Kind == ResponseCloseButton {
		return r.Content, true
	}
	return "", false
}

// AsReply mirrors NotificationResponse::as_reply.
func (r NotificationResponse) AsReply() (string, bool) {
	if r.Kind == ResponseReply {
		return r.Content, true
	}
	return "", false
}

// HasContent mirrors NotificationResponse::has_content.
func (r NotificationResponse) HasContent() bool {
	if _, ok := r.AsActionButton(); ok {
		return true
	}
	if _, ok := r.AsCloseButton(); ok {
		return true
	}
	if _, ok := r.AsReply(); ok {
		return true
	}
	return false
}
