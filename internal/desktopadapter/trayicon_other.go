// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build !windows && (!darwin || ios)

package desktopadapter

import "github.com/choism4/gouri/internal/port/tauri/image"

func stockTrayImage() (*image.Image, error) { return nil, nil }

func nativePNG([]byte) ([]byte, bool) { return nil, false }
