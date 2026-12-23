// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build darwin && !ios

package tauriruntimewry

import (
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"testing"

	o "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// The calls that an object of standIn got. It stands in for windows and screens: AppKit opens nothing here.
var standInCalls []string

const standInSheet = o.ID(0x5EE7)

func standIn(t *testing.T) o.ID {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	const name = "GouriRuntimeStandIn"
	class := o.GetClass(name)
	if class == 0 {
		note := func(format string, args ...any) { standInCalls = append(standInCalls, fmt.Sprintf(format, args...)) }
		var err error
		class, err = o.RegisterClass(name, o.GetClass("NSObject"), nil, nil, []o.MethodDef{
			{Cmd: o.RegisterName("setAlphaValue:"), Fn: func(_ o.ID, _ o.SEL, v float64) { note("alpha %v", v) }},
			{Cmd: o.RegisterName("beginSheet:completionHandler:"), Fn: func(_ o.ID, _ o.SEL, sheet, done o.ID) { note("begin %#x %#x", sheet, done) }},
			{Cmd: o.RegisterName("attachedSheet"), Fn: func(o.ID, o.SEL) o.ID { note("attached"); return standInSheet }},
			{Cmd: o.RegisterName("endSheet:"), Fn: func(_ o.ID, _ o.SEL, sheet o.ID) { note("end %#x", sheet) }},
			{Cmd: o.RegisterName("center"), Fn: func(o.ID, o.SEL) { note("center") }},
			// purego cannot give a rectangle back from Go, so that the numbers mean nothing.
			{Cmd: o.RegisterName("frame"), Fn: func(o.ID, o.SEL) { note("frame") }},
			{Cmd: o.RegisterName("visibleFrame"), Fn: func(o.ID, o.SEL) { note("visible frame") }},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	standInCalls = nil
	object := o.ID(class).Send(objc.Sel("new"))
	t.Cleanup(func() { objc.Release(object) })
	return object
}

func TestCocoaWindowSelectors(t *testing.T) {
	window := uintptr(standIn(t))
	var sys cocoaWindow
	sys.Frame(window)
	sys.SetAlphaValue(window, 0.5)
	sys.BeginSheet(window, uintptr(standInSheet))
	if got := sys.AttachedSheet(window); got != uintptr(standInSheet) {
		t.Errorf("attached sheet %#x", got)
	}
	sys.EndSheet(window, uintptr(standInSheet))
	sys.Center(window)
	want := []string{"frame", "alpha 0.5", "begin 0x5ee7 0x0", "attached", "end 0x5ee7", "center"}
	if !slices.Equal(standInCalls, want) {
		t.Errorf("got %q\nwant %q", standInCalls, want)
	}
}

// screenMonitor is a monitor whose NSScreen is an object of the test.
type screenMonitor struct {
	tao.PlatformMonitorHandle
	screen o.ID
}

func (m screenMonitor) NSScreen() (macos.ID, bool) { return macos.ID(objc.Retain(m.screen)), true }

// tao gives a reference of the screen away with each call.
func TestWorkAreaReleasesTheScreen(t *testing.T) {
	screen := standIn(t)
	count := func() uintptr { return objc.SendUintptr(screen, objc.Sel("retainCount")) }
	before := count()
	for range 3 {
		systemMacOS{}.WorkArea(tao.NewMonitorHandle(screenMonitor{loopMonitor{0}, screen}))
	}
	if after := count(); after != before {
		t.Errorf("%d references are left", after-before)
	}
	if want := []string{"frame", "visible frame"}; !slices.Equal(standInCalls[:2], want) {
		t.Errorf("got %q", standInCalls[:2])
	}
}

func TestTaoActivationPolicy(t *testing.T) {
	for policy, want := range map[tauriruntime.ActivationPolicy]macos.ActivationPolicy{
		tauriruntime.ActivationPolicyRegular:    macos.Regular,
		tauriruntime.ActivationPolicyAccessory:  macos.Accessory,
		tauriruntime.ActivationPolicyProhibited: macos.Prohibited,
	} {
		if got := taoActivationPolicy(policy); got != want {
			t.Errorf("%v gives %v", policy, got)
		}
	}
}

// macOS has no window icons, but tao checks the size there too.
func TestIconsOfMacOS(t *testing.T) {
	icons := systemMacOS{}.Icons()
	if icon, err := icons.IconFromRGBA(make([]byte, 16), 2, 2); err != nil || icon == nil {
		t.Error("a good icon:", icon, err)
	}
	if icon, err := icons.IconFromRGBA(make([]byte, 15), 2, 2); err == nil || icon != nil {
		t.Error("a broken icon:", icon, err)
	}
}

// Each value differs from the default of tao, where only the shadow is on.
func TestBuilderAttributesOfMacOS(t *testing.T) {
	id := "tabs"
	inset := dpi.Position(dpi.LogicalPosition{X: 20, Y: 30})
	want := macos.DefaultPlatformSpecificWindowBuilderAttributes()
	if !want.HasShadow {
		t.Error("tao's default has no shadow")
	}
	want.Parent, want.TitlebarTransparent, want.TitleHidden, want.FullsizeContentView = 7, true, true, true
	want.HasShadow, want.TrafficLightInset, want.AutomaticTabbing, want.TabbingIdentifier = false, inset, !want.AutomaticTabbing, &id
	got := systemMacOS{}.BuilderAttributes(PlatformAttributes{
		ParentWindow: 7, TitlebarTransparent: true, TitleHidden: true, FullsizeContentView: true,
		TrafficLightInset: inset, AutomaticTabbing: want.AutomaticTabbing, TabbingIdentifier: &id,
	})
	if !reflect.DeepEqual(got, tao.PlatformSpecificWindowBuilderAttributes(want)) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
