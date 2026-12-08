package sql_test

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	sqlplug "github.com/choism4/gouri/pkg/plugin/sql"
)

func TestSQLPluginImplementsPluginInterface(t *testing.T) {
	var _ plugin.Plugin = (*sqlplug.Plugin)(nil)
}

func TestSQLPluginEndToEndRouterAndContracts(t *testing.T) {
	p := sqlplug.New(sqlplug.WithPreload("memory:preloaded_db"))
	defer p.Close("")

	r := ipc.NewRouter()
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter: %v", err)
	}

	call := func(cmd string, payload any) core.InvokeResponse {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		return r.Handle(context.Background(), core.InvokeRequest{
			ID:   "req",
			Cmd:  cmd,
			Args: raw,
		})
	}

	// Verify preloaded DB is already queryable.
	if resp := call(sqlplug.CmdExecute, map[string]any{
		"db":    "memory:preloaded_db",
		"query": "CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT, score INTEGER)",
	}); !resp.OK {
		t.Fatalf("create table on preloaded DB failed: %+v", resp)
	}

	// Load a second DB via IPC.
	loadResp := call(sqlplug.CmdLoad, map[string]any{"db": "memory:notes_app"})
	if !loadResp.OK || loadResp.Data != "memory:notes_app" {
		t.Fatalf("load = %+v, want memory:notes_app", loadResp)
	}

	// Create table.
	if resp := call(sqlplug.CmdExecute, map[string]any{
		"db":    "memory:notes_app",
		"query": "CREATE TABLE IF NOT EXISTS notes (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT, body TEXT)",
	}); !resp.OK {
		t.Fatalf("create table failed: %+v", resp)
	}

	// Insert using Tauri-style $1, $2 placeholders (including literal $1 in quotes).
	ins1 := call(sqlplug.CmdExecute, map[string]any{
		"db":     "memory:notes_app",
		"query":  "INSERT INTO notes (title, body) VALUES ($1, $2)",
		"values": []any{"First", "Cost is $1"},
	})
	if !ins1.OK {
		t.Fatalf("insert 1 failed: %+v", ins1)
	}
	res1, ok := ins1.Data.(sqlplug.QueryResult)
	if !ok || res1.RowsAffected != 1 || res1.LastInsertID != 1 {
		t.Fatalf("insert 1 result = %#v, want {RowsAffected:1, LastInsertID:1}", ins1.Data)
	}
	// Verify exact JSON field names {rowsAffected, lastInsertId}.
	resJSON, _ := json.Marshal(res1)
	if string(resJSON) != `{"rowsAffected":1,"lastInsertId":1}` {
		t.Fatalf("QueryResult JSON = %s, want {\"rowsAffected\":1,\"lastInsertId\":1}", string(resJSON))
	}

	// Insert using ? placeholders.
	ins2 := call(sqlplug.CmdExecute, map[string]any{
		"db":     "memory:notes_app",
		"query":  "INSERT INTO notes (title, body) VALUES (?, ?)",
		"values": []any{"Second", "Hello world"},
	})
	if !ins2.OK {
		t.Fatalf("insert 2 failed: %+v", ins2)
	}
	res2 := ins2.Data.(sqlplug.QueryResult)
	if res2.LastInsertID != 2 || res2.RowsAffected != 1 {
		t.Fatalf("insert 2 result = %+v", res2)
	}

	// Select with $1 filter and ORDER BY DESC.
	selResp := call(sqlplug.CmdSelect, map[string]any{
		"db":     "memory:notes_app",
		"query":  "SELECT id, title, body FROM notes WHERE title = $1",
		"values": []any{"First"},
	})
	if !selResp.OK {
		t.Fatalf("select failed: %+v", selResp)
	}
	rows, ok := selResp.Data.([]map[string]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("select rows = %#v, want 1 row", selResp.Data)
	}
	if rows[0]["title"] != "First" || rows[0]["body"] != "Cost is $1" {
		t.Fatalf("row[0] = %+v", rows[0])
	}

	// Update row.
	updResp := call(sqlplug.CmdExecute, map[string]any{
		"db":     "memory:notes_app",
		"query":  "UPDATE notes SET body = $1 WHERE id = $2",
		"values": []any{"Updated body", 2},
	})
	if !updResp.OK {
		t.Fatalf("update failed: %+v", updResp)
	}
	if updRes := updResp.Data.(sqlplug.QueryResult); updRes.RowsAffected != 1 {
		t.Fatalf("update rowsAffected = %d, want 1", updRes.RowsAffected)
	}

	// Select all ordered descending.
	allResp := call(sqlplug.CmdSelect, map[string]any{
		"db":    "memory:notes_app",
		"query": "SELECT id, title, body FROM notes ORDER BY id DESC",
	})
	if !allResp.OK {
		t.Fatalf("select all failed: %+v", allResp)
	}
	allRows := allResp.Data.([]map[string]any)
	if len(allRows) != 2 || allRows[0]["title"] != "Second" || allRows[0]["body"] != "Updated body" {
		t.Fatalf("allRows = %+v", allRows)
	}

	// Delete row.
	delResp := call(sqlplug.CmdExecute, map[string]any{
		"db":     "memory:notes_app",
		"query":  "DELETE FROM notes WHERE id = $1",
		"values": []any{1},
	})
	if !delResp.OK || delResp.Data.(sqlplug.QueryResult).RowsAffected != 1 {
		t.Fatalf("delete = %+v", delResp)
	}

	// Select with 0 matching rows returns empty non-nil slice [].
	emptyResp := call(sqlplug.CmdSelect, map[string]any{
		"db":     "memory:notes_app",
		"query":  "SELECT * FROM notes WHERE title = $1",
		"values": []any{"NonExistent"},
	})
	if !emptyResp.OK {
		t.Fatalf("empty select failed: %+v", emptyResp)
	}
	emptyJSON, _ := json.Marshal(emptyResp.Data)
	if string(emptyJSON) != "[]" {
		t.Fatalf("empty select JSON = %s, want []", string(emptyJSON))
	}

	// Close database.
	closeResp := call(sqlplug.CmdClose, map[string]any{"db": "memory:notes_app"})
	if !closeResp.OK || closeResp.Data != true {
		t.Fatalf("close = %+v, want true", closeResp)
	}

	// Querying after close returns ERR_NOT_FOUND.
	afterClose := call(sqlplug.CmdSelect, map[string]any{
		"db":    "memory:notes_app",
		"query": "SELECT * FROM notes",
	})
	if afterClose.OK || !strings.Contains(afterClose.Error, sqlplug.ErrCodeNotFound) {
		t.Fatalf("expected ERR_NOT_FOUND after close, got %+v", afterClose)
	}
}

func TestSQLPluginTransactionsAndCustomDriver(t *testing.T) {
	// Register a custom scheme alias mapped to the built-in memory driver.
	p := sqlplug.New(
		sqlplug.WithDriver("custommem", sqlplug.MemoryDriverName),
		sqlplug.WithAllowedSchemes("custommem"),
	)
	defer p.Close("")

	ctx := context.Background()
	if _, err := p.Load(ctx, "memory:denied"); err == nil || !strings.Contains(err.Error(), sqlplug.ErrCodePermissionDenied) {
		t.Fatalf("expected ERR_PERMISSION_DENIED for disallowed scheme, got %v", err)
	}

	alias, err := p.Load(ctx, "custommem:tx_test")
	if err != nil {
		t.Fatalf("Load(custommem:tx_test): %v", err)
	}
	if _, err := p.Execute(ctx, alias, "CREATE TABLE kv (k TEXT PRIMARY KEY, v TEXT)", nil); err != nil {
		t.Fatalf("create table: %v", err)
	}

	// Commit transaction.
	err = p.WithTx(ctx, alias, func(tx *stdsql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO kv (k, v) VALUES (?, ?)", "a", "1")
		return err
	})
	if err != nil {
		t.Fatalf("WithTx commit: %v", err)
	}

	// Rollback transaction.
	err = p.WithTx(ctx, alias, func(tx *stdsql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO kv (k, v) VALUES (?, ?)", "b", "2"); err != nil {
			return err
		}
		return errors.New("abort tx")
	})
	if err == nil {
		t.Fatalf("expected rollback error")
	}

	rows, err := p.Select(ctx, alias, "SELECT k, v FROM kv", nil)
	if err != nil {
		t.Fatalf("Select after rollback: %v", err)
	}
	if len(rows) != 1 || rows[0]["k"] != "a" {
		t.Fatalf("rows after rollback = %+v, want only k='a'", rows)
	}
}

func TestRewritePlaceholders(t *testing.T) {
	// Repeated and reordered $N -> ? while ignoring '$1' inside string literal.
	q, vals, err := sqlplug.RewritePlaceholders(
		`SELECT '$1' FROM t WHERE b = $2 AND a = $1 AND c = $2`,
		[]any{"alpha", "beta"},
		sqlplug.PlaceholderQuestion,
	)
	if err != nil {
		t.Fatalf("RewritePlaceholders: %v", err)
	}
	wantQ := `SELECT '$1' FROM t WHERE b = ? AND a = ? AND c = ?`
	if q != wantQ {
		t.Fatalf("rewritten query = %q, want %q", q, wantQ)
	}
	if len(vals) != 3 || vals[0] != "beta" || vals[1] != "alpha" || vals[2] != "beta" {
		t.Fatalf("rewritten values = %v", vals)
	}

	// ? -> $1, $2 for PostgreSQL drivers.
	pq, pvals, err := sqlplug.RewritePlaceholders(
		`SELECT '?' FROM t WHERE a = ? AND b = ?`,
		[]any{10, 20},
		sqlplug.PlaceholderDollar,
	)
	if err != nil {
		t.Fatalf("RewritePlaceholders(dollar): %v", err)
	}
	if pq != `SELECT '?' FROM t WHERE a = $1 AND b = $2` || len(pvals) != 2 {
		t.Fatalf("dollar rewrite = (%q, %v)", pq, pvals)
	}

	// Out-of-range $N errors cleanly.
	if _, _, err := sqlplug.RewritePlaceholders(`SELECT * FROM t WHERE a = $2`, []any{1}, sqlplug.PlaceholderQuestion); err == nil {
		t.Fatalf("expected error for out-of-range $2")
	}
}
