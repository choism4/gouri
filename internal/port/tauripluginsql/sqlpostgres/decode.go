// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Adapted from tauri-plugin-sql 2.6.0, src/decode/postgres.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlpostgres

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/sqlx"
)

func decode(m *pgtype.Map, oid uint32, raw []byte) (any, error) {
	const voidOID = 2278
	if raw == nil || oid == voidOID {
		return nil, nil
	}
	scan := func(dst any) bool { return m.Scan(oid, pgtype.BinaryFormatCode, raw, dst) == nil }
	switch oid {
	case pgtype.Int2OID, pgtype.Int4OID, pgtype.Int8OID:
		var n int64
		if scan(&n) {
			return n, nil
		}
	case pgtype.Float4OID, pgtype.Float8OID:
		var n float64
		if scan(&n) {
			return n, nil
		}
	case pgtype.NumericOID:
		// SQLx converts through rust_decimal. A base-10000 group at weight
		// +/-8 cannot be represented in its 96-bit, 28-place decimal.
		if len(raw) < 8 {
			return nil, nil
		}
		count := int(binary.BigEndian.Uint16(raw))
		weight := int(int16(binary.BigEndian.Uint16(raw[2:])))
		if count > 0 && (weight > 7 || weight-count+1 < -7) {
			return nil, nil
		}
		var n pgtype.Numeric
		if scan(&n) && n.Valid && n.Int != nil {
			if weight == 7 {
				whole := new(big.Int).Abs(n.Int)
				exponent := big.NewInt(int64(n.Exp))
				power := new(big.Int).Exp(big.NewInt(10), exponent.Abs(exponent), nil)
				if n.Exp > 0 {
					whole.Mul(whole, power)
				} else {
					whole.Quo(whole, power)
				}
				if whole.BitLen() > 96 {
					return nil, nil
				}
			}
			if f, err := n.Float64Value(); err == nil && f.Valid {
				return f.Float64, nil
			}
		}
	case pgtype.BoolOID:
		var val bool
		if scan(&val) {
			return val, nil
		}
	case pgtype.UUIDOID:
		var val pgtype.UUID
		if scan(&val) {
			return val.String(), nil
		}
	case pgtype.ByteaOID:
		return bytes.Clone(raw), nil
	case pgtype.JSONOID, pgtype.JSONBOID:
		if oid == pgtype.JSONBOID {
			if len(raw) == 0 || raw[0] != 1 {
				return nil, nil
			}
			raw = raw[1:]
		}
		value, _ := serdejson.Parse(raw)
		return serdejson.Generic(value), nil
	case pgtype.DateOID:
		var d pgtype.Date
		if scan(&d) && d.InfinityModifier == pgtype.Finite {
			return d.Time.Format("2006-01-02"), nil
		}
	case pgtype.TimeOID:
		var t pgtype.Time
		if scan(&t) {
			s := int(t.Microseconds / 1_000_000)
			return sqlx.Clock(s/3600, s/60%60, s%60, int(t.Microseconds%1_000_000)), nil
		}
	case pgtype.TimestampOID:
		var t pgtype.Timestamp
		if scan(&t) && t.InfinityModifier == pgtype.Finite {
			return sqlx.Timestamp(t.Time, false), nil
		}
	case pgtype.TimestamptzOID:
		var t pgtype.Timestamptz
		if scan(&t) && t.InfinityModifier == pgtype.Finite {
			return sqlx.Timestamp(t.Time, true), nil
		}
	case pgtype.TextOID, pgtype.VarcharOID, pgtype.BPCharOID, pgtype.NameOID:
		if utf8.Valid(raw) {
			return string(raw), nil
		}
	default:
		// Enums and other unrecognised types can carry a UTF-8 representation.
		if utf8.Valid(raw) {
			return string(raw), nil
		}
		name := fmt.Sprint(oid)
		if t, ok := m.TypeForOID(oid); ok {
			name = strings.ToUpper(t.Name)
			if strings.HasPrefix(name, "_") {
				name = name[1:] + "[]"
			}
		}
		return nil, fmt.Errorf("unsupported datatype: %s", name)
	}
	return nil, nil
}
