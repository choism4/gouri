// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Translated from tao 0.37.3, src/platform_impl/macos/progress_bar.rs.
package macos

import "github.com/choism4/gouri/internal/port/tao"

func setProgressIndicator(p tao.ProgressBarState) {
	if p.Progress != nil {
		v := min(*p.Progress, 100)
		p.Progress = &v
	}
	if p.State != nil {
		v := *p.State
		p.State = &v
	}
	p.DesktopFilename = nil
	// Any thread may ask for this, but only the main thread looks at the loop.
	_ = sys.ExecAsync(func() {
		if s := currentLoop; s != nil {
			defer s.stopAppOnPanic()
			s.native.progress(p)
		}
	})
}

func progressRects(width, value float64) (NSRect, NSRect, NSRect) {
	return NSRect{Origin: NSPoint{Y: 4}, Size: NSSize{Width: width, Height: 8}},
		NSRect{Origin: NSPoint{X: .5, Y: 4.5}, Size: NSSize{Width: width - 1, Height: 7}},
		NSRect{Origin: NSPoint{X: 1, Y: 5}, Size: NSSize{Width: (width - 2) * max(0, min(1, value/100)), Height: 6}}
}
