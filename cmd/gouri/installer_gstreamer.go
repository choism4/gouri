package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/gstasset"
	"github.com/choism4/gouri/pkg/core"
)

// tauri-bundler 2.11.0 downloads this release. 2.11.1 embeds the exact
// same files. Keep the CLI a Go binary and verify all sources, including
// the cache populated by an earlier tauri build.
const (
	gstAssetName     = gstasset.Name
	gstAssetRelease  = "https://github.com/tauri-apps/tauri-gstreamer-plugin/releases/download/" + gstasset.Release + "/"
	gstAssetOverride = "GOURI_GSTREAMER_ASSET_PLUGIN"
)

func gstAssetFor(cli, goarch string) (gstasset.Target, bool) {
	if _, _, ok := splitVersion("v" + cli); !ok || versionBefore("v"+cli, "v2.13.0") {
		return gstasset.Target{}, false
	}
	return gstasset.ForArch(goarch)
}

func loadGSTAsset(target gstasset.Target, tools string) ([]byte, error) {
	if override := os.Getenv(gstAssetOverride); override != "" {
		data, err := target.Read(override)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", gstAssetOverride, err)
		}
		return data, nil
	}
	dir := target.Cache(tools)
	// Never overwrite a different Tauri version's plugin.
	cached := filepath.Join(target.DownloadDir(tools), gstAssetName)
	for _, file := range []string{filepath.Join(dir, gstAssetName), cached} {
		if data, err := target.Read(file); err == nil {
			return data, nil
		}
	}
	url := gstAssetRelease + "libgsttauriasset-" + target.Arch + ".so"
	data, err := httpGetLimited(url, gstasset.MaxSize)
	if err != nil {
		return nil, fmt.Errorf("download %s (set %s to a local copy): %w", url, gstAssetOverride, err)
	}
	if sha256Hex(data) != target.SHA256 {
		return nil, fmt.Errorf("unexpected SHA-256 for %s", url)
	}
	// The verified bytes can still be packaged with a read-only cache.
	_ = saveInstallerTool(cached, data)
	return data, nil
}

func linuxAssetPlugin(appDir, output string, cfg core.Config, goarch string) ([]byte, error) {
	target, ok := gstAssetFor(cfg.Build.TauriCLIVersion, goarch)
	if !ok {
		return nil, nil
	}
	tools, err := installerToolsDir(appDir, output, cfg.Bundle)
	if err != nil {
		return nil, err
	}
	return loadGSTAsset(target, tools)
}

// Add only the private directory staged for this dev binary. Do not
// change the builder's own plugin path or scan an override's parent.
func mediaPluginEnv(env []string, dir string) []string {
	const key = "GST_PLUGIN_PATH"
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, key+"="); ok && value != "" {
			dir += string(os.PathListSeparator) + value
			break
		}
	}
	return upsertEnv(env, key, dir)
}

func gstAssetPath(product string) string {
	return path.Join("usr/lib", product, "gstreamer-1.0", gstAssetName)
}

// The regular Linux packages each own a private plugin directory. The
// AppImage uses its media framework's plugin directory instead.
func addLinuxAssetPlugin(files []linuxTreeFile, product string, data []byte, mode int64) ([]linuxTreeFile, error) {
	if len(data) == 0 {
		return files, nil
	}
	if product == "" || product == "." || product == ".." || strings.ContainsAny(product, `/\`) {
		return nil, fmt.Errorf("invalid Linux product name %q for %s", product, gstAssetName)
	}
	rel := gstAssetPath(product)
	for _, f := range files {
		if f.rel == rel || (!f.dir && strings.HasPrefix(rel, f.rel+"/")) || strings.HasPrefix(f.rel, rel+"/") {
			return nil, fmt.Errorf("another package entry conflicts with /%s", rel)
		}
	}
	return append(files, linuxTreeFile{rel: rel, data: data, mode: mode}), nil
}
