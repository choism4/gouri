// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlpostgres

import (
	"bytes"
	"errors"
	"math/big"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/choism4/gouri/internal/port/sqlx"
)

func TestURL(t *testing.T) {
	cfg, capacity, err := parse("postgres://fixture@localhost/test?host=/tmp/pg&port=5433&dbname=override&application_name=Sample&ssl-mode=disable&statement-cache-capacity=0")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database != "override" || cfg.User != "fixture" || cfg.Host != "/tmp/pg" || cfg.Port != 5433 || cfg.RuntimeParams["application_name"] != "Sample" || cfg.RuntimeParams["timezone"] != "UTC" || capacity != 0 {
		t.Fatalf("wrong PostgreSQL defaults, db=%q host=%q capacity=%d", cfg.Database, cfg.Host, capacity)
	}
	if _, _, err := parse("postgres://fixture@localhost/test?statement-cache-capacity=-1"); err == nil {
		t.Fatal("accepted negative capacity")
	}
	if got := convertError(&pgconn.PgError{Code: "42P01", Message: `relation "nothing_here" does not exist`}); got.Error() != `error returned from database: relation "nothing_here" does not exist` {
		t.Fatal(got)
	}
	if !errors.Is(convertError(nil), nil) {
		t.Fatal("nil error wrapped")
	}
}

func TestParameters(t *testing.T) {
	m := pgtype.NewMap()
	oids, values, err := parameters(m, []any{nil, "", 2.25, sqlx.JSON("true"), sqlx.JSON(`{"a":1}`), []byte{0, 255}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(oids, []uint32{pgtype.JSONBOID, pgtype.TextOID, pgtype.Float8OID, pgtype.JSONBOID, pgtype.JSONBOID, pgtype.ByteaOID}) {
		t.Fatal(oids)
	}
	if values[0] != nil || values[1] == nil || len(values[1]) != 0 || string(values[3]) != "\x01true" || !bytes.Equal(values[5], []byte{0, 255}) {
		t.Fatalf("%q", values)
	}
}

// Captured with tauri-plugin-sql 2.6.0 on PostgreSQL 16.16.
func TestPostgresValues(t *testing.T) {
	m := pgtype.NewMap()
	stamp := time.Date(2024, 6, 5, 6, 15, 20, 250000000, time.UTC)
	for _, tc := range []struct {
		oid         uint32
		input, want any
	}{
		{pgtype.Int2OID, int16(-1), int64(-1)}, {pgtype.Float4OID, float32(1.25), 1.25},
		{pgtype.TextOID, "한글", "한글"}, {pgtype.BoolOID, false, false},
		{pgtype.JSONBOID, `{"a":[1,false,null]}`, map[string]any{"a": []any{int64(1), false, nil}}},
		{pgtype.JSONOID, `"한글"`, "한글"},
		{pgtype.ByteaOID, []byte{0, 255}, []byte{0, 255}},
		{pgtype.TimestampOID, stamp, "2024-06-05 6:15:20.25"},
		{pgtype.TimestamptzOID, stamp, "2024-06-05 6:15:20.25 +00:00:00"},
		{pgtype.TimeOID, pgtype.Time{Microseconds: (9*3600 + 3*60) * 1000000, Valid: true}, "9:03:00.0"},
		{pgtype.NumericOID, pgtype.Numeric{Int: big.NewInt(700321), Exp: -3, Valid: true}, 700.321},
		{pgtype.NumericOID, pgtype.Numeric{Int: big.NewInt(1), Exp: 29, Valid: true}, nil},
		{pgtype.NumericOID, pgtype.Numeric{Int: big.NewInt(123), Exp: -31, Valid: true}, nil},
		{pgtype.NumericOID, pgtype.Numeric{Int: big.NewInt(1), Exp: -28, Valid: true}, 1e-28},
	} {
		data, err := m.Encode(tc.oid, pgtype.BinaryFormatCode, tc.input, []byte{})
		if err != nil {
			t.Fatal(err)
		}
		v, err := decode(m, tc.oid, data)
		if err != nil || !reflect.DeepEqual(v, tc.want) {
			t.Errorf("OID %d, got %#v (%T), %v, want %#v", tc.oid, v, v, err, tc.want)
		}
	}
	for _, oid := range []uint32{pgtype.BoolOID, pgtype.JSONBOID, pgtype.TextOID, pgtype.ByteaOID, 2278} {
		if got, err := decode(m, oid, nil); err != nil || got != nil {
			t.Errorf("null: %v, %v", got, err)
		}
	}
	if got, err := decode(m, 90001, []byte("red")); err != nil || got != "red" {
		t.Fatal(got, err)
	}
}
