// Copyright (c) 2020 LaunchBadge, LLC
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from sqlx-core 0.8.6, src/error.rs and src/migrate/error.rs, and from sqlx-sqlite 0.8.6, src/error.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"errors"
	"fmt"
	"strings"
)

// SQLiteError is SqliteError: what SQLite itself says. Code is its extended result code.
type SQLiteError struct {
	Code    int
	Message string
}

func (e *SQLiteError) Error() string { return fmt.Sprintf("(code: %d) %s", e.Code, e.Message) }

// These are variants of Error.
var (
	ErrPoolClosed   = errors.New("attempted to acquire a connection on a closed pool")
	ErrPoolTimedOut = errors.New("pool timed out while waiting for an open connection")
)

func databaseError(e *SQLiteError) error {
	return fmt.Errorf("error returned from database: %w", e)
}

func ioError(message string) error {
	return errors.New("error communicating with database: " + message)
}

func configurationError(format string, args ...any) error {
	return fmt.Errorf("error with configuration: "+format, args...)
}

// protocolError is err_protocol!, which names the module and the line where it stands.
func protocolError(message, place string) error {
	return fmt.Errorf("encountered unexpected or invalid data: %s (sqlx_sqlite::%s)", message, place)
}

func decodeError(column int, message string) error {
	return fmt.Errorf("error occurred while decoding column %d: %s", column, message)
}

// executeError is MigrateError::Execute.
func executeError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("while executing migrations: %w", err)
}

func lossy(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }
