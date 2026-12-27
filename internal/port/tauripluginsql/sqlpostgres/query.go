// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlpostgres

import (
	"container/list"
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/choism4/gouri/internal/port/sqlx"
)

// SQLx binds all numbers from JavaScript as doubles. Objects, arrays, booleans
// and untyped nulls use the JSONB type. PostgreSQL needs the parameter types
// during Parse, even for a query containing only a parameter.
func parameters(m *pgtype.Map, args []any) ([]uint32, [][]byte, error) {
	oids := make([]uint32, len(args))
	data := make([][]byte, len(args))
	for i, arg := range args {
		switch v := arg.(type) {
		case nil:
			oids[i] = pgtype.JSONBOID
			continue
		case sqlx.JSON:
			oids[i] = pgtype.JSONBOID
			arg = string(v)
		case string:
			oids[i] = pgtype.TextOID
		case float64, float32:
			oids[i] = pgtype.Float8OID
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
			oids[i] = pgtype.Int8OID
		case bool:
			oids[i] = pgtype.BoolOID
		case []byte:
			oids[i] = pgtype.ByteaOID
		default:
			return nil, nil, fmt.Errorf("unsupported SQL parameter %T", arg)
		}
		var err error
		// An empty slice and a nil slice encode distinct PostgreSQL values.
		data[i], err = m.Encode(oids[i], pgtype.BinaryFormatCode, arg, []byte{})
		if err != nil {
			return nil, nil, err
		}
	}
	return oids, data, nil
}

type statements struct {
	byQuery map[string]*list.Element
	order   list.List
	next    uint64
}

type prepared struct {
	query, name string
}

// SQLx caches by query text on each physical connection. In particular, a
// subsequent call using another parameter type reuses the first Parse.
func (p *pool) prepare(ctx context.Context, pg *pgconn.PgConn, query string, oids []uint32) (string, error) {
	if p.capacity == 0 {
		_, err := pg.Prepare(ctx, "", query, oids)
		return "", err
	}
	const key = "gouri.sqlpostgres.statements"
	cache, _ := pg.CustomData()[key].(*statements)
	if cache == nil {
		cache = &statements{byQuery: make(map[string]*list.Element)}
		pg.CustomData()[key] = cache
	}
	if e := cache.byQuery[query]; e != nil {
		cache.order.MoveToFront(e)
		return e.Value.(prepared).name, nil
	}
	cache.next++
	name := "gouri_" + strconv.FormatUint(cache.next, 10)
	if _, err := pg.Prepare(ctx, name, query, oids); err != nil {
		return "", err
	}
	cache.byQuery[query] = cache.order.PushFront(prepared{query, name})
	if cache.order.Len() > p.capacity {
		oldest := cache.order.Remove(cache.order.Back()).(prepared)
		delete(cache.byQuery, oldest.query)
		if err := pg.Deallocate(ctx, oldest.name); err != nil {
			return "", err
		}
	}
	return name, nil
}

func (p *pool) Run(q sqlx.Query) (sqlx.Result, error) {
	query, args, row := q.SQL, q.Args, q.Row
	var result sqlx.Result
	conn, release, err := p.Acquire()
	if err != nil {
		return result, err
	}
	defer q.Return(release)
	ctx := context.Background()
	err = conn.Raw(func(raw any) error {
		c := raw.(*stdlib.Conn).Conn()
		pg, m := c.PgConn(), c.TypeMap()
		oids, data, err := parameters(m, args)
		if err != nil {
			return err
		}
		name, err := p.prepare(ctx, pg, query, oids)
		if err != nil {
			return convertError(err)
		}
		binary := []int16{pgtype.BinaryFormatCode}
		rows := pg.ExecPrepared(ctx, name, data, binary, binary)
		defer rows.Close()
		var names []string
		for row != nil && rows.NextRow() {
			cols := rows.FieldDescriptions()
			if names == nil {
				names = make([]string, len(cols))
				for i, col := range cols {
					names[i] = col.Name
				}
			}
			values := make([]any, len(cols))
			for i, b := range rows.Values() {
				values[i], err = decode(m, cols[i].DataTypeOID, b)
				if err != nil {
					return err
				}
			}
			if err := row(sqlx.NewRow(names, values)); err != nil {
				return err
			}
		}
		tag, err := rows.Close()
		if err != nil {
			return convertError(err)
		}
		result.RowsAffected = uint64(tag.RowsAffected())
		return nil
	})
	return result, err
}
