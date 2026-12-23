//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT
package gtk

import (
	"github.com/choism4/gouri/internal/port/sys/gobject"
	"os"
	"sync"
	"syscall"
)

func safeDirectory(st os.FileInfo) bool {
	return st.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid()) && st.Mode().Perm()&0022 == 0
}

// Load returns a diagnostic instead of the upstream dynamic-loader panic.
var Load = sync.OnceValues(func() (*Backend, error) {
	g, err := gobject.Load()
	if err != nil {
		return nil, err
	}
	b := &Backend{unref: g.Unref}
	err = findLibrary(func(name string) error {
		return gobject.Bind(name, map[string]any{
			"app_indicator_new": &b.newIndicator, "app_indicator_set_status": &b.status, "app_indicator_set_icon_theme_path": &b.theme, "app_indicator_set_icon_full": &b.icon, "app_indicator_set_label": &b.label, "app_indicator_set_menu": &b.menu,
		})
	})
	if err != nil {
		return nil, err
	}
	return b, nil
})
