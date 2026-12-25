// Package window_state implements Gouri's persistent window geometry & state plugin,
// saving and restoring per-window size, position, maximized, visibility, decoration,
// and fullscreen state atomically to JSON with Tauri v2 plugin:window-state|* IPC commands.
package window_state

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

const (
	// PluginName is the identifier of the window-state plugin.
	PluginName = "window-state"

	// DefaultFilename is the default state file name matching Tauri v2's plugin-window-state.
	DefaultFilename = ".window-state.json"

	// Standard Tauri v2 window-state IPC commands.
	CmdSaveWindowState     = "plugin:window-state|save_window_state"
	CmdRestoreState        = "plugin:window-state|restore_state"
	CmdRestoreStateCurrent = "plugin:window-state|restore_state_current"
	CmdFilename            = "plugin:window-state|filename"
)

// StateFlags controls which window properties are saved or restored.
// Bit values match Tauri v2 @tauri-apps/plugin-window-state StateFlags.
type StateFlags uint32

const (
	FlagSize       StateFlags = 1 << 0
	FlagPosition   StateFlags = 1 << 1
	FlagMaximized  StateFlags = 1 << 2
	FlagVisible    StateFlags = 1 << 3
	FlagDecorated  StateFlags = 1 << 4
	FlagFullscreen StateFlags = 1 << 5
	FlagAll        StateFlags = FlagSize | FlagPosition | FlagMaximized | FlagVisible | FlagDecorated | FlagFullscreen
)

// UnitsPhysical marks a WindowState whose geometry is in physical pixels.
const UnitsPhysical = "physical"

// WindowState represents the persisted geometry and visibility flags for a single window.
//
// Geometry is in physical pixels, as in Tauri's plugin-window-state. Files written
// before Units existed (Gouri v0.4.1 and earlier) stored logical points; such
// entries are scaled by the window's scale factor when restored or re-saved.
type WindowState struct {
	Width      int  `json:"width"`
	Height     int  `json:"height"`
	X          int  `json:"x"`
	Y          int  `json:"y"`
	PrevX      int  `json:"prev_x,omitempty"`
	PrevY      int  `json:"prev_y,omitempty"`
	Maximized  bool `json:"maximized"`
	Visible    bool `json:"visible"`
	Decorated  bool `json:"decorated"`
	Fullscreen bool `json:"fullscreen"`
	// Units is UnitsPhysical for entries written by this version. An empty value
	// marks a legacy entry whose geometry is logical.
	Units string `json:"units,omitempty"`
}

// toPhysical converts a legacy (logical) entry to physical pixels using scale,
// rounding like Rust's f64::round. Physical entries are returned unchanged.
func (st WindowState) toPhysical(scale float64) WindowState {
	if st.Units == UnitsPhysical {
		return st
	}
	if scale <= 0 {
		scale = 1
	}
	conv := func(v int) int { return int(math.Round(float64(v) * scale)) }
	st.Width, st.Height = conv(st.Width), conv(st.Height)
	st.X, st.Y = conv(st.X), conv(st.Y)
	st.PrevX, st.PrevY = conv(st.PrevX), conv(st.PrevY)
	st.Units = UnitsPhysical
	return st
}

// windowScale returns the scale factor of label, or 1 when the controller cannot
// report one.
func windowScale(ctrl plugin.WindowController, label string) float64 {
	if metrics, ok := ctrl.(plugin.WindowMetricsController); ok {
		if scale, err := metrics.WindowScaleFactor(label); err == nil && scale > 0 {
			return scale
		}
	}
	return 1
}

// WindowDecorationsController is an optional extension of plugin.WindowController
// for runtimes that expose live window decoration querying/toggling.
type WindowDecorationsController interface {
	IsWindowDecorated(label string) (bool, error)
	SetWindowDecorated(label string, decorated bool) error
}

// Option configures a window_state Plugin.
type Option func(*Plugin)

// WithDir overrides the directory where the state file is stored (defaults to <AppConfigDir>).
func WithDir(dir string) Option {
	return func(p *Plugin) {
		if trimmed := strings.TrimSpace(dir); trimmed != "" {
			p.dir = filepath.Clean(trimmed)
		}
	}
}

// WithAppIdentifier scopes the default AppConfigDir under identifier when WithDir is not set.
func WithAppIdentifier(identifier string) Option {
	return func(p *Plugin) {
		p.appIdentifier = strings.TrimSpace(identifier)
	}
}

// WithFilename overrides the state filename (defaults to ".window-state.json").
func WithFilename(name string) Option {
	return func(p *Plugin) {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			p.filename = filepath.Base(trimmed)
		}
	}
}

// WithWindowController injects the plugin.WindowController used to query and mutate windows.
func WithWindowController(ctrl plugin.WindowController) Option {
	return func(p *Plugin) {
		if ctrl != nil {
			p.controller = ctrl
		}
	}
}

// WithDefaultFlags overrides the default StateFlags used when a caller omits flags.
func WithDefaultFlags(flags StateFlags) Option {
	return func(p *Plugin) {
		if flags != 0 {
			p.defaultFlags = flags
		}
	}
}

// WithDenylist skips saving/restoring state for windows whose labels appear in labels.
func WithDenylist(labels ...string) Option {
	return func(p *Plugin) {
		if p.denylist == nil {
			p.denylist = make(map[string]struct{})
		}
		for _, l := range labels {
			if trimmed := strings.TrimSpace(l); trimmed != "" {
				p.denylist[trimmed] = struct{}{}
			}
		}
	}
}

// Plugin manages persistent window state and exposes plugin:window-state|* IPC commands.
type Plugin struct {
	mu            sync.Mutex
	dir           string
	appIdentifier string
	filename      string
	defaultFlags  StateFlags
	controller    plugin.WindowController
	denylist      map[string]struct{}
	states        map[string]WindowState
	loaded        bool
}

// New creates a new window_state Plugin configured with opts.
func New(opts ...Option) *Plugin {
	p := &Plugin{
		filename:     DefaultFilename,
		defaultFlags: FlagAll,
		denylist:     make(map[string]struct{}),
		states:       make(map[string]WindowState),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Name returns "window-state".
func (p *Plugin) Name() string {
	return PluginName
}

// Filename returns the configured window state JSON filename.
func (p *Plugin) Filename() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.filename
}

// StateFilePath returns the resolved absolute path of the persisted state JSON file.
func (p *Plugin) StateFilePath() (string, error) {
	p.mu.Lock()
	dir := p.dir
	id := p.appIdentifier
	fname := p.filename
	p.mu.Unlock()

	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("%s: resolve app config dir: %v", plugin.ErrCodeInternal, err)
		}
		if id != "" {
			dir = filepath.Join(base, id)
		} else {
			dir = base
		}
	}
	return filepath.Join(dir, fname), nil
}

// Register attaches app (auto-binding WindowController if implemented) and registers IPC commands.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.mu.Lock()
	if p.controller == nil {
		if ctrl, ok := app.(plugin.WindowController); ok {
			p.controller = ctrl
		}
	}
	p.mu.Unlock()
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:window-state|* commands onto r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return p.registerOn(r)
}

func (p *Plugin) registerOn(b plugin.CommandBinder) error {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdSaveWindowState, p.handleSaveWindowState)
	b.Bind(CmdRestoreState, p.handleRestoreState)
	b.Bind(CmdRestoreStateCurrent, p.handleRestoreStateCurrent)
	b.Bind(CmdFilename, p.handleFilename)
	return nil
}

// SaveWindowState captures the state of all open windows matching flags and writes
// the state map atomically to disk.
func (p *Plugin) SaveWindowState(flags StateFlags) error {
	p.mu.Lock()
	if flags == 0 {
		flags = p.defaultFlags
	}
	if err := p.loadLocked(); err != nil {
		p.mu.Unlock()
		return err
	}
	ctrl := p.controller
	p.mu.Unlock()

	if ctrl == nil {
		return fmt.Errorf("%s: window controller is not configured", plugin.ErrCodeUnsupported)
	}

	var labels []string
	if listCtrl, ok := ctrl.(plugin.WindowListController); ok {
		labels = listCtrl.ListWindows()
	} else if ctrl.WindowExists(core.DefaultWindowLabel) {
		labels = []string{core.DefaultWindowLabel}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	for _, label := range labels {
		if _, denied := p.denylist[label]; denied {
			continue
		}
		cur, existed := p.states[label]
		if cur.Width == 0 && cur.Height == 0 && !cur.Decorated {
			cur.Decorated = true
			cur.Visible = true
		}
		if existed {
			// Fields not refreshed by flags keep their stored values, so a legacy
			// entry is converted before it is re-marked as physical.
			cur = cur.toPhysical(windowScale(ctrl, label))
		}
		cur.Units = UnitsPhysical

		saveGeometry := true
		if st, ok := ctrl.(plugin.WindowStateController); ok && flags&(FlagMaximized|FlagSize|FlagPosition) != 0 {
			maximized, err := st.IsWindowMaximized(label)
			if err == nil && flags&FlagMaximized != 0 {
				cur.Maximized = maximized
			}
			if flags&(FlagSize|FlagPosition) != 0 {
				minimized, minErr := st.IsWindowMinimized(label)
				// Like Tauri's initial snapshot, keep a size and position
				// for a window first seen maximized.
				saveGeometry = err == nil && minErr == nil && !minimized && (!maximized || !existed)
			}
		}
		if saveGeometry && flags&FlagSize != 0 {
			if metrics, ok := ctrl.(plugin.WindowMetricsController); ok {
				if w, h, err := metrics.WindowInnerSize(label); err == nil && w > 0 && h > 0 {
					cur.Width = w
					cur.Height = h
				}
			}
		}
		if saveGeometry && flags&FlagPosition != 0 {
			if outerPos, ok := ctrl.(plugin.WindowOuterPositionController); ok {
				if x, y, err := outerPos.WindowOuterPosition(label); err == nil {
					cur.PrevX, cur.PrevY = cur.X, cur.Y
					cur.X, cur.Y = x, y
				}
			} else if metrics, ok := ctrl.(plugin.WindowMetricsController); ok {
				if x, y, err := metrics.WindowInnerPosition(label); err == nil {
					cur.PrevX, cur.PrevY = cur.X, cur.Y
					cur.X, cur.Y = x, y
				}
			}
		}
		if flags&FlagVisible != 0 {
			if visCtrl, ok := ctrl.(plugin.WindowVisibilityController); ok {
				if vis, err := visCtrl.IsWindowVisible(label); err == nil {
					cur.Visible = vis
				}
			}
		}
		if flags&FlagDecorated != 0 {
			if decCtrl, ok := ctrl.(WindowDecorationsController); ok {
				if dec, err := decCtrl.IsWindowDecorated(label); err == nil {
					cur.Decorated = dec
				}
			}
		}
		if flags&FlagFullscreen != 0 {
			if stCtrl, ok := ctrl.(plugin.WindowStateController); ok {
				if fs, err := stCtrl.IsWindowFullscreen(label); err == nil {
					cur.Fullscreen = fs
				}
			}
		}
		p.states[label] = cur
	}

	return p.persistLocked()
}

// RestoreState restores persisted state for the window matching label according to flags.
// If no state has been saved for label yet, RestoreState is a clean no-op.
func (p *Plugin) RestoreState(label string, flags StateFlags) error {
	target := strings.TrimSpace(label)
	if target == "" {
		target = core.DefaultWindowLabel
	}

	p.mu.Lock()
	if _, denied := p.denylist[target]; denied {
		p.mu.Unlock()
		return nil
	}
	if flags == 0 {
		flags = p.defaultFlags
	}
	if err := p.loadLocked(); err != nil {
		p.mu.Unlock()
		return err
	}
	st, exists := p.states[target]
	ctrl := p.controller
	p.mu.Unlock()

	if ctrl == nil {
		return fmt.Errorf("%s: window controller is not configured", plugin.ErrCodeUnsupported)
	}
	if !ctrl.WindowExists(target) {
		return fmt.Errorf("%s: window %q not found", plugin.ErrCodeNotFound, target)
	}
	if !exists {
		return nil
	}
	st = st.toPhysical(windowScale(ctrl, target))

	if flags&FlagDecorated != 0 {
		if decCtrl, ok := ctrl.(WindowDecorationsController); ok {
			if err := decCtrl.SetWindowDecorated(target, st.Decorated); err != nil {
				return err
			}
		}
	}
	if flags&FlagSize != 0 && st.Width > 0 && st.Height > 0 {
		if geomCtrl, ok := ctrl.(plugin.WindowGeometryController); ok {
			if err := geomCtrl.SetWindowSize(target, st.Width, st.Height); err != nil {
				return err
			}
		}
	}
	if flags&FlagPosition != 0 {
		if geomCtrl, ok := ctrl.(plugin.WindowGeometryController); ok {
			if err := geomCtrl.SetWindowPosition(target, st.X, st.Y); err != nil {
				return err
			}
		}
	}
	if flags&FlagMaximized != 0 {
		if stCtrl, ok := ctrl.(plugin.WindowStateController); ok {
			if st.Maximized {
				if err := stCtrl.MaximizeWindow(target); err != nil {
					return err
				}
			} else {
				if err := stCtrl.UnmaximizeWindow(target); err != nil {
					return err
				}
			}
		}
	}
	if flags&FlagFullscreen != 0 {
		if stCtrl, ok := ctrl.(plugin.WindowStateController); ok {
			if err := stCtrl.SetWindowFullscreen(target, st.Fullscreen); err != nil {
				return err
			}
		}
	}
	if flags&FlagVisible != 0 {
		if st.Visible {
			if err := ctrl.ShowWindow(target); err != nil {
				return err
			}
			// Showing does not bring the window forward; Tauri's plugin focuses it too.
			if focus, ok := ctrl.(plugin.WindowFocusController); ok {
				if err := focus.FocusWindow(target); err != nil {
					return err
				}
			}
		} else {
			if err := ctrl.HideWindow(target); err != nil {
				return err
			}
		}
	}
	return nil
}

// Snapshot returns a defensive copy of the currently loaded window states.
func (p *Plugin) Snapshot() (map[string]WindowState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.loadLocked(); err != nil {
		return nil, err
	}
	out := make(map[string]WindowState, len(p.states))
	for k, v := range p.states {
		out[k] = v
	}
	return out, nil
}

func (p *Plugin) loadLocked() error {
	if p.loaded {
		return nil
	}
	path, err := p.statePathLocked()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			p.loaded = true
			return nil
		}
		return fmt.Errorf("%s: read window state %q: %v", plugin.ErrCodeInternal, path, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		p.loaded = true
		return nil
	}
	loaded := make(map[string]WindowState)
	if err := json.Unmarshal(data, &loaded); err != nil {
		// Corrupt state file should not block startup; reset cleanly.
		p.states = make(map[string]WindowState)
		p.loaded = true
		return nil
	}
	p.states = loaded
	p.loaded = true
	return nil
}

func (p *Plugin) persistLocked() error {
	path, err := p.statePathLocked()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("%s: create state dir %q: %v", plugin.ErrCodeInternal, dir, err)
	}
	data, err := json.MarshalIndent(p.states, "", "  ")
	if err != nil {
		return fmt.Errorf("%s: marshal window state: %v", plugin.ErrCodeInternal, err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".window-state-*.tmp")
	if err != nil {
		return fmt.Errorf("%s: create temp state file: %v", plugin.ErrCodeInternal, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%s: write temp state file: %v", plugin.ErrCodeInternal, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%s: sync temp state file: %v", plugin.ErrCodeInternal, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("%s: close temp state file: %v", plugin.ErrCodeInternal, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("%s: rename temp state file: %v", plugin.ErrCodeInternal, err)
	}
	cleanup = false
	return nil
}

func (p *Plugin) statePathLocked() (string, error) {
	dir := p.dir
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("%s: resolve app config dir: %v", plugin.ErrCodeInternal, err)
		}
		if p.appIdentifier != "" {
			dir = filepath.Join(base, p.appIdentifier)
		} else {
			dir = base
		}
	}
	return filepath.Join(dir, p.filename), nil
}

func (p *Plugin) handleSaveWindowState(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Flags uint32 `json:"flags"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: save_window_state args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	return nil, p.SaveWindowState(StateFlags(args.Flags))
}

func (p *Plugin) handleRestoreState(_ context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Label string `json:"label"`
		Flags uint32 `json:"flags"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: restore_state args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	if strings.TrimSpace(args.Label) == "" {
		return nil, fmt.Errorf("%s: restore_state requires non-empty \"label\"", plugin.ErrCodeInvalidArgs)
	}
	return nil, p.RestoreState(args.Label, StateFlags(args.Flags))
}

func (p *Plugin) handleRestoreStateCurrent(ctx context.Context, payload json.RawMessage) (any, error) {
	var args struct {
		Label string `json:"label"`
		Flags uint32 `json:"flags"`
	}
	if err := unmarshalOptional(payload, &args); err != nil {
		return nil, fmt.Errorf("%s: restore_state_current args: %v", plugin.ErrCodeInvalidArgs, err)
	}
	label := strings.TrimSpace(args.Label)
	if label == "" {
		label = ipc.WindowLabelFromContext(ctx)
	}
	return nil, p.RestoreState(label, StateFlags(args.Flags))
}

func (p *Plugin) handleFilename(_ context.Context, _ json.RawMessage) (any, error) {
	return p.Filename(), nil
}

func unmarshalOptional(payload json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}
