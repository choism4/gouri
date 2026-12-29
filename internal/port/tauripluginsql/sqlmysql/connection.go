// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlmysql

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/go-mysql-org/go-mysql/client"
	"github.com/go-mysql-org/go-mysql/mysql"
)

// Use database/sql for the pool, maintenance and migrations. The page side
// also needs the client field metadata for BOOLEAN, aliases and binary types.
type connector struct {
	*options
	scripts bool
}

func (c connector) Driver() driver.Driver            { return c }
func (c connector) Open(string) (driver.Conn, error) { return c.Connect(context.Background()) }

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	dialer := net.Dialer{Timeout: 30 * time.Second}
	// Bound the initial MySQL handshake and session setup by the pool's
	// acquisition timeout. The driver uses ctx for dialing only.
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		socket, err := dialer.DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		if d, ok := ctx.Deadline(); ok {
			if err := socket.SetDeadline(d); err != nil {
				_ = socket.Close()
				return nil, err
			}
		}
		return socket, nil
	}
	connect := func(useTLS bool) (*client.Conn, error) {
		return client.ConnectWithDialer(ctx, c.network, c.address, c.username, c.password, c.database, dial, func(conn *client.Conn) error {
			if useTLS {
				conn.SetTLSConfig(c.tls)
			}
			// SQLx reports matched rows even when the stored value is unchanged.
			if err := conn.SetCapability(mysql.CLIENT_FOUND_ROWS); err != nil {
				return err
			}
			if c.scripts {
				return conn.SetCapability(mysql.CLIENT_MULTI_STATEMENTS)
			}
			return conn.SetCapability(mysql.CLIENT_PS_MULTI_RESULTS)
		})
	}
	conn, err := connect(c.tls != nil)
	if err != nil && c.preferred && strings.HasSuffix(err.Error(), "MySQL Server does not support TLS required by the client") {
		conn, err = connect(false)
	}
	if err != nil {
		return nil, err
	}
	r, err := conn.Execute(c.init)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	r.Close()
	if err := conn.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &connection{Conn: conn, statements: statements{capacity: c.capacity}, scripts: c.scripts}, nil
}

type connection struct {
	*client.Conn
	statements
	scripts bool
	broken  bool
}

func (c *connection) IsValid() bool { return !c.broken }
func (c *connection) Ping(ctx context.Context) error {
	if err := c.setDeadline(ctx); err != nil {
		return err
	}
	if err := c.Conn.Ping(); err != nil {
		return err
	}
	return c.SetDeadline(time.Time{})
}

// Keep deadlines scoped to pool checks and maintenance. A successful ping
// hands the connection back to the caller for unbounded app queries.
func (c *connection) setDeadline(ctx context.Context) error {
	if c.broken {
		return driver.ErrBadConn
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	return c.SetDeadline(deadline)
}
func (c *connection) Begin() (driver.Tx, error) {
	if err := c.Conn.Begin(); err != nil {
		return nil, err
	}
	return c.Conn, nil
}

// The maintenance queries use QueryContext/ExecContext. Prepared statements
// for app queries are managed on the underlying connection by prepare.
func (c *connection) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }

func argsOf(parameters []driver.NamedValue) []any {
	args := make([]any, len(parameters))
	for i, param := range parameters {
		args[i] = param.Value
	}
	return args
}

func (c *connection) ExecContext(ctx context.Context, q string, parameters []driver.NamedValue) (driver.Result, error) {
	if err := c.setDeadline(ctx); err != nil {
		return nil, err
	}
	var n uint64
	if c.scripts && len(parameters) == 0 {
		r, err := c.ExecuteMultiple(q, func(r *mysql.Result, _ error) {
			if r != nil {
				n += r.AffectedRows
				r.Close()
			}
		})
		if r != nil {
			r.Close()
		}
		return driver.RowsAffected(n), err
	}
	r, err := c.Execute(q, argsOf(parameters)...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return driver.RowsAffected(r.AffectedRows), nil
}

func (c *connection) QueryContext(ctx context.Context, q string, parameters []driver.NamedValue) (driver.Rows, error) {
	if err := c.setDeadline(ctx); err != nil {
		return nil, err
	}
	r, err := c.Execute(q, argsOf(parameters)...)
	if err != nil {
		return nil, err
	}
	return &rows{Result: r}, nil
}

type rows struct {
	*mysql.Result
	index int
}

func (r *rows) Close() error { r.Result.Close(); return nil }
func (r *rows) Columns() []string {
	cols := make([]string, len(r.Fields))
	for i, f := range r.Fields {
		cols[i] = string(f.Name)
	}
	return cols
}

func (r *rows) Next(dest []driver.Value) error {
	if r.index == len(r.Values) {
		return io.EOF
	}
	for i, v := range r.Values[r.index] {
		val := v.Value()
		if n, ok := val.(uint64); ok {
			val = int64(n)
		}
		dest[i] = val
	}
	r.index++
	return nil
}

func (c *connection) handle(err error) error {
	var e *mysql.MyError
	if err != nil && !errors.As(err, &e) {
		c.broken = true
	}
	return convertError(err)
}
