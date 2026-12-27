// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"fmt"
	"strings"
	"time"
)

// Clock and Timestamp use the Display format of the time crate.
func Clock(hour, minute, second, micros int) string {
	fraction := strings.TrimRight(fmt.Sprintf("%06d", micros), "0")
	if fraction == "" {
		fraction = "0"
	}
	return fmt.Sprintf("%d:%02d:%02d.%s", hour, minute, second, fraction)
}

func Timestamp(t time.Time, offset bool) string {
	if offset {
		t = t.UTC()
	}
	text := t.Format("2006-01-02") + " " + Clock(t.Hour(), t.Minute(), t.Second(), t.Nanosecond()/1000)
	if offset {
		text += " +00:00:00"
	}
	return text
}
