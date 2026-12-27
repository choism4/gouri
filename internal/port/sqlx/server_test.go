// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestRedactURL(t *testing.T) {
	for raw, want := range map[string]string{
		"sqlite:notes.db":         "sqlite:notes.db",
		"postgres://user@host/db": "postgres://user@host/db",
		"postgres://user:p%40ss@host:5432/db?ssl-mode=require":       "postgres://user:***@host:5432/db?ssl-mode=require",
		"mysql://u:t@st@example.org?socket=/tmp/t":                   "mysql://u:***@example.org?socket=/tmp/t",
		"postgres://x:@[::1]/db":                                     "postgres://x:***@[::1]/db",
		"postgres://u@h/a:b@x?name=a@b&password=value&sslpassword=x": "postgres://u@h/a:b@x?name=a@b&password=***&sslpassword=***",
	} {
		if RedactURL(raw) != want {
			t.Errorf("got %q, want %q", RedactURL(raw), want)
		}
	}
}

func TestServerDateAndTime(t *testing.T) {
	z := time.FixedZone("east", 3*3600)
	v := time.Date(2024, 6, 5, 6, 15, 20, 772911000, z)
	if Timestamp(v, true) != "2024-06-05 3:15:20.772911 +00:00:00" || Timestamp(v, false) != "2024-06-05 6:15:20.772911" || Clock(9, 3, 0, 0) != "9:03:00.0" || Clock(0, 0, 0, 120) != "0:00:00.00012" {
		t.Fatal("time crate output changed")
	}
}

func TestMigrationHistory(t *testing.T) {
	first := Migration{Version: 1, Description: "create", SQL: "CREATE TABLE journal (i INTEGER PRIMARY KEY)"}
	second := Migration{Version: 3, Description: "note", SQL: "INSERT INTO journal VALUES (2)"}
	var done []applied
	var versions []int64
	record := func(m Migration, checksum []byte) error {
		if len(checksum) != 48 {
			return errors.New("unexpected checksum size")
		}
		versions = append(versions, m.Version)
		done = append(done, applied{m.Version, checksum})
		return nil
	}
	for _, steps := range [][]Migration{{first}, {first, second}, {first, second}} {
		if err := verifyMigrations(steps, done, record); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(versions, []int64{1, 3}) {
		t.Fatal(versions)
	}
	if err := verifyMigrations([]Migration{first}, done, record); err == nil || err.Error() != "migration 3 was previously applied but is missing in the resolved migrations" {
		t.Fatal(err)
	}
	first.SQL += " "
	if err := verifyMigrations([]Migration{first, second}, done, record); err == nil || err.Error() != "migration 1 was previously applied but has been modified" {
		t.Fatal(err)
	}
}
