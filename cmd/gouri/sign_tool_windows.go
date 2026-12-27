package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/port/windowsregistry"
)

// Windows SDK 10 places the tool under bin/<kit version>/<host arch>,
// or directly under bin/<host arch> on older SDKs.
func windowsSDKSignTool() string {
	const wow64Key32 = 0x0200
	key, err := windowsregistry.LocalMachine.Open(`SOFTWARE\Microsoft\Windows Kits\Installed Roots`, windowsregistry.Read|wow64Key32)
	if err != nil {
		return ""
	}
	defer key.Close()
	root, err := key.String("KitsRoot10")
	if err != nil || !filepath.IsAbs(root) {
		return ""
	}
	platform := os.Getenv("PROCESSOR_ARCHITEW6432")
	if platform == "" {
		platform = os.Getenv("PROCESSOR_ARCHITECTURE")
	}
	if platform == "" {
		platform = runtime.GOARCH
	}
	arch := map[string]string{"amd64": "x64", "x86": "x86", "386": "x86", "arm": "arm", "arm64": "arm64"}[strings.ToLower(platform)]
	if arch == "" {
		return ""
	}
	return signToolInSDK(filepath.Join(root, "bin"), arch)
}
