// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-updater 2.14.1, src/config.rs.

package tauripluginupdater

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/url"
)

// WindowsUpdateInstallMode is config::WindowsUpdateInstallMode. The zero value is Passive.
type WindowsUpdateInstallMode int

const (
	Passive WindowsUpdateInstallMode = iota
	BasicUi
	Quiet
)

func (m *WindowsUpdateInstallMode) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	name, ok := v.(string)
	if !ok {
		return ipc.InvalidType(v, "string or map")
	}
	switch name {
	case "basicUi":
		*m = BasicUi
	case "quiet":
		*m = Quiet
	case "passive":
		*m = Passive
	default:
		return fmt.Errorf("unknown variant `%s`, expected one of `basicUi`, `quiet`, `passive`", name)
	}
	return nil
}

func (m WindowsUpdateInstallMode) msiexecArgs() []string {
	return []string{map[WindowsUpdateInstallMode]string{BasicUi: "/qb+", Quiet: "/quiet", Passive: "/passive"}[m]}
}

func (m WindowsUpdateInstallMode) msiRestartAfterInstallArgs() []string {
	return []string{"AUTOLAUNCHAPP=True"}
}

func (m WindowsUpdateInstallMode) nsisArgs() []string {
	// `/P`: Passive
	// `/S`: Silent
	// `/R`: Restart
	switch m {
	case Passive:
		return []string{"/P"}
	case Quiet:
		return []string{"/S"}
	}
	return nil
}

func (m WindowsUpdateInstallMode) nsisRestartAfterInstallArgs() []string {
	if m == BasicUi {
		return nil
	}
	return []string{"/R"}
}

// WindowsConfig is config::WindowsConfig.
type WindowsConfig struct {
	InstallerArgs []string
	InstallMode   WindowsUpdateInstallMode
}

func (c *WindowsConfig) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return decodeStruct(v, "WindowsConfig",
		field{serdejson.Field{Name: "installerArgs", Aliases: []string{"installer-args"}, Default: true}, &c.InstallerArgs},
		field{serdejson.Field{Name: "installMode", Aliases: []string{"install-mode"}, Default: true}, &c.InstallMode})
}

// Config is config::Config.
type Config struct {
	DangerousInsecureTransportProtocol bool
	DangerousAcceptInvalidCerts        bool
	DangerousAcceptInvalidHostnames    bool
	Endpoints                          []*url.URL
	Pubkey                             string
	RequireSignedVersion               bool
	AllowDowngrades                    bool
	Windows                            *WindowsConfig
}

func (c *Config) UnmarshalJSON(data []byte) error {
	return c.decode(data, updaterAPI{})
}

func (c *Config) decode(data []byte, api updaterAPI) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	v = jsonValue(v)
	flag := func(name, alias string) serdejson.Field {
		return serdejson.Field{Name: name, Aliases: []string{alias}, Default: true}
	}
	fields := []field{
		{flag("dangerousInsecureTransportProtocol", "dangerous-insecure-transport-protocol"), &c.DangerousInsecureTransportProtocol},
		{flag("dangerousAcceptInvalidCerts", "dangerous-accept-invalid-certs"), &c.DangerousAcceptInvalidCerts},
		{flag("dangerousAcceptInvalidHostnames", "dangerous-accept-invalid-hostnames"), &c.DangerousAcceptInvalidHostnames},
		{serdejson.Field{Name: "endpoints", Default: true}, func(v any) error { return decodeURLs(v, &c.Endpoints) }},
		{serdejson.Field{Name: "pubkey"}, &c.Pubkey},
		{flag("requireSignedVersion", "require-signed-version"), &c.RequireSignedVersion},
	}
	if !api.before(12) {
		fields = append(fields, field{flag("allowDowngrades", "allow-downgrades"), &c.AllowDowngrades})
	}
	fields = append(fields, field{serdejson.Field{Name: "windows", Optional: true}, &c.Windows})
	if err := decodeStruct(v, "Config", fields...); err != nil {
		return err
	}
	return validateEndpoints(c.Endpoints, c.DangerousInsecureTransportProtocol)
}

// validateEndpoints is validate_endpoints. A debug build of Tauri only warns, and here a program of gouri dev.
func validateEndpoints(endpoints []*url.URL, dangerousInsecureTransportProtocol bool) error {
	if dangerousInsecureTransportProtocol {
		return nil
	}
	for _, u := range endpoints {
		if u.Scheme() == "https" {
			continue
		}
		if !buildmode.Development() {
			return ErrInsecureTransportProtocol
		}
		fmt.Fprintf(os.Stderr, "[\x1b[33mWARNING\x1b[0m] The updater endpoint \"%s\" doesn't use `https` protocol. This is allowed in development but will fail in release builds.\n", u)
		fmt.Fprintln(os.Stderr, "[\x1b[33mWARNING\x1b[0m] if this is a desired behavior, you can enable `dangerousInsecureTransportProtocol` in the plugin configuration")
	}
	return nil
}

// field is a field of a struct with the place it goes to, or a func(any) error that takes it.
type field struct {
	serdejson.Field
	dst any
}

// decodeStruct is what serde derives for a struct, for a value that serdejson.Parse returned. The first wrong value counts.
func decodeStruct(v any, name string, fields ...field) error {
	decode := func(f field, value any) error {
		if f.Optional && value == nil {
			return nil
		}
		if take, ok := f.dst.(func(any) error); ok {
			return take(value)
		}
		return ipc.DecodeValue(value, f.dst)
	}
	names := make([]serdejson.Field, len(fields))
	for i, f := range fields {
		names[i] = f.Field
	}
	switch v := v.(type) {
	case *serdejson.Object:
		seen := make([]bool, len(fields))
		for _, pair := range v.Pairs {
			i := slices.IndexFunc(names, func(f serdejson.Field) bool { return f.Name == pair.Key || slices.Contains(f.Aliases, pair.Key) })
			if i < 0 {
				continue
			}
			if seen[i] {
				return fmt.Errorf("duplicate field `%s`", names[i].Name)
			}
			seen[i] = true
			if err := decode(fields[i], pair.Val); err != nil {
				return err
			}
		}
	case []any:
		for i := range min(len(v), len(fields)) {
			if err := decode(fields[i], v[i]); err != nil {
				return err
			}
		}
	default:
		return ipc.InvalidType(v, "struct "+name)
	}
	_, err := serdejson.NamedStruct(v, name, names...) // what is missing or too much
	return err
}

func decodeURL(v any, dst **url.URL) error {
	text, ok := v.(string)
	if !ok {
		return ipc.InvalidType(v, "a string representing an URL")
	}
	u, err := url.Parse(text)
	if err != nil {
		return fmt.Errorf("%w: %s", err, ipc.DebugString(text))
	}
	*dst = u
	return nil
}

func decodeURLs(v any, dst *[]*url.URL) error {
	list, ok := v.([]any)
	if !ok {
		return ipc.InvalidType(v, "a sequence")
	}
	*dst = make([]*url.URL, len(list))
	for i, item := range list {
		if err := decodeURL(item, &(*dst)[i]); err != nil {
			return err
		}
	}
	return nil
}

// substitute replaces the variables of an endpoint, which the parser of URLs encodes in a path but not in a
// query.
func substitute(endpoint string, variables [][2]string) string {
	for _, v := range variables {
		endpoint = strings.ReplaceAll(endpoint, "%7B%7B"+v[0]+"%7D%7D", v[1])
	}
	for _, v := range variables {
		endpoint = strings.ReplaceAll(endpoint, "{{"+v[0]+"}}", v[1])
	}
	return endpoint
}
