// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// Translated from tauri-plugin-store 2.0.0 and 2.0.1, src/lib.rs and src/store.rs.

package tauripluginstore

import (
	"errors"
	"time"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/serdejson"
)

// Each create_store returns a new webview resource. Handles for the same
// PathBuf share just the data. Each one has its own auto-save settings.
type webviewStore struct {
	storeData
	name string // the caller's path, before joining it with app_data_dir
	refs int    // under state.mu
}

type webviewChange struct {
	Path  string `json:"path"`
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func (s *state) compactJSON(cache map[string]any) ([]byte, error) {
	text, err := serdejson.MarshalWithRyu(cache, s.jsonFeatures.Ryu)
	return []byte(text), err
}

func (s *state) createStore(c *plugincommand.Call) (any, error) {
	var name plugincommand.PathBuf
	var delay *uint64
	if err := c.Args("path", &name, "autoSave", &delay); err != nil {
		return nil, err
	}
	if c.Table == nil {
		return nil, errNoWebview
	}
	root, err := s.app.Path().AppDataDir()
	if err != nil {
		return nil, err
	}
	sys := pathSystem()
	path := sys.Simplified(string(name))
	store := &Store{state: s, path: sys.Join(root, path), key: sys.ComponentKey(path), serialize: s.compactJSON, deserialize: s.deserializeJSON}
	if delay != nil {
		after := time.Duration(min(*delay, 1<<40)) * time.Millisecond
		store.autoSave = &after
	}
	s.mu.Lock()
	if s.views == nil {
		s.views = make(map[string]*webviewStore)
	}
	shared := s.views[store.key]
	if shared == nil {
		shared = &webviewStore{name: path, storeData: storeData{cache: map[string]any{}}}
		store.storeData = &shared.storeData
		_ = store.load(false)
		s.views[store.key] = shared
	}
	shared.refs++
	store.view = shared
	store.storeData = &shared.storeData
	s.mu.Unlock()
	return c.Table.Add(store), nil
}

var errNoWebview = errors.New("store requires a webview resource table")

func (s *Store) retainView() {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	if s.state.views[s.key] == nil {
		s.state.views[s.key] = s.view
	}
	s.view.refs++
}

func (s *Store) releaseView() {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	s.view.refs--
	if s.view.refs == 0 && s.state.views[s.key] == s.view {
		delete(s.state.views, s.key)
	}
}
