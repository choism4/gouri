// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/models.rs. The fields are exported, so the
// getters and the builders of upstream, which only read and set them, are left out.

package tauripluginnotification

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/url"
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
	ID  string        `json:"id"`
	URL AttachmentURL `json:"url"`
}

func (a *Attachment) UnmarshalJSON(data []byte) error {
	var out Attachment
	if err := decodeStruct(data, "Attachment", &out); err != nil {
		return err
	}
	*a = out
	return nil
}

// AttachmentURL is a Url with its serde implementation.
type AttachmentURL struct{ *url.URL }

func (u AttachmentURL) MarshalJSON() ([]byte, error) {
	if u.URL == nil {
		return nil, errors.New("attachment without a URL")
	}
	return []byte(serdejson.Quote(u.String())), nil
}

func (u *AttachmentURL) UnmarshalJSON(data []byte) error {
	s, err := decodeString(data, "a string representing an URL")
	if err != nil {
		return err
	}
	parsed, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("%w: %s", err, ipc.DebugString(s))
	}
	u.URL = parsed
	return nil
}

func decodeString(data []byte, expected string) (string, error) {
	v, err := serdejson.Parse(data)
	if err != nil {
		return "", err
	}
	s, ok := v.(string)
	if !ok {
		return "", ipc.InvalidType(v, expected)
	}
	return s, nil
}

// ScheduleInterval mirrors crate::ScheduleInterval.
type ScheduleInterval struct {
	Year    *uint8 `json:"year"`
	Month   *uint8 `json:"month"`
	Day     *uint8 `json:"day"`
	Weekday *uint8 `json:"weekday"`
	Hour    *uint8 `json:"hour"`
	Minute  *uint8 `json:"minute"`
	Second  *uint8 `json:"second"`
}

func (s *ScheduleInterval) UnmarshalJSON(data []byte) error {
	var out ScheduleInterval
	if err := decodeStruct(data, "ScheduleInterval", &out); err != nil {
		return err
	}
	*s = out
	return nil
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
	raw, err := decodeString(data, "a string")
	if err != nil {
		return err
	}
	lower := strings.ToLower(raw)
	for _, every := range []ScheduleEvery{
		ScheduleEveryYear, ScheduleEveryMonth, ScheduleEveryTwoWeeks, ScheduleEveryWeek,
		ScheduleEveryDay, ScheduleEveryHour, ScheduleEveryMinute, ScheduleEverySecond,
	} {
		if lower == strings.ToLower(string(every)) {
			*s = every
			return nil
		}
	}
	return fmt.Errorf("unknown every kind '%s'", raw)
}

// Schedule mirrors crate::Schedule. Exactly one field is set.
type Schedule struct {
	At       *ScheduleAt
	Interval *ScheduleByFields
	Every    *ScheduleByEvery
}

// ScheduleAt mirrors Schedule::At.
type ScheduleAt struct {
	Date           ScheduleDate `json:"date"`
	Repeating      bool         `json:"repeating" serde:"default"`
	AllowWhileIdle bool         `json:"allowWhileIdle" serde:"default"`
}

// ScheduleByFields mirrors Schedule::Interval.
type ScheduleByFields struct {
	Interval       ScheduleInterval `json:"interval"`
	AllowWhileIdle bool             `json:"allowWhileIdle" serde:"default"`
}

// ScheduleByEvery mirrors Schedule::Every.
type ScheduleByEvery struct {
	Interval       ScheduleEvery `json:"interval"`
	Count          uint8         `json:"count"`
	AllowWhileIdle bool          `json:"allowWhileIdle" serde:"default"`
}

func (s Schedule) MarshalJSON() ([]byte, error) {
	var variant string
	var content any
	switch {
	case s.At != nil:
		variant, content = "at", s.At
	case s.Interval != nil:
		variant, content = "interval", s.Interval
	case s.Every != nil:
		variant, content = "every", s.Every
	default:
		return nil, errors.New("schedule without a variant")
	}
	text, err := serdejson.Marshal(map[string]any{variant: content})
	return []byte(text), err
}

func (s *Schedule) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	variant, content, err := decodeVariant(v, "at", "interval", "every")
	if err != nil {
		return err
	}
	var out Schedule
	var fields any
	switch variant {
	case "at":
		out.At = new(ScheduleAt)
		fields = out.At
	case "interval":
		out.Interval = new(ScheduleByFields)
		fields = out.Interval
	default:
		out.Every = new(ScheduleByEvery)
		fields = out.Every
	}
	if err := decodeStructValue(content, "", fields); err != nil {
		return err
	}
	*s = out
	return nil
}

// ScheduleDate is an OffsetDateTime, written with the module iso8601 of src/models.rs.
type ScheduleDate struct{ time.Time }

func (d ScheduleDate) MarshalJSON() ([]byte, error) {
	text, err := formatISO8601(d.Time)
	return []byte(serdejson.Quote(text)), err
}

func (d *ScheduleDate) UnmarshalJSON(data []byte) error {
	s, err := decodeString(data, "an ISO 8601-formatted `OffsetDateTime`")
	if err != nil {
		return err
	}
	t, err := parseISO8601(s)
	if err != nil {
		return err
	}
	d.Time = t
	return nil
}

// NotificationData mirrors crate::NotificationData.
type NotificationData struct {
	ID                   int32          `json:"id" serde:"default"`
	ChannelID            *string        `json:"channelId"`
	Title                *string        `json:"title"`
	Body                 *string        `json:"body"`
	Schedule             *Schedule      `json:"schedule"`
	LargeBody            *string        `json:"largeBody"`
	Summary              *string        `json:"summary"`
	ActionTypeID         *string        `json:"actionTypeId"`
	Group                *string        `json:"group"`
	GroupSummary         bool           `json:"groupSummary" serde:"default"`
	Sound                *string        `json:"sound"`
	InboxLines           []string       `json:"inboxLines" serde:"default"`
	Icon                 *string        `json:"icon"`
	LargeIcon            *string        `json:"largeIcon"`
	IconColor            *string        `json:"iconColor"`
	Attachments          []Attachment   `json:"attachments" serde:"default"`
	Extra                map[string]any `json:"extra" serde:"default"`
	Ongoing              bool           `json:"ongoing" serde:"default"`
	AutoCancel           bool           `json:"autoCancel" serde:"default"`
	Silent               bool           `json:"silent" serde:"default"`
	When                 *int64         `json:"when"`
	UsesChronometer      bool           `json:"usesChronometer" serde:"default"`
	ChronometerCountDown bool           `json:"chronometerCountDown" serde:"default"`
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

// The original NotificationData ends at silent. Serde ignores newer
// keys, even when their values would be invalid on 2.8 and later.
type originalNotificationData NotificationData

func (n *originalNotificationData) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	out := DefaultNotificationData()
	const fieldsThroughSilent = 20
	if err := decodeStructFields(v, "NotificationData", &out, fieldsThroughSilent); err != nil {
		return err
	}
	*n = originalNotificationData(out)
	return nil
}

func (n *NotificationData) UnmarshalJSON(data []byte) error {
	out := DefaultNotificationData()
	if err := decodeStruct(data, "NotificationData", &out); err != nil {
		return err
	}
	*n = out
	return nil
}

// PendingNotification mirrors crate::PendingNotification.
type PendingNotification struct {
	ID       int32    `json:"id"`
	Title    *string  `json:"title"`
	Body     *string  `json:"body"`
	Schedule Schedule `json:"schedule"`
}

func (n *PendingNotification) UnmarshalJSON(data []byte) error {
	var out PendingNotification
	if err := decodeStruct(data, "PendingNotification", &out); err != nil {
		return err
	}
	*n = out
	return nil
}

// ActiveNotification mirrors crate::ActiveNotification.
type ActiveNotification struct {
	ID           int32             `json:"id"`
	Tag          *string           `json:"tag"`
	Title        *string           `json:"title"`
	Body         *string           `json:"body"`
	Group        *string           `json:"group"`
	GroupSummary bool              `json:"groupSummary" serde:"default"`
	Data         map[string]string `json:"data" serde:"default"`
	Extra        map[string]any    `json:"extra" serde:"default"`
	Attachments  []Attachment      `json:"attachments" serde:"default"`
	ActionTypeID *string           `json:"actionTypeId"`
	Schedule     *Schedule         `json:"schedule"`
	Sound        *string           `json:"sound"`
}

func (n *ActiveNotification) UnmarshalJSON(data []byte) error {
	out := ActiveNotification{Data: map[string]string{}, Extra: map[string]any{}, Attachments: []Attachment{}}
	if err := decodeStruct(data, "ActiveNotification", &out); err != nil {
		return err
	}
	*n = out
	return nil
}

// ActionType mirrors crate::ActionType.
type ActionType struct {
	ID                            string   `json:"id"`
	Actions                       []Action `json:"actions" serde:"default"`
	HiddenPreviewsBodyPlaceholder *string  `json:"hiddenPreviewsBodyPlaceholder"`
	CustomDismissAction           bool     `json:"customDismissAction" serde:"default"`
	AllowInCarPlay                bool     `json:"allowInCarPlay" serde:"default"`
	HiddenPreviewsShowTitle       bool     `json:"hiddenPreviewsShowTitle" serde:"default"`
	HiddenPreviewsShowSubtitle    bool     `json:"hiddenPreviewsShowSubtitle" serde:"default"`
}

func (a *ActionType) UnmarshalJSON(data []byte) error {
	out := ActionType{Actions: []Action{}}
	if err := decodeStruct(data, "ActionType", &out); err != nil {
		return err
	}
	*a = out
	return nil
}

// Action mirrors crate::Action.
type Action struct {
	ID                     string  `json:"id"`
	Title                  string  `json:"title"`
	RequiresAuthentication bool    `json:"requiresAuthentication" serde:"default"`
	Foreground             bool    `json:"foreground" serde:"default"`
	Destructive            bool    `json:"destructive" serde:"default"`
	Input                  bool    `json:"input" serde:"default"`
	InputButtonTitle       *string `json:"inputButtonTitle"`
	InputPlaceholder       *string `json:"inputPlaceholder"`
}

func (a *Action) UnmarshalJSON(data []byte) error {
	var out Action
	if err := decodeStruct(data, "Action", &out); err != nil {
		return err
	}
	*a = out
	return nil
}

// ActionPerformed mirrors crate::ActionPerformed.
type ActionPerformed struct {
	ActionID     string              `json:"actionId"`
	InputValue   *string             `json:"inputValue"`
	Notification *ActiveNotification `json:"notification"`
}

func (a *ActionPerformed) UnmarshalJSON(data []byte) error {
	var out struct {
		ActionID     string              `json:"actionId"`
		InputValue   *string             `json:"inputValue"`
		Notification lenientNotification `json:"notification" serde:"default"`
	}
	if err := decodeStruct(data, "ActionPerformed", &out); err != nil {
		return err
	}
	*a = ActionPerformed{out.ActionID, out.InputValue, out.Notification.ActiveNotification}
	return nil
}

// lenientNotification is lenient_notification: a notification that cannot be read is missing, and the
// action is still reported.
type lenientNotification struct{ *ActiveNotification }

func (l *lenientNotification) UnmarshalJSON(data []byte) error {
	var active ActiveNotification
	if active.UnmarshalJSON(data) == nil {
		l.ActiveNotification = &active
	}
	return nil
}
