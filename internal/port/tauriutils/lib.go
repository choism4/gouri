// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/lib.rs (types referenced by
// src/config.rs and src/platform.rs, plus display_path and write_if_changed).

package tauriutils

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// DisplayPath matches tauri_utils::display_path on POSIX targets by normalizing
// duplicate separators and redundant "." segments while preserving "..".
// (dunce::simplified only alters Windows extended-length \\?\ prefixes.)
func DisplayPath(p string) string {
	if p == "" {
		return ""
	}
	isAbs := strings.HasPrefix(p, "/")
	parts := strings.Split(p, "/")
	var kept []string
	for i, part := range parts {
		if part == "" {
			continue
		}
		if part == "." {
			if i == 0 && !isAbs && len(kept) == 0 {
				kept = append(kept, ".")
			}
			continue
		}
		kept = append(kept, part)
	}
	if isAbs {
		return "/" + strings.Join(kept, "/")
	}
	if len(kept) == 0 {
		return "."
	}
	return strings.Join(kept, "/")
}

// writeFileAtomic resolves symlinks first (writing beside the real target so
// links stay intact and dangling links return an error instead of being silently
// replaced), checks that an existing target is writable without truncating it
// (so read-only files are refused as upstream refuses them), writes content to a
// temporary file in the target's directory, preserves existing permissions
// (defaulting to 0o644), and renames it into place.
// On any error the temporary file is removed and the original file is left intact.
func writeFileAtomic(path string, content []byte) error {
	target := path
	if linfo, err := os.Lstat(path); err == nil {
		if linfo.Mode()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return fmt.Errorf("failed to resolve symlink %s: %w", path, err)
			}
			target = resolved
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	mode := os.FileMode(0o644)
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm()
		// Open O_WRONLY without O_TRUNC so read-only files (e.g. 0444) are
		// refused by the OS without modifying a single byte.
		f, err := os.OpenFile(target, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		_ = f.Close()
	} else if !os.IsNotExist(err) {
		return err
	}

	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".gouri-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// WriteIfChanged compares raw bytes against the existing file (matching
// tauri_utils::write_if_changed, tauri-utils 2.10.4 src/lib.rs:397-407) and skips
// writing when identical. When bytes differ it replaces the file atomically via
// writeFileAtomic (safety departure from upstream truncating std::fs::write).
func WriteIfChanged(path string, content []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return nil
	}
	return writeFileAtomic(path, content)
}

// PackageInfo holds `tauri::App` package information.
type PackageInfo struct {
	Name        string
	Version     string
	Authors     string
	Description string
	CrateName   string
}

// Env holds a desktop application's launch environment, including argv[0].
// The Set flags retain the distinction between Some("") and None on Linux.
type Env struct {
	AppImage    string
	AppDir      string
	AppImageSet bool
	AppDirSet   bool
	ArgsOS      []string
}

// DefaultEnv captures the process environment once when building an app.
func DefaultEnv() Env {
	e := Env{ArgsOS: slices.Clone(os.Args)}
	if runtime.GOOS == "linux" {
		e.AppImage, e.AppImageSet = os.LookupEnv("APPIMAGE")
		e.AppDir, e.AppDirSet = os.LookupEnv("APPDIR")
	}
	return e
}

// Clone keeps the managed arguments independent of the caller's slice.
func (e Env) Clone() Env {
	e.ArgsOS = slices.Clone(e.ArgsOS)
	return e
}

// Errors translated from tauri_utils::Error (variants used by platform.rs).
var (
	ErrArchitecture        = errors.New("Unable to determine target-architecture")
	ErrOs                  = errors.New("Unable to determine target-os")
	ErrEnvironment         = errors.New("Unable to determine target-environment")
	ErrUnsupportedPlatform = errors.New("Unsupported platform for reading resources")
)

// WindowEffect enumerates platform-specific window effects.
// Mirrors tauri_utils::WindowEffect with #[serde(rename_all = "camelCase")].
type WindowEffect string

const (
	// Deprecated: macOS 10.14-.
	WindowEffectAppearanceBased WindowEffect = "appearanceBased"
	// Deprecated: macOS 10.14-.
	WindowEffectLight WindowEffect = "light"
	// Deprecated: macOS 10.14-.
	WindowEffectDark WindowEffect = "dark"
	// Deprecated: macOS 10.14-.
	WindowEffectMediumLight WindowEffect = "mediumLight"
	// Deprecated: macOS 10.14-.
	WindowEffectUltraDark WindowEffect = "ultraDark"

	WindowEffectTitlebar              WindowEffect = "titlebar"
	WindowEffectSelection             WindowEffect = "selection"
	WindowEffectMenu                  WindowEffect = "menu"
	WindowEffectPopover               WindowEffect = "popover"
	WindowEffectSidebar               WindowEffect = "sidebar"
	WindowEffectHeaderView            WindowEffect = "headerView"
	WindowEffectSheet                 WindowEffect = "sheet"
	WindowEffectWindowBackground      WindowEffect = "windowBackground"
	WindowEffectHudWindow             WindowEffect = "hudWindow"
	WindowEffectFullScreenUI          WindowEffect = "fullScreenUI"
	WindowEffectTooltip               WindowEffect = "tooltip"
	WindowEffectContentBackground     WindowEffect = "contentBackground"
	WindowEffectUnderWindowBackground WindowEffect = "underWindowBackground"
	WindowEffectUnderPageBackground   WindowEffect = "underPageBackground"
	WindowEffectLiquidGlassRegular    WindowEffect = "liquidGlassRegular"
	WindowEffectLiquidGlassClear      WindowEffect = "liquidGlassClear"
	WindowEffectMica                  WindowEffect = "mica"
	WindowEffectMicaDark              WindowEffect = "micaDark"
	WindowEffectMicaLight             WindowEffect = "micaLight"
	WindowEffectTabbed                WindowEffect = "tabbed"
	WindowEffectTabbedDark            WindowEffect = "tabbedDark"
	WindowEffectTabbedLight           WindowEffect = "tabbedLight"
	WindowEffectBlur                  WindowEffect = "blur"
	WindowEffectAcrylic               WindowEffect = "acrylic"
)

var validWindowEffects = map[WindowEffect]bool{
	WindowEffectAppearanceBased:       true,
	WindowEffectLight:                 true,
	WindowEffectDark:                  true,
	WindowEffectMediumLight:           true,
	WindowEffectUltraDark:             true,
	WindowEffectTitlebar:              true,
	WindowEffectSelection:             true,
	WindowEffectMenu:                  true,
	WindowEffectPopover:               true,
	WindowEffectSidebar:               true,
	WindowEffectHeaderView:            true,
	WindowEffectSheet:                 true,
	WindowEffectWindowBackground:      true,
	WindowEffectHudWindow:             true,
	WindowEffectFullScreenUI:          true,
	WindowEffectTooltip:               true,
	WindowEffectContentBackground:     true,
	WindowEffectUnderWindowBackground: true,
	WindowEffectUnderPageBackground:   true,
	WindowEffectLiquidGlassRegular:    true,
	WindowEffectLiquidGlassClear:      true,
	WindowEffectMica:                  true,
	WindowEffectMicaDark:              true,
	WindowEffectMicaLight:             true,
	WindowEffectTabbed:                true,
	WindowEffectTabbedDark:            true,
	WindowEffectTabbedLight:           true,
	WindowEffectBlur:                  true,
	WindowEffectAcrylic:               true,
}

var windowEffectVariants = "`appearanceBased`, `light`, `dark`, `mediumLight`, `ultraDark`, `titlebar`, `selection`, `menu`, `popover`, `sidebar`, `headerView`, `sheet`, `windowBackground`, `hudWindow`, `fullScreenUI`, `tooltip`, `contentBackground`, `underWindowBackground`, `underPageBackground`, `liquidGlassRegular`, `liquidGlassClear`, `mica`, `micaDark`, `micaLight`, `tabbed`, `tabbedDark`, `tabbedLight`, `blur`, `acrylic`"

// WindowEffectState represents macOS NSVisualEffectView::State.
// Mirrors tauri_utils::WindowEffectState with #[serde(rename_all = "camelCase")].
type WindowEffectState string

const (
	WindowEffectStateFollowsWindowActiveState WindowEffectState = "followsWindowActiveState"
	WindowEffectStateActive                   WindowEffectState = "active"
	WindowEffectStateInactive                 WindowEffectState = "inactive"
)

var validWindowEffectStates = map[WindowEffectState]bool{
	WindowEffectStateFollowsWindowActiveState: true,
	WindowEffectStateActive:                   true,
	WindowEffectStateInactive:                 true,
}

const windowEffectStateVariants = "`followsWindowActiveState`, `active`, `inactive`"

// TitleBarStyle defines how the window title bar is displayed on macOS.
// Mirrors tauri_utils::TitleBarStyle.
type TitleBarStyle string

const (
	TitleBarStyleVisible     TitleBarStyle = "Visible"
	TitleBarStyleTransparent TitleBarStyle = "Transparent"
	TitleBarStyleOverlay     TitleBarStyle = "Overlay"
)

// DefaultTitleBarStyle returns TitleBarStyle::Visible.
func DefaultTitleBarStyle() TitleBarStyle { return TitleBarStyleVisible }

// ParseTitleBarStyle mirrors TitleBarStyle's custom Deserialize impl:
// lowercases input; "transparent" -> Transparent, "overlay" -> Overlay, anything else -> Visible.
func ParseTitleBarStyle(s string) TitleBarStyle {
	switch strings.ToLower(s) {
	case "transparent":
		return TitleBarStyleTransparent
	case "overlay":
		return TitleBarStyleOverlay
	default:
		return TitleBarStyleVisible
	}
}

// String implements fmt.Stringer matching Display for TitleBarStyle.
func (t TitleBarStyle) String() string {
	switch t {
	case TitleBarStyleTransparent:
		return "Transparent"
	case TitleBarStyleOverlay:
		return "Overlay"
	default:
		return "Visible"
	}
}

// Theme represents the system theme.
// Mirrors tauri_utils::Theme.
type Theme string

const (
	ThemeLight Theme = "light"
	ThemeDark  Theme = "dark"
)

// ParseTheme mirrors Theme's custom Deserialize impl:
// lowercases input; "dark" -> Dark, anything else -> Light.
func ParseTheme(s string) Theme {
	if strings.ToLower(s) == "dark" {
		return ThemeDark
	}
	return ThemeLight
}

// String implements fmt.Stringer matching Display for Theme.
func (t Theme) String() string {
	if t == ThemeDark {
		return "dark"
	}
	return "light"
}
