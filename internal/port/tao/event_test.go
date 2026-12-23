// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"cmp"
	"math"
	"net/url"
	"testing"
)

type fakeDeviceId int

func (d fakeDeviceId) isPlatformDeviceId() {}
func (d fakeDeviceId) String() string      { return "dev" }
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

func TestEventMapNonuserAndToStatic(t *testing.T) {
	if _, ok := (EventUser{Event: "msg"}).MapNonuserEvent(); ok {
		t.Error("EventUser.MapNonuserEvent() = true, want false")
	}
	if got, ok := (EventMainEventsCleared{}).MapNonuserEvent(); !ok || got == nil {
		t.Error("EventMainEventsCleared.MapNonuserEvent() failed")
	}

	sz := PhysicalSize{Width: 100, Height: 200}
	sfEvent := EventWindow{
		Event: WindowEventScaleFactorChanged{ScaleFactor: 2.0, NewInnerSize: &sz},
	}
	if _, ok := sfEvent.ToStatic(); ok {
		t.Error("ScaleFactorChanged.ToStatic() = true, want false")
	}
	if _, ok := sfEvent.CloneStatic(); ok {
		t.Error("ScaleFactorChanged.CloneStatic() = true, want false")
	}

	text := "a"
	keyEv := EventWindow{
		Event: WindowEventKeyboardInput{
			DeviceId: DeviceIdDummy(func() PlatformDeviceId { return fakeDeviceId(0) }),
			Event: KeyEvent{
				Text:             &text,
				platformSpecific: fakeKeyEventExtra{text: "\x01", has: true, key: "a"},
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

	u, _ := url.Parse("https://example.com/a")
	opened := EventOpened{URLs: []*url.URL{u}}
	openedClone, ok := opened.CloneStatic()
	if !ok {
		t.Fatal("opened.CloneStatic() failed")
	}
	clonedURL := openedClone.(EventOpened).URLs[0]
	if clonedURL == u || clonedURL.String() != u.String() {
		t.Error("EventOpened.CloneStatic should deep copy URLs")
	}
}

func TestKeyEventExtrasAndDeviceId(t *testing.T) {
	ke := KeyEvent{
		platformSpecific: fakeKeyEventExtra{text: "\x01", has: true, key: "a"},
	}
	if got, ok := ke.TextWithAllModifiers(); !ok || got != "\x01" {
		t.Errorf("TextWithAllModifiers() = (%q, %v)", got, ok)
	}
	if got := ke.KeyWithoutModifiers(); got != "a" {
		t.Errorf("KeyWithoutModifiers() = %v, want a", got)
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
}

func TestForceNormalized(t *testing.T) {
	if got := (ForceNormalized{Force: 0.42}).Normalized(); got != 0.42 {
		t.Errorf("ForceNormalized = %v, want 0.42", got)
	}

	// Without altitude angle: force / max_possible_force
	if got := (ForceCalibrated{Force: 2.0, MaxPossibleForce: 4.0}).Normalized(); got != 0.5 {
		t.Errorf("ForceCalibrated (nil angle) = %v, want 0.5", got)
	}

	// With altitude angle pi/2 (perpendicular): sin(pi/2) = 1.0
	angle := math.Pi / 2
	got := (ForceCalibrated{Force: 2.0, MaxPossibleForce: 4.0, AltitudeAngle: &angle}).Normalized()
	if math.Abs(got-0.5) > 1e-12 {
		t.Errorf("ForceCalibrated (pi/2) = %v, want 0.5", got)
	}

	// With altitude angle pi/6: sin(pi/6) = 0.5 -> (1.0 / 0.5) / 4.0 = 0.5
	angle = math.Pi / 6
	got = (ForceCalibrated{Force: 1.0, MaxPossibleForce: 4.0, AltitudeAngle: &angle}).Normalized()
	if math.Abs(got-0.5) > 1e-12 {
		t.Errorf("ForceCalibrated (pi/6) = %v, want 0.5", got)
	}
}

func TestEnumOrderings(t *testing.T) {
	if TouchPhaseStarted != 0 || TouchPhaseMoved != 1 || TouchPhaseEnded != 2 || TouchPhaseCancelled != 3 {
		t.Error("TouchPhase order mismatch")
	}
	if ElementStatePressed != 0 || ElementStateReleased != 1 {
		t.Error("ElementState order mismatch")
	}
}
