// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Translated from tao 0.37.3, src/platform_impl/macos/dock.rs.
package macos

import (
	"time"

	"github.com/choism4/gouri/internal/port/tao"
)

func (s *loopState) dock(show bool) {
	now := tao.InstantNow()
	if show {
		s.aux.lastShow = &now
	} else if last := s.aux.lastShow; last != nil && now.Sub(*last) < time.Second {
		return
	}
	s.native.transform(show)
}
