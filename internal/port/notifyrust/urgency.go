// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/urgency.rs.

package notifyrust

import (
	"fmt"
	"strings"
)

// Urgency mirrors notify_rust::Urgency.
type Urgency int

const (
	UrgencyLow      Urgency = 0
	UrgencyNormal   Urgency = 1
	UrgencyCritical Urgency = 2
)

// ParseUrgency mirrors impl FromStr for Urgency.
func ParseUrgency(s string) (Urgency, error) {
	switch strings.ToLower(s) {
	case "low", "lo":
		return UrgencyLow, nil
	case "normal", "medium":
		return UrgencyNormal, nil
	case "critical", "high", "hi":
		return UrgencyCritical, nil
	default:
		return UrgencyNormal, Error{Kind: ErrorKindConversion, Msg: fmt.Sprintf("invalid input %q", s)}
	}
}

// UrgencyFromU64 mirrors impl From<u64> for Urgency.
func UrgencyFromU64(v uint64) Urgency {
	switch {
	case v == 0:
		return UrgencyLow
	case v == 1:
		return UrgencyNormal
	default:
		return UrgencyCritical
	}
}

// UrgencyFromOption mirrors impl From<Option<u64>> for Urgency. A missing value is Normal.
func UrgencyFromOption(v *uint64) Urgency {
	if v == nil {
		return UrgencyNormal
	}
	return UrgencyFromU64(*v)
}
