// Package global_shortcut implements Gouri's system-wide global hotkey plugin
// with canonical Tauri v2 accelerator parsing, Zero-Cgo macOS Carbon / Win32 /
// Linux backends, and plugin:global-shortcut|* IPC commands.
package global_shortcut

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

const (
	// PluginName is the identifier of the global-shortcut plugin.
	PluginName = "global-shortcut"

	// EventGlobalShortcut is emitted onto core.App whenever a registered shortcut triggers.
	EventGlobalShortcut = "tauri://global-shortcut"

	// Standard Tauri v2 global-shortcut IPC commands.
	CmdRegister      = "plugin:global-shortcut|register"
	CmdRegisterAll   = "plugin:global-shortcut|register_all"
	CmdUnregister    = "plugin:global-shortcut|unregister"
	CmdUnregisterAll = "plugin:global-shortcut|unregister_all"
	CmdIsRegistered  = "plugin:global-shortcut|is_registered"
)

// Modifier flags for global shortcut accelerators.
type Modifiers uint32

const (
	ModShift Modifiers = 1 << iota
	ModControl
	ModAlt
	ModSuper
)

// ShortcutState indicates whether a hotkey event is a press or release.
type ShortcutState string

const (
	StatePressed  ShortcutState = "Pressed"
	StateReleased ShortcutState = "Released"
)

// ShortcutEvent is passed to handlers and emitted as tauri://global-shortcut.
type ShortcutEvent struct {
	ID       uint32        `json:"id"`
	Shortcut string        `json:"shortcut"`
	State    ShortcutState `json:"state"`
}

// Handler is invoked when a registered global shortcut fires.
type Handler func(ev ShortcutEvent)

// Accelerator represents a parsed, normalized global shortcut.
type Accelerator struct {
	Raw       string
	Canonical string
	Modifiers Modifiers
	Key       string
	// Platform key codes computed by ParseAccelerator. A key that a platform cannot
	// register as a global hotkey (as in global-hotkey) has HasMacKeyCode false /
	// WinVKCode 0, and registration on that platform fails.
	MacKeyCode    uint32
	HasMacKeyCode bool
	// MacMediaKey is the NX_KEYTYPE of a media key (play/pause, next, previous, fast
	// forward, rewind). macOS cannot register these with Carbon; they are matched from
	// system-defined events instead, like global-hotkey does. Zero for other keys.
	MacMediaKey uint32
	WinVKCode   uint32
	LinuxKey    string
}

// ParseAccelerator parses a Tauri v2 shortcut string (e.g. "CommandOrControl+Shift+V",
// "Alt+Space", "Super+K", "F12") into normalized modifiers and platform virtual key codes.
func ParseAccelerator(raw string) (Accelerator, error) {
	return ParseAcceleratorForOS(raw, runtime.GOOS)
}

// ParseAcceleratorForOS parses raw resolving CommandOrControl according to targetOS.
func ParseAcceleratorForOS(raw, targetOS string) (Accelerator, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Accelerator{}, fmt.Errorf("%s: shortcut must not be empty", plugin.ErrCodeInvalidArgs)
	}

	var modTokens []string
	var keyToken string
	switch {
	case trimmed == "+":
		keyToken = "+"
	case strings.HasSuffix(trimmed, "++"):
		prefix := strings.TrimSuffix(trimmed, "++")
		if prefix != "" {
			modTokens = strings.Split(prefix, "+")
		}
		keyToken = "+"
	default:
		parts := strings.Split(trimmed, "+")
		if len(parts) > 1 {
			modTokens = parts[:len(parts)-1]
		}
		keyToken = parts[len(parts)-1]
	}

	var mods Modifiers
	for _, tok := range modTokens {
		t := strings.ToLower(strings.TrimSpace(tok))
		if t == "" {
			continue
		}
		switch t {
		case "cmdorctrl", "commandorcontrol", "commandorctrl", "cmdorcontrol":
			if targetOS == "darwin" {
				mods |= ModSuper
			} else {
				mods |= ModControl
			}
		case "cmd", "command", "super", "meta":
			mods |= ModSuper
		case "ctrl", "control":
			mods |= ModControl
		case "alt", "option", "altgr":
			mods |= ModAlt
		case "shift":
			mods |= ModShift
		default:
			return Accelerator{}, fmt.Errorf("%s: unknown shortcut modifier %q in %q", plugin.ErrCodeInvalidArgs, tok, raw)
		}
	}

	key, ok := lookupKey(keyToken)
	if !ok {
		return Accelerator{}, fmt.Errorf("%s: unsupported shortcut key %q in %q", plugin.ErrCodeInvalidArgs, keyToken, raw)
	}

	var canonicalParts []string
	if mods&ModControl != 0 {
		canonicalParts = append(canonicalParts, "Control")
	}
	if mods&ModAlt != 0 {
		canonicalParts = append(canonicalParts, "Alt")
	}
	if mods&ModShift != 0 {
		canonicalParts = append(canonicalParts, "Shift")
	}
	if mods&ModSuper != 0 {
		canonicalParts = append(canonicalParts, "Super")
	}
	canonicalParts = append(canonicalParts, key.name)

	winVK := key.winVK
	if key.name == "Pause" && mods&ModControl != 0 {
		// Windows reports Ctrl+Pause as Break (VK_CANCEL); global-hotkey registers that.
		winVK = vkCancel
	}

	return Accelerator{
		Raw:           trimmed,
		Canonical:     strings.Join(canonicalParts, "+"),
		Modifiers:     mods,
		Key:           key.name,
		MacKeyCode:    uint32(max(key.mac, 0)),
		HasMacKeyCode: key.mac >= 0,
		MacMediaKey:   key.macMedia,
		WinVKCode:     winVK,
		LinuxKey:      key.name,
	}, nil
}

// Backend abstracts OS-level global hotkey registration.
type Backend interface {
	Register(id uint32, accel Accelerator, onTrigger func(state ShortcutState)) error
	Unregister(id uint32) error
}

// Option configures a global_shortcut Plugin.
type Option func(*Plugin)

// WithBackend injects a custom Backend implementation (useful for tests).
func WithBackend(backend Backend) Option {
	return func(p *Plugin) {
		if backend != nil {
			p.backend = backend
		}
	}
}

type registeredEntry struct {
	id      uint32
	accel   Accelerator
	handler Handler
}

// Plugin manages registered global shortcuts and exposes plugin:global-shortcut|* IPC commands.
type Plugin struct {
	mu      sync.RWMutex
	app     core.App
	backend Backend
	nextID  atomic.Uint32
	byCanon map[string]*registeredEntry
	byID    map[uint32]*registeredEntry
}

// New creates a new global_shortcut Plugin configured with opts.
func New(opts ...Option) *Plugin {
	p := &Plugin{
		backend: defaultBackend(),
		byCanon: make(map[string]*registeredEntry),
		byID:    make(map[uint32]*registeredEntry),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns "global-shortcut".
func (p *Plugin) Name() string {
	return PluginName
}

// Register attaches app and binds all plugin:global-shortcut|* commands onto app.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:global-shortcut|* commands onto r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return p.registerOn(r)
}

// SetApp attaches a core.App used to emit EventGlobalShortcut ("tauri://global-shortcut").
func (p *Plugin) SetApp(app core.App) {
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
}

func (p *Plugin) registerOn(b plugin.CommandBinder) error {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdRegister, p.handleRegister)
	b.Bind(CmdRegisterAll, p.handleRegisterAll)
	b.Bind(CmdUnregister, p.handleUnregister)
	b.Bind(CmdUnregisterAll, p.handleUnregisterAll)
	b.Bind(CmdIsRegistered, p.handleIsRegistered)
	return nil
}

// RegisterShortcut registers a global shortcut string and optional Go handler.
func (p *Plugin) RegisterShortcut(shortcut string, handler Handler) error {
	accel, err := ParseAccelerator(shortcut)
	if err != nil {
		return err
	}

	p.mu.Lock()
	if _, exists := p.byCanon[accel.Canonical]; exists {
		p.mu.Unlock()
		return fmt.Errorf("%s: shortcut %q is already registered", plugin.ErrCodeInvalidArgs, shortcut)
	}
	id := p.nextID.Add(1)
	entry := &registeredEntry{
		id:      id,
		accel:   accel,
		handler: handler,
	}
	backend := p.backend
	p.byCanon[accel.Canonical] = entry
	p.byID[id] = entry
	p.mu.Unlock()

	if backend != nil {
		if err := backend.Register(id, accel, func(state ShortcutState) {
			p.dispatchTrigger(id, state)
		}); err != nil {
			p.mu.Lock()
			delete(p.byCanon, accel.Canonical)
			delete(p.byID, id)
			p.mu.Unlock()
			return fmt.Errorf("%s: register shortcut %q: %v", plugin.ErrCodeInternal, shortcut, err)
		}
	}
	return nil
}

// RegisterAll registers multiple shortcuts sharing handler. Rolls back on error.
func (p *Plugin) RegisterAll(shortcuts []string, handler Handler) error {
	var registered []string
	for _, s := range shortcuts {
		if err := p.RegisterShortcut(s, handler); err != nil {
			for _, prev := range registered {
				_ = p.Unregister(prev)
			}
			return err
		}
		registered = append(registered, s)
	}
	return nil
}

// Unregister unregisters a previously registered shortcut.
func (p *Plugin) Unregister(shortcut string) error {
	accel, err := ParseAccelerator(shortcut)
	if err != nil {
		return err
	}

	p.mu.Lock()
	entry, ok := p.byCanon[accel.Canonical]
	if !ok {
		p.mu.Unlock()
		return nil
	}
	delete(p.byCanon, accel.Canonical)
	delete(p.byID, entry.id)
	backend := p.backend
	p.mu.Unlock()

	if backend != nil {
		if err := backend.Unregister(entry.id); err != nil {
			return fmt.Errorf("%s: unregister shortcut %q: %v", plugin.ErrCodeInternal, shortcut, err)
		}
	}
	return nil
}

// UnregisterAll unregisters every active global shortcut.
func (p *Plugin) UnregisterAll() error {
	p.mu.Lock()
	entries := make([]*registeredEntry, 0, len(p.byID))
	for _, e := range p.byID {
		entries = append(entries, e)
	}
	p.byCanon = make(map[string]*registeredEntry)
	p.byID = make(map[uint32]*registeredEntry)
	backend := p.backend
	p.mu.Unlock()

	var firstErr error
	for _, e := range entries {
		if backend != nil {
			if err := backend.Unregister(e.id); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// IsRegistered reports whether shortcut is currently registered.
func (p *Plugin) IsRegistered(shortcut string) (bool, error) {
	accel, err := ParseAccelerator(shortcut)
	if err != nil {
		return false, err
	}
	p.mu.RLock()
	_, ok := p.byCanon[accel.Canonical]
	p.mu.RUnlock()
	return ok, nil
}

// Trigger programmatically simulates a hotkey event (useful in tests and custom event loops).
func (p *Plugin) Trigger(shortcut string, state ShortcutState) bool {
	accel, err := ParseAccelerator(shortcut)
	if err != nil {
		return false
	}
	p.mu.RLock()
	entry, ok := p.byCanon[accel.Canonical]
	p.mu.RUnlock()
	if !ok {
		return false
	}
	p.dispatchTrigger(entry.id, state)
	return true
}

func (p *Plugin) dispatchTrigger(id uint32, state ShortcutState) {
	p.mu.RLock()
	entry, ok := p.byID[id]
	app := p.app
	p.mu.RUnlock()
	if !ok || entry == nil {
		return
	}
	if state == "" {
		state = StatePressed
	}
	ev := ShortcutEvent{
		ID:       entry.id,
		Shortcut: entry.accel.Raw,
		State:    state,
	}
	if entry.handler != nil {
		func() {
			defer func() { _ = recover() }()
			entry.handler(ev)
		}()
	}
	if app != nil {
		_ = app.Emit(EventGlobalShortcut, ev)
	}
}

func (p *Plugin) handleRegister(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Shortcut  string   `json:"shortcut"`
		Shortcuts []string `json:"shortcuts"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: global-shortcut register args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if len(args.Shortcuts) > 0 {
		return nil, p.RegisterAll(args.Shortcuts, nil)
	}
	return nil, p.RegisterShortcut(args.Shortcut, nil)
}

func (p *Plugin) handleRegisterAll(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Shortcuts []string `json:"shortcuts"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: global-shortcut register_all args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if len(args.Shortcuts) == 0 {
		return nil, fmt.Errorf("%s: register_all requires non-empty \"shortcuts\"", plugin.ErrCodeInvalidArgs)
	}
	return nil, p.RegisterAll(args.Shortcuts, nil)
}

func (p *Plugin) handleUnregister(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Shortcut  string   `json:"shortcut"`
		Shortcuts []string `json:"shortcuts"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: global-shortcut unregister args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if len(args.Shortcuts) > 0 {
		for _, s := range args.Shortcuts {
			if err := p.Unregister(s); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
	return nil, p.Unregister(args.Shortcut)
}

func (p *Plugin) handleUnregisterAll(_ context.Context, _ json.RawMessage) (any, error) {
	return nil, p.UnregisterAll()
}

func (p *Plugin) handleIsRegistered(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Shortcut string `json:"shortcut"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: global-shortcut is_registered args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	return p.IsRegistered(args.Shortcut)
}

// Package-level convenience wrappers backed by a default Plugin instance.
var defaultPlugin = New()

// ErrShortcutAlreadyRegistered is wrapped by backends when the OS refuses a shortcut
// because another application already owns it.
var ErrShortcutAlreadyRegistered = errors.New("shortcut already registered")

func Register(shortcut string, handler Handler) error {
	return defaultPlugin.RegisterShortcut(shortcut, handler)
}
func Unregister(shortcut string) error           { return defaultPlugin.Unregister(shortcut) }
func UnregisterAll() error                       { return defaultPlugin.UnregisterAll() }
func IsRegistered(shortcut string) (bool, error) { return defaultPlugin.IsRegistered(shortcut) }

func unmarshalOptional(payload json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}
