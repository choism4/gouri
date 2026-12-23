// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform/macos.rs.
package platform

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
)

type ActivationPolicy = macos.ActivationPolicy

const (
	Regular    = macos.Regular
	Accessory  = macos.Accessory
	Prohibited = macos.Prohibited
)

// The extension methods live on the native objects returned by Inner and Platform.
type WindowMacOS = macos.Window
type EventLoopMacOS = macos.EventLoop
type EventLoopWindowTargetMacOS = macos.EventLoopWindowTarget
type MonitorHandleMacOS = macos.MonitorHandle

type WindowBuilderMacOS struct{ tao.WindowBuilder }

func (b WindowBuilderMacOS) attributes() macos.PlatformSpecificWindowBuilderAttributes {
	if b.PlatformSpecific == nil {
		return macos.DefaultPlatformSpecificWindowBuilderAttributes()
	}
	return b.PlatformSpecific.(macos.PlatformSpecificWindowBuilderAttributes)
}

func (b WindowBuilderMacOS) WithParentWindow(v macos.ID) WindowBuilderMacOS {
	a := b.attributes()
	a.Parent = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithMovableByWindowBackground(v bool) WindowBuilderMacOS {
	a := b.attributes()
	a.MovableByWindowBackground = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithTitlebarTransparent(v bool) WindowBuilderMacOS {
	a := b.attributes()
	a.TitlebarTransparent = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithTitlebarHidden(v bool) WindowBuilderMacOS {
	a := b.attributes()
	a.TitlebarHidden = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithTitlebarButtonsHidden(v bool) WindowBuilderMacOS {
	a := b.attributes()
	a.TitlebarButtonsHidden = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithTitleHidden(v bool) WindowBuilderMacOS {
	a := b.attributes()
	a.TitleHidden = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithFullsizeContentView(v bool) WindowBuilderMacOS {
	a := b.attributes()
	a.FullsizeContentView = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithResizeIncrements(v dpi.LogicalSize) WindowBuilderMacOS {
	a := b.attributes()
	a.ResizeIncrements = &v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithDisallowHidpi(v bool) WindowBuilderMacOS {
	a := b.attributes()
	a.DisallowHidpi = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithHasShadow(v bool) WindowBuilderMacOS {
	a := b.attributes()
	a.HasShadow = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithTrafficLightInset(v dpi.Position) WindowBuilderMacOS {
	a := b.attributes()
	a.TrafficLightInset = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithAutomaticWindowTabbing(v bool) WindowBuilderMacOS {
	a := b.attributes()
	a.AutomaticTabbing = v
	b.PlatformSpecific = a
	return b
}

func (b WindowBuilderMacOS) WithTabbingIdentifier(v string) WindowBuilderMacOS {
	a := b.attributes()
	a.TabbingIdentifier = &v
	b.PlatformSpecific = a
	return b
}
