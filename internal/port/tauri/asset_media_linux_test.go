//go:build linux && !android

package tauri

import (
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/ebitengine/purego"
)

func TestAssetMediaSettings(t *testing.T) {
	for before, want := range map[string]string{"": "asset", "   ": "asset", "http,https": "http,https,asset", "https, aSSeT ": "https, aSSeT ", "myasset": "myasset,asset"} {
		if got := withAssetProtocol(before); got != want {
			t.Errorf("%q -> %q, want %q", before, got, want)
		}
	}
	name := "Video Viewer"
	got := packagedMediaDirs("/usr/bin/viewer", &name)
	if want := []string{"/usr/lib/Video Viewer/gstreamer-1.0", "/usr/lib/viewer/gstreamer-1.0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("plugin directories = %q", got)
	}
	for _, bad := range []string{"", "..", "../lib64", "/tmp"} {
		if dirs := packagedMediaDirs("/usr/bin/viewer", &bad); len(dirs) != 1 || dirs[0] != "/usr/lib/viewer/gstreamer-1.0" {
			t.Errorf("unexpected plugin directories %q", dirs)
		}
	}
}

// Exercise the same environment that WebKit reads and avoid changing
// process-global settings for other tests.
func TestAssetMediaChildEnvironment(t *testing.T) {
	const child = "GOURI_TEST_MEDIA_ENV"
	const key = "WEBKIT_GST_ALLOWED_URI_PROTOCOLS"
	if os.Getenv(child) != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAssetMediaChildEnvironment$")
		cmd.Env = append(os.Environ(), child+"=1", key+"=https")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("child %v: %s", err, out)
		}
		return
	}
	ctx := &Context{TauriCrateVersion: "2.13.1", AssetProtocol: &protocol.AssetOptions{}}
	check := func(want string) {
		t.Helper()
		if err := configureAssetMedia(ctx); err != nil {
			t.Fatal(err)
		}
		if got := os.Getenv(key); got != want {
			t.Errorf("Go: got %q, want %q", got, want)
		}
		var getenv func(string) string
		purego.RegisterLibFunc(&getenv, purego.RTLD_DEFAULT, "getenv")
		if got := getenv(key); got != want {
			t.Errorf("WebKit: got %q, want %q", got, want)
		}
	}
	check("https")
	ctx.Config.App.Security.AssetProtocol.Enable = true
	ctx.TauriCrateVersion = "2.12.7"
	check("https")
	ctx.TauriCrateVersion = "2.13.1"
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		check("https,asset")
		check("https,asset")
	} else {
		check("https")
	}
}
