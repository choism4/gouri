// Package store implements a persistent key-value store plugin compatible with
// @tauri-apps/plugin-store (tauri-plugin-store). Stores are JSON files inside
// the application data directory; the frontend addresses a loaded store by a
// resource id, exactly like the upstream plugin.
package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

const (
	// PluginName is the upstream plugin identifier.
	PluginName = "store"

	CmdLoad     = "plugin:store|load"
	CmdGetStore = "plugin:store|get_store"
	CmdSet      = "plugin:store|set"
	CmdGet      = "plugin:store|get"
	CmdHas      = "plugin:store|has"
	CmdDelete   = "plugin:store|delete"
	CmdClear    = "plugin:store|clear"
	CmdReset    = "plugin:store|reset"
	CmdKeys     = "plugin:store|keys"
	CmdValues   = "plugin:store|values"
	CmdEntries  = "plugin:store|entries"
	CmdLength   = "plugin:store|length"
	CmdReload   = "plugin:store|reload"
	CmdSave     = "plugin:store|save"
	// CmdClose closes a store resource. Upstream closes it through the shared
	// plugin:resources|close command; pkg/ipc gates this command as that one.
	CmdClose = "plugin:store|close"

	// EventChange is emitted on every change of a loaded store.
	EventChange = "store://change"

	// DefaultAutoSave is the upstream default debounce for automatic saves.
	DefaultAutoSave = 100 * time.Millisecond
)

// SerializeFunc turns the store contents into file bytes.
type SerializeFunc func(map[string]any) ([]byte, error)

// DeserializeFunc turns file bytes into store contents.
type DeserializeFunc func([]byte) (map[string]any, error)

// Emitter delivers store://change events to the webviews.
type Emitter interface {
	Emit(event string, payload any) error
}

// Option configures a Plugin.
type Option func(*Plugin)

// WithAppDataDir sets the directory store paths are resolved against
// (Tauri's BaseDirectory::AppData).
func WithAppDataDir(dir string) Option {
	return func(p *Plugin) {
		if dir != "" {
			p.dataDir = dir
		}
	}
}

// WithIdentifier resolves the application data directory from the bundle
// identifier, the same directory Tauri's app_data_dir() returns.
func WithIdentifier(identifier string) Option {
	return func(p *Plugin) {
		if identifier == "" {
			return
		}
		dir, err := plugin.NewTauriBaseDirResolver(identifier, "")(plugin.BaseDirAppData)
		if err == nil && dir != "" {
			p.dataDir = dir
		}
	}
}

// WithEmitter sets the event emitter used for store://change (Register uses
// the app itself when none is set).
func WithEmitter(e Emitter) Option {
	return func(p *Plugin) {
		if e != nil {
			p.emitter = e
		}
	}
}

// WithSerializeFn registers a serialize function the frontend can select by
// name with the serializeFnName load option.
func WithSerializeFn(name string, fn SerializeFunc) Option {
	return func(p *Plugin) {
		if name != "" && fn != nil {
			p.serializeFns[name] = fn
		}
	}
}

// WithDeserializeFn registers a deserialize function the frontend can select
// by name with the deserializeFnName load option.
func WithDeserializeFn(name string, fn DeserializeFunc) Option {
	return func(p *Plugin) {
		if name != "" && fn != nil {
			p.deserializeFns[name] = fn
		}
	}
}

// WithDefaultSerializeFn replaces the default serializer (pretty printed JSON).
func WithDefaultSerializeFn(fn SerializeFunc) Option {
	return func(p *Plugin) {
		if fn != nil {
			p.defaultSerialize = fn
		}
	}
}

// WithDefaultDeserializeFn replaces the default deserializer (JSON).
func WithDefaultDeserializeFn(fn DeserializeFunc) Option {
	return func(p *Plugin) {
		if fn != nil {
			p.defaultDeserialize = fn
		}
	}
}

// Plugin is the store plugin. It owns the loaded stores and their resource ids.
type Plugin struct {
	dataDir            string
	emitter            Emitter
	serializeFns       map[string]SerializeFunc
	deserializeFns     map[string]DeserializeFunc
	defaultSerialize   SerializeFunc
	defaultDeserialize DeserializeFunc

	mu      sync.RWMutex
	nextRID uint32
	byRID   map[uint32]*Store
	byPath  map[string]uint32
}

// New creates a store plugin.
func New(opts ...Option) *Plugin {
	p := &Plugin{
		serializeFns:       map[string]SerializeFunc{},
		deserializeFns:     map[string]DeserializeFunc{},
		defaultSerialize:   DefaultSerialize,
		defaultDeserialize: DefaultDeserialize,
		byRID:              map[uint32]*Store{},
		byPath:             map[string]uint32{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns "store".
func (p *Plugin) Name() string { return PluginName }

// Register binds the plugin:store|* commands on app and emits change events
// through it unless WithEmitter was given.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.mu.Lock()
	if p.emitter == nil {
		p.emitter = app
	}
	p.mu.Unlock()
	p.registerOn(app)
	return nil
}

// RegisterOnRouter binds the plugin:store|* commands on r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.registerOn(r)
	return nil
}

func (p *Plugin) registerOn(b plugin.CommandBinder) {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdLoad, p.handleLoad)
	b.Bind(CmdGetStore, p.handleGetStore)
	b.Bind(CmdSet, p.withStore(func(s *Store, a args) (any, error) {
		if a.Key == nil {
			return nil, missing("key")
		}
		if len(a.Value) == 0 {
			return nil, missing("value")
		}
		v, err := decodeValue(a.Value)
		if err != nil {
			return nil, err
		}
		s.Set(*a.Key, v)
		return nil, nil
	}))
	b.Bind(CmdGet, p.withStore(func(s *Store, a args) (any, error) {
		if a.Key == nil {
			return nil, missing("key")
		}
		v, ok := s.Get(*a.Key)
		return []any{v, ok}, nil
	}))
	b.Bind(CmdHas, p.withStore(func(s *Store, a args) (any, error) {
		if a.Key == nil {
			return nil, missing("key")
		}
		return s.Has(*a.Key), nil
	}))
	b.Bind(CmdDelete, p.withStore(func(s *Store, a args) (any, error) {
		if a.Key == nil {
			return nil, missing("key")
		}
		return s.Delete(*a.Key), nil
	}))
	b.Bind(CmdClear, p.withStore(func(s *Store, _ args) (any, error) { s.Clear(); return nil, nil }))
	b.Bind(CmdReset, p.withStore(func(s *Store, _ args) (any, error) { s.Reset(); return nil, nil }))
	b.Bind(CmdKeys, p.withStore(func(s *Store, _ args) (any, error) { return s.Keys(), nil }))
	b.Bind(CmdValues, p.withStore(func(s *Store, _ args) (any, error) { return s.Values(), nil }))
	b.Bind(CmdEntries, p.withStore(func(s *Store, _ args) (any, error) { return s.Entries(), nil }))
	b.Bind(CmdLength, p.withStore(func(s *Store, _ args) (any, error) { return s.Len(), nil }))
	b.Bind(CmdReload, p.withStore(func(s *Store, a args) (any, error) {
		if a.IgnoreDefaults != nil && *a.IgnoreDefaults {
			return nil, s.ReloadIgnoreDefaults()
		}
		return nil, s.Reload()
	}))
	b.Bind(CmdSave, p.withStore(func(s *Store, _ args) (any, error) { return nil, s.Save() }))
	b.Bind(CmdClose, p.handleClose)
}

type args struct {
	RID            *uint32         `json:"rid"`
	Key            *string         `json:"key"`
	Value          json.RawMessage `json:"value"`
	IgnoreDefaults *bool           `json:"ignoreDefaults"`
}

func missing(field string) error {
	return fmt.Errorf("%s: missing required key %s", plugin.ErrCodeInvalidArgs, field)
}

func (p *Plugin) withStore(fn func(*Store, args) (any, error)) core.InvokeHandler {
	return func(_ context.Context, raw json.RawMessage) (any, error) {
		var a args
		if err := unmarshalArgs(raw, &a); err != nil {
			return nil, err
		}
		if a.RID == nil {
			return nil, missing("rid")
		}
		s, err := p.storeByRID(*a.RID)
		if err != nil {
			return nil, err
		}
		return fn(s, a)
	}
}

func unmarshalArgs(raw json.RawMessage, v any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%s: %v", plugin.ErrCodeInvalidArgs, err)
	}
	return nil
}

func (p *Plugin) storeByRID(rid uint32) (*Store, error) {
	p.mu.RLock()
	s := p.byRID[rid]
	p.mu.RUnlock()
	if s == nil {
		// Same message as tauri::resources::Error::BadResourceId.
		return nil, fmt.Errorf("resource id %d is invalid", rid)
	}
	return s, nil
}

// LoadOptions mirrors the upstream StoreOptions passed to load().
type LoadOptions struct {
	Defaults          map[string]json.RawMessage `json:"defaults,omitempty"`
	AutoSave          json.RawMessage            `json:"autoSave,omitempty"`
	SerializeFnName   string                     `json:"serializeFnName,omitempty"`
	DeserializeFnName string                     `json:"deserializeFnName,omitempty"`
	CreateNew         bool                       `json:"createNew,omitempty"`
	OverrideDefaults  bool                       `json:"overrideDefaults,omitempty"`
}

func (p *Plugin) handleLoad(_ context.Context, raw json.RawMessage) (any, error) {
	var a struct {
		Path    *string      `json:"path"`
		Options *LoadOptions `json:"options"`
	}
	if err := unmarshalArgs(raw, &a); err != nil {
		return nil, err
	}
	if a.Path == nil {
		return nil, missing("path")
	}
	b, err := p.builderFromOptions(*a.Path, a.Options)
	if err != nil {
		return nil, err
	}
	_, rid, err := b.build()
	if err != nil {
		return nil, err
	}
	return rid, nil
}

func (p *Plugin) handleGetStore(_ context.Context, raw json.RawMessage) (any, error) {
	var a struct {
		Path *string `json:"path"`
	}
	if err := unmarshalArgs(raw, &a); err != nil {
		return nil, err
	}
	if a.Path == nil {
		return nil, missing("path")
	}
	path, err := p.ResolvePath(*a.Path)
	if err != nil {
		return nil, err
	}
	p.mu.RLock()
	rid, ok := p.byPath[path]
	p.mu.RUnlock()
	if !ok {
		return nil, nil
	}
	return rid, nil
}

func (p *Plugin) handleClose(_ context.Context, raw json.RawMessage) (any, error) {
	var a args
	if err := unmarshalArgs(raw, &a); err != nil {
		return nil, err
	}
	if a.RID == nil {
		return nil, missing("rid")
	}
	p.mu.Lock()
	s := p.byRID[*a.RID]
	if s == nil {
		p.mu.Unlock()
		return nil, fmt.Errorf("resource id %d is invalid", *a.RID)
	}
	delete(p.byRID, *a.RID)
	if p.byPath[s.path] == *a.RID {
		delete(p.byPath, s.path)
	}
	p.mu.Unlock()
	// Dropping the last handle of an upstream store applies a pending auto save.
	s.flushPendingAutoSave()
	return nil, nil
}

// ResolvePath resolves a store path against the application data directory.
// Unlike upstream (which joins any path onto AppData, so an absolute path or
// ".." escapes it), the result must stay inside that directory.
func (p *Plugin) ResolvePath(path string) (string, error) {
	if p.dataDir == "" {
		return "", fmt.Errorf("%s: store plugin has no app data directory (use WithIdentifier or WithAppDataDir)", plugin.ErrCodeUnsupported)
	}
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("%s: store path must not be empty", plugin.ErrCodeInvalidArgs)
	}
	if strings.ContainsRune(path, 0) {
		return "", fmt.Errorf("%s: store path contains a NUL byte", plugin.ErrCodeInvalidArgs)
	}
	native := filepath.FromSlash(path)
	if filepath.IsAbs(native) || filepath.VolumeName(native) != "" || strings.HasPrefix(native, string(filepath.Separator)) {
		return "", fmt.Errorf("%s: store path %q must be relative to the app data directory", plugin.ErrCodePermissionDenied, path)
	}
	base := filepath.Clean(p.dataDir)
	full := filepath.Join(base, native)
	rel, err := filepath.Rel(base, full)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s: store path %q escapes the app data directory", plugin.ErrCodePermissionDenied, path)
	}
	return full, nil
}

// Builder configures and loads a store, like upstream StoreBuilder.
type Builder struct {
	p                *Plugin
	path             string
	defaults         map[string]any
	hasDefaults      bool
	serialize        SerializeFunc
	deserialize      DeserializeFunc
	autoSave         time.Duration
	autoSaveDisabled bool
	createNew        bool
	overrideDefaults bool
}

// Builder returns a store builder for path with the default settings.
func (p *Plugin) Builder(path string) *Builder {
	return &Builder{
		p:           p,
		path:        path,
		serialize:   p.defaultSerialize,
		deserialize: p.defaultDeserialize,
		autoSave:    DefaultAutoSave,
	}
}

// Defaults sets the default values of the store.
func (b *Builder) Defaults(d map[string]any) *Builder {
	b.defaults, b.hasDefaults = cloneMap(d), true
	return b
}

// AutoSave sets the debounce duration for automatic saves (0 saves on every change).
func (b *Builder) AutoSave(d time.Duration) *Builder {
	b.autoSave, b.autoSaveDisabled = d, false
	return b
}

// DisableAutoSave turns automatic saving off.
func (b *Builder) DisableAutoSave() *Builder { b.autoSaveDisabled = true; return b }

// CreateNew replaces any loaded store at the path and ignores the file on disk.
func (b *Builder) CreateNew() *Builder { b.createNew = true; return b }

// OverrideDefaults makes the file contents replace the defaults instead of merging.
func (b *Builder) OverrideDefaults() *Builder { b.overrideDefaults = true; return b }

// Serialize sets the serializer of the store.
func (b *Builder) Serialize(fn SerializeFunc) *Builder { b.serialize = fn; return b }

// Deserialize sets the deserializer of the store.
func (b *Builder) Deserialize(fn DeserializeFunc) *Builder { b.deserialize = fn; return b }

// Build loads the store, or returns the one already loaded at the path.
func (b *Builder) Build() (*Store, error) {
	s, _, err := b.build()
	return s, err
}

func (p *Plugin) builderFromOptions(path string, o *LoadOptions) (*Builder, error) {
	b := p.Builder(path)
	if o == nil {
		return b, nil
	}
	if o.Defaults != nil {
		d := make(map[string]any, len(o.Defaults))
		for k, raw := range o.Defaults {
			v, err := decodeValue(raw)
			if err != nil {
				return nil, err
			}
			d[k] = v
		}
		b.Defaults(d)
	}
	if t := bytes.TrimSpace(o.AutoSave); len(t) > 0 && !bytes.Equal(t, []byte("null")) {
		var flag bool
		var ms uint64
		switch {
		case json.Unmarshal(t, &flag) == nil:
			if !flag {
				b.DisableAutoSave()
			}
		case json.Unmarshal(t, &ms) == nil:
			b.AutoSave(time.Duration(ms) * time.Millisecond)
		default:
			return nil, fmt.Errorf("%s: autoSave must be a boolean or a non-negative number of milliseconds", plugin.ErrCodeInvalidArgs)
		}
	}
	if o.SerializeFnName != "" {
		fn, ok := p.serializeFns[o.SerializeFnName]
		if !ok {
			return nil, fmt.Errorf("Serialize Function %q not found", o.SerializeFnName)
		}
		b.Serialize(fn)
	}
	if o.DeserializeFnName != "" {
		fn, ok := p.deserializeFns[o.DeserializeFnName]
		if !ok {
			return nil, fmt.Errorf("Deserialize Function %q not found", o.DeserializeFnName)
		}
		b.Deserialize(fn)
	}
	if o.CreateNew {
		b.CreateNew()
	}
	if o.OverrideDefaults {
		b.OverrideDefaults()
	}
	return b, nil
}

func (b *Builder) build() (*Store, uint32, error) {
	p := b.p
	path, err := p.ResolvePath(b.path)
	if err != nil {
		return nil, 0, err
	}
	if !b.createNew {
		p.mu.RLock()
		rid, ok := p.byPath[path]
		s := p.byRID[rid]
		p.mu.RUnlock()
		if ok && s != nil {
			return s, rid, nil
		}
	}
	s := &Store{
		p:           p,
		path:        path,
		serialize:   b.serialize,
		deserialize: b.deserialize,
		autoSave:    b.autoSave,
		autoSaveOff: b.autoSaveDisabled,
		cache:       map[string]any{},
	}
	if b.hasDefaults {
		s.defaults = b.defaults
		s.cache = cloneMap(b.defaults)
	}
	if !b.createNew {
		// Like upstream, a missing or unreadable file leaves the defaults.
		if b.overrideDefaults {
			_ = s.loadLocked(true)
		} else {
			_ = s.loadLocked(false)
		}
	}

	var replaced *Store
	p.mu.Lock()
	if b.createNew {
		if old, ok := p.byPath[path]; ok {
			replaced = p.byRID[old]
			delete(p.byRID, old)
			delete(p.byPath, path)
		}
	} else if rid, ok := p.byPath[path]; ok && p.byRID[rid] != nil {
		p.mu.Unlock()
		return p.byRID[rid], rid, nil
	}
	p.nextRID++
	rid := p.nextRID
	p.byRID[rid] = s
	p.byPath[path] = rid
	p.mu.Unlock()
	// Upstream takes the old store out of the resource table, and its Drop
	// applies a pending auto-save. Flush it now, before the new store is
	// handed out, so its debounce cannot fire later and overwrite the file.
	if replaced != nil {
		replaced.flushPendingAutoSave()
	}
	return s, rid, nil
}

// Store returns the loaded store at path, or nil.
func (p *Plugin) Store(path string) *Store {
	full, err := p.ResolvePath(path)
	if err != nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.byRID[p.byPath[full]]
}

// SaveAll saves every loaded store. Upstream does this on RunEvent::Exit;
// call it after App.Run returns.
func (p *Plugin) SaveAll() error {
	p.mu.RLock()
	stores := make([]*Store, 0, len(p.byPath))
	for _, rid := range p.byPath {
		if s := p.byRID[rid]; s != nil {
			stores = append(stores, s)
		}
	}
	p.mu.RUnlock()
	var errs []error
	for _, s := range stores {
		if err := s.Save(); err != nil {
			errs = append(errs, fmt.Errorf("save store %s: %w", s.path, err))
		}
	}
	return errors.Join(errs...)
}

func (p *Plugin) ridOf(s *Store) (uint32, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	rid, ok := p.byPath[s.path]
	if !ok || p.byRID[rid] != s {
		return 0, false
	}
	return rid, true
}

// changePayload matches upstream ChangePayload (camelCase).
type changePayload struct {
	Path       string  `json:"path"`
	ResourceID *uint32 `json:"resourceId"`
	Key        string  `json:"key"`
	Value      any     `json:"value"`
	Exists     bool    `json:"exists"`
}

func (p *Plugin) emitChange(s *Store, key string, value any, exists bool) {
	p.mu.RLock()
	em := p.emitter
	p.mu.RUnlock()
	if em == nil {
		return
	}
	payload := changePayload{Path: s.path, Key: key, Value: value, Exists: exists}
	if rid, ok := p.ridOf(s); ok {
		payload.ResourceID = &rid
	}
	if !exists {
		payload.Value = nil
	}
	_ = em.Emit(EventChange, payload)
}

// Store is one loaded key-value store.
type Store struct {
	p           *Plugin
	path        string
	serialize   SerializeFunc
	deserialize DeserializeFunc
	autoSave    time.Duration
	autoSaveOff bool

	mu       sync.Mutex
	cache    map[string]any
	defaults map[string]any

	saveMu    sync.Mutex
	saveTimer *time.Timer
	// writeMu serializes writes of the store file (lock order: saveMu, then
	// writeMu).
	writeMu sync.Mutex
}

// Path returns the absolute file path of the store.
func (s *Store) Path() string { return s.path }

type change struct {
	key    string
	value  any
	exists bool
}

func (s *Store) emit(changes []change) {
	for _, c := range changes {
		s.p.emitChange(s, c.key, c.value, c.exists)
	}
}

// Set stores value under key.
func (s *Store) Set(key string, value any) {
	s.mu.Lock()
	s.cache[key] = value
	s.mu.Unlock()
	s.emit([]change{{key, value, true}})
	s.triggerAutoSave()
}

// Get returns the value under key.
func (s *Store) Get(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.cache[key]
	return v, ok
}

// Has reports whether key exists.
func (s *Store) Has(key string) bool {
	_, ok := s.Get(key)
	return ok
}

// Delete removes key and reports whether it existed.
func (s *Store) Delete(key string) bool {
	s.mu.Lock()
	_, ok := s.cache[key]
	delete(s.cache, key)
	s.mu.Unlock()
	if ok {
		s.emit([]change{{key, nil, false}})
		s.triggerAutoSave()
	}
	return ok
}

// Clear removes every key.
func (s *Store) Clear() {
	s.mu.Lock()
	changes := make([]change, 0, len(s.cache))
	for k := range s.cache {
		changes = append(changes, change{k, nil, false})
	}
	s.cache = map[string]any{}
	s.mu.Unlock()
	s.emit(changes)
	s.triggerAutoSave()
}

// Reset restores the defaults, or clears the store when it has none.
func (s *Store) Reset() {
	s.mu.Lock()
	if s.defaults == nil {
		s.mu.Unlock()
		s.Clear()
		return
	}
	var changes []change
	for k, v := range s.cache {
		d, ok := s.defaults[k]
		if !ok || !reflect.DeepEqual(d, v) {
			changes = append(changes, change{k, d, ok})
		}
	}
	for k, d := range s.defaults {
		if _, ok := s.cache[k]; !ok {
			changes = append(changes, change{k, d, true})
		}
	}
	s.cache = cloneMap(s.defaults)
	s.mu.Unlock()
	s.emit(changes)
	s.triggerAutoSave()
}

// Keys returns the keys of the store.
func (s *Store) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.cache))
	for k := range s.cache {
		out = append(out, k)
	}
	return out
}

// Values returns the values of the store.
func (s *Store) Values() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]any, 0, len(s.cache))
	for _, v := range s.cache {
		out = append(out, v)
	}
	return out
}

// Entries returns the [key, value] pairs of the store.
func (s *Store) Entries() [][2]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([][2]any, 0, len(s.cache))
	for k, v := range s.cache {
		out = append(out, [2]any{k, v})
	}
	return out
}

// Len returns the number of keys.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.cache)
}

// Reload reads the file again and merges it over the current values.
func (s *Store) Reload() error { return s.loadLocked(false) }

// ReloadIgnoreDefaults reads the file again and replaces the current values.
func (s *Store) ReloadIgnoreDefaults() error { return s.loadLocked(true) }

func (s *Store) loadLocked(replace bool) error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	m, err := s.deserialize(data)
	if err != nil {
		return fmt.Errorf("Failed to deserialize store. %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if replace {
		s.cache = map[string]any{}
	}
	for k, v := range m {
		s.cache[k] = v
	}
	return nil
}

// Save writes the store to disk now and cancels a pending auto save.
func (s *Store) Save() error {
	s.saveMu.Lock()
	if s.saveTimer != nil {
		s.saveTimer.Stop()
		s.saveTimer = nil
	}
	// Taken before saveMu is released: an auto-save that already claimed its
	// timer holds writeMu, so Save waits for it instead of writing the file
	// at the same time, and one that has not claimed it will find its timer
	// gone and not write at all.
	s.writeMu.Lock()
	s.saveMu.Unlock()
	defer s.writeMu.Unlock()
	return s.write()
}

func (s *Store) write() error {
	s.mu.Lock()
	data, err := s.serialize(s.cache)
	s.mu.Unlock()
	if err != nil {
		return fmt.Errorf("Failed to serialize store. %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	return writeFile(s.path, data, 0o644)
}

// writeFile writes the store file; tests replace it to observe writes.
var writeFile = writeFileAtomic

// syncFile flushes a written file to disk; tests replace it to fail a write.
var syncFile = (*os.File).Sync

// writeFileAtomic replaces path with data in one step: a temp file in the
// same directory is written, synced and renamed over path, so a crash or a
// failed write leaves the previous store, never a torn one. Upstream uses
// fs::write, which truncates first. Otherwise it behaves like fs::write and
// os.WriteFile: a new file gets perm masked by the process umask (the temp
// file is created with it), an existing file keeps its exact mode, and an
// existing file that cannot be opened for writing (read-only) is an error
// and stays as it is.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	keepMode := os.FileMode(0)
	if fi, err := os.Stat(path); err == nil {
		existing, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		_ = existing.Close()
		keepMode = fi.Mode().Perm()
	}
	f, tmp, err := createTempExcl(dir, "."+filepath.Base(path)+".tmp-", perm)
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := syncFile(f); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if keepMode != 0 {
		if err := os.Chmod(tmp, keepMode); err != nil {
			return err
		}
	}
	if err := renameReplacing(tmp, path); err != nil {
		return err
	}
	done = true
	syncDir(dir)
	return nil
}

// createTempExcl creates a new file named prefix+random in dir with perm
// (masked by the umask, unlike os.CreateTemp's 0600 plus a chmod).
func createTempExcl(dir, prefix string, perm os.FileMode) (*os.File, string, error) {
	for i := 0; ; i++ {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, "", err
		}
		name := filepath.Join(dir, prefix+hex.EncodeToString(b[:]))
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if err == nil {
			return f, name, nil
		}
		if !os.IsExist(err) || i >= 10 {
			return nil, "", err
		}
	}
}

// renameReplacing renames over an existing file. On Windows another process
// (an indexer, an antivirus scan) briefly holding the target open makes the
// rename fail with an access or sharing error, so it is retried for a while.
func renameReplacing(from, to string) error {
	err := os.Rename(from, to)
	if runtime.GOOS != "windows" {
		return err
	}
	for delay := 5 * time.Millisecond; err != nil && delay < time.Second; delay *= 2 {
		time.Sleep(delay)
		err = os.Rename(from, to)
	}
	return err
}

// syncDir makes the rename durable where directories can be synced.
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

func (s *Store) triggerAutoSave() {
	if s.autoSaveOff {
		return
	}
	if s.autoSave <= 0 {
		_ = s.Save()
		return
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	if s.saveTimer != nil {
		s.saveTimer.Reset(s.autoSave)
		return
	}
	var t *time.Timer
	t = time.AfterFunc(s.autoSave, func() {
		s.saveMu.Lock()
		if s.saveTimer != t {
			s.saveMu.Unlock()
			return
		}
		s.saveTimer = nil
		s.writeMu.Lock()
		s.saveMu.Unlock()
		defer s.writeMu.Unlock()
		_ = s.write()
	})
	s.saveTimer = t
}

func (s *Store) flushPendingAutoSave() {
	s.saveMu.Lock()
	pending := s.saveTimer != nil
	s.saveMu.Unlock()
	if pending {
		_ = s.Save()
	}
}

// DefaultSerialize writes pretty printed JSON (serde_json::to_vec_pretty).
func DefaultSerialize(m map[string]any) ([]byte, error) {
	if m == nil {
		m = map[string]any{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// DefaultDeserialize reads a JSON object; numbers keep their exact text.
func DefaultDeserialize(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errors.New("invalid type: null, expected a map")
	}
	return m, nil
}

func decodeValue(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("%s: %v", plugin.ErrCodeInvalidArgs, err)
	}
	return v, nil
}

func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
