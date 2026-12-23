// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/mod.rs.
package linux

import (
	"cmp"
	"fmt"

	"github.com/choism4/gouri/internal/port/tao"
)

type PlatformSpecificWindowBuilderAttributes struct {
	Parent                                                                                           *Window
	RawParent                                                                                        *TransientParent
	SkipTaskbar, AutoTransparent, DoubleBuffered, AppPaintable, RGBAVisual, CursorMoved, DefaultVBox bool
}

func DefaultWindowBuilderAttributes() PlatformSpecificWindowBuilderAttributes {
	return PlatformSpecificWindowBuilderAttributes{AutoTransparent: true, DoubleBuffered: true, CursorMoved: true, DefaultVBox: true}
}

type OsError struct{}

func (OsError) Error() string { return "" }

type DeviceId uintptr

func DummyDeviceId() DeviceId                          { return 0 }
func (id DeviceId) String() string                     { return fmt.Sprint(uintptr(id)) }
func (id DeviceId) Equal(o tao.PlatformDeviceId) bool  { x, ok := o.(DeviceId); return ok && id == x }
func (id DeviceId) Compare(o tao.PlatformDeviceId) int { return cmp.Compare(id, o.(DeviceId)) }

var deviceID = tao.NewDeviceId(DummyDeviceId())

func (i PlatformIcon) String() string { return fmt.Sprintf("Icon(%dx%d)", i.Width(), i.Height()) }
func (PlatformIcon) Close()           {}
