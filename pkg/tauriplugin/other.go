//go:build !((darwin && !ios) || windows || (linux && !android))

package tauriplugin

// ClipboardManager does nothing on this system.
func ClipboardManager() Plugin { return Plugin{Name: "clipboard-manager"} }

// Dialog does nothing on this system.
func Dialog() Plugin { return Plugin{Name: "dialog"} }

// FS does nothing on this system.
func FS() Plugin { return Plugin{Name: "fs"} }

// GlobalShortcut does nothing on this system.
func GlobalShortcut(...GlobalShortcutOption) Plugin { return Plugin{Name: "global-shortcut"} }

// Log does nothing on this system.
func Log(...LogOption) Plugin { return Plugin{Name: "log"} }

// Notification does nothing on this system.
func Notification() Plugin { return Plugin{Name: "notification"} }

// Opener does nothing on this system.
func Opener(...OpenerOption) Plugin { return Plugin{Name: "opener"} }

// OS does nothing on this system.
func OS() Plugin { return Plugin{Name: "os"} }

// Positioner does nothing on this system.
func Positioner() Plugin { return Plugin{Name: "positioner"} }

// Process does nothing on this system.
func Process() Plugin { return Plugin{Name: "process"} }

// Shell does nothing on this system.
func Shell() Plugin { return Plugin{Name: "shell"} }

// SingleInstance does nothing on this system.
func SingleInstance(func(args []string, cwd string), ...SingleInstanceOption) Plugin {
	return Plugin{Name: "single-instance"}
}

// Store does nothing on this system.
func Store() Plugin { return Plugin{Name: "store"} }

// Updater does nothing on this system.
func Updater() Plugin { return Plugin{Name: "updater"} }

// WindowState does nothing on this system.
func WindowState(...WindowStateOption) Plugin { return Plugin{Name: "window-state"} }
