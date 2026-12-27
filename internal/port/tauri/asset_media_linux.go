//go:build linux && !android

package tauri

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/gstasset"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/ebitengine/purego"
)

// Linux WebKit uses GStreamer for media. Configuring only the webview's
// asset handler makes fetch work, but leaves <audio> and <video> unable to
// load the same URLs. Set the environment before starting the web processes.
func configureAssetMedia(ctx *Context) error {
	if ctx.AssetProtocol == nil || !ctx.Config.App.Security.AssetProtocol.Enable || !coreAtLeast13(ctx.TauriCrateVersion) {
		return nil
	}
	target, ok := gstasset.ForArch(runtime.GOARCH)
	if !ok {
		return nil
	}
	kind, _ := tauriutils.CurrentBundleType()
	var dirs []string
	switch kind {
	case tauriutils.BundleTypeDeb, tauriutils.BundleTypeRpm, tauriutils.BundleTypePacman:
		if exe, err := tauriutils.CurrentExe(); err == nil {
			dirs = packagedMediaDirs(exe, ctx.Config.ProductName)
		}
	case "":
		if ctx.Dev {
			if cache, err := os.UserCacheDir(); err == nil {
				tools := filepath.Join(cache, "tauri")
				dirs = []string{target.Cache(tools), target.DownloadDir(tools)}
			}
		}
	}
	// AppImage uses its own GST_PLUGIN_PATH_1_0 in the media framework hook.
	for _, dir := range dirs {
		if strings.ContainsRune(dir, os.PathListSeparator) {
			continue
		}
		if _, err := target.Read(filepath.Join(dir, gstasset.Name)); err != nil {
			continue
		}
		const key = "GST_PLUGIN_PATH"
		current := os.Getenv(key)
		paths := filepath.SplitList(current)
		if !slices.Contains(paths, dir) {
			if err := setMediaEnv(key, strings.Join(append([]string{dir}, paths...), string(os.PathListSeparator))); err != nil {
				return err
			}
		}
		break
	}
	const protocols = "WEBKIT_GST_ALLOWED_URI_PROTOCOLS"
	current := os.Getenv(protocols)
	if updated := withAssetProtocol(current); updated != current {
		return setMediaEnv(protocols, updated)
	}
	return nil
}

func packagedMediaDirs(exe string, product *string) []string {
	root := filepath.Join(filepath.Dir(exe), "..", "lib")
	var dirs []string
	if product != nil && *product != "" && *product != "." && *product != ".." && filepath.Base(*product) == *product {
		dirs = append(dirs, filepath.Join(root, *product, "gstreamer-1.0"))
	}
	return append(dirs, filepath.Join(root, filepath.Base(exe), "gstreamer-1.0"))
}

func withAssetProtocol(current string) string {
	for item := range strings.SplitSeq(current, ",") {
		if strings.EqualFold(strings.TrimSpace(item), "asset") {
			return current
		}
	}
	if strings.TrimSpace(current) == "" {
		return "asset"
	}
	return current + ",asset"
}

// With CGO_ENABLED=0 os.Setenv updates Go's copy of the environment.
// WebKit launches its children from libc and reads libc's copy.
func setMediaEnv(key, value string) error {
	addr, err := purego.Dlsym(purego.RTLD_DEFAULT, "setenv")
	if err != nil {
		return err
	}
	var setenv func(string, string, int32) int32
	purego.RegisterFunc(&setenv, addr)
	if setenv(key, value, 1) != 0 {
		return fmt.Errorf("unable to set %s for WebKit", key)
	}
	return os.Setenv(key, value)
}
