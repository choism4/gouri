//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package main

import (
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriplugindialog"
)

// attachPortInstallers registers the plugins that src-tauri/src/main.rs always has beside the others.
func attachPortInstallers(reg interface{ RegisterPortPlugin(*tauri.Plugin) error }) error {
	return reg.RegisterPortPlugin(tauriplugindialog.Init())
}
