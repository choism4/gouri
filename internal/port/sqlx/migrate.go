// Copyright (c) 2020 LaunchBadge, LLC
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from sqlx-core 0.8.6, src/migrate/migrator.rs and src/migrate/migration.rs, and from sqlx-sqlite 0.8.6,
// src/migrate.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"bytes"
	"crypto/sha512"
	"fmt"
	"time"
)

// Migration is a step in the history of a database.
type Migration struct {
	Version          int64
	Description, SQL string
}

// The text of a table stays in the database, so it has every space of sqlx.
const (
	createMigrations = `
CREATE TABLE IF NOT EXISTS _sqlx_migrations (
    version BIGINT PRIMARY KEY,
    description TEXT NOT NULL,
    installed_on TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    success BOOLEAN NOT NULL,
    checksum BLOB NOT NULL,
    execution_time BIGINT NOT NULL
);
                `
	dirtyMigration   = "SELECT version FROM _sqlx_migrations WHERE success = false ORDER BY version LIMIT 1"
	listMigrations   = "SELECT version, checksum FROM _sqlx_migrations ORDER BY version"
	insertMigration  = "INSERT INTO _sqlx_migrations ( version, description, success, checksum, execution_time ) VALUES ( ?1, ?2, TRUE, ?3, -1 )"
	measureMigration = "UPDATE _sqlx_migrations SET execution_time = ?1 WHERE version = ?2"
)

// Migrate is Migrator::run: it runs the migrations that the database does not have yet, in the order of the list.
func (p *Pool) Migrate(migrations []Migration) error {
	c, err := p.acquire()
	if err != nil {
		return executeError(err)
	}
	defer p.release(c)
	return c.migrate(migrations)
}

func (c *connection) migrate(migrations []Migration) error {
	if _, err := c.run(createMigrations, nil, false, nil); err != nil {
		return executeError(err)
	}
	var dirty *int64
	if _, err := c.run(dirtyMigration, []any{}, true, func(r *Row) error {
		version, err := versionOf(r)
		dirty = &version
		return err
	}); err != nil {
		return executeError(err)
	}
	if dirty != nil {
		return fmt.Errorf("migration %d is partially applied; fix and remove row from `_sqlx_migrations` table", *dirty)
	}
	var done []applied
	if _, err := c.run(listMigrations, []any{}, true, func(r *Row) error {
		version, err := versionOf(r)
		if err != nil {
			return err
		}
		checksum, err := checksumOf(r)
		done = append(done, applied{version, checksum})
		return err
	}); err != nil {
		return executeError(err)
	}
	return verifyMigrations(migrations, done, c.apply)
}

type applied struct {
	version  int64
	checksum []byte
}

func verifyMigrations(migrations []Migration, done []applied, apply func(Migration, []byte) error) error {
	known := map[int64]bool{}
	for _, m := range migrations {
		known[m.Version] = true
	}
	checksums := map[int64][]byte{}
	for _, a := range done {
		if !known[a.version] {
			return fmt.Errorf("migration %d was previously applied but is missing in the resolved migrations", a.version)
		}
		checksums[a.version] = a.checksum
	}
	for _, m := range migrations {
		sum := sha512.Sum384([]byte(m.SQL))
		if before, ok := checksums[m.Version]; !ok {
			if err := apply(m, sum[:]); err != nil {
				return err
			}
		} else if !bytes.Equal(before, sum[:]) {
			return fmt.Errorf("migration %d was previously applied but has been modified", m.Version)
		}
	}
	return nil
}

// apply runs a migration and notes it in one transaction.
func (c *connection) apply(m Migration, checksum []byte) error {
	if err := c.execute("BEGIN"); err != nil {
		return executeError(err)
	}
	start := time.Now()
	if _, err := c.run(m.SQL, nil, false, nil); err != nil {
		_ = c.execute("ROLLBACK")
		return fmt.Errorf("while executing migration %d: %w", m.Version, err)
	}
	if _, err := c.run(insertMigration, []any{m.Version, m.Description, checksum}, true, nil); err != nil {
		_ = c.execute("ROLLBACK")
		return executeError(err)
	}
	if err := c.execute("COMMIT"); err != nil {
		_ = c.execute("ROLLBACK")
		return executeError(err)
	}
	_, err := c.run(measureMigration, []any{time.Since(start).Nanoseconds(), m.Version}, true, nil)
	return executeError(err)
}

func versionOf(r *Row) (int64, error) {
	switch v := r.Value(0).(type) {
	case int64:
		return v, nil
	case nil:
		return 0, nil // The number of a NULL is 0, and its bytes are none.
	default:
		return 0, mismatchedTypes(0, "i64", "INTEGER", v)
	}
}

func checksumOf(r *Row) ([]byte, error) {
	switch v := r.Value(1).(type) {
	case []byte:
		return v, nil
	case string:
		return []byte(v), nil
	case nil:
		return nil, nil
	default:
		return nil, mismatchedTypes(1, "alloc::vec::Vec<u8>", "BLOB", v)
	}
}

func mismatchedTypes(column int, rust, sql string, v any) error {
	found := "TEXT"
	switch v.(type) {
	case int64:
		found = "INTEGER"
	case float64:
		found = "REAL"
	case []byte:
		found = "BLOB"
	}
	return decodeError(column, fmt.Sprintf("mismatched types; Rust type `%s` (as SQL type `%s`) is not compatible with SQL type `%s`", rust, sql, found))
}
