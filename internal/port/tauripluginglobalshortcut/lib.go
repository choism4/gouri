//go:build (darwin && !ios) || windows || (linux && !android)

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-global-shortcut 2.4.1, src/lib.rs and src/error.rs.

// Package tauripluginglobalshortcut translates tauri-plugin-global-shortcut 2.4.1.
package tauripluginglobalshortcut

import (
	_ "embed"
	"encoding/json"
	"errors"
	"sync"

	"github.com/choism4/gouri/internal/port/globalhotkey"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

//go:embed api-iife.js
var globalAPI string

type (
	Shortcut = globalhotkey.HotKey
	Event    = globalhotkey.Event
	Handler  func(*tauri.AppHandle, Shortcut, Event)
)

// manager is what the plugin uses of globalhotkey.Manager. All of it is for the main thread.
type manager interface {
	Register(Shortcut) error
	Unregister(Shortcut) error
	UnregisterAll([]Shortcut) error
	Close()
}

// registered is RegisteredShortcut. The channel is empty for a shortcut that no page has registered, and handler is nil
// for one that no Go code has registered with a function.
type registered struct {
	shortcut Shortcut
	page     ipc.Channel
	handler  Handler
}

// GlobalShortcut is GlobalShortcut.
type GlobalShortcut struct {
	app     *tauri.AppHandle
	onMain  func(work, lost func()) error
	manager manager
	handler Handler // for all shortcuts, or nil

	mu        sync.Mutex
	shortcuts map[uint32]registered
}

// run is run_main_thread!.
func (g *GlobalShortcut) run(work func(manager) error) error {
	done := make(chan error, 1)
	if err := g.onMain(func() { done <- work(g.manager) }, func() { done <- errors.New("receiving on a closed channel") }); err != nil {
		return err
	}
	return <-done
}

// Register is on_shortcuts, and register_multiple with a nil handler.
func (g *GlobalShortcut) Register(shortcuts []Shortcut, handler Handler) error {
	return g.register(shortcuts, ipc.Channel{}, handler)
}

// Unregister is unregister_multiple.
func (g *GlobalShortcut) Unregister(shortcuts []Shortcut) error {
	return g.unregister(shortcuts, false)
}

// UnregisterOne calls the single-key backend, matching unregister.
func (g *GlobalShortcut) UnregisterOne(s Shortcut) error { return g.unregister([]Shortcut{s}, true) }

// register is register_multiple_internal. Each shortcut keeps the channel open. Upstream holds the lock while it waits
// for the main thread; here only the main thread has it, which may be about to send an event.
func (g *GlobalShortcut) register(shortcuts []Shortcut, page ipc.Channel, handler Handler) error {
	return g.run(func(m manager) error {
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, s := range shortcuts {
			if err := m.Register(s); err != nil {
				return err
			}
			g.shortcuts[s.ID].page.Close()
			g.shortcuts[s.ID] = registered{s, page.Clone(), handler}
		}
		return nil
	})
}

func (g *GlobalShortcut) unregister(shortcuts []Shortcut, single bool) error {
	return g.run(func(m manager) error {
		var err error
		if single {
			err = m.Unregister(shortcuts[0])
		} else {
			err = m.UnregisterAll(shortcuts)
		}
		if err != nil {
			return err
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, s := range shortcuts {
			g.shortcuts[s.ID].page.Close()
			delete(g.shortcuts, s.ID)
		}
		return nil
	})
}

// UnregisterAll drops the registrations before returning them to the system.
func (g *GlobalShortcut) UnregisterAll() error {
	return g.run(func(m manager) error {
		g.mu.Lock()
		defer g.mu.Unlock()
		var all []Shortcut
		for _, r := range g.shortcuts {
			r.page.Close()
			all = append(all, r.shortcut)
		}
		clear(g.shortcuts)
		return m.UnregisterAll(all)
	})
}

// IsRegistered checks the app's registration, including page shortcuts.
func (g *GlobalShortcut) IsRegistered(s Shortcut) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.shortcuts[s.ID]
	return ok
}

type jsEvent struct {
	Shortcut string `json:"shortcut"`
	ID       uint32 `json:"id"`
	State    string `json:"state"`
}

// dispatch is dispatch_shortcut_event. The lock is not held while a handler runs, so it can use the plugin.
func (g *GlobalShortcut) dispatch(e Event) {
	g.mu.Lock()
	r, ok := g.shortcuts[e.ID]
	page := r.page.Clone()
	g.mu.Unlock()
	if !ok {
		return
	}
	defer page.Close()
	if !page.IsZero() {
		state := "Released"
		if e.Pressed {
			state = "Pressed"
		}
		_ = page.SendValue(jsEvent{r.shortcut.String(), e.ID, state})
	}
	if r.handler != nil {
		r.handler(g.app, r.shortcut, e)
	}
	if g.handler != nil {
		g.handler(g.app, r.shortcut, e)
	}
}

// ParseShortcuts validates a complete batch before the first OS call.
func ParseShortcuts(names []string) ([]Shortcut, error) {
	shortcuts := make([]Shortcut, len(names))
	for i, name := range names {
		var err error
		if shortcuts[i], err = globalhotkey.Parse(name); err != nil {
			return nil, err
		}
	}
	return shortcuts, nil
}

func (g *GlobalShortcut) commands() map[string]plugincommand.Command {
	type call = plugincommand.Call
	return map[string]plugincommand.Command{
		"register": func(c *call) (any, error) {
			var names []string
			var page ipc.Channel
			defer func() { page.Close() }()
			if err := c.Args("shortcuts", &names, "handler", &page); err != nil {
				return nil, err
			}
			shortcuts, err := ParseShortcuts(names)
			if err != nil {
				return nil, err
			}
			return nil, g.register(shortcuts, page, nil)
		},
		"unregister": func(c *call) (any, error) {
			var names []string
			if err := c.Args("shortcuts", &names); err != nil {
				return nil, err
			}
			shortcuts, err := ParseShortcuts(names)
			if err != nil {
				return nil, err
			}
			return nil, g.Unregister(shortcuts)
		},
		"unregister_all": func(*call) (any, error) { return nil, g.UnregisterAll() },
		"is_registered": func(c *call) (any, error) {
			var name string
			if err := c.Args("shortcut", &name); err != nil {
				return nil, err
			}
			s, err := globalhotkey.Parse(name)
			return g.IsRegistered(s), err
		},
	}
}

// The plugin updated global-hotkey to 0.7 in 2.2.1 and 0.8 in 2.3.2.
func hotkeyVersion(plugin string) globalhotkey.Version {
	v, err := semver.ParseVersion(plugin)
	switch {
	case err != nil || v.Major != 2:
		return globalhotkey.V08
	case v.Minor < 2 || v.Minor == 2 && v.Patch == 0:
		return globalhotkey.V06
	case v.Minor == 2 || v.Minor == 3 && v.Patch < 2:
		return globalhotkey.V07
	default:
		return globalhotkey.V08
	}
}

// Builder is Builder.
type Builder struct {
	shortcuts []Shortcut
	handler   Handler
	err       error
}

func NewBuilder() *Builder { return &Builder{} }

// WithShortcuts adds shortcuts that the application has from its start. One that is not a shortcut is an error of the
// setup of the plugin.
func (b *Builder) WithShortcuts(names ...string) *Builder {
	for _, name := range names {
		s, err := globalhotkey.Parse(name)
		b.err = errors.Join(b.err, err)
		b.shortcuts = append(b.shortcuts, s)
	}
	return b
}

// WithHandler is called for all shortcuts, after what a page has registered for it.
func (b *Builder) WithHandler(h Handler) *Builder {
	b.handler = h
	return b
}

func (b *Builder) Build() *tauri.Plugin {
	g := &GlobalShortcut{handler: b.handler, shortcuts: map[uint32]registered{}}
	return &tauri.Plugin{
		Name:      "global-shortcut",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(g.commands(), "register", "unregister", "unregister_all", "is_registered"),
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			if b.err != nil {
				return b.err
			}
			g.app, g.onMain = app, app.OnMainThread
			m, err := globalhotkey.NewManagerForVersion(g.dispatch, hotkeyVersion(app.PluginVersion("global-shortcut")))
			if err != nil {
				return err
			}
			g.manager = m
			for _, s := range b.shortcuts {
				if err := m.Register(s); err != nil {
					m.Close()
					return err
				}
				g.mu.Lock()
				g.shortcuts[s.ID] = registered{shortcut: s}
				g.mu.Unlock()
			}
			tauri.Manage(app, g)
			return nil
		},
	}
}
