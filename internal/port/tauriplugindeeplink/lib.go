//go:build (darwin && !ios) || windows || (linux && !android)

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-deep-link 2.6.3, src/lib.rs, src/commands.rs and src/error.rs.

// Package tauriplugindeeplink translates tauri-plugin-deep-link 2.6.3.
package tauriplugindeeplink

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"sync"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
)

//go:embed api-iife.js
var globalAPI string

const newURL = "deep-link://new-url"

// ErrUnsupportedPlatform is Error::UnsupportedPlatform: a scheme of an application for macOS is in its Info.plist.
var ErrUnsupportedPlatform = errors.New("unsupported platform")

// Version comes from the resolved Cargo dependency. A native Gouri
// application without a lock uses the current plugin.
type linkAPI struct{ version semver.Version }

func apiForVersion(version string) linkAPI {
	v, _ := semver.ParseVersion(version)
	return linkAPI{version: v}
}

func (a linkAPI) before(minor, patch uint64) bool {
	v := a.version
	return v.Major == 2 && (v.Minor < minor || v.Minor == minor && v.Patch < patch)
}

// DeepLink is DeepLink. It is the state that the plugin leaves with the application.
type DeepLink struct {
	linkAPI
	app    *tauri.AppHandle
	config *config
	goos   string

	mu      sync.Mutex
	current []string // nil if no URL has started the application
}

// Init is init.
func Init() *tauri.Plugin { return (&DeepLink{goos: runtime.GOOS}).plugin(os.Args) }

func (d *DeepLink) plugin(args []string) *tauri.Plugin {
	command := func(f func(scheme string) (any, error)) plugincommand.Command {
		return func(c *plugincommand.Call) (any, error) {
			var protocol string
			if err := c.Args("protocol", &protocol); err != nil {
				return nil, err
			}
			return f(protocol)
		}
	}
	return &tauri.Plugin{
		Name:      "deep-link",
		GlobalAPI: globalAPI,
		Initialize: func(app *tauri.AppHandle, raw json.RawMessage) error {
			if err := ipc.NewInvokeResponseBodyJSON(string(raw)).DeserializeInto(&d.config); err != nil {
				return fmt.Errorf("Error deserializing 'plugins.deep-link' within your Tauri configuration: %w", err) //nolint:staticcheck // the text of Tauri
			}
			d.app = app
			d.linkAPI = apiForVersion(app.PluginVersion("deep-link"))
			d.HandleCLIArguments(args)
			tauri.Manage(app, d)
			return nil
		},
		OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
			opened, ok := e.Runtime.(tauriruntime.RunEventOpened)
			if !ok || d.goos != "darwin" {
				return
			}
			urls := make([]string, len(opened.URLs))
			for i, u := range opened.URLs {
				urls[i] = u.String()
			}
			_ = d.app.Emit(newURL, urls)
			d.set(urls)
		},
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{
			"get_current": func(*plugincommand.Call) (any, error) {
				if urls := d.Current(); urls != nil {
					return urls, nil
				}
				return nil, nil
			},
			"register":      command(func(s string) (any, error) { return nil, d.Register(s) }),
			"unregister":    command(func(s string) (any, error) { return nil, d.Unregister(s) }),
			"is_registered": command(func(s string) (any, error) { return d.IsRegistered(s) }),
		}),
	}
}

func (d *DeepLink) set(urls []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.current = urls
}

// Current is get_current: the URLs that the application was last opened with, or nil.
func (d *DeepLink) Current() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.current)
}

// HandleCLIArguments is handle_cli_arguments. On Windows and Linux a URL comes as the only argument of a new process. It
// counts if the configuration has its scheme.
func (d *DeepLink) HandleCLIArguments(args []string) {
	if d.config == nil || d.goos != "windows" && d.goos != "linux" || len(args) != 2 {
		return
	}
	u, err := url.Parse(args[1])
	if err != nil || !slices.Contains(d.config.schemes, u.Scheme()) {
		return
	}
	d.set([]string{u.String()})
	_ = d.app.Emit(newURL, []string{u.String()})
}

// RegisterAll registers the schemes of the configuration.
func (d *DeepLink) RegisterAll() error {
	if d.config == nil {
		return nil
	}
	for _, scheme := range d.config.schemes {
		if err := d.Register(scheme); err != nil {
			return err
		}
	}
	return nil
}

// OnOpenURL is on_open_url.
func (d *DeepLink) OnOpenURL(f func(urls []string)) error {
	if f == nil {
		return errors.New("deep-link: missing URL handler")
	}
	_, err := d.ListenOpenURL(func(_ event.EventId, urls []string) { f(urls) })
	return err
}

// ListenOpenURL preserves the ID returned by on_open_url. Like a regular
// app listener it can be removed, including from inside its own callback.
func (d *DeepLink) ListenOpenURL(f func(event.EventId, []string)) (event.EventId, error) {
	if f == nil {
		return 0, errors.New("deep-link: missing URL handler")
	}
	return d.app.Listen(newURL, func(e event.Event) {
		var texts []string
		// serde_json accepts [] for Vec<Url> but rejects null.
		if json.Unmarshal([]byte(e.Payload()), &texts) != nil || texts == nil {
			return
		}
		for i, text := range texts { // an event of a page may have anything
			u, err := url.Parse(text)
			if err != nil {
				return
			}
			texts[i] = u.String()
		}
		f(e.ID(), texts)
	})
}
