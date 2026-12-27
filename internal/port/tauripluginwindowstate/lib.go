// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-window-state 2.5.0, src/lib.rs.

// Package tauripluginwindowstate translates tauri-plugin-window-state 2.5.0.
package tauripluginwindowstate

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

// DefaultFilename mirrors DEFAULT_FILENAME.
const DefaultFilename = ".window-state.json"

// StateFlags mirrors bitflags struct StateFlags: u32.
type StateFlags uint32

const (
	FlagSize        StateFlags = 1 << 0
	FlagPosition    StateFlags = 1 << 1
	FlagMaximized   StateFlags = 1 << 2
	FlagVisible     StateFlags = 1 << 3
	FlagDecorations StateFlags = 1 << 4
	FlagFullscreen  StateFlags = 1 << 5
	FlagAll         StateFlags = FlagSize | FlagPosition | FlagMaximized | FlagVisible | FlagDecorations | FlagFullscreen
)

// StateFlagsFromBits mirrors StateFlags::from_bits.
func StateFlagsFromBits(bits uint32) (StateFlags, bool) {
	if bits & ^uint32(FlagAll) != 0 {
		return 0, false
	}
	return StateFlags(bits), true
}

func (f StateFlags) contains(other StateFlags) bool   { return f&other == other }
func (f StateFlags) intersects(other StateFlags) bool { return f&other != 0 }

// WindowState mirrors struct WindowState (exact JSON field names; no extra "units" field).
type WindowState struct {
	Width      uint32 `json:"width"`
	Height     uint32 `json:"height"`
	X          int32  `json:"x"`
	Y          int32  `json:"y"`
	PrevX      int32  `json:"prev_x"`
	PrevY      int32  `json:"prev_y"`
	Maximized  bool   `json:"maximized"`
	Visible    bool   `json:"visible"`
	Decorated  bool   `json:"decorated"`
	Fullscreen bool   `json:"fullscreen"`
}

func defaultWindowState() WindowState {
	return WindowState{
		Visible:   true,
		Decorated: true,
	}
}

type pluginState struct {
	stateFlags StateFlags
	filename   string
	mapLabel   func(string) string
}

type windowStateCache struct {
	mu     sync.Mutex
	states map[string]WindowState
}

type restoringWindowState struct {
	mu sync.Mutex
}

func appConfigDir(app *tauri.AppHandle) (string, error) {
	return app.Path().AppConfigDir()
}

func (ps *pluginState) mappedLabel(label string) string {
	if ps.mapLabel != nil {
		return ps.mapLabel(label)
	}
	return label
}

// States shares the plugin configuration, cached positions and restore lock
// between native callers, window events and page commands.
type States struct {
	plugin    *pluginState
	cache     *windowStateCache
	restoring *restoringWindowState
}

// Filename is AppHandleExt::filename.
func (s *States) Filename() string { return s.plugin.filename }

// Save is AppHandleExt::save_window_state.
func (s *States) Save(app *tauri.AppHandle, bits uint32) error {
	flags, err := getStateFlags(s.plugin, &bits)
	if err != nil {
		return err
	}
	return saveWindowState(app, s.plugin, s.cache, flags)
}

// Restore is WindowExt::restore_state. It works for a native Window as
// well as for the Window underlying a WebviewWindow.
func (s *States) Restore(app *tauri.AppHandle, label string, bits uint32) error {
	flags, err := getStateFlags(s.plugin, &bits)
	if err != nil {
		return err
	}
	w := app.GetWindow(label)
	if w == nil {
		return fmt.Errorf("Couldn't find window with label: %s", label)
	}
	return restoreState(w, s.plugin, s.cache, s.restoring, flags)
}

// saveWindowState mirrors AppHandleExt::save_window_state.
func saveWindowState(app *tauri.AppHandle, ps *pluginState, cache *windowStateCache, flags StateFlags) error {
	appDir, err := appConfigDir(app)
	if err != nil {
		return err
	}
	statePath := filepath.Join(appDir, ps.filename)
	windows := app.WebviewWindows()

	cache.mu.Lock()
	defer cache.mu.Unlock()
	for label, s := range cache.states {
		var ww *tauri.WebviewWindow
		if ps.mapLabel != nil {
			for l, w := range windows {
				if ps.mapLabel(l) == label {
					ww = w
					break
				}
			}
		} else {
			ww = windows[label]
		}
		if ww != nil {
			if err := updateState(ww.Window, &s, flags); err != nil {
				return err
			}
			cache.states[label] = s
		}
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cache.states, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(statePath, data, 0o644)
}

// restoreState mirrors WindowExt::restore_state.
func restoreState(w *tauri.Window, ps *pluginState, cache *windowStateCache, restoring *restoringWindowState, flags StateFlags) error {
	label := ps.mappedLabel(w.Label())

	restoring.mu.Lock()
	defer restoring.mu.Unlock()
	cache.mu.Lock()
	defer cache.mu.Unlock()

	shouldShow := true
	state, ok := cache.states[label]
	if ok && state != defaultWindowState() {
		if flags.contains(FlagDecorations) {
			if err := w.SetDecorations(state.Decorated); err != nil {
				return err
			}
		}
		if flags.contains(FlagPosition) {
			pos := dpi.PhysicalPosition{X: state.X, Y: state.Y}
			size := dpi.PhysicalSize{Width: state.Width, Height: state.Height}
			monitors, err := w.AvailableMonitors()
			if err != nil {
				return err
			}
			for _, m := range monitors {
				if monitorIntersects(m, pos, size) {
					x, y := state.X, state.Y
					if state.Maximized {
						x, y = state.PrevX, state.PrevY
					}
					if err := w.SetPosition(dpi.PhysicalPosition{X: x, Y: y}); err != nil {
						return err
					}
				}
			}
		}
		if flags.contains(FlagSize) {
			if err := w.SetSize(dpi.PhysicalSize{Width: state.Width, Height: state.Height}); err != nil {
				return err
			}
		}
		if flags.contains(FlagMaximized) && state.Maximized {
			if err := w.Maximize(); err != nil {
				return err
			}
		}
		if flags.contains(FlagFullscreen) {
			if err := w.SetFullscreen(state.Fullscreen); err != nil {
				return err
			}
		}
		shouldShow = state.Visible
	} else {
		metadata := defaultWindowState()
		if flags.contains(FlagSize) {
			size, err := w.InnerSize()
			if err != nil {
				return err
			}
			metadata.Width = size.Width
			metadata.Height = size.Height
		}
		if flags.contains(FlagPosition) {
			pos, err := w.OuterPosition()
			if err != nil {
				return err
			}
			metadata.X = pos.X
			metadata.Y = pos.Y
		}
		if flags.contains(FlagMaximized) {
			maxed, err := w.IsMaximized()
			if err != nil {
				return err
			}
			metadata.Maximized = maxed
		}
		if flags.contains(FlagVisible) {
			vis, err := w.IsVisible()
			if err != nil {
				return err
			}
			metadata.Visible = vis
		}
		if flags.contains(FlagDecorations) {
			dec, err := w.IsDecorated()
			if err != nil {
				return err
			}
			metadata.Decorated = dec
		}
		if flags.contains(FlagFullscreen) {
			fs, err := w.IsFullscreen()
			if err != nil {
				return err
			}
			metadata.Fullscreen = fs
		}
		cache.states[label] = metadata
	}

	if flags.contains(FlagVisible) && shouldShow {
		if err := w.Show(); err != nil {
			return err
		}
		if err := w.SetFocus(); err != nil {
			return err
		}
	}
	return nil
}

// updateState mirrors WindowExtInternal::update_state.
func updateState(w *tauri.Window, state *WindowState, flags StateFlags) error {
	isMaximized := false
	if flags.intersects(FlagMaximized | FlagPosition | FlagSize) {
		m, err := w.IsMaximized()
		if err != nil {
			return err
		}
		isMaximized = m
	}
	isMinimized := false
	if flags.intersects(FlagPosition | FlagSize) {
		m, err := w.IsMinimized()
		if err != nil {
			return err
		}
		isMinimized = m
	}

	if flags.contains(FlagMaximized) {
		state.Maximized = isMaximized
	}
	if flags.contains(FlagFullscreen) {
		fs, err := w.IsFullscreen()
		if err != nil {
			return err
		}
		state.Fullscreen = fs
	}
	if flags.contains(FlagDecorations) {
		dec, err := w.IsDecorated()
		if err != nil {
			return err
		}
		state.Decorated = dec
	}
	if flags.contains(FlagVisible) {
		vis, err := w.IsVisible()
		if err != nil {
			return err
		}
		state.Visible = vis
	}
	if flags.contains(FlagSize) && !isMaximized && !isMinimized {
		size, err := w.InnerSize()
		if err != nil {
			return err
		}
		// It doesn't make sense to save a window with 0 height or width
		if size.Width > 0 && size.Height > 0 {
			state.Width = size.Width
			state.Height = size.Height
		}
	}
	if flags.contains(FlagPosition) && !isMaximized && !isMinimized {
		pos, err := w.OuterPosition()
		if err != nil {
			return err
		}
		state.X = pos.X
		state.Y = pos.Y
	}
	return nil
}

// Builder mirrors struct Builder.
type Builder struct {
	denylist         map[string]struct{}
	filterCallback   func(string) bool
	skipInitialState map[string]struct{}
	stateFlags       StateFlags
	mapLabel         func(string) string
	filename         string
}

// NewBuilder mirrors Builder::new.
func NewBuilder() *Builder {
	return &Builder{
		denylist:         map[string]struct{}{},
		skipInitialState: map[string]struct{}{},
		stateFlags:       FlagAll,
	}
}

func (b *Builder) WithStateFlags(flags StateFlags) *Builder {
	b.stateFlags = flags
	return b
}

func (b *Builder) WithFilename(filename string) *Builder {
	b.filename = filename
	return b
}

func (b *Builder) WithDenylist(denylist []string) *Builder {
	b.denylist = make(map[string]struct{}, len(denylist))
	for _, l := range denylist {
		b.denylist[l] = struct{}{}
	}
	return b
}

func (b *Builder) WithFilter(fn func(string) bool) *Builder {
	b.filterCallback = fn
	return b
}

func (b *Builder) SkipInitialState(label string) *Builder {
	b.skipInitialState[label] = struct{}{}
	return b
}

func (b *Builder) MapLabel(fn func(string) string) *Builder {
	b.mapLabel = fn
	return b
}

// Build mirrors Builder::build.
func (b *Builder) Build() *tauri.Plugin {
	stateFlags := b.stateFlags
	filename := b.filename
	if filename == "" {
		filename = DefaultFilename
	}
	ps := &pluginState{
		stateFlags: stateFlags,
		filename:   filename,
		mapLabel:   b.mapLabel,
	}
	cache := &windowStateCache{states: map[string]WindowState{}}
	restoring := &restoringWindowState{}
	denylist := b.denylist
	filter := b.filterCallback
	skip := b.skipInitialState

	return &tauri.Plugin{
		Name:      "window-state",
		GlobalAPI: globalAPI,
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			if loaded, err := loadSavedWindowStates(app, filename); err == nil && loaded != nil {
				cache.mu.Lock()
				cache.states = loaded
				cache.mu.Unlock()
			}
			tauri.Manage(app, &States{ps, cache, restoring})
			return nil
		},
		ExtendAPI: ps.extendAPI(cache, restoring),
		WindowCreated: func(w *tauri.Window) {
			label := ps.mappedLabel(w.Label())
			if _, denied := denylist[label]; denied {
				return
			}
			if filter != nil && !filter(label) {
				return
			}
			if _, skipped := skip[label]; !skipped {
				_ = restoreState(w, ps, cache, restoring, stateFlags)
			}
			cache.mu.Lock()
			if _, exists := cache.states[label]; !exists {
				cache.states[label] = defaultWindowState()
			}
			cache.mu.Unlock()

			w.OnWindowEvent(func(e tauri.WindowEvent) {
				switch ev := e.(type) {
				case rt.WindowEventCloseRequested:
					cache.mu.Lock()
					if s, ok := cache.states[label]; ok {
						_ = updateState(w, &s, stateFlags)
						cache.states[label] = s
					}
					cache.mu.Unlock()
				case rt.WindowEventMoved:
					if !stateFlags.contains(FlagPosition) {
						return
					}
					if !restoring.mu.TryLock() {
						return
					}
					restoring.mu.Unlock()
					if min, _ := w.IsMinimized(); min {
						return
					}
					cache.mu.Lock()
					if s, ok := cache.states[label]; ok {
						s.PrevX = s.X
						s.PrevY = s.Y
						s.X = ev.Position.X
						s.Y = ev.Position.Y
						cache.states[label] = s
					}
					cache.mu.Unlock()
				case rt.WindowEventResized:
					if !stateFlags.contains(FlagSize) {
						return
					}
					if !restoring.mu.TryLock() {
						return
					}
					restoring.mu.Unlock()
					// TODO: Remove once https://github.com/tauri-apps/tauri/issues/5812 is resolved.
					isMax := false
					if runtime.GOOS == "darwin" {
						dec, _ := w.IsDecorated()
						res, _ := w.IsResizable()
						if dec && res {
							isMax, _ = w.IsMaximized()
						}
					} else {
						isMax, _ = w.IsMaximized()
					}
					if min, _ := w.IsMinimized(); !min && !isMax {
						cache.mu.Lock()
						if s, ok := cache.states[label]; ok {
							s.Width = ev.Size.Width
							s.Height = ev.Size.Height
							cache.states[label] = s
						}
						cache.mu.Unlock()
					}
				}
			})
		},
		OnEvent: func(app *tauri.AppHandle, event tauri.RunEvent) {
			if _, ok := event.Runtime.(rt.RunEventExit); ok {
				_ = saveWindowState(app, ps, cache, stateFlags)
			}
		},
	}
}

// loadSavedWindowStates mirrors fn load_saved_window_states.
func loadSavedWindowStates(app *tauri.AppHandle, filename string) (map[string]WindowState, error) {
	appDir, err := appConfigDir(app)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(appDir, filename))
	if err != nil {
		return nil, err
	}
	// Use the same typed decoder as a Tauri command. A partial or
	// duplicated field invalidates the entire cache, and a positional
	// struct is valid. Do not restore a partially decoded layout.
	value, err := serdejson.Parse(data)
	if err != nil {
		return nil, err
	}
	var states map[string]WindowState
	if err := ipc.DecodeValue(value, &states); err != nil {
		return nil, err
	}
	return states, nil
}

// monitorIntersects mirrors MonitorExt::intersects.
func monitorIntersects(m tauri.Monitor, position dpi.PhysicalPosition, size dpi.PhysicalSize) bool {
	left := m.Position.X
	right := left + int32(m.Size.Width)
	top := m.Position.Y
	bottom := top + int32(m.Size.Height)

	for _, pt := range [4][2]int32{
		{position.X, position.Y},
		{position.X + int32(size.Width), position.Y},
		{position.X, position.Y + int32(size.Height)},
		{position.X + int32(size.Width), position.Y + int32(size.Height)},
	} {
		if pt[0] >= left && pt[0] < right && pt[1] >= top && pt[1] < bottom {
			return true
		}
	}
	return false
}
