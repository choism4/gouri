// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package platform

import (
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/linux"
)

func TestUnixOptions(t *testing.T) {
	b := tao.NewWindowBuilder()
	x := WithSkipTaskbar(b, true)
	parent := new(linux.Window)
	x = WithTransientFor(x, parent)
	x = WithTransparentDraw(x, false)
	x = WithDoubleBuffered(x, false)
	x = WithRGBAVisual(x, true)
	x = WithAppPaintable(x, true)
	x = WithCursorMovedEvent(x, false)
	x = WithDefaultVBox(x, false)
	if b.PlatformSpecific != nil || unixAttrs(x) != (linux.PlatformSpecificWindowBuilderAttributes{Parent: parent, SkipTaskbar: true, RGBAVisual: true, AppPaintable: true}) {
		t.Fatal(x.PlatformSpecific)
	}
	var el tao.EventLoopBuilder
	WithAppID(WithAnyThread(&el, true), "example.test")
	p := el.PlatformSpecific.(linux.PlatformSpecificEventLoopAttributes)
	if !p.AnyThread || *p.AppID != "example.test" {
		t.Fatal(p)
	}
}

func TestTransientForRawRefusesNull(t *testing.T) {
	target := tao.NewEventLoopWindowTarget(&linux.EventLoopWindowTarget{})
	b := WithSkipTaskbar(tao.NewWindowBuilder(), true)
	got, err := WithTransientForRaw(b, &target, 0)
	if err == nil || unixAttrs(got) != unixAttrs(b) {
		t.Fatal("invalid transient parent changed the builder")
	}
}
