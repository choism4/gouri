// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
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

func TestChronoDateTimeArguments(t *testing.T) {
	for _, tc := range []struct {
		kind, in, want string
		err            error
	}{
		{"DateTimeUtc", "2024-03-01 00:45:56+0900", "2024-02-29T15:45:56Z", nil},
		{"DateTimeUtc", "2024-01-01T0:3:4.9+05:45", "2023-12-31T18:18:04.900Z", nil},
		{"DateTimeUtc", "1969-12-31T23:59:59.90000000-03:30", "1970-01-01T03:29:59.900Z", nil},
		{"DateTimeUtc", "2017-01-01T08:59:60.6+09:00", "2016-12-31T23:59:60.600Z", nil},
		{"DateTimeUtc", "0000-01-01T00:00:00+03:00", "-0001-12-31T21:00:00Z", nil},
		{"DateTimeUtc", "+010000-01-01T00:00:00+01:00", "9999-12-31T23:00:00Z", nil},
		{"DateTimeFixedOffset", "2024-3-1t4:5:6 utc", "2024-03-01T04:05:06Z", nil},
		{"DateTimeFixedOffset", "2024-03-01T12:34:56-00:00", "2024-03-01T12:34:56Z", nil},
		{"DateTimeFixedOffset", "2024-03-01T12:34:56−03:30", "2024-03-01T12:34:56-03:30", nil},
		{"DateTimeFixedOffset", "2024-03-01T12:34:56.1234567890+02 30", "2024-03-01T12:34:56.123456789+02:30", nil},
		{"DateTimeUtc", "2024-01-01T01:02:03", "", errChronoShort},
		{"DateTimeUtc", "2024-01-01T01:02:03+01", "", errChronoShort},
		{"DateTimeUtc", "2024-01-01T01:02:03+24:00", "", errChronoRange},
		{"DateTimeUtc", "2024-01-01T01:02:03+03:60", "", errChronoRange},
		{"DateTimeLocal", "2024-01-01T01:02:03+03:00:00", "", errChronoLong},
		{"DateTimeFixedOffset", "2024-01-01T01:02:03+1:00", "", errChronoInvalid},
		{"DateTimeFixedOffset", "2024-01-01T01:02Z", "", errChronoInvalid},
		{"DateTimeFixedOffset", "-262143-01-01T00:00:00+01:00", "", errChronoRange},
	} {
		got, err := stringArgument(tc.in, tc.kind)
		if got != tc.want || err != tc.err {
			t.Errorf("%s %q got %q, %v, want %q, %v", tc.kind, tc.in, got, err, tc.want, tc.err)
		}
	}
	if _, err := stringArgument(false, "DateTimeLocal"); err == nil || err.Error() != "invalid type: boolean `false`, expected an RFC 3339 formatted date and time string" {
		t.Fatal(err)
	}
}

func TestChronoUnixTimestamp(t *testing.T) {
	lo := time.Date(-262143, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	hi := time.Date(262143, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	for unit, scale := range map[string]int64{"seconds": 1, "milliseconds": 1000, "microseconds": 1000000, "nanoseconds": 1000000000} {
		for _, prefix := range []string{"", "naive_"} {
			hint := prefix + "ts_" + unit
			expected := "a unix timestamp"
			if prefix == "" {
				expected += " in " + unit
			}
			var n int64
			for _, bad := range []any{true, "17", nil, 1.5} {
				err := DecodeValueWithInteger(bad, &n, hint)
				if err == nil || !strings.HasSuffix(err.Error(), ", expected "+expected) {
					t.Fatalf("%s %v: %v", hint, bad, err)
				}
			}
			values := []int64{-1, 0, 1, 1582804800 * scale}
			if unit == "nanoseconds" {
				values = append(values, math.MinInt64, math.MaxInt64)
			} else {
				values = append(values, lo*scale, hi*scale-1)
				for _, bad := range []int64{lo*scale - 1, hi * scale} {
					err := DecodeValueWithInteger(bad, &n, hint)
					if err == nil || err.Error() != fmt.Sprintf("value is not a legal timestamp: %d", bad) {
						t.Errorf("%s %d: %v", hint, bad, err)
					}
				}
			}
			for _, v := range values {
				err := DecodeValueWithInteger(v, &n, hint)
				if err != nil || n != v {
					t.Errorf("%s %d: %d %v", hint, v, n, err)
				}
			}
			if err := DecodeValueWithInteger(uint64(42), &n, hint); err != nil || n != 42 {
				t.Errorf("unsigned %s: %v", hint, err)
			}
		}
	}
}
