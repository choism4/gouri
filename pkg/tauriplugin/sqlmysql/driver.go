//go:build (darwin && !ios) || (linux && !android) || windows

// Package sqlmysql enables the mysql feature of tauri-plugin-sql in Go.
// Pass Driver to tauriplugin.SQLDrivers when registering the SQL plugin.
package sqlmysql

import (
	"github.com/choism4/gouri/internal/port/tauripluginsql/sqlmysql"
	"github.com/choism4/gouri/pkg/tauriplugin"
)

// Driver enables mysql: connections for the Tauri SQL plugin.
func Driver() tauriplugin.SQLDriver { return sqlmysql.Driver() }
