// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"cmp"
	"math"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/url"
)

type fakeDeviceId int

func (d fakeDeviceId) String() string { return "dev" }
func (d fakeDeviceId) Equal(other PlatformDeviceId) bool {
	o, ok := other.(fakeDeviceId)
	return ok && d == o
}
func (d fakeDeviceId) Compare(other PlatformDeviceId) int {
	return cmp.Compare(d, other.(fakeDeviceId))
}

type fakeKeyEventExtra struct {
	text string
	has  bool
	key  Key
}

func (k fakeKeyEventExtra) TextWithAllModifiers() (string, bool) { return k.text, k.has }
func (k fakeKeyEventExtra) KeyWithoutModifiers() Key             { return k.key }

func TestEventMapNonuserToStaticAndClone(t *testing.T) {
	if _, ok := (EventUser{Event: "msg"}).MapNonuserEvent(); ok {
		t.Error("EventUser.MapNonuserEvent() = true, want false")
	}

	wid := NewWindowId(fakeWindowId(42))
	u, _ := url.Parse("https://example.com/a")
	nonUser := []Event{
		EventNewEvents{Cause: StartCauseInit{}},
		EventWindow{WindowId: wid, Event: WindowEventResized{Size: dpi.PhysicalSize{Width: 10, Height: 20}}},
		EventDevice{DeviceId: NewDeviceId(fakeDeviceId(1)), Event: DeviceEventAdded{}},
		EventMainEventsCleared{},
		EventRedrawRequested{WindowId: wid},
		EventRedrawEventsCleared{},
		EventLoopDestroyed{},
		EventOpened{URLs: []*url.URL{u}},
		EventReopen{HasVisibleWindows: true},
	}
	for _, ev := range nonUser {
		mapped, ok := ev.MapNonuserEvent()
		if !ok || !mapped.Equal(ev) {
			t.Errorf("MapNonuserEvent(%T) = (%#v, %v)", ev, mapped, ok)
		}
		static, ok := ev.ToStatic()
		if !ok || !static.Equal(ev) {
			t.Errorf("ToStatic(%T) = (%#v, %v)", ev, static, ok)
		}
		cloned, ok := ev.CloneStatic()
		if !ok || !cloned.Equal(ev) {
			t.Errorf("CloneStatic(%T) = (%#v, %v)", ev, cloned, ok)
		}
	}

	// Specifically check EventWindow preserves WindowId in ToStatic/CloneStatic.
	ew := EventWindow{WindowId: wid, Event: WindowEventResized{Size: dpi.PhysicalSize{Width: 3, Height: 4}}}
	staticEW, ok := ew.ToStatic()
	if !ok || !staticEW.(EventWindow).WindowId.Equal(wid) {
		t.Errorf("EventWindow.ToStatic lost WindowId: %#v", staticEW)
	}

	// ScaleFactorChanged is non-static.
	sz := dpi.PhysicalSize{Width: 100, Height: 200}
	sfEvent := EventWindow{
		Event: WindowEventScaleFactorChanged{ScaleFactor: 2.0, NewInnerSize: &sz},
	}
	if _, ok := sfEvent.ToStatic(); ok {
		t.Error("ScaleFactorChanged.ToStatic() = true, want false")
	}
	if _, ok := sfEvent.CloneStatic(); ok {
		t.Error("ScaleFactorChanged.CloneStatic() = true, want false")
	}

	// Check every WindowEvent variant round-trips CloneStatic/ToStatic and keeps identity.
	text := "a"
	alt := 1.0
	winEvents := []WindowEvent{
		WindowEventResized{Size: dpi.PhysicalSize{Width: 10, Height: 20}},
		WindowEventMoved{Position: dpi.PhysicalPosition{X: -5, Y: 6}},
		WindowEventCloseRequested{},
		WindowEventDestroyed{},
		WindowEventStarted{},
		WindowEventSuspended{},
		WindowEventResumed{},
		WindowEventStopped{},
		WindowEventDroppedFile{Path: "/a"},
		WindowEventHoveredFile{Path: "/b"},
		WindowEventHoveredFileCancelled{},
		WindowEventReceivedImeText{Text: "hi"},
		WindowEventFocused{Focused: true},
		WindowEventKeyboardInput{DeviceId: NewDeviceId(fakeDeviceId(1)), Event: KeyEvent{Text: &text}},
		WindowEventModifiersChanged{Modifiers: 3},
		WindowEventCursorMoved{DeviceId: NewDeviceId(fakeDeviceId(1)), Position: dpi.PhysicalPositionF64{X: 1.5, Y: 2.5}},
		WindowEventCursorEntered{DeviceId: NewDeviceId(fakeDeviceId(1))},
		WindowEventCursorLeft{DeviceId: NewDeviceId(fakeDeviceId(1))},
		WindowEventMouseWheel{Delta: MouseScrollDeltaLineDelta{X: 1, Y: -1}, Phase: TouchPhaseMoved},
		WindowEventMouseInput{State: ElementStatePressed, Button: MouseButtonLeft{}},
		WindowEventTouchpadPressure{Pressure: 0.5, Stage: 1},
		WindowEventAxisMotion{Axis: 2, Value: 0.75},
		WindowEventTouch{Touch: Touch{Phase: TouchPhaseStarted, Force: ForceCalibrated{Force: 1, MaxPossibleForce: 2, AltitudeAngle: &alt}}},
		WindowEventThemeChanged{Theme: ThemeDark},
		WindowEventDecorationsClick{},
	}
	for _, we := range winEvents {
		st, ok := we.ToStatic()
		if !ok || !st.Equal(we) {
			t.Errorf("WindowEvent.ToStatic(%T) mismatch: (%#v, %v)", we, st, ok)
		}
		cl, ok := we.CloneStatic()
		if !ok || !cl.Equal(we) {
			t.Errorf("WindowEvent.CloneStatic(%T) mismatch: (%#v, %v)", we, cl, ok)
		}
	}

	// Ensure Stopped != Started.
	if (WindowEventStopped{}).Equal(WindowEventStarted{}) {
		t.Error("Stopped must not equal Started")
	}

	// Deep copy checks.
	keyEv := EventWindow{
		WindowId: wid,
		Event: WindowEventKeyboardInput{
			DeviceId: DeviceIdDummy(func() PlatformDeviceId { return fakeDeviceId(0) }),
			Event: KeyEvent{
				Text:             &text,
				LogicalKey:       KeyFromString("a"),
				PlatformSpecific: fakeKeyEventExtra{text: "\x01", has: true, key: KeyFromString("a")},
			},
		},
	}
	cloned, ok := keyEv.CloneStatic()
	if !ok {
		t.Fatal("keyEv.CloneStatic() failed")
	}
	clonedText := cloned.(EventWindow).Event.(WindowEventKeyboardInput).Event.Text
	if clonedText == &text || *clonedText != "a" {
		t.Error("CloneStatic should deep copy KeyEvent.Text pointer")
	}

	opened := EventOpened{URLs: []*url.URL{u}}
	openedClone, ok := opened.CloneStatic()
	if !ok {
		t.Fatal("opened.CloneStatic() failed")
	}
	clonedURL := openedClone.(EventOpened).URLs[0]
	if clonedURL == u || clonedURL.String() != u.String() {
		t.Error("EventOpened.CloneStatic should deep copy URLs")
	}
	if !opened.Equal(openedClone) {
		t.Error("EventOpened.Equal should return true for identical URL values")
	}

	// StartCauseWaitCancelled Equal compares time values, not pointer addresses.
	now := time.Now()
	t1, t2 := now, now
	sc1 := StartCauseWaitCancelled{Start: now, RequestedResume: &t1}
	sc2 := StartCauseWaitCancelled{Start: now, RequestedResume: &t2}
	if !sc1.Equal(sc2) {
		t.Error("StartCauseWaitCancelled.Equal should compare time values")
	}
}

func TestKeyEventExtrasAndMobileFallback(t *testing.T) {
	text := "A"
	// Desktop: delegates to PlatformSpecific.
	ke := KeyEvent{
		Text:             &text,
		LogicalKey:       KeyFromString("A"),
		PlatformSpecific: fakeKeyEventExtra{text: "\x01", has: true, key: KeyFromString("a")},
	}
	if got, ok := ke.TextWithAllModifiers(); !ok || got != "\x01" {
		t.Errorf("desktop TextWithAllModifiers() = (%q, %v)", got, ok)
	}
	if got := ke.KeyWithoutModifiers(); got == nil || !got.Equal(KeyFromString("a")) {
		t.Errorf("desktop KeyWithoutModifiers() = %v, want Character(\"a\")", got)
	}

	// iOS/Android fallback (event.rs:827, 832): nil PlatformSpecific returns Text / LogicalKey.
	mobile := KeyEvent{Text: &text, LogicalKey: KeyFromString("A")}
	if got, ok := mobile.TextWithAllModifiers(); !ok || got != "A" {
		t.Errorf("mobile TextWithAllModifiers() = (%q, %v), want (A, true)", got, ok)
	}
	if got := mobile.KeyWithoutModifiers(); got == nil || !got.Equal(KeyFromString("A")) {
		t.Errorf("mobile KeyWithoutModifiers() = %v, want Character(\"A\")", got)
	}

	var empty KeyEvent
	if _, ok := empty.TextWithAllModifiers(); ok {
		t.Error("empty KeyEvent.TextWithAllModifiers() = true, want false")
	}
	if empty.KeyWithoutModifiers() != nil {
		t.Error("empty KeyEvent.KeyWithoutModifiers() != nil")
	}

	d0 := DeviceIdDummy(func() PlatformDeviceId { return fakeDeviceId(0) })
	d1 := DeviceIdDummy(func() PlatformDeviceId { return fakeDeviceId(1) })
	if !d0.Equal(d0) || d0.Equal(d1) {
		t.Error("DeviceId.Equal mismatch")
	}
	if d0.Compare(d1) >= 0 {
		t.Error("expected d0 < d1")
	}

	// KeyEvent.Equal checks physical key, logical key (including nil), text, and state.
	base := KeyEvent{
		PhysicalKey: NewKeyCode(KeyCodeKindKeyA),
		LogicalKey:  KeyFromString("a"),
		Text:        &text,
		Location:    KeyLocationStandard,
		State:       ElementStatePressed,
	}
	if !base.Equal(base) {
		t.Error("KeyEvent must equal itself")
	}
	diffPhys := base
	diffPhys.PhysicalKey = NewKeyCode(KeyCodeKindKeyB)
	if base.Equal(diffPhys) {
		t.Error("KeyEvent with different PhysicalKey must not be equal")
	}
	diffLog := base
	diffLog.LogicalKey = KeyFromString("b")
	if base.Equal(diffLog) {
		t.Error("KeyEvent with different LogicalKey must not be equal")
	}
	nilLog := base
	nilLog.LogicalKey = nil
	if base.Equal(nilLog) || nilLog.Equal(base) {
		t.Error("KeyEvent with nil LogicalKey must not equal non-nil LogicalKey")
	}

	// WindowEventKeyboardInput.CloneStatic copies dead key rune pointer.
	ch := '^'
	ev := WindowEventKeyboardInput{
		Event: KeyEvent{
			PhysicalKey: NewKeyCode(KeyCodeKindDigit6),
			LogicalKey:  KeyDead{Char: &ch},
		},
	}
	clonedAny, ok := ev.CloneStatic()
	if !ok {
		t.Fatal("CloneStatic returned false")
	}
	ch = '~'
	cloned := clonedAny.(WindowEventKeyboardInput)
	dead, ok := cloned.Event.LogicalKey.(KeyDead)
	if !ok || dead.Char == nil || *dead.Char != '^' {
		t.Fatalf("CloneStatic did not copy KeyDead char pointer: got %#v", cloned.Event.LogicalKey)
	}
}

func TestForceNormalized(t *testing.T) {
	if got := (ForceNormalized{Force: 0.42}).Normalized(); got != 0.42 {
		t.Errorf("ForceNormalized = %v, want 0.42", got)
	}
	if got := (ForceCalibrated{Force: 2.0, MaxPossibleForce: 4.0}).Normalized(); got != 0.5 {
		t.Errorf("ForceCalibrated (nil angle) = %v, want 0.5", got)
	}
	angle := math.Pi / 2
	got := (ForceCalibrated{Force: 2.0, MaxPossibleForce: 4.0, AltitudeAngle: &angle}).Normalized()
	if math.Abs(got-0.5) > 1e-12 {
		t.Errorf("ForceCalibrated (pi/2) = %v, want 0.5", got)
	}
	angle = math.Pi / 6
	got = (ForceCalibrated{Force: 1.0, MaxPossibleForce: 4.0, AltitudeAngle: &angle}).Normalized()
	if math.Abs(got-0.5) > 1e-12 {
		t.Errorf("ForceCalibrated (pi/6) = %v, want 0.5", got)
	}
}

func TestEventEnumOrderings(t *testing.T) {
	if TouchPhaseStarted != 0 || TouchPhaseMoved != 1 || TouchPhaseEnded != 2 || TouchPhaseCancelled != 3 {
		t.Error("TouchPhase order mismatch")
	}
	if ElementStatePressed != 0 || ElementStateReleased != 1 {
		t.Error("ElementState order mismatch")
	}
}

func TestOpenedSerializedEquality(t *testing.T) {
	opened := func(raw string) EventOpened {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return EventOpened{URLs: []*url.URL{u}}
	}
	a := opened("https://EXAMPLE.org:443/x#")
	if !a.Equal(opened("https://example.org/x#")) || a.Equal(opened("https://example.org/x")) {
		t.Fatal("Opened must compare the serialized text, including an empty fragment")
	}
}
