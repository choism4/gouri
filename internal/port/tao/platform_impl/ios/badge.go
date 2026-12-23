// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/ios/badge.rs.
package ios

func (l *EventLoop) SetBadgeCount(count int32) { l.main(); l.ui.SetBadge(count) }
func (w *Window) SetBadgeCount(count int32)    { w.loop.SetBadgeCount(count) }
