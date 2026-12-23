// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/ios/view.rs.
package ios

// The host implements the ObjC class declarations and calls super before
// layout/scale and after draw/key. Touch snapshots preserve NSSet order.
import (
	"errors"

	"github.com/choism4/gouri/internal/port/dpi"
	t "github.com/choism4/gouri/internal/port/tao"
	p "github.com/choism4/gouri/internal/port/tao/platform"
)

type Property uint8

const (
	StatusBar Property = iota
	Orientations
	HomeIndicator
	GestureEdges
)

func flag(b bool) uint {
	if b {
		return 1
	}
	return 0
}

func (l *EventLoop) createView(frame CGRect, b p.WindowBuilderIOS) (ID, ID, bool, error) {
	u := l.ui
	v := u.NewView(b.RootViewClass, frame)
	if v == 0 {
		return 0, 0, false, errors.New("Failed to initialize UIView instance")
	}
	if b.ScaleFactor != nil {
		u.SetScale(v, *b.ScaleFactor)
	}
	gpu := u.GPU(v)
	c := u.NewController()
	if c == 0 {
		u.Release(v)
		return 0, 0, false, errors.New("Failed to initialize UIViewController instance")
	}
	u.SetProperty(c, StatusBar, flag(b.PrefersStatusBarHidden))
	u.SetProperty(c, Orientations, uint(FromValidOrientationsIdiom(b.ValidOrientations, l.Idiom())))
	u.SetProperty(c, HomeIndicator, flag(b.PrefersHomeIndicatorHidden))
	u.SetProperty(c, GestureEdges, uint(FromScreenEdge(b.PreferredScreenEdgesDeferringSystemGestures)))
	u.SetView(c, v)
	return v, c, gpu, nil
}

func (l *EventLoop) Draw(id ID) {
	l.main()
	if w := l.windows[id]; w != nil && w.live() {
		l.dispatch(false, wrap(t.EventRedrawRequested{WindowId: w.windowID()}), wrap(t.EventRedrawEventsCleared{}))
	}
}

func (l *EventLoop) Key(id ID, focused bool) {
	l.main()
	if w := l.windows[id]; w != nil && w.live() {
		l.dispatch(false, windowEvent(id, t.WindowEventFocused{Focused: focused}))
	}
}

func (l *EventLoop) Layout(id ID) {
	l.main()
	w := l.windows[id]
	if w == nil || !w.live() {
		return
	}
	u := l.ui
	bounds := u.Bounds(id)
	screen := u.Screen(id)
	frame := u.Convert(w.view, screen, bounds, false)
	size := physical(frame.Size, u.ScreenScale(screen))
	if u.Frame(w.view) != bounds {
		u.SetFrame(w.view, bounds)
	}
	if w.live() {
		l.dispatch(false, windowEvent(id, t.WindowEventResized{Size: size}))
	}
}

func physical(s CGSize, f float64) dpi.PhysicalSize {
	return dpi.PhysicalSize{Width: dpi.PixelU32(s.Width * f), Height: dpi.PixelU32(s.Height * f)}
}

func (l *EventLoop) ScaleChanged(id ID) error {
	l.main()
	if w := l.windows[id]; w != nil && w.live() {
		return w.scaleChanged(w.ScaleFactor())
	}
	return nil
}

func (w *Window) scaleChanged(f float64) error {
	if !dpi.ValidateScaleFactor(f) {
		return errors.New("invalid scale_factor set on UIView")
	}
	u := w.loop.ui
	frame := u.Convert(w.view, u.Screen(w.id), u.Bounds(w.view), false)
	size := physical(frame.Size, f)
	proxy := windowEvent(w.id, t.WindowEventScaleFactorChanged{ScaleFactor: f, NewInnerSize: &size})
	proxy.dpi = w
	w.loop.dispatch(false, proxy, windowEvent(w.id, t.WindowEventResized{Size: size}))
	return nil
}

func (w *Window) hidpi(event t.Event, flow t.ControlFlow) {
	if !w.live() {
		return
	}
	l := w.loop
	l.handler(event, &l.target, &flow)
	if !w.live() {
		return
	}
	d := event.(t.EventWindow).Event.(t.WindowEventScaleFactorChanged)
	frame := w.screenFrame()
	frame.Size = CGSize{float64(d.NewInnerSize.Width) / d.ScaleFactor, float64(d.NewInnerSize.Height) / d.ScaleFactor}
	if w.live() {
		l.ui.SetFrame(w.view, frame)
	}
}

type Touch struct {
	ID                       ID
	Phase                    UITouchPhase
	Type                     UITouchType
	Location                 CGPoint
	Capability               UIForceTouchCapability
	Force, Maximum, Altitude float64
}

func (l *EventLoop) Touches(id ID, touches []Touch) error {
	l.main()
	w := l.windows[id]
	if w == nil || !w.live() {
		return nil
	}
	device := t.NewDeviceId(DeviceID{l.ui.Screen(id)})
	var batch []eventWrapper
	for _, x := range touches {
		var phase t.TouchPhase
		switch x.Phase {
		case Began:
			phase = t.TouchPhaseStarted
		case Moved:
			phase = t.TouchPhaseMoved
		case Ended:
			phase = t.TouchPhaseEnded
		case Cancelled:
			phase = t.TouchPhaseCancelled
		default:
			return errors.New("unexpected touch phase")
		}
		f := w.ScaleFactor()
		touch := t.Touch{Id: uint64(x.ID), Phase: phase, DeviceId: device, Location: dpi.PhysicalPositionF64{X: x.Location.X * f, Y: x.Location.Y * f}}
		if l.atLeast(9, 0) && x.Capability == Available {
			force := t.ForceCalibrated{Force: x.Force, MaxPossibleForce: x.Maximum}
			if x.Type == Pencil {
				force.AltitudeAngle = &x.Altitude
			}
			touch.Force = force
		}
		batch = append(batch, windowEvent(id, t.WindowEventTouch{Touch: touch}))
	}
	l.dispatch(false, batch...)
	return nil
}

func (l *EventLoop) KeyboardChanged(begin, end CGRect) {
	l.main()
	if !l.closed && l.KeyboardFrame != nil && l.state.phase != terminated {
		l.KeyboardFrame(begin, end)
	}
}
