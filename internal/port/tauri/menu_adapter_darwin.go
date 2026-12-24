// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build darwin && !ios

package tauri

import (
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/muda/platform_impl/macos"
)

func (macosMenus) contextHandle(menu muda.ContextMenu) (uintptr, error) { return macos.NSMenu(menu) }
