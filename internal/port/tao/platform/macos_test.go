// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
)

func TestMacOSBuilder(t *testing.T) {
	initial := WindowBuilderMacOS{tao.NewWindowBuilder()}
	defaults := initial.attributes()
	if !defaults.HasShadow || !defaults.AutomaticTabbing || defaults.TitleHidden || defaults.TabbingIdentifier != nil {
		t.Fatal(defaults)
	}
	step := dpi.LogicalSize{Width: 7, Height: 4}
	inset := dpi.LogicalPosition{X: 14, Y: 9}
	tag := "tabs"
	b := initial.WithParentWindow(11).WithMovableByWindowBackground(true).
		WithTitlebarTransparent(true).WithTitleHidden(true).WithTitlebarHidden(true).
		WithTitlebarButtonsHidden(true).WithFullsizeContentView(true).
		WithResizeIncrements(step).WithDisallowHidpi(true).WithHasShadow(false).
		WithTrafficLightInset(inset).WithAutomaticWindowTabbing(false).WithTabbingIdentifier(tag)
	want := macos.PlatformSpecificWindowBuilderAttributes{
		Parent: 11, MovableByWindowBackground: true, TitlebarTransparent: true, TitleHidden: true,
		TitlebarHidden: true, TitlebarButtonsHidden: true, FullsizeContentView: true, ResizeIncrements: &step,
		DisallowHidpi: true, TrafficLightInset: inset, TabbingIdentifier: &tag,
	}
	if initial.PlatformSpecific != nil || !reflect.DeepEqual(b.PlatformSpecific, want) {
		t.Fatal(b.PlatformSpecific)
	}
}
