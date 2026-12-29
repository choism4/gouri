//go:build (darwin && !ios) || (linux && !android) || windows

// Package sqlpostgres enables the postgres feature of tauri-plugin-sql in Go.
// Pass Driver to tauriplugin.SQLDrivers when registering the SQL plugin.
package sqlpostgres

import (
	"github.com/choism4/gouri/internal/port/tauripluginsql/sqlpostgres"
	"github.com/choism4/gouri/pkg/tauriplugin"
)

// Driver enables postgres: connections for the Tauri SQL plugin.
func Driver() tauriplugin.SQLDriver { return sqlpostgres.Driver() }
