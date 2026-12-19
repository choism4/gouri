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
	"strings"
	"time"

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
		return "", false, errors.New(`bundle.windows.webviewInstallMode "fixedRuntime" is not supported by gouri build yet; use "downloadBootstrapper", "embedBootstrapper", "offlineInstaller" or "skip"`)
	}
	return "", false, fmt.Errorf("bundle.windows.webviewInstallMode.type %q is invalid (skip, downloadBootstrapper, embedBootstrapper, offlineInstaller)", m.Type)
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
