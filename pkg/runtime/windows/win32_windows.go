//go:build windows

package windows

import syswin32 "github.com/choism4/gouri/internal/port/sys/win32"

func init() {
	querySystemDarkMode = syswin32.QueryWindowsAppsUseDarkTheme
}
