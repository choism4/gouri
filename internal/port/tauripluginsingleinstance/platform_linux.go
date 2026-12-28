//go:build linux && !android

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-single-instance 2.5.5, src/platform_impl/linux.rs.

package tauripluginsingleinstance

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/choism4/gouri/internal/port/dbus"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauripluginsingleinstance/compat"
)

const dbusInterface = "org.SingleInstance.DBus"

// instanceLock owns the name on the bus until the application ends.
type instanceLock struct{ connection *dbus.Conn }

func (*instanceLock) ResourceName() string { return "single-instance-lock" }

func (l *instanceLock) Close() { _ = l.connection.Close() }

func dbusNameAndPath(identifier string, customID *string, suffix string, legacy bool) (name, objPath string) {
	if legacy {
		// Until 2.4 the crate used a fixed prefix and one path component.
		id := strings.NewReplacer(".", "_", "-", "_").Replace(identifier) + suffix
		return "org." + id + ".SingleInstance", "/org/" + id + "/SingleInstance"
	}
	base := identifier
	if customID != nil {
		base = *customID
	}
	name = base + ".SingleInstance" + suffix
	objPath = strings.NewReplacer(".", "/", "-", "_").Replace(name)
	if !strings.HasPrefix(objPath, "/") {
		objPath = "/" + objPath
	}
	return name, objPath
}

func nameFlags(plugin, zbus string) dbus.NameFlags {
	if compat.ReplacesLinuxInstance(plugin, zbus) {
		return dbus.DoNotQueue | dbus.AllowReplacement | dbus.ReplaceExisting
	}
	return dbus.DoNotQueue
}

func platformInit(cb Callback, options instanceOptions) *tauri.Plugin {
	return &tauri.Plugin{
		Name: "single-instance",
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			plugin := app.PluginVersion("single-instance")
			legacy := before(plugin, 4, 0)
			flags := nameFlags(plugin, app.PluginDependencyVersion("single-instance", "zbus"))
			name, path := dbusNameAndPath(app.Config().Identifier, options.dbusID, options.suffix(app), legacy)
			cwd, _ := os.Getwd()
			lock, second, err := acquire(name, path, flags, os.Args, cwd, func(args []string, cwd string) { cb(app, args, cwd) })
			switch {
			case err != nil:
				return err
			case second:
				app.CleanupBeforeExit()
				os.Exit(0)
			case lock != nil:
				manageInstanceLock(app, lock)
			}
			return nil
		},
	}
}

// acquire takes the name. If it is taken and cannot be replaced, the owner gets args and cwd, and second is true. Without a bus
// there is no way to find other instances, so there is neither a lock nor an error then.
func acquire(name, path string, flags dbus.NameFlags, args []string, cwd string, started func([]string, string)) (lock *instanceLock, second bool, err error) {
	if err := errors.Join(dbus.CheckName(name), dbus.CheckPath(path)); err != nil {
		return nil, false, err
	}
	connection, err := dbus.Session(func(c dbus.Call) error {
		if c.Path != path || c.Interface != "" && c.Interface != dbusInterface || c.Member != "ExecuteCallback" {
			return c.UnknownMethod()
		}
		args, cwd := c.Body.Strings(), c.Body.String()
		if c.Signature != "ass" || c.Body.Err() != nil {
			return &dbus.Error{Name: "org.freedesktop.DBus.Error.InvalidArgs", Message: "expected a list of strings and a string"}
		}
		started(args, cwd)
		return nil
	})
	if err != nil {
		slog.Warn("single-instance: D-Bus session bus unavailable, launching normally", "error", err)
		return nil, false, nil
	}
	switch err := connection.RequestNameWithFlags(name, flags); {
	case err == nil:
		return &instanceLock{connection}, false, nil
	case !errors.Is(err, dbus.ErrNameTaken):
		_ = connection.Close()
		slog.Warn("single-instance: D-Bus session bus unavailable, launching normally", "error", err)
		return nil, false, nil
	}
	defer connection.Close()
	lossy := make([]string, len(args))
	for i, arg := range args {
		lossy[i] = strings.ToValidUTF8(arg, "\uFFFD")
	}
	if _, err := connection.Call(name, path, dbusInterface, "ExecuteCallback", lossy, strings.ToValidUTF8(cwd, "\uFFFD")); err != nil {
		return nil, false, fmt.Errorf("failed to forward arguments to the running instance: %w", err)
	}
	return nil, true, nil
}
