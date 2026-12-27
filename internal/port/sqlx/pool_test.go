// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"crypto/sha512"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T, address string) *Pool {
	t.Helper()
	p, err := Connect(address, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func file(t *testing.T) string {
	t.Helper()
	return "sqlite:" + filepath.ToSlash(filepath.Join(t.TempDir(), "a.db"))
}

func rows(t *testing.T, p *Pool, query string, args ...any) [][]any {
	t.Helper()
	var all [][]any
	if err := p.Select(query, args, func(r *Row) error {
		var row []any
		for i := range r.Columns() {
			row = append(row, r.Value(i))
		}
		all = append(all, row)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return all
}

func isError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || err.Error() != want {
		t.Errorf("%v, want %s", err, want)
	}
}

func TestValues(t *testing.T) {
	p := open(t, "sqlite::memory:")
	in := []any{nil, int64(-1 << 63), 0.1, "한 \x00 글", "", []byte{0, 255}, []byte{}}
	if got := rows(t, p, "SELECT ?, ?, ?, ?, ?, ?, ?", in...); !reflect.DeepEqual(got, [][]any{in}) {
		t.Errorf("%#v", got)
	}
	if got := rows(t, p, "SELECT typeof(?1), typeof(?2), typeof(?3), typeof(?4), typeof(?6)", in...); !reflect.DeepEqual(got, [][]any{{"null", "integer", "real", "text", "blob"}}) {
		t.Errorf("%#v", got)
	}
	if _, err := p.Execute("SELECT ?", true); err == nil {
		t.Error("a bool was taken")
	}
	stop := errors.New("enough")
	n := 0
	if err := p.Select("SELECT 1 UNION ALL SELECT 2; SELECT 3", nil, func(*Row) error { n++; return stop }); !errors.Is(err, stop) || n != 1 {
		t.Error(err, n)
	}
	// The connection is as good as new after it.
	if got := rows(t, p, "SELECT 1 UNION ALL SELECT 2; SELECT 3"); len(got) != 3 {
		t.Error(got)
	}
	var e *SQLiteError
	if _, err := p.Execute("CREATE TABLE t (a UNIQUE); INSERT INTO t VALUES (1), (1)"); !errors.As(err, &e) || e.Code != 2067 {
		t.Error(err)
	}
}

// Two connections to one cache lock each other out with SQLITE_LOCKED_SHAREDCACHE, for which the time of
// sqlite3_busy_timeout does not count.
func TestSharedCache(t *testing.T) {
	p := open(t, file(t)+"?mode=rwc&cache=shared")
	if _, err := p.Execute("CREATE TABLE t (a)"); err != nil {
		t.Fatal(err)
	}
	c, err := p.acquire()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.run("BEGIN IMMEDIATE; INSERT INTO t VALUES (1)", []any{}, true, nil); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		rows int
		err  error
	}
	got := make(chan answer)
	go func() {
		var a answer
		a.err = p.Select("SELECT a FROM t", nil, func(*Row) error { a.rows++; return nil })
		got <- a
	}()
	select {
	case a := <-got:
		t.Fatalf("it did not wait: %+v", a)
	case <-time.After(50 * time.Millisecond):
	}
	if err := c.execute("COMMIT"); err != nil {
		t.Fatal(err)
	}
	if a := <-got; a.rows != 1 || a.err != nil {
		t.Errorf("%+v", a)
	}
	p.release(c)

	// Without sqlite3_unlock_notify it gives up in the end.
	h := &handle{api: &api{extendedErrcode: c.extendedErrcode, errmsg: c.errmsg}, db: c.db}
	since := time.Now()
	if err := h.waitForUnlock(&since); err != nil {
		t.Error(err)
	}
	since = time.Now().Add(-2 * busyTimeout)
	if err := h.waitForUnlock(&since); err == nil {
		t.Error("it waits for ever")
	}
}

func TestLimitsOfThePool(t *testing.T) {
	p := open(t, file(t)+"?mode=rwc")
	p.timeout = 20 * time.Millisecond
	var all []*pooled
	for range maxConnections {
		c, err := p.acquire()
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, c)
	}
	if _, err := p.Execute("SELECT 1"); !errors.Is(err, ErrPoolTimedOut) {
		t.Error(err)
	}
	all[0].created = time.Now().Add(-2 * maxLifetime)
	for _, c := range all {
		p.release(c)
	}
	if len(p.idle) != maxConnections-1 {
		t.Errorf("%d connections are idle; the old one had to go", len(p.idle))
	}
	p.idle[0].idleSince = time.Now().Add(-2 * idleTimeout)
	p.idle[3].created = time.Now().Add(-2 * maxLifetime)
	p.closeOld(time.Now())
	if len(p.idle) != maxConnections-3 {
		t.Errorf("%d connections are idle, want %d", len(p.idle), maxConnections-3)
	}
	if got := rows(t, p, "SELECT 1"); len(got) != 1 {
		t.Error(got)
	}

	// Close waits for the query that runs, and those that wait for a connection get an error.
	c, err := p.acquire()
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() { p.Close(); close(closed) }()
	select {
	case <-closed:
		t.Error("it did not wait")
	case <-time.After(20 * time.Millisecond):
	}
	if _, err := c.run("SELECT 1", []any{}, true, nil); err != nil {
		t.Error(err)
	}
	p.release(c)
	<-closed
	p.Close()
	if _, err := p.Execute("SELECT 1"); !errors.Is(err, ErrPoolClosed) || !p.IsClosed() {
		t.Error(err)
	}
	if err := p.Migrate(nil); err == nil || err.Error() != "while executing migrations: "+ErrPoolClosed.Error() {
		t.Error(err)
	}
}

func TestMigrate(t *testing.T) {
	address := file(t)
	if err := CreateDatabase(address, ""); err != nil {
		t.Fatal(err)
	}
	p := open(t, address)
	steps := []Migration{{1, "first", "CREATE TABLE t (a); INSERT INTO t VALUES (1)"}, {2, "second", "INSERT INTO t VALUES (2); INSERT INTO none VALUES (1)"}}
	isError(t, p.Migrate(steps), "while executing migration 2: error returned from database: (code: 1) no such table: none")
	if got := rows(t, p, "SELECT a FROM t"); !reflect.DeepEqual(got, [][]any{{int64(1)}}) {
		t.Errorf("the failed step has left something: %v", got)
	}
	steps[1].SQL = "INSERT INTO t VALUES (2)"
	for range 2 {
		if err := p.Migrate(steps); err != nil {
			t.Fatal(err)
		}
	}
	if got := rows(t, p, "SELECT count(*), max(a) FROM t"); !reflect.DeepEqual(got, [][]any{{int64(2), int64(2)}}) {
		t.Error(got)
	}
	if got := rows(t, p, "SELECT version, description, success, hex(checksum), execution_time > 0 FROM _sqlx_migrations WHERE version = 2"); !reflect.DeepEqual(got, [][]any{{int64(2), "second", int64(1), fmt.Sprintf("%X", sha512.Sum384([]byte("INSERT INTO t VALUES (2)"))), int64(1)}}) {
		t.Error(got)
	}
	steps[0].SQL += " "
	isError(t, p.Migrate(steps), "migration 1 was previously applied but has been modified")
	isError(t, p.Migrate(steps[1:]), "migration 1 was previously applied but is missing in the resolved migrations")
	// A step that ends the transaction itself.
	isError(t, p.Migrate([]Migration{steps[1], {1, "", "CREATE TABLE t (a); INSERT INTO t VALUES (1)"}, {3, "", "COMMIT"}}),
		"while executing migrations: error returned from database: (code: 1) cannot commit - no transaction is active")
}

func TestAddresses(t *testing.T) {
	for address, want := range map[string]options{
		"sqlite:a b.db":               {filename: "a b.db"},
		"sqlite://sqlite://a%20b.db?": {filename: "a b.db"},
		"a.db?mode=ro&cache=shared":   {filename: "a.db", readOnly: true, sharedCache: true},
		"a.db?mode=rwc&cache=private": {filename: "a.db", createIfMissing: true},
		"a.db?mode=memory&&mode=rw":   {filename: "a.db", inMemory: true, sharedCache: true},
		"a.db?immutable=1":            {filename: "a.db", immutable: true},
		"a.db?immutable=false":        {filename: "a.db"},
	} {
		got, err := parseOptions(address)
		if err != nil || *got != want {
			t.Errorf("%s: %+v %v", address, got, err)
		}
	}
	for address, want := range map[string]string{
		"a?mode=x":        "error with configuration: unknown value \"x\" for `mode`",
		"a?cache=":        "error with configuration: unknown value \"\" for `cache`",
		"a?immutable=2":   "error with configuration: unknown value \"2\" for `immutable`",
		"a?a+b=1":         "error with configuration: unknown query parameter `a b` while parsing connection URL",
		"a%ff":            "error with configuration: invalid utf-8 sequence of 1 bytes from index 1",
		"%ea%b0%80%e2%82": "error with configuration: incomplete utf-8 byte sequence from index 3",
		"%e2%82a":         "error with configuration: invalid utf-8 sequence of 2 bytes from index 0",
	} {
		_, err := parseOptions(address)
		isError(t, err, want)
	}
	o, err := parseOptions("한.db?vfs=a b*&immutable=true")
	if err != nil {
		t.Fatal(err)
	}
	if name, flags, err := o.file(); name != "file:%ED%95%9C%2Edb?immutable=true&vfs=a+b*" || flags != openURI|openNoMutex|openReadWrite|openPrivateCache || err != nil {
		t.Error(name, flags, err)
	}
	if exists, err := DatabaseExists("sqlite::memory:"); !exists || err != nil {
		t.Error(exists, err)
	}
	code := 14
	if runtime.GOOS == "windows" {
		code |= 2 << 8 // SQLITE_CANTOPEN_ISDIR, which SQLite has only there
	}
	if _, err := Connect("sqlite:"+t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("(code: %d) unable to open database file", code)) {
		t.Error(err)
	}
}

// The oldest of a hundred prepared statements goes when there is one more.
func TestStatementsAreKept(t *testing.T) {
	p := open(t, "sqlite::memory:")
	for i := range 3 * cachedStatements {
		if got := rows(t, p, fmt.Sprintf("SELECT %d; SELECT ?", i), "x"); !reflect.DeepEqual(got, [][]any{{int64(i)}, {"x"}}) {
			t.Fatal(got)
		}
		rows(t, p, "SELECT 'often'")
	}
	c := p.idle[0]
	if len(c.statements) != cachedStatements || c.recent.Len() != cachedStatements || c.statements["SELECT 'often'"] == nil || c.statements["SELECT 0; SELECT ?"] != nil {
		t.Error(len(c.statements), c.recent.Len())
	}
}

// A mapped app-config path must keep a named memory database shared even
// when a second connection is opened before the first one returns.
func TestSharedMemoryAcrossConnections(t *testing.T) {
	name := file(t)
	p := open(t, name+"?mode=memory&cache=shared")
	if _, err := p.Execute("CREATE TABLE journal(i INTEGER); INSERT INTO journal VALUES(42)"); err != nil {
		t.Fatal(err)
	}
	first, err := p.acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer p.release(first)
	if got := rows(t, p, "SELECT i FROM journal"); !reflect.DeepEqual(got, [][]any{{int64(42)}}) {
		t.Fatal(got)
	}
	if exists, err := DatabaseExists(name); err != nil || exists {
		t.Fatalf("memory database created a file, exists=%v err=%v", exists, err)
	}
}

func TestIdleSessionsKeepFIFOOrder(t *testing.T) {
	p := open(t, file(t)+"?mode=rwc")
	a, err := p.acquire()
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.acquire()
	if err != nil {
		p.release(a)
		t.Fatal(err)
	}
	for i, c := range []*pooled{a, b} {
		if _, err := c.run("CREATE TEMPORARY TABLE session (i); INSERT INTO session VALUES (?)", []any{int64(i)}, true, nil); err != nil {
			p.release(a)
			p.release(b)
			t.Fatal(err)
		}
	}
	p.release(b)
	p.release(a)
	for _, i := range []int64{1, 0, 1, 0} {
		if got := rows(t, p, "SELECT i FROM session"); !reflect.DeepEqual(got, [][]any{{i}}) {
			t.Fatalf("got %v, want %d", got, i)
		}
	}
}
