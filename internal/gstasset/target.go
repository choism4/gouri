// Package gstasset identifies the Tauri GStreamer asset protocol plugin
// shared by the CLI and the Linux runtime.
package gstasset

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	Name    = "libgsttauriasset.so"
	MaxSize = 1 << 20
	Release = "gst-plugin-tauri-v0.0.2"
)

type Target struct{ Arch, SHA256 string }

func (t Target) Cache(tools string) string {
	return filepath.Join(tools, "gstreamer-1.0", t.Arch)
}

// DownloadDir keeps Gouri downloads outside the directory that GStreamer
// scans for a pre-existing Tauri installation.
func (t Target) DownloadDir(tools string) string {
	return filepath.Join(tools, "gouri", Release, t.Arch)
}

// ForArch identifies the files shipped by tauri-bundler 2.11.1.
func ForArch(goarch string) (Target, bool) {
	switch goarch {
	case "amd64":
		return Target{"x86_64", "7e94585bd146e20022df4fee574f10967840bae9ded3b5099a13b182cdb0d2f8"}, true
	case "arm64":
		return Target{"aarch64", "7b80b57e5bcb8b806fd620ca879d52ccdd9a4d65a196918ad9b0ea8feffb8e5a"}, true
	}
	return Target{}, false
}

// Read verifies a plugin before packaging it or exposing it to WebKit.
func (target Target) Read(filename string) ([]byte, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxSize+1))
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != target.SHA256 {
		return nil, fmt.Errorf("unexpected SHA-256 for %s (%s)", filename, target.Arch)
	}
	return data, nil
}
