// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/dpi.rs. Only
// dpi_to_scale_factor.

package windows

// baseDPI is BASE_DPI.
const baseDPI uint32 = 96

func dpiToScaleFactor(dpi uint32) float64 { return float64(dpi) / float64(baseDPI) }
