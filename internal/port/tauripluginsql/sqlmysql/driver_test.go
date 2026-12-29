// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlmysql

import (
	"context"
	"database/sql/driver"
	"github.com/go-mysql-org/go-mysql/client"
	"github.com/go-mysql-org/go-mysql/packet"
	"io"
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/go-mysql-org/go-mysql/mysql"

	"github.com/choism4/gouri/internal/port/sqlx"
)

func TestSessionDeadline(t *testing.T) {
	socket, peer := net.Pipe()
	defer socket.Close()
	defer peer.Close()
	c := &connection{Conn: &client.Conn{Conn: packet.NewConn(socket)}}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Ping(ctx) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("ping succeeded without a server reply")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ping did not observe the pool deadline")
	}
	c.broken = true
	if err := c.Ping(context.Background()); err != driver.ErrBadConn {
		t.Fatalf("reusing a broken session: %v", err)
	}
}

type trackedSocket struct {
	net.Conn
	deadline time.Time
}

func (s *trackedSocket) SetDeadline(d time.Time) error {
	s.deadline = d
	return s.Conn.SetDeadline(d)
}

func TestSessionReuse(t *testing.T) {
	raw, peer := net.Pipe()
	socket := &trackedSocket{Conn: raw}
	defer socket.Close()
	defer peer.Close()
	c := &connection{Conn: &client.Conn{Conn: packet.NewConn(socket)}}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() {
		if _, err := io.ReadFull(peer, make([]byte, 5)); err == nil {
			// OK response to COM_PING.
			_, _ = peer.Write([]byte{7, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0})
		}
	}()
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if !socket.deadline.IsZero() {
		t.Fatal("ping deadline remained on the application connection")
	}
}

func TestURL(t *testing.T) {
	c, err := parse("mysql://fixture@localhost/sample%20db?socket=%2Ftmp%2Ftest.sock&ssl-mode=disabled&statement-cache-capacity=0")
	if err != nil {
		t.Fatal(err)
	}
	if c.network != "unix" || c.address != "/tmp/test.sock" || c.username != "fixture" || c.database != "sample db" || c.tls != nil || c.capacity != 0 {
		t.Fatalf("wrong MySQL settings, addr=%q db=%q capacity=%d", c.address, c.database, c.capacity)
	}
	c, err = parse("mysql://fixture@[::1]:3308/db?sslmode=verify_identity")
	if err != nil {
		t.Fatal(err)
	}
	if c.address != "[::1]:3308" || c.tls == nil || c.tls.ServerName != "::1" || c.tls.InsecureSkipVerify || c.preferred || c.capacity != 100 {
		t.Fatal("expected a verified connection")
	}
	for _, url := range []string{
		"mysql://localhost/db?ssl-mode=unknown",
		"mysql://localhost/db?statement-cache-capacity=-1",
		"mysql://localhost/db?charset=invalid%20name",
		"mysql://localhost/db?timezone=invalid%27zone",
	} {
		if _, err := parse(url); err == nil {
			t.Errorf("accepted %q", url)
		}
	}
	e := &mysql.MyError{Code: 1054, State: "42S22", Message: "Unknown column 'not_a_column' in 'field list'"}
	if got := convertError(e).Error(); got != "error returned from database: 1054 (42S22): Unknown column 'not_a_column' in 'field list'" {
		t.Fatal(got)
	}
}

func TestParameters(t *testing.T) {
	input := []any{"", sqlx.JSON(`{"a":1}`), nil, 1.25, []byte{0, 255}}
	want := []any{mysql.TypedBytes{Type: mysql.MYSQL_TYPE_VAR_STRING, Bytes: []byte{}}, `{"a":1}`, nil, 1.25, mysql.TypedBytes{Type: mysql.MYSQL_TYPE_BLOB, Bytes: []byte{0, 255}}}
	if got := parameters(input); !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

// Captured with tauri-plugin-sql 2.6.0 on MySQL 8.0.
func TestMySQLValues(t *testing.T) {
	for _, tc := range []struct {
		col         mysql.Field
		input, want any
	}{
		{mysql.Field{Type: mysql.MYSQL_TYPE_TINY, ColumnLength: 4}, int64(1), int64(1)},
		{mysql.Field{Type: mysql.MYSQL_TYPE_TINY, ColumnLength: 1, Name: []byte("alias")}, int64(1), true},
		{mysql.Field{Type: mysql.MYSQL_TYPE_TINY, ColumnLength: 1}, int64(0), false},
		{mysql.Field{Type: mysql.MYSQL_TYPE_TINY, ColumnLength: 1}, nil, nil},
		{mysql.Field{Type: mysql.MYSQL_TYPE_LONGLONG, Flag: mysql.UNSIGNED_FLAG}, uint64(4294967296), uint64(4294967296)},
		{mysql.Field{Type: mysql.MYSQL_TYPE_BLOB, Flag: mysql.BINARY_FLAG}, []byte{0, 255, 128}, []byte{0, 255, 128}},
		{mysql.Field{Type: mysql.MYSQL_TYPE_BLOB}, []byte("한국어"), "한국어"},
		{mysql.Field{Type: mysql.MYSQL_TYPE_JSON}, []byte(`{"k":[1,true]}`), map[string]any{"k": []any{int64(1), true}}},
		{mysql.Field{Type: mysql.MYSQL_TYPE_TIME}, []byte("09:03:00"), "9:03:00.0"},
		{mysql.Field{Type: mysql.MYSQL_TYPE_TIME}, []byte("33:22:33"), nil},
		{mysql.Field{Type: mysql.MYSQL_TYPE_TIME}, []byte("-01:23:45"), nil},
		{mysql.Field{Type: mysql.MYSQL_TYPE_DATETIME}, []byte("2024-06-05 06:15:20.250000"), "2024-06-05 6:15:20.25"},
		{mysql.Field{Type: mysql.MYSQL_TYPE_TIMESTAMP}, []byte("2024-06-05 06:15:20.772911"), "2024-06-05 6:15:20.772911 +00:00:00"},
		{mysql.Field{Type: mysql.MYSQL_TYPE_NEWDECIMAL}, nil, nil},
	} {
		got, err := decode(&tc.col, tc.input)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("type %d, got %#v, %v, want %#v", tc.col.Type, got, err, tc.want)
		}
	}
	for kind, name := range map[uint8]string{mysql.MYSQL_TYPE_NEWDECIMAL: "DECIMAL", mysql.MYSQL_TYPE_VAR_STRING: "VARBINARY"} {
		_, err := decode(&mysql.Field{Type: kind, Flag: mysql.BINARY_FLAG}, []byte("1"))
		if err == nil || err.Error() != "unsupported datatype: "+name {
			t.Error(err)
		}
	}
}
