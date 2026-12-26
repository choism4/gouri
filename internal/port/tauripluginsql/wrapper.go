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
func (s *Instances) connect(db string, autoCreate bool) (*sqlx.Pool, error) {
	scheme, name, ok := strings.Cut(db, ":")
	if !ok || scheme != "sqlite" {
		return nil, errors.New("invalid connection url: " + db)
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
