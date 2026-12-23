// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform/android.rs.
// The empty marker traits need no Go equivalent. D3 supplies the window types.
package platform

import glue "github.com/choism4/gouri/internal/port/tao/platform_impl/android"

// AndroidWindow forwards to the native window, borrowing its configuration.
type AndroidWindow[Configuration any] struct {
	Native interface {
		ContentRect() glue.Rect
		Config() Configuration
		ActivityName() string
	}
}

func (w AndroidWindow[C]) ContentRect() glue.Rect { return w.Native.ContentRect() }
func (w AndroidWindow[C]) Config() C              { return w.Native.Config() }
func (w AndroidWindow[C]) ActivityName() string   { return w.Native.ActivityName() }

type AndroidAttributes struct {
	ActivityName, CreatedByActivityName *string
}

func (b AndroidAttributes) WithActivityName(name string) AndroidAttributes {
	b.ActivityName = &name
	return b
}

func (b AndroidAttributes) WithCreatedByActivityName(name string) AndroidAttributes {
	b.CreatedByActivityName = &name
	return b
}
