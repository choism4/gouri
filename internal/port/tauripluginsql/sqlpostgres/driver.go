// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlpostgres

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/choism4/gouri/internal/port/sqlx"
)

// Driver enables postgres: connections.
func Driver() sqlx.Driver {
	return sqlx.Driver{Scheme: "postgres", Connect: connect}
}

type pool struct {
	*sqlx.Server
	capacity int
}

func connect(raw string, create bool) (sqlx.Database, error) {
	cfg, capacity, err := parse(raw)
	if err != nil {
		return nil, err
	}
	maintenance := cfg.Copy()
	maintenance.Database = "postgres"
	if cfg.Database == "postgres" {
		maintenance.Database = "template1"
	}
	server, err := sqlx.OpenServer(raw, create, sqlx.ServerOptions{
		Postgres: true, Database: cfg.Database,
		Maintenance: stdlib.GetConnector(*maintenance),
		Target:      stdlib.GetConnector(*cfg), ConvertError: convertError,
	})
	if err != nil {
		return nil, err
	}
	return &pool{server, capacity}, nil
}

func parse(raw string) (*pgx.ConnConfig, int, error) {
	bad := errors.New("error with configuration: invalid PostgreSQL URL")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" {
		return nil, 0, bad
	}
	q := url.Values{}
	capacity := 100
	var options []string
	// Reproduce SQLx URL aliases and its ordering of repeated options.
	for part := range strings.SplitSeq(u.RawQuery, "&") {
		k, v, _ := strings.Cut(part, "=")
		k, err = url.QueryUnescape(k)
		if err != nil {
			return nil, 0, bad
		}
		v, err = url.QueryUnescape(v)
		if err != nil {
			return nil, 0, bad
		}
		switch k {
		case "sslmode", "ssl-mode":
			q.Set("sslmode", v)
		case "sslrootcert", "ssl-root-cert", "ssl-ca":
			q.Set("sslrootcert", v)
		case "sslcert", "ssl-cert":
			q.Set("sslcert", v)
		case "sslkey", "ssl-key":
			q.Set("sslkey", v)
		case "host", "port", "user", "password", "application_name":
			q.Set(k, v)
		case "dbname":
			q.Set("database", v)
		case "hostaddr":
			if net.ParseIP(v) == nil {
				return nil, 0, bad
			}
			q.Set("host", v)
		case "options":
			options = append(options, v)
		case "statement-cache-capacity":
			capacity, err = strconv.Atoi(v)
			if err != nil || capacity < 0 {
				return nil, 0, bad
			}
		default:
			if key, ok := strings.CutPrefix(k, "options["); ok && strings.HasSuffix(key, "]") {
				options = append(options, "-c", strings.TrimSuffix(key, "]")+"="+v)
			}
		}
	}
	if len(options) != 0 {
		q.Set("options", strings.Join(options, " "))
	}
	u.RawQuery = q.Encode()
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		return nil, 0, bad
	}
	if cfg.Database == "" {
		cfg.Database = cfg.User
	}
	cfg.RuntimeParams["timezone"] = "UTC"
	cfg.RuntimeParams["datestyle"] = "ISO, MDY"
	cfg.RuntimeParams["client_encoding"] = "UTF8"
	cfg.RuntimeParams["extra_float_digits"] = "2"
	return cfg, capacity, nil
}

func convertError(err error) error {
	if err == nil {
		return nil
	}
	var e *pgconn.PgError
	if errors.As(err, &e) {
		return errors.New("error returned from database: " + e.Message)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return sqlx.ErrPoolTimedOut
	}
	var parse *pgconn.ParseConfigError
	if errors.As(err, &parse) {
		return errors.New("error with configuration: invalid PostgreSQL URL")
	}
	return fmt.Errorf("error communicating with database: %w", err)
}
