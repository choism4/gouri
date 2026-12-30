// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"strings"
	"testing"
)

func TestChronoNaiveArguments(t *testing.T) {
	for _, tc := range []struct {
		kind, in, want string
		err            error
	}{
		{"NaiveDate", " 2000 - 2-29 ", "2000-02-29", nil},
		{"NaiveDate", "0000-2-29", "0000-02-29", nil},
		{"NaiveDate", "-1-2-3", "-0001-02-03", nil},
		{"NaiveDate", "+0010000-02-01", "+10000-02-01", nil},
		{"NaiveDate", "-262143-1-1", "-262143-01-01", nil},
		{"NaiveDate", "1900-2-29", "", errChronoRange},
		{"NaiveDate", "2023-02-29", "", errChronoRange},
		{"NaiveDate", "2024-01", "", errChronoShort},
		{"NaiveDate", "2024-3-5Z", "", errChronoLong},
		{"NaiveDate", "10000-1-1", "", errChronoInvalid},
		{"NaiveDate", "+262143-1-1", "", errChronoRange},
		{"NaiveDate", "-" + strings.Repeat("9", 80) + "-2-1", "", errChronoRange},
		{"NaiveTime", " 8: 3 ", "08:03:00", nil},
		{"NaiveTime", "23:59:60.5", "23:59:60.500", nil},
		{"NaiveTime", "0:0:0.12345678975", "00:00:00.123456789", nil},
		{"NaiveTime", "4:5:6.0000", "04:05:06", nil},
		{"NaiveTime", "00:00:00.0000001", "00:00:00.000000100", nil},
		{"NaiveTime", "12:60", "", errChronoRange},
		{"NaiveTime", "24:00", "", errChronoRange},
		{"NaiveTime", "12:34:61", "", errChronoLong},
		{"NaiveTime", "12:34:56.", "", errChronoLong},
		{"NaiveDateTime", "2024-2-29 T 4:5:6.1234", "2024-02-29T04:05:06.123400", nil},
		{"NaiveDateTime", "2023-2-28T23:59:60", "2023-02-28T23:59:60", nil},
		{"NaiveDateTime", "2024-01-02 01:02:03", "", errChronoInvalid},
		{"NaiveDateTime", "2024-01-02T01:02", "", errChronoShort},
		{"NaiveDateTime", "2024-01-02T01:02:61", "", errChronoRange},
		{"NaiveDateTime", "2024-01-02T01:02:03Z", "", errChronoLong},
	} {
		got, err := stringArgument(tc.in, tc.kind)
		if got != tc.want || err != tc.err {
			t.Errorf("%s %q got %q, %v, want %q, %v", tc.kind, tc.in, got, err, tc.want, tc.err)
		}
	}
	for kind, name := range map[string]string{"NaiveDate": "date", "NaiveTime": "time", "NaiveDateTime": "date and time"} {
		_, err := stringArgument(false, kind)
		if err == nil || err.Error() != "invalid type: boolean `false`, expected a formatted "+name+" string" {
			t.Errorf("%s: %v", kind, err)
		}
	}
}
