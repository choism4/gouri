// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-fs 2.7.1, src/lib.rs, src/config.rs, src/error.rs and src/scope.rs.

// Package tauripluginfs translates tauri-plugin-fs 2.7.1.
package tauripluginfs

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

//go:embed api-iife.js
var globalAPI string

// config is Config. Both are nil when tauri.conf.json does not have them.
type config struct {
	// Whether the . of hidden files has to be in the pattern. The default is true, on Windows false.
	requireLiteralLeadingDot *bool
	// Whether pages may use what a person drops on a window. The default is true.
	scopeDroppedPaths *bool
}

func (c *config) read(data json.RawMessage) error {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	object, ok := v.(*serdejson.Object)
	if !ok {
		return ipc.InvalidType(v, "struct Config")
	}
	for _, p := range object.Pairs {
		switch p.Key {
		case "requireLiteralLeadingDot":
			err = ipc.DecodeValue(p.Val, &c.requireLiteralLeadingDot)
		case "scopeDroppedPaths":
			err = ipc.DecodeValue(p.Val, &c.scopeDroppedPaths)
		default:
			err = fmt.Errorf("unknown field `%s`, expected `requireLiteralLeadingDot` or `scopeDroppedPaths`", p.Key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// The guest and the native side changed their wire format independently
// of Tauri core. Unversioned Go callers use the current format.
type fsAPI struct {
	jsonFileIO, jsonText, readPadded  bool
	bodyFirst, looseWrites, byteLines bool
}

func apiForVersion(version string) fsAPI {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 2 {
		return fsAPI{}
	}
	return fsAPI{
		jsonFileIO:  v.Minor == 0 && v.Patch < 2,
		jsonText:    v.Minor == 0,
		bodyFirst:   v.Minor < 4 || v.Minor == 4 && v.Patch < 3,
		byteLines:   v.Minor < 5,
		looseWrites: v.Minor < 6,
		readPadded:  v.Minor < 7,
	}
}

// plugin has what the commands need. paths, entries and dev are of the application.
type plugin struct {
	config
	debounce08 bool
	api        fsAPI
	scope      *scope.Scope // is Scope: what the application and the person have allowed while it runs
	paths      func() *path.PathResolver
	entries    func(ipc.Invoke) (allow, deny []string, err error)
	dev        bool // cfg!(debug_assertions)
}

// FsScopeConfig for scope.New.
type patterns struct {
	allow, deny []string
	leadingDot  *bool
}

func (p patterns) AllowedPaths() []string          { return p.allow }
func (p patterns) ForbiddenPaths() []string        { return p.deny }
func (p patterns) RequireLiteralLeadingDot() *bool { return p.leadingDot }

func (p *plugin) newScope(allow, deny []string) (*scope.Scope, error) {
	s, err := scope.New(p.paths(), patterns{allow, deny, p.requireLiteralLeadingDot})
	if err != nil {
		return nil, fmt.Errorf("invalid glob pattern: %w", err)
	}
	return s, nil
}

// decodeEntry reads scope::Entry: a path, or an object with a path. A variable for a folder that this system does not have
// gives nil.
func decodeEntry(paths *path.PathResolver) func(acl.Value) (*string, error) {
	return func(raw acl.Value) (*string, error) {
		data, err := json.Marshal(raw)
		if err != nil {
			return nil, err
		}
		var text *string
		var object struct {
			Path *string `json:"path"`
		}
		if json.Unmarshal(data, &text) != nil || text == nil {
			if json.Unmarshal(data, &object) != nil || object.Path == nil {
				return nil, errors.New("data did not match any variant of untagged enum EntryRaw")
			}
			text = object.Path
		}
		parsed, err := paths.Parse(*text)
		if e := (*tauri.Error)(nil); errors.As(err, &e) && e.Kind == tauri.ErrKindUnknownPath {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		return &parsed, nil
	}
}

// entriesOf reads the scopes that the capabilities give to a call.
func entriesOf(app *tauri.AppHandle) func(ipc.Invoke) (allow, deny []string, err error) {
	return func(i ipc.Invoke) (allow, deny []string, err error) {
		if app.Authority() == nil {
			return nil, nil, nil
		}
		name, decode := "fs", decodeEntry(app.Path())
		global, err := ipc.ResolveGlobalScope(app.Authority(), &name, decode)
		if err != nil {
			return nil, nil, err
		}
		command, err := ipc.ResolveCommandScope(app.Authority(), i.ACL, decode)
		if err != nil {
			return nil, nil, err
		}
		known := func(all ...[]**string) (out []string) {
			for _, list := range all {
				for _, e := range list {
					if e != nil && *e != nil {
						out = append(out, **e)
					}
				}
			}
			return out
		}
		return known(global.Allows(), command.Allows()), known(global.Denies(), command.Denies()), nil
	}
}

// Scope is FsExt::try_fs_scope: the files and folders that pages may use besides those of the capabilities. It is nil when
// the application does not have the plugin.
func Scope(m tauri.Manager) *scope.Scope {
	if s, ok := tauri.TryState[*plugin](m); ok {
		return (*s.Get()).scope
	}
	return nil
}

func (p *plugin) dropped(paths []string) {
	if on := p.scopeDroppedPaths; on != nil && !*on {
		return
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			_ = p.scope.AllowFile(path)
		} else {
			_ = p.scope.AllowDirectory(path, true)
		}
	}
}

func (p *plugin) leadingDot() bool {
	if v := p.requireLiteralLeadingDot; v != nil {
		return *v
	}
	return runtime.GOOS != "windows"
}

// Init is init.
func Init() *tauri.Plugin {
	return InitWithOptions(true, false)
}

// InitWithOptions also models a Rust build without the watch feature.
// The debounce08 switch selects the notify-debouncer-full 0.8 behavior.
func InitWithOptions(watch, debounce08 bool) *tauri.Plugin {
	p := &plugin{debounce08: debounce08}
	commands := p.commands()
	if !watch {
		delete(commands, "watch")
	}
	return &tauri.Plugin{
		Name:      "fs",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(commands, "create", "open", "mkdir", "read_text_file_lines", "remove", "rename", "stat",
			"lstat", "fstat", "exists", "watch"),
		Initialize: func(app *tauri.AppHandle, data json.RawMessage) (err error) {
			if err := p.config.read(data); err != nil {
				return err
			}
			p.api = apiForVersion(app.PluginVersion("fs"))
			p.paths, p.entries, p.dev = app.Path, entriesOf(app), app.IsDev()
			if p.scope, err = p.newScope(nil, nil); err == nil {
				tauri.Manage(app, p)
			}
			return err
		},
		OnEvent: func(_ *tauri.AppHandle, e tauri.RunEvent) {
			if w, ok := e.Runtime.(rt.RunEventWindowEvent); ok && p.scope != nil {
				if d, ok := w.Event.(rt.WindowEventDragDrop); ok {
					if drop, ok := d.Event.(rt.DragDropEventDrop); ok {
						p.dropped(drop.Paths)
					}
				}
			}
		},
	}
}
