// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/event/event_name.rs.
//
// Upstream quirks preserved verbatim:
// - Empty string "" is a valid event name (all() over empty iterator is true).
// - Character check uses Unicode alphanumeric (letters/numbers) plus '-', '/', ':', '_'.
// - Deserialize error text differs from Error::IllegalEventName Display text.

package event

import (
	"errors"
	"sort"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	tauri "github.com/choism4/gouri/internal/port/tauri/taurierr"
)

// ErrInvalidEventNameDeserialize is the exact serde::de::Error::custom message
// returned by EventName's Deserialize impl.
var ErrInvalidEventNameDeserialize = errors.New("Event name must include only alphanumeric characters, `-`, `/`, `:` and `_`.")

// IsEventNameValid mirrors src/event/event_name.rs::is_event_name_valid.
func IsEventNameValid(event string) bool {
	for _, r := range event {
		if !isRustAlphanumeric(r) && r != '-' && r != '/' && r != ':' && r != '_' {
			return false
		}
	}
	return true
}

// isRustAlphanumeric matches Rust's char::is_alphanumeric() exactly across all
// 1,112,064 Unicode scalar values using the generated rustAlnumRanges table.
func isRustAlphanumeric(r rune) bool {
	if r < 0x80 {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
	}
	i := sort.Search(len(rustAlnumRanges), func(i int) bool {
		return rustAlnumRanges[i][1] >= r
	})
	return i < len(rustAlnumRanges) && r >= rustAlnumRanges[i][0]
}

// EventName mirrors tauri::event::EventName<String>.
type EventName string

// NewEventName mirrors EventName::new.
func NewEventName(s string) (EventName, error) {
	if !IsEventNameValid(s) {
		return "", tauri.NewIllegalEventNameError(s)
	}
	return EventName(s), nil
}

// EventNameFromStatic mirrors EventName::from_str (unchecked compile-time helper).
func EventNameFromStatic(s string) EventName {
	return EventName(s)
}

// AsStr mirrors EventName::as_str.
func (e EventName) AsStr() string {
	return string(e)
}

// String implements fmt.Stringer / Display.
func (e EventName) String() string {
	return string(e)
}

// UnmarshalJSON mirrors Deserialize for EventName. Rejects null and non-strings
// (keeping empty string "" valid and distinct from null).
func (e *EventName) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	var s string
	if err := ipc.DecodeValue(v, &s); err != nil {
		return err
	}
	if !IsEventNameValid(s) {
		return ErrInvalidEventNameDeserialize
	}
	*e = EventName(s)
	return nil
}

// MarshalJSON serializes EventName as a JSON string without HTML escaping.
func (e EventName) MarshalJSON() ([]byte, error) {
	return []byte(serdejson.Quote(string(e))), nil
}
