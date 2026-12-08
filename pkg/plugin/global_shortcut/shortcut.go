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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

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
	// Platform-independent key codes computed by ParseAccelerator.
	MacKeyCode uint32
	WinVKCode  uint32
	LinuxKey   string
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
		case "cmdorctrl", "commandorcontrol":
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

	keyName, macCode, winCode, ok := lookupKeyCode(keyToken)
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
	canonicalParts = append(canonicalParts, keyName)

	return Accelerator{
		Raw:        trimmed,
		Canonical:  strings.Join(canonicalParts, "+"),
		Modifiers:  mods,
		Key:        keyName,
		MacKeyCode: macCode,
		WinVKCode:  winCode,
		LinuxKey:   keyName,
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

type keyMapping struct {
	name    string
	macCode uint32
	winVK   uint32
}

var keyTable = map[string]keyMapping{
	"a": {"A", 0x00, 0x41}, "keya": {"A", 0x00, 0x41},
	"s": {"S", 0x01, 0x53}, "keys": {"S", 0x01, 0x53},
	"d": {"D", 0x02, 0x44}, "keyd": {"D", 0x02, 0x44},
	"f": {"F", 0x03, 0x46}, "keyf": {"F", 0x03, 0x46},
	"h": {"H", 0x04, 0x48}, "keyh": {"H", 0x04, 0x48},
	"g": {"G", 0x05, 0x47}, "keyg": {"G", 0x05, 0x47},
	"z": {"Z", 0x06, 0x5A}, "keyz": {"Z", 0x06, 0x5A},
	"x": {"X", 0x07, 0x58}, "keyx": {"X", 0x07, 0x58},
	"c": {"C", 0x08, 0x43}, "keyc": {"C", 0x08, 0x43},
	"v": {"V", 0x09, 0x56}, "keyv": {"V", 0x09, 0x56},
	"b": {"B", 0x0B, 0x42}, "keyb": {"B", 0x0B, 0x42},
	"q": {"Q", 0x0C, 0x51}, "keyq": {"Q", 0x0C, 0x51},
	"w": {"W", 0x0D, 0x57}, "keyw": {"W", 0x0D, 0x57},
	"e": {"E", 0x0E, 0x45}, "keye": {"E", 0x0E, 0x45},
	"r": {"R", 0x0F, 0x52}, "keyr": {"R", 0x0F, 0x52},
	"y": {"Y", 0x10, 0x59}, "keyy": {"Y", 0x10, 0x59},
	"t": {"T", 0x11, 0x54}, "keyt": {"T", 0x11, 0x54},
	"1": {"1", 0x12, 0x31}, "digit1": {"1", 0x12, 0x31},
	"2": {"2", 0x13, 0x32}, "digit2": {"2", 0x13, 0x32},
	"3": {"3", 0x14, 0x33}, "digit3": {"3", 0x14, 0x33},
	"4": {"4", 0x15, 0x34}, "digit4": {"4", 0x15, 0x34},
	"6": {"6", 0x16, 0x36}, "digit6": {"6", 0x16, 0x36},
	"5": {"5", 0x17, 0x35}, "digit5": {"5", 0x17, 0x35},
	"=": {"Equal", 0x18, 0xBB}, "equal": {"Equal", 0x18, 0xBB}, "+": {"Equal", 0x18, 0xBB}, "plus": {"Equal", 0x18, 0xBB},
	"9": {"9", 0x19, 0x39}, "digit9": {"9", 0x19, 0x39},
	"7": {"7", 0x1A, 0x37}, "digit7": {"7", 0x1A, 0x37},
	"-": {"Minus", 0x1B, 0xBD}, "minus": {"Minus", 0x1B, 0xBD},
	"8": {"8", 0x1C, 0x38}, "digit8": {"8", 0x1C, 0x38},
	"0": {"0", 0x1D, 0x30}, "digit0": {"0", 0x1D, 0x30},
	"]": {"BracketRight", 0x1E, 0xDD}, "bracketright": {"BracketRight", 0x1E, 0xDD},
	"o": {"O", 0x1F, 0x4F}, "keyo": {"O", 0x1F, 0x4F},
	"u": {"U", 0x20, 0x55}, "keyu": {"U", 0x20, 0x55},
	"[": {"BracketLeft", 0x21, 0xDB}, "bracketleft": {"BracketLeft", 0x21, 0xDB},
	"i": {"I", 0x22, 0x49}, "keyi": {"I", 0x22, 0x49},
	"p": {"P", 0x23, 0x50}, "keyp": {"P", 0x23, 0x50},
	"enter": {"Enter", 0x24, 0x0D}, "return": {"Enter", 0x24, 0x0D},
	"l": {"L", 0x25, 0x4C}, "keyl": {"L", 0x25, 0x4C},
	"j": {"J", 0x26, 0x4A}, "keyj": {"J", 0x26, 0x4A},
	"'": {"Quote", 0x27, 0xDE}, "quote": {"Quote", 0x27, 0xDE},
	"k": {"K", 0x28, 0x4B}, "keyk": {"K", 0x28, 0x4B},
	";": {"Semicolon", 0x29, 0xBA}, "semicolon": {"Semicolon", 0x29, 0xBA},
	"\\": {"Backslash", 0x2A, 0xDC}, "backslash": {"Backslash", 0x2A, 0xDC},
	",": {"Comma", 0x2B, 0xBC}, "comma": {"Comma", 0x2B, 0xBC},
	"/": {"Slash", 0x2C, 0xBF}, "slash": {"Slash", 0x2C, 0xBF},
	"n": {"N", 0x2D, 0x4E}, "keyn": {"N", 0x2D, 0x4E},
	"m": {"M", 0x2E, 0x4D}, "keym": {"M", 0x2E, 0x4D},
	".": {"Period", 0x2F, 0xBE}, "period": {"Period", 0x2F, 0xBE},
	"tab":   {"Tab", 0x30, 0x09},
	"space": {"Space", 0x31, 0x20},
	"`":     {"Backquote", 0x32, 0xC0}, "backquote": {"Backquote", 0x32, 0xC0},
	"backspace": {"Backspace", 0x33, 0x08},
	"escape":    {"Escape", 0x35, 0x1B}, "esc": {"Escape", 0x35, 0x1B},
	"delete": {"Delete", 0x75, 0x2E}, "del": {"Delete", 0x75, 0x2E},
	"home":     {"Home", 0x73, 0x24},
	"end":      {"End", 0x77, 0x23},
	"pageup":   {"PageUp", 0x74, 0x21},
	"pagedown": {"PageDown", 0x79, 0x22},
	"left":     {"ArrowLeft", 0x7B, 0x25}, "arrowleft": {"ArrowLeft", 0x7B, 0x25},
	"right": {"ArrowRight", 0x7C, 0x27}, "arrowright": {"ArrowRight", 0x7C, 0x27},
	"down": {"ArrowDown", 0x7D, 0x28}, "arrowdown": {"ArrowDown", 0x7D, 0x28},
	"up": {"ArrowUp", 0x7E, 0x26}, "arrowup": {"ArrowUp", 0x7E, 0x26},
}

var macFunctionKeys = [12]uint32{
	0x7A, // F1
	0x78, // F2
	0x63, // F3
	0x76, // F4
	0x60, // F5
	0x61, // F6
	0x62, // F7
	0x64, // F8
	0x65, // F9
	0x6D, // F10
	0x67, // F11
	0x6F, // F12
}

func lookupKeyCode(token string) (name string, macCode uint32, winVK uint32, ok bool) {
	lower := strings.ToLower(strings.TrimSpace(token))
	if lower == "" {
		return "", 0, 0, false
	}
	if m, exists := keyTable[lower]; exists {
		return m.name, m.macCode, m.winVK, true
	}
	if strings.HasPrefix(lower, "f") && len(lower) >= 2 && len(lower) <= 3 {
		if n, err := strconv.Atoi(lower[1:]); err == nil && n >= 1 && n <= 12 {
			return "F" + strconv.Itoa(n), macFunctionKeys[n-1], uint32(0x70 + n - 1), true
		}
	}
	return "", 0, 0, false
}
