// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlmysql

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/go-mysql-org/go-mysql/mysql"

	"github.com/choism4/gouri/internal/port/sqlx"
)

// Driver enables mysql: connections.
func Driver() sqlx.Driver {
	return sqlx.Driver{Scheme: "mysql", Connect: connect}
}

type pool struct{ *sqlx.Server }

type options struct {
	address, network, username, password, database string
	init                                           string
	tls                                            *tls.Config
	preferred                                      bool
	capacity                                       int
}

func connect(raw string, create bool) (sqlx.Database, error) {
	cfg, err := parse(raw)
	if err != nil {
		return nil, err
	}
	maintenance := *cfg
	maintenance.database = ""
	server, err := sqlx.OpenServer(raw, create, sqlx.ServerOptions{
		Database: cfg.database, Maintenance: connector{&maintenance, false}, Target: connector{cfg, false},
		Migrations: connector{cfg, true}, ConvertError: convertError,
	})
	if err != nil {
		return nil, err
	}
	return &pool{server}, nil
}

func parse(raw string) (*options, error) {
	bad := errors.New("error with configuration: invalid MySQL URL")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "mysql" {
		return nil, bad
	}
	cfg := &options{}
	host := u.Hostname()
	if host == "" {
		host = "localhost"
	}
	port := u.Port()
	if port == "" {
		port = "3306"
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return nil, bad
	}
	cfg.network, cfg.address = "tcp", net.JoinHostPort(host, port)
	cfg.username = u.User.Username()
	if cfg.username == "" {
		cfg.username = "root"
	}
	cfg.password, _ = u.User.Password()
	cfg.database = strings.TrimLeft(u.Path, "/")

	q := u.Query()
	if sock := q.Get("socket"); sock != "" {
		cfg.network, cfg.address = "unix", sock
	}
	charset := q.Get("charset")
	if charset == "" {
		charset = "utf8mb4"
	}
	collation := q.Get("collation")
	if collation == "" && charset == "utf8mb4" {
		collation = "utf8mb4_unicode_ci"
	}
	if !validName(charset) || !validName(collation) {
		return nil, bad
	}
	zone := option(q, "timezone", "time-zone")
	if zone == "" {
		zone = "+00:00"
	}
	if !validName(strings.NewReplacer("+", "", "-", "", ":", "", "/", "").Replace(zone)) {
		return nil, bad
	}
	cfg.init = "SET sql_mode=(SELECT CONCAT(@@sql_mode, ',PIPES_AS_CONCAT,NO_ENGINE_SUBSTITUTION')), time_zone='" + zone + "', NAMES " + charset
	if collation != "" {
		cfg.init += " COLLATE " + collation
	}
	capacity := 100
	if v := q.Get("statement-cache-capacity"); v != "" {
		capacity, err = strconv.Atoi(v)
		if err != nil || capacity < 0 {
			return nil, bad
		}
	}
	if err := tlsOptions(cfg, q, host); err != nil {
		return nil, err
	}
	cfg.capacity = capacity
	return cfg, nil
}

func validName(text string) bool {
	for _, r := range text {
		if r != '_' && (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
			return false
		}
	}
	return true
}

func option(q url.Values, names ...string) string {
	for _, name := range names {
		if q.Has(name) {
			return q.Get(name)
		}
	}
	return ""
}

func tlsOptions(cfg *options, q url.Values, host string) error {
	mode := strings.ToLower(option(q, "sslmode", "ssl-mode"))
	switch mode {
	case "disabled":
		return nil
	case "", "preferred":
		cfg.preferred = true
	case "required", "verify_ca", "verify_identity":
	default:
		return fmt.Errorf("error with configuration: unknown value %q for `ssl_mode`", mode)
	}
	ca := option(q, "sslca", "ssl-ca")
	cert, key := option(q, "sslcert", "ssl-cert"), option(q, "sslkey", "ssl-key")

	opts := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if ca != "" {
		pem, err := os.ReadFile(ca)
		if err != nil {
			return err
		}
		opts.RootCAs = x509.NewCertPool()
		if !opts.RootCAs.AppendCertsFromPEM(pem) {
			return errors.New("error with configuration: invalid root certificate")
		}
	}
	if cert != "" || key != "" {
		pair, err := tls.LoadX509KeyPair(cert, key)
		if err != nil {
			return err
		}
		opts.Certificates = []tls.Certificate{pair}
	}
	if mode == "verify_ca" {
		// This mode verifies the chain to a trusted root without checking
		// the DNS name. Delegate certificate verification to crypto/x509.
		opts.InsecureSkipVerify = true //nolint:gosec // VerifyConnection below enforces CA verification
		opts.VerifyConnection = func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("missing server certificate")
			}
			chain := x509.NewCertPool()
			for _, cert := range state.PeerCertificates[1:] {
				chain.AddCert(cert)
			}
			_, err := state.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: opts.RootCAs, Intermediates: chain})
			return err
		}
	}
	// SQLx uses certificate verification for the two verify modes.
	if mode == "required" || cfg.preferred {
		opts.InsecureSkipVerify = true //nolint:gosec // SQLx SSL mode
	}
	cfg.tls = opts
	return nil
}

func convertError(err error) error {
	if err == nil {
		return nil
	}
	var e *mysql.MyError
	if errors.As(err, &e) {
		if e.State == "" {
			return fmt.Errorf("error returned from database: %d: %s", e.Code, e.Message)
		}
		return fmt.Errorf("error returned from database: %d (%s): %s", e.Code, e.State, e.Message)
	}
	return fmt.Errorf("error communicating with database: %w", err)
}
