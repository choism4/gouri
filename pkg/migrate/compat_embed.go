package migrate

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed compat_assets/*
var compatAssetsFS embed.FS

// ExtractCompatShim writes all embedded @gouri-apps/tauri-compat runtime and
// TypeScript declaration files into destDir and returns the written paths.
func ExtractCompatShim(destDir string) ([]string, error) {
	trimmed := strings.TrimSpace(destDir)
	if trimmed == "" {
		return nil, fmt.Errorf("compat destination directory must not be empty")
	}

	if err := os.MkdirAll(trimmed, 0o755); err != nil {
		return nil, fmt.Errorf("create compat dir %q: %w", trimmed, err)
	}

	entries, err := fs.ReadDir(compatAssetsFS, "compat_assets")
	if err != nil {
		return nil, fmt.Errorf("read embedded compat assets: %w", err)
	}

	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	written := make([]string, 0, len(names))
	for _, name := range names {
		data, err := fs.ReadFile(compatAssetsFS, "compat_assets/"+name)
		if err != nil {
			return nil, fmt.Errorf("read embedded compat asset %q: %w", name, err)
		}
		outPath := filepath.Join(trimmed, name)
		if err := os.WriteFile(outPath, data, 0o644); err != nil {
			return nil, fmt.Errorf("write compat asset %q: %w", outPath, err)
		}
		written = append(written, outPath)
	}

	return written, nil
}

// CompatAlias maps a Tauri v2 frontend module specifier (e.g., "@tauri-apps/api/tray")
// to its corresponding runtime JS and TypeScript declaration filenames inside
// @gouri-apps/tauri-compat.
type CompatAlias struct {
	Module     string
	JSFile     string
	TypesFile  string
	SubpathKey string
}

// TauriCompatAliases returns the canonical ordered list of @tauri-apps/* module
// aliases mapped to @gouri-apps/tauri-compat files. Specific subpaths precede
// the root "@tauri-apps/api" entry so bundler prefix matchers (such as Vite
// resolve.alias) match exact subpaths first.
func TauriCompatAliases() []CompatAlias {
	return []CompatAlias{
		{Module: "@tauri-apps/api/core", JSFile: "core.js", TypesFile: "core.d.ts", SubpathKey: "./core"},
		{Module: "@tauri-apps/api/dpi", JSFile: "dpi.js", TypesFile: "dpi.d.ts", SubpathKey: "./dpi"},
		{Module: "@tauri-apps/api/event", JSFile: "event.js", TypesFile: "event.d.ts", SubpathKey: "./event"},
		{Module: "@tauri-apps/api/window", JSFile: "window.js", TypesFile: "window.d.ts", SubpathKey: "./window"},
		{Module: "@tauri-apps/api/webviewWindow", JSFile: "webviewWindow.js", TypesFile: "webviewWindow.d.ts", SubpathKey: "./webviewWindow"},
		{Module: "@tauri-apps/api/webview", JSFile: "webview.js", TypesFile: "webview.d.ts", SubpathKey: "./webview"},
		{Module: "@tauri-apps/api/app", JSFile: "app.js", TypesFile: "app.d.ts", SubpathKey: "./app"},
		{Module: "@tauri-apps/api/path", JSFile: "path.js", TypesFile: "path.d.ts", SubpathKey: "./path"},
		{Module: "@tauri-apps/api/tray", JSFile: "tray.js", TypesFile: "tray.d.ts", SubpathKey: "./tray"},
		{Module: "@tauri-apps/api/menu", JSFile: "menu.js", TypesFile: "menu.d.ts", SubpathKey: "./menu"},
		{Module: "@tauri-apps/api/mocks", JSFile: "mocks.js", TypesFile: "mocks.d.ts", SubpathKey: "./mocks"},
		{Module: "@tauri-apps/api", JSFile: "index.js", TypesFile: "index.d.ts", SubpathKey: "."},
		{Module: "@tauri-apps/plugin-dialog", JSFile: "plugin-dialog.js", TypesFile: "plugin-dialog.d.ts", SubpathKey: "./plugin-dialog"},
		{Module: "@tauri-apps/plugin-fs", JSFile: "plugin-fs.js", TypesFile: "plugin-fs.d.ts", SubpathKey: "./plugin-fs"},
		{Module: "@tauri-apps/plugin-clipboard", JSFile: "plugin-clipboard.js", TypesFile: "plugin-clipboard.d.ts", SubpathKey: "./plugin-clipboard"},
		{Module: "@tauri-apps/plugin-clipboard-manager", JSFile: "plugin-clipboard.js", TypesFile: "plugin-clipboard.d.ts", SubpathKey: "./plugin-clipboard-manager"},
		{Module: "@tauri-apps/plugin-shell", JSFile: "plugin-shell.js", TypesFile: "plugin-shell.d.ts", SubpathKey: "./plugin-shell"},
		{Module: "@tauri-apps/plugin-opener", JSFile: "plugin-opener.js", TypesFile: "plugin-opener.d.ts", SubpathKey: "./plugin-opener"},
		{Module: "@tauri-apps/plugin-process", JSFile: "plugin-process.js", TypesFile: "plugin-process.d.ts", SubpathKey: "./plugin-process"},
		{Module: "@tauri-apps/plugin-updater", JSFile: "plugin-updater.js", TypesFile: "plugin-updater.d.ts", SubpathKey: "./plugin-updater"},
		{Module: "@tauri-apps/plugin-notification", JSFile: "plugin-notification.js", TypesFile: "plugin-notification.d.ts", SubpathKey: "./plugin-notification"},
		{Module: "@tauri-apps/plugin-os", JSFile: "plugin-os.js", TypesFile: "plugin-os.d.ts", SubpathKey: "./plugin-os"},
		{Module: "@tauri-apps/plugin-global-shortcut", JSFile: "plugin-global-shortcut.js", TypesFile: "plugin-global-shortcut.d.ts", SubpathKey: "./plugin-global-shortcut"},
		{Module: "@tauri-apps/plugin-autostart", JSFile: "plugin-autostart.js", TypesFile: "plugin-autostart.d.ts", SubpathKey: "./plugin-autostart"},
		{Module: "@tauri-apps/plugin-window-state", JSFile: "plugin-window-state.js", TypesFile: "plugin-window-state.d.ts", SubpathKey: "./plugin-window-state"},
		{Module: "@tauri-apps/plugin-deep-link", JSFile: "plugin-deep-link.js", TypesFile: "plugin-deep-link.d.ts", SubpathKey: "./plugin-deep-link"},
		{Module: "@tauri-apps/plugin-sql", JSFile: "plugin-sql.js", TypesFile: "plugin-sql.d.ts", SubpathKey: "./plugin-sql"},
		{Module: "@tauri-apps/plugin-log", JSFile: "plugin-log.js", TypesFile: "plugin-log.d.ts", SubpathKey: "./plugin-log"},
		{Module: "@tauri-apps/plugin-store", JSFile: "plugin-store.js", TypesFile: "plugin-store.d.ts", SubpathKey: "./plugin-store"},
		{Module: "@tauri-apps/plugin-upload", JSFile: "plugin-upload.js", TypesFile: "plugin-upload.d.ts", SubpathKey: "./plugin-upload"},
		{Module: "@tauri-apps/plugin-websocket", JSFile: "plugin-websocket.js", TypesFile: "plugin-websocket.d.ts", SubpathKey: "./plugin-websocket"},
		{Module: "@tauri-apps/plugin-http", JSFile: "plugin-http.js", TypesFile: "plugin-http.d.ts", SubpathKey: "./plugin-http"},
		{Module: "@tauri-apps/plugin-cli", JSFile: "plugin-cli.js", TypesFile: "plugin-cli.d.ts", SubpathKey: "./plugin-cli"},
	}
}
