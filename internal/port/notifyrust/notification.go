// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/notification.rs (subset used by
// tauri-plugin-notification 2.8.1).

// Package notifyrust translates the subset of notify-rust 4.19.1 used by
// tauri-plugin-notification 2.8.1.
package notifyrust

import (
	"os"
	"path/filepath"
)

// exeName is exe_name, which asks std::env::current_exe and not Tauri. Upstream panics where this
// is empty.
func exeName() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Base(exe)
}

// Notification mirrors notify_rust::Notification.
type Notification struct {
	Appname          string
	SummaryText      string
	SubtitleText     *string
	BodyText         string
	IconName         string
	Actions          []string // flat [id, label, id, label, ...]
	SoundNameVal     *string
	PathToImage      *string
	ReplyPlaceholder *string
	CloseButtonLabel *string
	ActionsLabel     *string
	AppIDVal         *string
	UrgencyVal       *Urgency
	TimeoutVal       Timeout
	IDVal            *uint32
}

// New mirrors Notification::new / Default::default.
func New() *Notification {
	return &Notification{
		Appname:    exeName(),
		TimeoutVal: Timeout{Kind: TimeoutDefault},
	}
}

func (n *Notification) AppName(appname string) *Notification {
	n.Appname = appname
	return n
}

func (n *Notification) Summary(summary string) *Notification {
	n.SummaryText = summary
	return n
}

func (n *Notification) Subtitle(subtitle string) *Notification {
	s := subtitle
	n.SubtitleText = &s
	return n
}

func (n *Notification) Body(body string) *Notification {
	n.BodyText = body
	return n
}

func (n *Notification) Icon(icon string) *Notification {
	n.IconName = icon
	return n
}

func (n *Notification) AutoIcon() *Notification {
	n.IconName = exeName()
	return n
}

func (n *Notification) SoundName(name string) *Notification {
	s := name
	n.SoundNameVal = &s
	return n
}

func (n *Notification) ImagePath(path string) *Notification {
	s := path
	n.PathToImage = &s
	return n
}

func (n *Notification) Action(id, label string) *Notification {
	n.Actions = append(n.Actions, id, label)
	return n
}

func (n *Notification) AppID(appID string) *Notification {
	s := appID
	n.AppIDVal = &s
	return n
}

func (n *Notification) Timeout(t Timeout) *Notification {
	n.TimeoutVal = t
	return n
}

func (n *Notification) Urgency(u Urgency) *Notification {
	n.UrgencyVal = &u
	return n
}

// Reply mirrors Notification::reply (macOS).
func (n *Notification) Reply(placeholder string) *Notification {
	n.ReplyPlaceholder = &placeholder
	return n
}

// SetActions mirrors the deprecated Notification::actions.
func (n *Notification) SetActions(actions []string) *Notification {
	n.Actions = actions
	return n
}

// ID mirrors Notification::id.
func (n *Notification) ID(id uint32) *Notification {
	n.IDVal = &id
	return n
}

// Finalize is a clone. The optional fields are never written through, so they are shared.
func (n *Notification) Finalize() *Notification {
	cp := *n
	if n.Actions != nil {
		cp.Actions = append([]string(nil), n.Actions...)
	}
	return &cp
}

// Show mirrors Notification::show. On macOS nothing is shown before the handle is used or closed.
func (n *Notification) Show() (*NotificationHandle, error) {
	return showNotification(n)
}
