// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-store 2.5.1, src/store.rs.

package tauripluginstore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

func (s *state) serializeJSON(cache map[string]any) ([]byte, error) {
	text, err := serdejson.MarshalWithRyu(cache, s.jsonFeatures.Ryu)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = json.Indent(&out, []byte(text), "", "  ")
	return out.Bytes(), err
}

func (s *state) deserializeJSON(data []byte) (map[string]any, error) {
	// The plugin deserializes HashMap<String, Value> directly. The map
	// visitor rejects an array at '[' and a scalar before trailing data.
	tree, err := s.jsonFeatures.ParseSelected(data, &serdejson.Selection{
		Member: func(string) *serdejson.Selection { return nil },
		Visit: func(v any) error {
			if _, ok := v.(*serdejson.Object); ok {
				return nil
			}
			// With arbitrary_precision, peek_invalid_type still recognizes
			// i64/u64 integers. Value has already normalized -0 to 0.
			if n, ok := v.(serdejson.Number); ok && !bytes.HasPrefix(bytes.TrimLeft(data, " \t\r\n"), []byte("-0")) {
				if i, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
					v = i
				} else if u, err := strconv.ParseUint(n.String(), 10, 64); err == nil {
					v = u
				}
			}
			err := ipc.InvalidType(v, "a map")
			if s.jsonFeatures.Ryu {
				return ipc.RyuFloatDiagnostic(err)
			}
			return err
		},
	})
	if err != nil {
		return nil, err
	}
	obj := tree.(*serdejson.Object)
	all := make(map[string]any, len(obj.Pairs))
	for _, p := range obj.Pairs {
		all[p.Key], _ = serdejson.NormalizeValue(p.Val, s.jsonFeatures.PreserveOrder)
	}
	return all, nil
}

func resolveStorePath(app host, p string) (string, error) {
	p, err := app.Path().Resolve(p, path.BaseDirectoryAppData)
	if err != nil {
		return "", err
	}
	return pathSystem().Simplified(p), nil
}

func pathSystem() rustpath.System {
	if runtime.GOOS == "windows" {
		return rustpath.Windows
	}
	return rustpath.Unix
}

// StoreBuilder makes a Store or finds the one that is there for the path.
type StoreBuilder struct {
	state                       *state
	path                        string
	defaults                    map[string]any // nil for none
	serialize                   SerializeFn
	deserialize                 DeserializeFn
	autoSave                    *time.Duration
	createNew, overrideDefaults bool
}

func newStoreBuilder(s *state, path string) *StoreBuilder {
	after := 100 * time.Millisecond
	return &StoreBuilder{state: s, path: path, serialize: s.defaultSerialize, deserialize: s.defaultDeserialize, autoSave: &after}
}

// valuesFromGo owns a snapshot of native defaults or decoded values.
// Only a reload from a JSON file applies the file parser's rounding.
func (s *state) valuesFromGo(values map[string]any) (map[string]any, error) {
	if values == nil {
		return map[string]any{}, nil
	}
	cache := make(map[string]any, len(values))
	for key, value := range values {
		v, err := s.jsonFeatures.ValueFromGo(value)
		if err != nil {
			return nil, err
		}
		cache[key] = v
	}
	return cache, nil
}

// ValuesFromGo is used by defaults and per-file decoders.
func (b *StoreBuilder) ValuesFromGo(values map[string]any) (map[string]any, error) {
	return b.state.valuesFromGo(values)
}

// Defaults are the values of the keys that the file does not have.
func (b *StoreBuilder) Defaults(defaults map[string]any) *StoreBuilder {
	b.defaults = defaults
	return b
}

// Serialize selects the writer for this store.
func (b *StoreBuilder) Serialize(f SerializeFn) *StoreBuilder { b.serialize = f; return b }

// Deserialize selects the reader for this store.
func (b *StoreBuilder) Deserialize(f DeserializeFn) *StoreBuilder { b.deserialize = f; return b }

// Build makes the store and reads its file, or returns the one that is open for the path.
func (b *StoreBuilder) Build() (*Store, error) {
	store, _, err := b.build()
	return store, err
}

// AutoSave saves so long after the last change.
func (b *StoreBuilder) AutoSave(after time.Duration) *StoreBuilder { b.autoSave = &after; return b }

// DisableAutoSave leaves saving to the application.
func (b *StoreBuilder) DisableAutoSave() *StoreBuilder { b.autoSave = nil; return b }

// CreateNew replaces an open store and starts from the defaults without reading a file.
func (b *StoreBuilder) CreateNew() *StoreBuilder { b.createNew = true; return b }

// OverrideDefaults loads the file without merging the defaults into it.
func (b *StoreBuilder) OverrideDefaults() *StoreBuilder { b.overrideDefaults = true; return b }

func (s *state) existing(key string) (*Store, resources.ResourceId, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rid, ok := s.stores[key]
	if !ok {
		return nil, 0, false, nil
	}
	// The id can be invalid when something else has changed the table.
	store, err := resources.Get[*Store](s.app.ResourcesTable(), rid)
	return store, rid, true, err
}

func (b *StoreBuilder) build() (*Store, resources.ResourceId, error) {
	var err error
	if b.path, err = resolveStorePath(b.state.app, b.path); err != nil {
		return nil, 0, err
	}
	// PathBuf compares by component. Keep the original spelling for IO and events.
	key := pathSystem().ComponentKey(b.path)
	// First here, to avoid reading the file, and once more below.
	if !b.createNew {
		if store, rid, ok, err := b.state.existing(key); ok {
			return store, rid, err
		}
	}
	store := &Store{state: b.state, path: b.path, key: key, defaults: b.defaults, storeData: &storeData{cache: maps.Clone(b.defaults)},
		serialize: b.serialize, deserialize: b.deserialize, autoSave: b.autoSave}
	if store.cache == nil {
		store.cache = map[string]any{}
	}
	if !b.createNew {
		_ = store.load(b.overrideDefaults)
	}
	var old *Store
	b.state.mu.Lock()
	table := b.state.app.ResourcesTable()
	if rid, ok := b.state.stores[key]; ok {
		if !b.createNew {
			defer b.state.mu.Unlock()
			other, err := resources.Get[*Store](table, rid)
			return other, rid, err
		}
		delete(b.state.stores, key)
		old, _ = resources.Take[*Store](table, rid)
	}
	rid := table.Add(store)
	b.state.stores[key] = rid
	b.state.mu.Unlock()
	if old != nil {
		old.applyPendingAutoSave()
	}
	return store, rid, nil
}

// A Store is a map of names to JSON values, with a file. It has the fields of StoreInner too.
type Store struct {
	key         string
	state       *state
	path        string
	serialize   SerializeFn
	deserialize DeserializeFn
	autoSave    *time.Duration

	timerMu sync.Mutex
	timer   *time.Timer // not nil while a change waits to be saved

	*storeData
	view     *webviewStore  // only for create_store in 2.0
	defaults map[string]any // nil for none
}

type storeData struct {
	mu    sync.Mutex
	cache map[string]any
}

// ResourceName implements resources.Resource.
func (s *Store) ResourceName() string { return "Store" }

// Close implements resources.Resource. In Rust the drop of the store then saves what was not saved yet.
func (s *Store) Close() {
	if s.view != nil {
		s.releaseView()
		return
	}
	s.mu.Lock()
	s.state.mu.Lock()
	delete(s.state.stores, s.key)
	s.state.mu.Unlock()
	s.mu.Unlock()
	s.applyPendingAutoSave()
}

// CloseResource takes the store out of the table of resources, which closes it.
func (s *Store) CloseResource() {
	if rid := s.state.ridForKey(s.key); rid != nil {
		_ = s.state.app.ResourcesTable().Close(*rid)
	}
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o777); err != nil {
		return rustio.Error(err)
	}
	data, err := s.serialize(s.cache)
	if err != nil {
		return fmt.Errorf("Failed to serialize store. %w", err)
	}
	return rustio.Error(os.WriteFile(s.path, data, 0o666))
}

func (s *Store) load(ignoreDefaults bool) error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return rustio.Error(err)
	}
	all, err := s.deserialize(data)
	if err != nil {
		return fmt.Errorf("Failed to deserialize store. %w", err)
	}
	if ignoreDefaults || s.cache == nil {
		s.cache = map[string]any{}
	}
	maps.Copy(s.cache, all)
	return nil
}

func (s *Store) emitChange(key string, value any, exists bool) {
	if s.view != nil {
		_ = s.state.app.Emit("store://change", webviewChange{s.view.name, key, value})
		return
	}
	_ = s.state.app.Emit("store://change", changePayload{s.path, s.state.ridForKey(s.key), key, value, exists})
}

// SetGo takes an owned Value using the caller's native float widths.
func (s *Store) SetGo(key string, input any) error {
	value, err := s.state.jsonFeatures.ValueFromGo(input)
	if err == nil {
		s.Set(key, value)
	}
	return err
}

// GetJSON serializes the current value with the same number formatter as Save.
func (s *Store) GetJSON(key string) ([]byte, bool, error) {
	v, ok := s.Get(key)
	if !ok {
		return nil, false, nil
	}
	text, err := serdejson.MarshalWithRyu(v, s.state.jsonFeatures.Ryu)
	return []byte(text), true, err
}

// Set puts a value of JSON under the key.
func (s *Store) Set(key string, value any) {
	s.mu.Lock()
	s.cache[key] = value
	s.emitChange(key, value, true)
	s.mu.Unlock()
	s.triggerAutoSave()
}

// Get returns the value of the key, and whether there is one.
func (s *Store) Get(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.cache[key]
	return v, ok
}

// Delete reports whether the key was there.
func (s *Store) Delete(key string) bool {
	s.mu.Lock()
	_, ok := s.cache[key]
	if ok {
		delete(s.cache, key)
		s.emitChange(key, nil, false)
	}
	s.mu.Unlock()
	if ok {
		s.triggerAutoSave()
	}
	return ok
}

func (s *Store) clearLocked() {
	keys := slices.Sorted(maps.Keys(s.cache))
	clear(s.cache)
	for _, key := range keys {
		s.emitChange(key, nil, false)
	}
}

// Clear deletes all keys.
func (s *Store) Clear() {
	s.mu.Lock()
	s.clearLocked()
	s.mu.Unlock()
	s.triggerAutoSave()
}

// serde_json::Map equality ignores insertion order, even with preserve_order.
// Keep the actual order in both objects for reads, events and serialization.
func equalStoreValue(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	return reflect.DeepEqual(serdejson.Generic(a), serdejson.Generic(b))
}

// Reset returns to the defaults. Without defaults it is Clear.
func (s *Store) Reset() {
	s.mu.Lock()
	if s.defaults == nil {
		s.clearLocked()
	} else {
		for _, key := range slices.Sorted(maps.Keys(s.cache)) {
			value, ok := s.defaults[key]
			if !ok || !equalStoreValue(value, s.cache[key]) {
				s.emitChange(key, value, ok)
			}
		}
		for _, key := range slices.Sorted(maps.Keys(s.defaults)) {
			if _, ok := s.cache[key]; !ok {
				s.emitChange(key, s.defaults[key], true)
			}
		}
		s.cache = maps.Clone(s.defaults)
	}
	s.mu.Unlock()
	s.triggerAutoSave()
}

// Keys returns the keys. Rust has them in no order, here they are sorted.
func (s *Store) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.AppendSeq([]string{}, slices.Values(slices.Sorted(maps.Keys(s.cache))))
}

// Entries returns pairs of a key and its value.
func (s *Store) Entries() [][2]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := [][2]any{}
	for _, key := range slices.Sorted(maps.Keys(s.cache)) {
		out = append(out, [2]any{key, s.cache[key]})
	}
	return out
}

// Length is the number of keys.
func (s *Store) Length() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.cache)
}

// Reload reads the file again. What only the memory has stays, except when ignoreDefaults is true.
func (s *Store) Reload(ignoreDefaults bool) error { return s.reload(ignoreDefaults) }

func (s *Store) reload(ignoreDefaults bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load(ignoreDefaults)
}

// Save writes the file now.
func (s *Store) Save() error {
	s.cancelAutoSave()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

// cancelAutoSave reports whether a change was waiting.
func (s *Store) cancelAutoSave() bool {
	s.timerMu.Lock()
	defer s.timerMu.Unlock()
	if s.timer == nil {
		return false
	}
	s.timer.Stop()
	s.timer = nil
	if s.view != nil {
		s.releaseView()
	}
	return true
}

func (s *Store) triggerAutoSave() {
	if s.autoSave == nil {
		return
	}
	if *s.autoSave == 0 {
		_ = s.Save()
		return
	}
	s.timerMu.Lock()
	defer s.timerMu.Unlock()
	if s.timer != nil {
		s.timer.Stop() // When it has just run, this one saves once more.
	} else if s.view != nil {
		// In 2.0 the pending save owns an Arc to the shared data. Resetting
		// the timer transfers that reference to the replacement callback.
		s.retainView()
	}
	var timer *time.Timer
	timer = time.AfterFunc(*s.autoSave, func() {
		s.timerMu.Lock()
		mine := s.timer == timer
		if mine {
			s.timer = nil
		}
		s.timerMu.Unlock()
		if mine {
			if s.view != nil {
				defer s.releaseView()
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			_ = s.saveLocked()
		}
	})
	s.timer = timer
}

func (s *Store) applyPendingAutoSave() {
	if s.cancelAutoSave() {
		_ = s.Save()
	}
}
