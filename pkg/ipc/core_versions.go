package ipc

import (
	"strconv"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// Core command additions through 2.13.1. The permission names, allow/deny
// definitions and default groups remain in tauri_acl_gen.go. Only the first
// minor release of each new command is needed to select a historical table.
// scripts/acl/gen_core_history.py checks every stable release for removals,
// changes of defaults and commands introduced between minor releases.
var coreCommandSince = map[string]int{
	"plugin:webview|set_webview_background_color": 2,
	"plugin:window|set_background_color":          2,
	"plugin:window|set_badge_count":               2,
	"plugin:window|set_badge_label":               2,
	"plugin:window|set_overlay_icon":              2,
	"plugin:app|fetch_data_store_identifiers":     4,
	"plugin:app|identifier":                       4,
	"plugin:app|remove_data_store":                4,
	"plugin:window|is_always_on_top":              4,
	"plugin:app|set_dock_visibility":              5,
	"plugin:webview|set_webview_auto_resize":      6,
	"plugin:app|bundle_type":                      7,
	"plugin:window|set_focusable":                 8,
	"plugin:window|set_simple_fullscreen":         8,
	"plugin:app|register_listener":                9,
	"plugin:app|remove_listener":                  9,
	"plugin:app|supports_multiple_windows":        11,
	"plugin:tray|set_icon_with_as_template":       11,
	"plugin:window|activity_name":                 11,
	"plugin:window|scene_identifier":              11,
	"plugin:app|exit":                             12,
	"plugin:window|set_fullscreen_on_monitor":     12,
	"plugin:app|fetch_profile_identifiers":        13,
	"plugin:app|remove_profile":                   13,
	"plugin:path|resolve_external_bin":            13,
	"plugin:tray|set_icon_templated":              13,
	"plugin:tray|set_native_icon":                 13,
	"plugin:tray|set_show_menu_on_right_click":    13,
	"plugin:tray|show_menu":                       13,
}

const bundledCore = 13

func projectCoreMinor(cfg core.Config) int {
	if !cfg.App.TauriWindowDefaults && cfg.Build.TauriCrateVersion == "" {
		return bundledCore
	}
	return sourceCoreMinor(cfg.Build.TauriCrateVersion)
}

func sourceCoreMinor(crateVersion string) int {
	// Migration already validated the lock entry as semver. Only its
	// numeric components affect the table. Keep the IPC package usable
	// on mobile without pulling in the desktop config reader.
	version, _, _ := strings.Cut(crateVersion, "+")
	version, _, _ = strings.Cut(version, "-")
	if tail, ok := strings.CutPrefix(version, "2."); ok {
		minor, patch, full := strings.Cut(tail, ".")
		n, err := strconv.ParseUint(minor, 10, 31)
		p, patchErr := strconv.ParseUint(patch, 10, 64)
		if full && err == nil && patchErr == nil && strconv.FormatUint(n, 10) == minor && strconv.FormatUint(p, 10) == patch {
			return int(n)
		}
	}
	// Match getTauriVersion's 2.12.7 fallback for projects without a lock.
	return 12
}

func availableInCore(def tauriPermissionDef, minor int) bool {
	if len(def.Allow) == 1 {
		return coreCommandSince[def.Allow[0]] <= minor
	}
	if len(def.Deny) == 1 {
		return coreCommandSince[def.Deny[0]] <= minor
	}
	return true
}
