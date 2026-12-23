// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/ios/monitor.rs.
package ios

import (
	"cmp"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"

	"github.com/choism4/gouri/internal/port/dpi"
	t "github.com/choism4/gouri/internal/port/tao"
)

type Monitor struct {
	loop   *EventLoop
	id     ID
	closed *bool
}

func (l *EventLoop) monitor(id ID) *Monitor {
	l.main()
	l.ui.Retain(id)
	return &Monitor{l, id, new(bool)}
}

func (l *EventLoop) PrimaryMonitor() (t.MonitorHandle, bool) {
	l.main()
	return t.NewMonitorHandle(l.monitor(l.ui.MainScreen())), true
}

func (l *EventLoop) AvailableMonitors() (out []t.PlatformMonitorHandle) {
	l.main()
	for _, id := range l.ui.Screens() {
		out = append(out, l.monitor(id))
	}
	return
}

func (m *Monitor) UIScreen() ID {
	m.loop.main()
	if *m.closed {
		panic("closed screen")
	}
	return m.id
}

func (m *Monitor) Clone() *Monitor { return m.loop.monitor(m.UIScreen()) }
func (m *Monitor) Close() {
	m.loop.main()
	if !*m.closed {
		*m.closed = true
		m.loop.ui.Release(m.id)
	}
}

func (m *Monitor) Name() (string, bool) {
	u := m.loop.ui
	id := m.UIScreen()
	main := u.MainScreen()
	if main == id {
		return "Primary", true
	}
	if u.Mirrored(main) == id {
		return "Mirrored", true
	}
	if i := slices.Index(u.Screens(), id); i >= 0 {
		return strconv.Itoa(i), true
	}
	return "", false
}

func (m *Monitor) String() string {
	name, _ := m.Name()
	return fmt.Sprintf("MonitorHandle { name: %q, size: %v, position: %v, scale_factor: %v }", name, m.Size(), m.Position(), m.ScaleFactor())
}

func (m *Monitor) Equal(other t.PlatformMonitorHandle) bool {
	o, ok := other.(*Monitor)
	return ok && m.id == o.id
}

func (m *Monitor) Compare(o t.PlatformMonitorHandle) int { return cmp.Compare(m.id, o.(*Monitor).id) }
func nativeSize(s CGSize) dpi.PhysicalSize {
	return physical(CGSize{math.Trunc(s.Width), math.Trunc(s.Height)}, 1)
}

func (m *Monitor) Size() dpi.PhysicalSize {
	return nativeSize(m.loop.ui.NativeBounds(m.UIScreen()).Size)
}

func (m *Monitor) Position() dpi.PhysicalPosition {
	p := m.loop.ui.NativeBounds(m.UIScreen()).Origin
	return dpi.PhysicalPosition{X: dpi.PixelI32(p.X), Y: dpi.PixelI32(p.Y)}
}

func (m *Monitor) ScaleFactor() float64 { return m.loop.ui.NativeScale(m.UIScreen()) }
func (m *Monitor) PreferredVideoMode() t.VideoMode {
	return t.NewVideoMode(m.mode(m.loop.ui.Preferred(m.UIScreen())))
}

func (m *Monitor) VideoModes() []t.VideoMode {
	var modes []*VideoMode
	for _, id := range m.loop.ui.Modes(m.UIScreen()) {
		v := m.mode(id)
		i, found := slices.BinarySearchFunc(modes, v, compareMode)
		if found {
			v.Close()
		} else {
			modes = slices.Insert(modes, i, v)
		}
	}
	out := make([]t.VideoMode, len(modes))
	for i, v := range modes {
		out[i] = t.NewVideoMode(v)
	}
	return out
}

type VideoMode struct {
	screen *Monitor
	id     ID
	size   dpi.PhysicalSize
	rate   uint16
	closed *bool
}

func (m *Monitor) mode(id ID) *VideoMode {
	u := m.loop.ui
	rate := 60
	if m.loop.atLeast(10, 3) {
		rate = u.FPS(m.UIScreen())
	} else {
		v := u.Version()
		slog.Warn(fmt.Sprintf("tao: `-[UIScreen maximumFramesPerSecond]` requires iOS 10.3+. This device is running iOS %d.%d.%d. defaulting to 60 fps", v.Major, v.Minor, v.Patch))
	}
	size := nativeSize(u.ModeSize(id))
	u.Retain(id)
	return &VideoMode{m.Clone(), id, size, uint16(rate), new(bool)}
}

func (v *VideoMode) nativeID() ID {
	v.screen.loop.main()
	if *v.closed {
		panic("closed video mode")
	}
	return v.id
}

func (v *VideoMode) Clone() *VideoMode {
	id := v.nativeID()
	v.screen.loop.ui.Retain(id)
	return &VideoMode{v.screen.Clone(), id, v.size, v.rate, new(bool)}
}

func (v *VideoMode) Close() {
	v.screen.loop.main()
	if !*v.closed {
		*v.closed = true
		v.screen.loop.ui.Release(v.id)
		v.screen.Close()
	}
}

func (v *VideoMode) Size() dpi.PhysicalSize   { return v.size }
func (v *VideoMode) BitDepth() uint16         { return 32 }
func (v *VideoMode) RefreshRate() uint16      { return v.rate }
func (v *VideoMode) Monitor() t.MonitorHandle { return t.NewMonitorHandle(v.screen.Clone()) }
func (v *VideoMode) String() string {
	return fmt.Sprintf("%dx%d @ %d Hz", v.size.Width, v.size.Height, v.rate)
}

func (v *VideoMode) Equal(other t.PlatformVideoMode) bool {
	o, ok := other.(*VideoMode)
	return ok && v.id == o.id && v.screen.Equal(o.screen) && compareMode(v, o) == 0
}

func compareMode(a, b *VideoMode) int {
	return cmp.Or(cmp.Compare(b.size.Width, a.size.Width), cmp.Compare(b.size.Height, a.size.Height), cmp.Compare(b.rate, a.rate))
}
