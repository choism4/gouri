// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-plugin-sql 2.6.0, src/wrapper.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package tauripluginsql

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/sqlx"
)

// connect is DbPool::connect and ensure_database.
func (s *Instances) connect(db string, autoCreate bool) (sqlx.Database, error) {
	scheme, name, ok := strings.Cut(db, ":")
	driver, enabled := s.drivers[scheme]
	if ok && len(s.drivers) == 0 {
		return nil, errors.New("invalid connection url: " + sqlx.RedactURL(db) + " - No database driver enabled!")
	}
	if !ok || !enabled {
		return nil, errors.New("invalid connection url: " + sqlx.RedactURL(db))
	}
	if scheme != "sqlite" {
		if driver.Connect == nil {
			return nil, errors.New("invalid connection url: " + sqlx.RedactURL(db))
		}
		return driver.Connect(db, autoCreate)
	}
	folder, err := s.app.Path().AppConfigDir()
	if err != nil {
		return nil, fmt.Errorf("No App config path was found!: %w", err) //nolint:staticcheck // the text of Tauri, which panics
	}
	if autoCreate {
		if err := os.MkdirAll(folder, 0o777); err != nil { //nolint:gosec // as create_dir_all, with the umask
			return nil, fmt.Errorf("Couldn't create app config dir: %w", err) //nolint:staticcheck // the text of Tauri, which panics
		}
	}
	address := "sqlite:" + rustpath.Host.Join(folder, name)
	exists, err := sqlx.DatabaseExists(address)
	switch {
	case exists:
	case autoCreate:
		if err := sqlx.CreateDatabase(address, s.library); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		return nil, errors.New("database " + db + " does not exist")
	}
	return sqlx.Connect(address, s.library)
}
