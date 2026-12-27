package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

// Shared by the NSIS and MSI installers: bundle.windows.webviewInstallMode and the
// WebView2 installers tauri-bundler embeds.

// WebView2 download links tauri-bundler uses (the offline installer per architecture).
const webview2BootstrapperURL = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

var webview2OfflineInstallerURL = map[string]string{
	"x64":   "https://go.microsoft.com/fwlink/?linkid=2124701",
	"x86":   "https://go.microsoft.com/fwlink/?linkid=2099617",
	"arm64": "https://go.microsoft.com/fwlink/?linkid=2099616",
}

// webviewInstallMode resolves bundle.windows.webviewInstallMode (Tauri's default is
// downloadBootstrapper, silent).
func webviewInstallMode(cfg core.Config) (string, bool, error) {
	if cfg.Bundle.Windows == nil || cfg.Bundle.Windows.WebviewInstallMode == nil {
		return core.WebviewInstallDownloadBootstrapper, true, nil
	}
	m := cfg.Bundle.Windows.WebviewInstallMode
	silent := m.Silent == nil || *m.Silent
	switch m.Type {
	case core.WebviewInstallSkip, core.WebviewInstallDownloadBootstrapper, core.WebviewInstallEmbedBootstrapper, core.WebviewInstallOfflineInstaller:
		return m.Type, silent, nil
	case core.WebviewInstallFixedRuntime:
		if strings.TrimSpace(m.Path) == "" {
			return "", false, errors.New("bundle.windows.webviewInstallMode.path is required for fixedRuntime")
		}
		// The runtime is a resource. Both Tauri installer templates use
		// their skip branch, without a WebView2 download or installer.
		return core.WebviewInstallSkip, true, nil
	}
	return "", false, fmt.Errorf("bundle.windows.webviewInstallMode.type %q is invalid (skip, downloadBootstrapper, embedBootstrapper, offlineInstaller, fixedRuntime)", m.Type)
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func httpGetLimited(url string, limit int64) ([]byte, error) {
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("GET %s: more than %d bytes", url, limit)
	}
	return data, nil
}

// webview2Download fetches a WebView2 installer for the embedBootstrapper and
// offlineInstaller modes (GOURI_WEBVIEW2_BOOTSTRAPPER / GOURI_WEBVIEW2_OFFLINE_INSTALLER
// point at local copies), caching it like tauri-bundler.
func webview2Download(envVar, url, cacheName string) (string, error) {
	if p := strings.TrimSpace(os.Getenv(envVar)); p != "" {
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("%s: %w", envVar, err)
		}
		return p, nil
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no cache directory for the WebView2 installer (set %s): %w", envVar, err)
	}
	p := filepath.Join(cacheDir, "gouri", "webview2", cacheName)
	if info, err := os.Stat(p); err == nil && info.Size() > 0 {
		return p, nil
	}
	data, err := httpGetLimited(url, 512<<20)
	if err != nil {
		return "", fmt.Errorf("download the WebView2 installer (set %s to a local copy): %w", envVar, err)
	}
	if !bytes.HasPrefix(data, []byte("MZ")) {
		return "", fmt.Errorf("%s did not return a Windows executable", url)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, data, 0o644)
}

// tauri-build and tauri-cli add a fixed WebView2 runtime to the Windows
// resources in both dev and release. Include the same files in installer
// claims and keep the path configured for the running application.
func bundleBinaryResources(appDir string, cfg core.Config, out, targetOS string, claims outputClaims) ([]string, error) {
	if win := cfg.Bundle.Windows; targetOS == "windows" && win != nil && win.WebviewInstallMode != nil && win.WebviewInstallMode.Type == core.WebviewInstallFixedRuntime {
		if _, _, err := webviewInstallMode(cfg); err != nil {
			return nil, err
		}
		mode := win.WebviewInstallMode
		path := strings.ReplaceAll(mode.Path, "\\", "/")
		dest := tauriutils.ResourceRelPath(path)
		if dest == "" || !filepath.IsLocal(dest) || strings.ContainsAny(path, "*?[") {
			return nil, fmt.Errorf("fixedRuntime: expected a folder path, got %q", mode.Path)
		}
		src := mode.Source
		if src == "" {
			src = path
		}
		src = filepath.FromSlash(src)
		if !filepath.IsAbs(src) {
			src = filepath.Join(appDir, src)
		}
		src, err := filepath.EvalSymlinks(src)
		if err != nil {
			return nil, fmt.Errorf("fixedRuntime: %w", err)
		}
		info, err := os.Stat(src)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("fixedRuntime: %q must be a directory", src)
		}
		realOut, err := filepath.EvalSymlinks(out)
		if err != nil {
			return nil, err
		}
		if rel, err := filepath.Rel(src, realOut); err == nil && filepath.IsLocal(rel) {
			return nil, fmt.Errorf("fixedRuntime: %q contains the output directory", src)
		}
		cfg.Bundle.Resources = append(slices.Clone(cfg.Bundle.Resources), core.BundleResource{Source: src, Dest: dest})
	}
	return bundleResourcesTo(appDir, cfg, out, claims)
}
