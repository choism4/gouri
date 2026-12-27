// Copyright (c) 2020 LaunchBadge, LLC
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Adapted from sqlx 0.8.6, sqlx-mysql and sqlx-postgres, src/migrate.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"hash/crc32"
	"strconv"
	"strings"
	"time"
)

// ServerOptions describes a SQLx server pool. Maintenance connects without
// selecting the target database so that an absent database can be created.
// Migrations, if provided, is only used for trusted migration scripts.
type ServerOptions struct {
	Postgres                        bool
	Database                        string
	Maintenance, Target, Migrations driver.Connector
	ConvertError                    func(error) error
}

// Server holds the common database lifecycle and migration state.
type Server struct {
	db      *sql.DB
	options ServerOptions
	*queue[*serverConn]
}

type serverConn struct {
	*sql.Conn
	lifetime
}

func (c *serverConn) ping(ctx context.Context) bool { return c.PingContext(ctx) == nil }
func (c *serverConn) close()                        { _ = c.Conn.Close() }

// OpenServer follows ensure_database in tauri-plugin-sql and tests the first
// connection before publishing the pool to other callers.
func OpenServer(raw string, create bool, opts ServerOptions) (*Server, error) {
	if opts.Database == "" {
		return nil, configurationError("DATABASE_URL does not specify a database")
	}
	if strings.IndexByte(opts.Database, 0) >= 0 {
		return nil, configurationError("invalid database name")
	}
	if err := opts.ensureDatabase(raw, create); err != nil {
		return nil, err
	}
	db := sql.OpenDB(opts.Target)
	// Keep each sql.Conn checked out until SQLx evicts it. database/sql
	// would otherwise reset open transactions and use the last idle
	// connection first. SQLx takes the oldest idle connection instead.
	db.SetMaxIdleConns(0)
	queue := newQueue(func(ctx context.Context) (*serverConn, error) {
		c, err := db.Conn(ctx)
		if err != nil {
			return nil, opts.convert(err)
		}
		return &serverConn{Conn: c}, nil
	})
	server := &Server{db: db, options: opts, queue: queue}
	c, err := queue.acquire()
	if err != nil {
		server.Close()
		return nil, err
	}
	queue.release(c)
	go queue.maintain()
	return server, nil
}

func (o ServerOptions) convert(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrPoolTimedOut
	}
	return o.ConvertError(err)
}

func (o ServerOptions) ensureDatabase(raw string, create bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), acquireTimeout)
	defer cancel()
	db := sql.OpenDB(o.Maintenance)
	defer db.Close()
	check, quote := "SELECT EXISTS(SELECT 1 FROM INFORMATION_SCHEMA.SCHEMATA WHERE SCHEMA_NAME = ?)", "`"
	if o.Postgres {
		check, quote = "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)", `"`
	}
	var exists bool
	err := db.QueryRowContext(ctx, check, o.Database).Scan(&exists)
	switch {
	case err == nil && exists:
		return nil
	case create:
		name := quote + strings.ReplaceAll(o.Database, quote, quote+quote) + quote
		_, err = db.ExecContext(ctx, "CREATE DATABASE "+name)
		return o.convert(err)
	case err != nil:
		return o.convert(err)
	default:
		return errors.New("database " + RedactURL(raw) + " does not exist")
	}
}

// Close waits for active sessions and then closes the underlying driver.
func (p *Server) Close() {
	p.queue.Close()
	_ = p.db.Close()
}

// Acquire leases one physical connection until the returned release call.
func (p *Server) Acquire() (*sql.Conn, func(), error) {
	c, err := p.acquire()
	if err != nil {
		return nil, nil, err
	}
	return c.Conn, func() { p.release(c) }, nil
}

// Migrate holds the same advisory lock and writes the same metadata as SQLx.
// A migration may include several statements. No page query uses its connector.
func (p *Server) Migrate(migrations []Migration) error {
	if p.IsClosed() {
		return executeError(ErrPoolClosed)
	}
	o := p.options
	var conn *sql.Conn
	var release func()
	var err error
	if o.Migrations != nil {
		m := sql.OpenDB(o.Migrations)
		defer m.Close()
		ctx, cancel := context.WithTimeout(context.Background(), acquireTimeout)
		conn, err = m.Conn(ctx)
		cancel()
		err = o.convert(err)
		release = func() { _ = conn.Close() }
	} else {
		conn, release, err = p.Acquire()
	}
	if err != nil {
		return executeError(err)
	}
	defer release()
	ctx := context.Background()
	unlock, err := o.lock(ctx, conn)
	if err != nil {
		return executeError(o.convert(err))
	}
	err = o.migrate(ctx, conn, migrations)
	if e := unlock(); e != nil {
		// Do not hand a connection that could still hold a lock to a caller.
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		if err == nil {
			return executeError(o.convert(e))
		}
	}
	return err
}

func (o ServerOptions) lock(ctx context.Context, conn *sql.Conn) (func() error, error) {
	id := int64(0x3d32ad9e) * int64(crc32.ChecksumIEEE([]byte(o.Database)))
	if o.Postgres {
		if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", id); err != nil {
			return nil, err
		}
		return func() error { _, err := conn.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", id); return err }, nil
	}
	key := strconv.FormatInt(id, 16)
	var held bool
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, -1)", key).Scan(&held); err != nil {
		return nil, err
	}
	if !held {
		return nil, errors.New("could not acquire database migration lock")
	}
	return func() error { _, err := conn.ExecContext(ctx, "SELECT RELEASE_LOCK(?)", key); return err }, nil
}

func (o ServerOptions) migrate(ctx context.Context, conn *sql.Conn, migrations []Migration) error {
	create := createMigrations
	if o.Postgres {
		create = strings.NewReplacer("TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP", "TIMESTAMPTZ NOT NULL DEFAULT now()", "BLOB", "BYTEA").Replace(create)
	}
	if _, err := conn.ExecContext(ctx, create); err != nil {
		return executeError(o.convert(err))
	}
	var dirty int64
	if err := conn.QueryRowContext(ctx, dirtyMigration).Scan(&dirty); err == nil {
		return fmt.Errorf("migration %d is partially applied; fix and remove row from `_sqlx_migrations` table", dirty)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return executeError(o.convert(err))
	}
	rows, err := conn.QueryContext(ctx, listMigrations)
	if err != nil {
		return executeError(o.convert(err))
	}
	defer rows.Close()
	var done []applied
	for rows.Next() {
		var v applied
		if err := rows.Scan(&v.version, &v.checksum); err != nil {
			return executeError(o.convert(err))
		}
		done = append(done, v)
	}
	if err := rows.Err(); err != nil {
		return executeError(o.convert(err))
	}
	return verifyMigrations(migrations, done, func(m Migration, sum []byte) error {
		return o.apply(ctx, conn, m, sum)
	})
}

func (o ServerOptions) apply(ctx context.Context, conn *sql.Conn, m Migration, sum []byte) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return executeError(o.convert(err))
	}
	defer tx.Rollback()
	start := time.Now()
	const insert = "INSERT INTO _sqlx_migrations (version,description,success,checksum,execution_time) VALUES "
	if !o.Postgres {
		// MySQL DDL may commit the transaction implicitly. Preserve the dirty
		// row if the script fails partway through.
		if _, err := tx.ExecContext(ctx, insert+"(?,?,FALSE,?,-1)", m.Version, m.Description, sum); err != nil {
			return executeError(o.convert(err))
		}
	}
	if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
		return fmt.Errorf("while executing migration %d: %w", m.Version, o.convert(err))
	}
	measure := "UPDATE _sqlx_migrations SET execution_time = ? WHERE version = ?"
	if o.Postgres {
		_, err = tx.ExecContext(ctx, insert+"($1,$2,TRUE,$3,-1)", m.Version, m.Description, sum)
		measure = "UPDATE _sqlx_migrations SET execution_time = $1 WHERE version = $2"
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE _sqlx_migrations SET success = TRUE WHERE version = ?", m.Version)
	}
	if err != nil {
		return executeError(o.convert(err))
	}
	if err := tx.Commit(); err != nil {
		return executeError(o.convert(err))
	}
	_, err = conn.ExecContext(ctx, measure, time.Since(start).Nanoseconds(), m.Version)
	return executeError(o.convert(err))
}
