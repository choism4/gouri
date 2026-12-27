// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Adapted from tauri-plugin-sql 2.6.0, src/decode/mysql.rs and src/wrapper.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlmysql

import (
	"bytes"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/go-mysql-org/go-mysql/mysql"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/sqlx"
)

func parameters(args []any) []any {
	values := make([]any, len(args))
	for i, arg := range args {
		switch v := arg.(type) {
		case string:
			arg = mysql.TypedBytes{Type: mysql.MYSQL_TYPE_VAR_STRING, Bytes: []byte(v)}
		case sqlx.JSON:
			arg = string(v)
		case []byte:
			arg = mysql.TypedBytes{Type: mysql.MYSQL_TYPE_BLOB, Bytes: v}
		}
		values[i] = arg
	}
	return values
}

func (p *pool) Run(q sqlx.Query) (sqlx.Result, error) {
	query, args, row := q.SQL, q.Args, q.Row
	var result sqlx.Result
	conn, release, err := p.Acquire()
	if err != nil {
		return result, err
	}
	defer q.Return(release)
	err = conn.Raw(func(raw any) error {
		c := raw.(*connection)
		stmt, err := c.prepare(query)
		if err != nil {
			return c.handle(err)
		}
		if c.capacity == 0 {
			defer stmt.Close()
		}
		return stmt.ExecuteProcedureMultiResults(func(r *mysql.Result, err error) error {
			if err != nil {
				return c.handle(err)
			}
			defer r.Close()
			result.RowsAffected += r.AffectedRows
			result.LastInsertID = int64(r.InsertId)
			if row == nil || r.Resultset == nil {
				return nil
			}
			names := make([]string, len(r.Fields))
			for i, col := range r.Fields {
				names[i] = string(col.Name)
			}
			for _, record := range r.Values {
				values := make([]any, len(record))
				for i, field := range record {
					values[i], err = decode(r.Fields[i], field.Value())
					if err != nil {
						return err
					}
				}
				if err := row(sqlx.NewRow(names, values)); err != nil {
					return err
				}
			}
			return nil
		}, parameters(args)...)
	})
	return result, err
}

func decode(col *mysql.Field, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	binary := col.Flag&mysql.BINARY_FLAG != 0
	b, _ := v.([]byte)
	switch col.Type {
	case mysql.MYSQL_TYPE_TINY:
		if col.ColumnLength == 1 {
			switch n := v.(type) {
			case int64:
				return n != 0, nil
			case uint64:
				return n != 0, nil
			}
		}
		return v, nil
	case mysql.MYSQL_TYPE_SHORT, mysql.MYSQL_TYPE_INT24, mysql.MYSQL_TYPE_LONG, mysql.MYSQL_TYPE_LONGLONG,
		mysql.MYSQL_TYPE_YEAR, mysql.MYSQL_TYPE_FLOAT, mysql.MYSQL_TYPE_DOUBLE:
		return v, nil
	case mysql.MYSQL_TYPE_STRING, mysql.MYSQL_TYPE_VAR_STRING, mysql.MYSQL_TYPE_VARCHAR, mysql.MYSQL_TYPE_ENUM:
		if binary {
			if col.Type == mysql.MYSQL_TYPE_STRING {
				return nil, unsupported("BINARY")
			}
			return nil, unsupported("VARBINARY")
		}
		if utf8.Valid(b) {
			return string(b), nil
		}
	case mysql.MYSQL_TYPE_DATE:
		if t, err := time.Parse(time.DateOnly, string(b)); err == nil {
			return t.Format(time.DateOnly), nil
		}
	case mysql.MYSQL_TYPE_TIMESTAMP, mysql.MYSQL_TYPE_DATETIME:
		if t, err := time.Parse(time.DateTime, string(b)); err == nil {
			return sqlx.Timestamp(t, col.Type == mysql.MYSQL_TYPE_TIMESTAMP), nil
		}
	case mysql.MYSQL_TYPE_TIME:
		if t, err := time.Parse(time.TimeOnly, string(b)); err == nil {
			return sqlx.Clock(t.Hour(), t.Minute(), t.Second(), t.Nanosecond()/1000), nil
		}
	case mysql.MYSQL_TYPE_JSON:
		j, _ := serdejson.Parse(b)
		return serdejson.Generic(j), nil
	case mysql.MYSQL_TYPE_TINY_BLOB, mysql.MYSQL_TYPE_MEDIUM_BLOB, mysql.MYSQL_TYPE_BLOB, mysql.MYSQL_TYPE_LONG_BLOB:
		if binary {
			if col.Type == mysql.MYSQL_TYPE_TINY_BLOB {
				return nil, unsupported("TINYBLOB")
			}
			return bytes.Clone(b), nil
		}
		if utf8.Valid(b) {
			return string(b), nil
		}
	case mysql.MYSQL_TYPE_DECIMAL, mysql.MYSQL_TYPE_NEWDECIMAL:
		return nil, unsupported("DECIMAL")
	case mysql.MYSQL_TYPE_BIT:
		return nil, unsupported("BIT")
	case mysql.MYSQL_TYPE_SET:
		return nil, unsupported("SET")
	case mysql.MYSQL_TYPE_GEOMETRY:
		return nil, unsupported("GEOMETRY")
	case mysql.MYSQL_TYPE_NULL:
		return nil, nil
	default:
		return nil, unsupported(fmt.Sprint(col.Type))
	}
	return nil, nil
}

func unsupported(name string) error { return fmt.Errorf("unsupported datatype: %s", name) }
