// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package tauripluginsql

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/sqlx"
)

// The database drivers have their own tests. Here we exercise the JavaScript
// wire format, feature selection and shared state through the plugin router.
type sampleDatabase struct {
	closed     bool
	migrations []sqlx.Migration
	args       []any
}

func (d *sampleDatabase) Close()                           { d.closed = true }
func (d *sampleDatabase) IsClosed() bool                   { return d.closed }
func (d *sampleDatabase) Migrate(m []sqlx.Migration) error { d.migrations = m; return nil }
func (d *sampleDatabase) Run(q sqlx.Query) (sqlx.Result, error) {
	if d.closed {
		return sqlx.Result{}, sqlx.ErrPoolClosed
	}
	if q.Row == nil {
		d.args = q.Args
		return sqlx.Result{RowsAffected: 1, LastInsertID: 12}, nil
	}
	return sqlx.Result{}, q.Row(sqlx.NewRow([]string{"a", "b", "payload", "count", "a"}, []any{1.0, true, map[string]any{"k": []any{int64(1), false}}, uint64(4294967296), nil}))
}

func TestServerCommands(t *testing.T) {
	for _, tc := range []struct{ scheme, insert string }{{"postgres", "[1,null]"}, {"mysql", "[1,12]"}} {
		t.Run(tc.scheme, func(t *testing.T) {
			onOneThread(t)
			id, _ := folder(t)
			url := tc.scheme + "://fixture@localhost/sample"
			db := &sampleDatabase{}
			var loaded string
			var create bool
			b := &Builder{}
			b.Drivers(sqlx.Driver{Scheme: tc.scheme, Connect: func(raw string, auto bool) (sqlx.Database, error) {
				loaded, create = raw, auto
				return db, nil
			}})
			b.AddMigrations(url, []Migration{{Version: 1, SQL: "SELECT 1"}, {Version: 2, Down: true}})
			page, app, err := start(t, id, "", b)
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			expect(t, page.Call(t, "load", map[string]any{"db": "sqlite:test.db"}), "error invalid connection url: sqlite:test.db")
			expect(t, page.Call(t, "load", map[string]any{"db": url, "options": map[string]any{"autoCreate": false}}), `"`+url+`"`)
			if loaded != url || create || len(db.migrations) != 1 || db.migrations[0].Version != 1 {
				t.Errorf("load %s %v steps %v", loaded, create, db.migrations)
			}
			args := map[string]any{"db": url, "query": "SELECT 1", "values": []any{int64(1), "text", true, []any{false, nil}, map[string]any{"v": 1}, nil}}
			expect(t, page.Call(t, "execute", args), tc.insert)
			want := []any{float64(1), "text", sqlx.JSON("true"), sqlx.JSON("[false,null]"), sqlx.JSON(`{"v":1}`), nil}
			if !reflect.DeepEqual(db.args, want) {
				t.Errorf("got %#v, want %#v", db.args, want)
			}
			expect(t, page.Call(t, "select", args), `[{"a":null,"b":true,"payload":{"k":[1,false]},"count":4294967296}]`)
			expect(t, page.Call(t, "close", map[string]any{"db": url}), "true")
			expect(t, page.Call(t, "select", args), "error "+sqlx.ErrPoolClosed.Error())
		})
	}
}

func TestNoDriverFeature(t *testing.T) {
	onOneThread(t)
	id, _ := folder(t)
	b := &Builder{}
	b.Drivers([]sqlx.Driver{}...)
	page, app, err := start(t, id, "", b)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	expect(t, page.Call(t, "load", map[string]any{"db": "sqlite:test.db"}), "error invalid connection url: sqlite:test.db - No database driver enabled!")
}
