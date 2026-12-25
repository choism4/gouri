//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package main

import (
	"encoding/json"
	"os"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriplugindialog"
	"github.com/choism4/gouri/internal/port/tauripluginupdater"
)

// attachPortInstallers registers the plugins that src-tauri/src/main.rs always has beside the others.
func attachPortInstallers(reg interface{ RegisterPortPlugin(*tauri.Plugin) error }) error {
	if err := reg.RegisterPortPlugin(tauriplugindialog.Init()); err != nil {
		return err
	}
	return reg.RegisterPortPlugin(updaterOfThisRun())
}

// updaterOfThisRun has the server and the key of the runner in its configuration, as src-tauri/src/main.rs puts
// them there. That the server has no TLS is allowed in tauri.conf.json, and gouri.conf.json has no such option.
func updaterOfThisRun() *tauri.Plugin {
	updater := tauripluginupdater.Init()
	initialize := updater.Initialize
	updater.Initialize = func(app *tauri.AppHandle, raw json.RawMessage) error {
		var config map[string]any
		if err := json.Unmarshal(raw, &config); err != nil {
			return err
		}
		if config == nil {
			config = map[string]any{}
		}
		config["dangerousInsecureTransportProtocol"] = true
		if endpoint := os.Getenv("PARITY_UPDATER_ENDPOINT"); endpoint != "" {
			config["endpoints"] = []string{endpoint}
			if key, ok := os.LookupEnv("PARITY_UPDATER_PUBKEY"); ok {
				config["pubkey"] = key
			}
		}
		raw, err := json.Marshal(config)
		if err != nil {
			return err
		}
		return initialize(app, raw)
	}
	return updater
}
