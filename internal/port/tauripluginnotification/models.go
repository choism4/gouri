// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/models.rs.

package tauripluginnotification

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
)

// PermissionState mirrors tauri::plugin::PermissionState.
type PermissionState string

const (
	PermissionStateGranted             PermissionState = "granted"
	PermissionStateDenied              PermissionState = "denied"
	PermissionStatePrompt              PermissionState = "prompt"
	PermissionStatePromptWithRationale PermissionState = "prompt-with-rationale"
)

// Attachment mirrors crate::Attachment.
type Attachment struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// ScheduleInterval mirrors crate::ScheduleInterval.
type ScheduleInterval struct {
	Year    *uint8 `json:"year,omitempty"`
	Month   *uint8 `json:"month,omitempty"`
	Day     *uint8 `json:"day,omitempty"`
	Weekday *uint8 `json:"weekday,omitempty"`
	Hour    *uint8 `json:"hour,omitempty"`
	Minute  *uint8 `json:"minute,omitempty"`
	Second  *uint8 `json:"second,omitempty"`
}

// ScheduleEvery mirrors crate::ScheduleEvery.
type ScheduleEvery string

const (
	ScheduleEveryYear     ScheduleEvery = "year"
	ScheduleEveryMonth    ScheduleEvery = "month"
	ScheduleEveryTwoWeeks ScheduleEvery = "twoWeeks"
	ScheduleEveryWeek     ScheduleEvery = "week"
	ScheduleEveryDay      ScheduleEvery = "day"
	ScheduleEveryHour     ScheduleEvery = "hour"
	ScheduleEveryMinute   ScheduleEvery = "minute"
	ScheduleEverySecond   ScheduleEvery = "second"
)

func (s *ScheduleEvery) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch strings.ToLower(raw) {
	case "year":
		*s = ScheduleEveryYear
	case "month":
		*s = ScheduleEveryMonth
	case "twoweeks":
		*s = ScheduleEveryTwoWeeks
	case "week":
		*s = ScheduleEveryWeek
	case "day":
		*s = ScheduleEveryDay
	case "hour":
		*s = ScheduleEveryHour
	case "minute":
		*s = ScheduleEveryMinute
	case "second":
		*s = ScheduleEverySecond
	default:
		return fmt.Errorf("unknown every kind '%s'", raw)
	}
	return nil
}

// Schedule mirrors crate::Schedule (externally tagged serde enum).
type Schedule struct {
	At       *ScheduleAt       `json:"at,omitempty"`
	Interval *ScheduleByFields `json:"interval,omitempty"`
	Every    *ScheduleByEvery  `json:"every,omitempty"`
}

// ScheduleAt mirrors Schedule::At.
type ScheduleAt struct {
	Date           string `json:"date"`
	Repeating      bool   `json:"repeating,omitempty"`
	AllowWhileIdle bool   `json:"allowWhileIdle,omitempty"`
}

// ScheduleByFields mirrors Schedule::Interval.
type ScheduleByFields struct {
	Interval       ScheduleInterval `json:"interval"`
	AllowWhileIdle bool             `json:"allowWhileIdle,omitempty"`
}

// ScheduleByEvery mirrors Schedule::Every.
type ScheduleByEvery struct {
	Interval       ScheduleEvery `json:"interval"`
	Count          uint8         `json:"count"`
	AllowWhileIdle bool          `json:"allowWhileIdle,omitempty"`
}

// NotificationData mirrors crate::NotificationData.
type NotificationData struct {
	ID                   int32          `json:"id"`
	ChannelID            *string        `json:"channelId,omitempty"`
	Title                *string        `json:"title,omitempty"`
	Body                 *string        `json:"body,omitempty"`
	Schedule             *Schedule      `json:"schedule,omitempty"`
	LargeBody            *string        `json:"largeBody,omitempty"`
	Summary              *string        `json:"summary,omitempty"`
	ActionTypeID         *string        `json:"actionTypeId,omitempty"`
	Group                *string        `json:"group,omitempty"`
	GroupSummary         bool           `json:"groupSummary"`
	Sound                *string        `json:"sound,omitempty"`
	InboxLines           []string       `json:"inboxLines"`
	Icon                 *string        `json:"icon,omitempty"`
	LargeIcon            *string        `json:"largeIcon,omitempty"`
	IconColor            *string        `json:"iconColor,omitempty"`
	Attachments          []Attachment   `json:"attachments"`
	Extra                map[string]any `json:"extra"`
	Ongoing              bool           `json:"ongoing"`
	AutoCancel           bool           `json:"autoCancel"`
	Silent               bool           `json:"silent"`
	When                 *int64         `json:"when,omitempty"`
	UsesChronometer      bool           `json:"usesChronometer"`
	ChronometerCountDown bool           `json:"chronometerCountDown"`
}

func defaultID() int32 {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return int32(binary.LittleEndian.Uint32(b[:]))
}

// DefaultNotificationData mirrors Default::default for NotificationData.
func DefaultNotificationData() NotificationData {
	return NotificationData{
		ID:          defaultID(),
		InboxLines:  []string{},
		Attachments: []Attachment{},
		Extra:       map[string]any{},
	}
}

func (n *NotificationData) UnmarshalJSON(data []byte) error {
	type alias NotificationData
	raw := alias(DefaultNotificationData())
	raw.ID = 0
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if _, hasID := probe["id"]; !hasID {
		raw.ID = defaultID()
	}
	if raw.InboxLines == nil {
		raw.InboxLines = []string{}
	}
	if raw.Attachments == nil {
		raw.Attachments = []Attachment{}
	}
	if raw.Extra == nil {
		raw.Extra = map[string]any{}
	}
	*n = NotificationData(raw)
	return nil
}

// PendingNotification mirrors crate::PendingNotification.
type PendingNotification struct {
	ID       int32    `json:"id"`
	Title    *string  `json:"title,omitempty"`
	Body     *string  `json:"body,omitempty"`
	Schedule Schedule `json:"schedule"`
}

// ActiveNotification mirrors crate::ActiveNotification.
type ActiveNotification struct {
	ID           int32             `json:"id"`
	Tag          *string           `json:"tag,omitempty"`
	Title        *string           `json:"title,omitempty"`
	Body         *string           `json:"body,omitempty"`
	Group        *string           `json:"group,omitempty"`
	GroupSummary bool              `json:"groupSummary"`
	Data         map[string]string `json:"data"`
	Extra        map[string]any    `json:"extra"`
	Attachments  []Attachment      `json:"attachments"`
	ActionTypeID *string           `json:"actionTypeId,omitempty"`
	Schedule     *Schedule         `json:"schedule,omitempty"`
	Sound        *string           `json:"sound,omitempty"`
}

// ActionType mirrors crate::ActionType.
type ActionType struct {
	ID                            string   `json:"id"`
	Actions                       []Action `json:"actions"`
	HiddenPreviewsBodyPlaceholder *string  `json:"hiddenPreviewsBodyPlaceholder,omitempty"`
	CustomDismissAction           bool     `json:"customDismissAction"`
	AllowInCarPlay                bool     `json:"allowInCarPlay"`
	HiddenPreviewsShowTitle       bool     `json:"hiddenPreviewsShowTitle"`
	HiddenPreviewsShowSubtitle    bool     `json:"hiddenPreviewsShowSubtitle"`
}

func (a *ActionType) UnmarshalJSON(data []byte) error {
	type alias ActionType
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.ID == "" {
		return fmt.Errorf("missing field `id`")
	}
	if raw.Actions == nil {
		raw.Actions = []Action{}
	}
	*a = ActionType(raw)
	return nil
}

// Action mirrors crate::Action.
type Action struct {
	ID                     string  `json:"id"`
	Title                  string  `json:"title"`
	RequiresAuthentication bool    `json:"requiresAuthentication"`
	Foreground             bool    `json:"foreground"`
	Destructive            bool    `json:"destructive"`
	Input                  bool    `json:"input"`
	InputButtonTitle       *string `json:"inputButtonTitle,omitempty"`
	InputPlaceholder       *string `json:"inputPlaceholder,omitempty"`
}

func (a *Action) UnmarshalJSON(data []byte) error {
	type alias Action
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.ID == "" {
		return fmt.Errorf("missing field `id`")
	}
	if raw.Title == "" {
		return fmt.Errorf("missing field `title`")
	}
	*a = Action(raw)
	return nil
}

// ActionPerformed mirrors crate::ActionPerformed.
type ActionPerformed struct {
	ActionID     string              `json:"actionId"`
	InputValue   *string             `json:"inputValue"`
	Notification *ActiveNotification `json:"notification"`
}

// UnmarshalJSON mirrors lenient_notification in src/models.rs: an unreadable
// notification payload still reports the action with Notification == nil.
func (a *ActionPerformed) UnmarshalJSON(data []byte) error {
	var raw struct {
		ActionID     string          `json:"actionId"`
		InputValue   *string         `json:"inputValue"`
		Notification json.RawMessage `json:"notification"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	a.ActionID = raw.ActionID
	a.InputValue = raw.InputValue
	a.Notification = nil
	if len(raw.Notification) > 0 && string(raw.Notification) != "null" {
		var active ActiveNotification
		if err := json.Unmarshal(raw.Notification, &active); err == nil {
			a.Notification = &active
		}
	}
	return nil
}
