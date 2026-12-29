// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-store 2.5.1, src/lib.rs and src/error.rs.

// Package tauripluginstore translates tauri-plugin-store 2.5.1.
package tauripluginstore

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

type changePayload struct {
	Path       string                `json:"path"`
	ResourceID *resources.ResourceId `json:"resourceId"`
	Key        string                `json:"key"`
	Value      any                   `json:"value"`
	Exists     bool                  `json:"exists"`
}

// SerializeFn makes the content of the file.
type SerializeFn func(map[string]any) ([]byte, error)

// DeserializeFn reads the content of the file.
type DeserializeFn func([]byte) (map[string]any, error)

// host is what the plugin uses of the application.
type host interface {
	Path() *path.PathResolver
	Emit(name string, payload any) error
	ResourcesTable() *resources.ResourceTable
}

// The store API changed how it creates a store in 2.1 and how it
// receives load options in 2.4. Select both from the plugin crate.
type storeAPI uint8

const (
	nestedOptions storeAPI = iota
	flatOptions
	webviewHandles
)

func apiForVersion(version string) storeAPI {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 2 {
		return nestedOptions
	}
	switch {
	case v.Minor == 0:
		return webviewHandles
	case v.Minor < 4:
		return flatOptions
	default:
		return nestedOptions
	}
}

// state is StoreState. The lock of a Store comes before mu.
type state struct {
	jsonFeatures       serdejson.Features
	views              map[string]*webviewStore
	api                storeAPI
	app                host
	mu                 sync.RWMutex
	stores             map[string]resources.ResourceId
	serializeFns       map[string]SerializeFn
	deserializeFns     map[string]DeserializeFn
	defaultSerialize   SerializeFn
	defaultDeserialize DeserializeFn
}

func (s *state) rid(path string) *resources.ResourceId {
	return s.ridForKey(pathSystem().ComponentKey(path))
}

func (s *state) ridForKey(key string) *resources.ResourceId {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if rid, ok := s.stores[key]; ok {
		return &rid
	}
	return nil
}

// autoSave is a time in milliseconds or a bool.
type autoSave struct {
	after *uint64
	on    bool
}

func (a *autoSave) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, &a.after) == nil && a.after != nil {
		return nil
	}
	a.after = nil
	if json.Unmarshal(data, &a.on) == nil {
		return nil
	}
	return errors.New("data did not match any variant of untagged enum AutoSave")
}

type loadStoreOptions struct {
	Defaults          *map[string]ipc.JSONValue `json:"defaults"`
	AutoSave          *autoSave                 `json:"autoSave"`
	SerializeFnName   *string                   `json:"serializeFnName"`
	DeserializeFnName *string                   `json:"deserializeFnName"`
	CreateNew         bool                      `json:"createNew"`
	OverrideDefaults  bool                      `json:"overrideDefaults"`
}

func (o *loadStoreOptions) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeStruct(data, "LoadStoreOptions",
		plugincommand.Option("defaults", &o.Defaults),
		plugincommand.Option("autoSave", &o.AutoSave),
		plugincommand.Option("serializeFnName", &o.SerializeFnName),
		plugincommand.Option("deserializeFnName", &o.DeserializeFnName),
		plugincommand.Default("createNew", &o.CreateNew),
		plugincommand.Default("overrideDefaults", &o.OverrideDefaults))
}

func (s *state) builder(path string, o *loadStoreOptions) (*StoreBuilder, error) {
	b := newStoreBuilder(s, path)
	if o == nil {
		return b, nil
	}
	if o.Defaults != nil {
		b.defaults = make(map[string]any, len(*o.Defaults))
		for key, item := range *o.Defaults {
			b.defaults[key] = item.Value
		}
	}
	if a := o.AutoSave; a != nil {
		if a.after != nil {
			b.AutoSave(time.Duration(min(*a.after, 1<<40)) * time.Millisecond)
		} else if !a.on {
			b.DisableAutoSave()
		}
	}
	if n := o.SerializeFnName; n != nil {
		if b.serialize = s.serializeFns[*n]; b.serialize == nil {
			return nil, fmt.Errorf("Serialize Function %q not found", *n)
		}
	}
	if n := o.DeserializeFnName; n != nil {
		if b.deserialize = s.deserializeFns[*n]; b.deserialize == nil {
			return nil, fmt.Errorf("Deserialize Function %q not found", *n)
		}
	}
	b.createNew = o.CreateNew
	b.overrideDefaults = o.OverrideDefaults
	return b, nil
}

func (s *state) commands() map[string]plugincommand.Command {
	type call = plugincommand.Call
	// on is a command for a store that a page has loaded.
	on := func(run func(*Store, *call) (any, error)) plugincommand.Command {
		return func(c *call) (any, error) {
			var rid resources.ResourceId
			if err := c.Args("rid", &rid); err != nil {
				return nil, err
			}
			// A wrong argument is an error before a wrong id.
			var table *resources.ResourceTable
			if s.api == webviewHandles {
				if c.Table == nil {
					return nil, errNoWebview
				}
				table = c.Table
			} else {
				table = s.app.ResourcesTable()
			}
			store, err := resources.Get[*Store](table, rid)
			if err != nil {
				store = nil
			}
			v, argErr := run(store, c)
			if store == nil && argErr == errNoStore {
				return nil, err
			}
			return v, argErr
		}
	}
	key := func(run func(*Store, string) (any, error)) plugincommand.Command {
		return on(func(store *Store, c *call) (any, error) {
			var key string
			if err := c.Args("key", &key); err != nil {
				return nil, err
			}
			if store == nil {
				return nil, errNoStore
			}
			return run(store, key)
		})
	}
	plain := func(run func(*Store) (any, error)) plugincommand.Command {
		return on(func(store *Store, _ *call) (any, error) {
			if store == nil {
				return nil, errNoStore
			}
			return run(store)
		})
	}
	commands := map[string]plugincommand.Command{
		"load": func(c *call) (any, error) {
			var path plugincommand.PathBuf
			var options *loadStoreOptions
			if s.api == flatOptions {
				options = &loadStoreOptions{}
				var createNew *bool
				if err := c.Args("path", &path, "autoSave", &options.AutoSave,
					"serializeFnName", &options.SerializeFnName, "deserializeFnName", &options.DeserializeFnName,
					"createNew", &createNew); err != nil {
					return nil, err
				}
				options.CreateNew = createNew != nil && *createNew
			} else if err := c.Args("path", &path, "options", &options); err != nil {
				return nil, err
			}
			b, err := s.builder(string(path), options)
			if err != nil {
				return nil, err
			}
			_, rid, err := b.build()
			if err != nil {
				return nil, err
			}
			return rid, nil
		},
		"get_store": func(c *call) (any, error) {
			var path plugincommand.PathBuf
			if err := c.Args("path", &path); err != nil {
				return nil, err
			}
			resolved, err := resolveStorePath(s.app, string(path))
			if err != nil {
				return nil, err
			}
			return s.rid(resolved), nil
		},
		"set": on(func(store *Store, c *call) (any, error) {
			var key string
			var value ipc.JSONValue
			if err := c.Args("key", &key, "value", &value); err != nil {
				return nil, err
			}
			if store == nil {
				return nil, errNoStore
			}
			store.Set(key, value.Value)
			return nil, nil
		}),
		"get": key(func(store *Store, key string) (any, error) {
			v, ok := store.Get(key)
			if s.api == webviewHandles {
				return v, nil
			}
			return []any{v, ok}, nil
		}),
		"has": key(func(store *Store, key string) (any, error) {
			_, ok := store.Get(key)
			return ok, nil
		}),
		"delete": key(func(store *Store, key string) (any, error) { return store.Delete(key), nil }),
		"clear":  plain(func(store *Store) (any, error) { store.Clear(); return nil, nil }),
		"reset":  plain(func(store *Store) (any, error) { store.Reset(); return nil, nil }),
		"keys":   plain(func(store *Store) (any, error) { return store.Keys(), nil }),
		"values": plain(func(store *Store) (any, error) {
			values := []any{}
			for _, e := range store.Entries() {
				values = append(values, e[1])
			}
			return values, nil
		}),
		"entries": plain(func(store *Store) (any, error) { return store.Entries(), nil }),
		"length":  plain(func(store *Store) (any, error) { return store.Length(), nil }),
		"reload": on(func(store *Store, c *call) (any, error) {
			var ignoreDefaults *bool
			if s.api == nestedOptions {
				if err := c.Args("ignoreDefaults", &ignoreDefaults); err != nil {
					return nil, err
				}
			}
			if store == nil {
				return nil, errNoStore
			}
			return nil, store.reload(ignoreDefaults != nil && *ignoreDefaults)
		}),
		"save": plain(func(store *Store) (any, error) { return nil, store.Save() }),
	}
	if s.api == webviewHandles {
		commands["create_store"] = s.createStore
		commands["load"] = plain(func(store *Store) (any, error) { return nil, store.reload(false) })
		delete(commands, "reload")
		delete(commands, "get_store")
	}
	return commands
}

// Stores is what StoreExt gives to Rust code.
type Stores struct{ s *state }

// Builder is store_builder.
func (s *Stores) Builder(path string) *StoreBuilder { return newStoreBuilder(s.s, path) }

// GetStore is StoreExt::get_store. Resolving the name or looking up a missing
// resource yields None. This never reads a file or allocates a resource.
func (s *Stores) GetStore(path string) *Store {
	resolved, err := resolveStorePath(s.s.app, path)
	if err != nil {
		return nil
	}
	store, _, _, _ := s.s.existing(pathSystem().ComponentKey(resolved))
	return store
}

var errNoStore = errors.New("no store")

// Builder mirrors crate::Builder.
type Builder struct{ s state }

// NewBuilder makes a Builder for stores in JSON.
func NewBuilder() *Builder {
	b := &Builder{s: state{
		stores:         map[string]resources.ResourceId{},
		serializeFns:   map[string]SerializeFn{},
		deserializeFns: map[string]DeserializeFn{},
	}}
	b.s.defaultSerialize = b.s.serializeJSON
	b.s.defaultDeserialize = b.s.deserializeJSON
	return b
}

// ValuesFromGo uses the running application's JSON features, which are
// set during Initialize, after the named decoders have been registered.
func (b *Builder) ValuesFromGo(values map[string]any) (map[string]any, error) {
	return b.s.valuesFromGo(values)
}

// RegisterSerializeFn lets pages choose f by its name.
func (b *Builder) RegisterSerializeFn(name string, f SerializeFn) *Builder {
	b.s.serializeFns[name] = f
	return b
}

// RegisterDeserializeFn lets pages choose f by its name.
func (b *Builder) RegisterDeserializeFn(name string, f DeserializeFn) *Builder {
	b.s.deserializeFns[name] = f
	return b
}

// DefaultSerializeFn replaces JSON.
func (b *Builder) DefaultSerializeFn(f SerializeFn) *Builder { b.s.defaultSerialize = f; return b }

// DefaultDeserializeFn replaces JSON.
func (b *Builder) DefaultDeserializeFn(f DeserializeFn) *Builder {
	b.s.defaultDeserialize = f
	return b
}

// Build makes the plugin. Use the Builder once.
func (b *Builder) Build() *tauri.Plugin {
	s := &b.s
	handler := plugincommand.Handler(s.commands())
	return &tauri.Plugin{
		Name:      "store",
		GlobalAPI: globalAPI,
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			s.app = app
			s.jsonFeatures = app.JSONFeatures()
			s.api = apiForVersion(app.PluginVersion("store"))
			if s.api == webviewHandles {
				handler = plugincommand.Handler(s.commands())
			}
			tauri.Manage(app, &Stores{s})
			return nil
		},
		ExtendAPI: func(i ipc.Invoke) bool { return handler(i) },
		OnEvent: func(_ *tauri.AppHandle, event tauri.RunEvent) {
			if _, ok := event.Runtime.(rt.RunEventExit); !ok {
				return
			}
			s.mu.RLock()
			stores := map[string]*Store{}
			for _, rid := range s.stores {
				if store, err := resources.Get[*Store](s.app.ResourcesTable(), rid); err == nil {
					stores[store.path] = store
				}
			}
			s.mu.RUnlock()
			for path, store := range stores {
				if err := store.Save(); err != nil {
					slog.Error("failed to save store", "path", path, "error", err)
				}
			}
		},
	}
}
