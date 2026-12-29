// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"net/url"
	"strings"
)

// Database is the common interface of the SQLite, MySQL and PostgreSQL pools.
type Database interface {
	Close()
	IsClosed() bool
	Migrate([]Migration) error
	Run(Query) (Result, error)
}

// Query is one SQLx execution. A nil Row discards result rows.
type Query struct {
	SQL  string
	Args []any
	Row  func(*Row) error
	// A backend can issue another query while SQLx is still returning
	// the previous connection. A page waits for the IPC round trip.
	AsyncDrop bool
}

// Return hands the connection back to the pool after the driver released
// its rows. SQLx implements PoolConnection::drop by spawning this work.
func (q Query) Return(release func()) {
	if q.AsyncDrop {
		go release()
	} else {
		release()
	}
}

// Driver corresponds to a feature selected for tauri-plugin-sql. SQLite is
// opened by the plugin because its path depends on the owning application.
type Driver struct {
	Scheme  string
	Connect func(string, bool) (Database, error)
}

// JSON distinguishes JSON parameters from parameters of type text.
type JSON string

// NewRow wraps a decoded row for a server query.
func NewRow(names []string, values []any) *Row {
	return &Row{names: names, values: values}
}

// RedactURL preserves the original URL spelling. Match redact_password from
// tauri-plugin-sql and also hide credentials supplied as URL parameters.
func RedactURL(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return raw
	}
	authority := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		authority = rest[:end]
	}
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		if user, _, ok := strings.Cut(authority[:at], ":"); ok {
			rest = user + ":***" + rest[at:]
		}
	}
	if base, q, ok := strings.Cut(rest, "?"); ok {
		parts := strings.Split(q, "&")
		for i, part := range parts {
			key, _, found := strings.Cut(part, "=")
			if !found {
				continue
			}
			name, _ := url.QueryUnescape(key)
			switch strings.ToLower(name) {
			case "password", "sslpassword", "pass", "pwd":
				parts[i] = key + "=***"
			}
		}
		rest = base + "?" + strings.Join(parts, "&")
	}
	return scheme + "://" + rest
}
