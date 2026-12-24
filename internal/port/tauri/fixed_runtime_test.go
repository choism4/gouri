package tauri

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func TestFixedRuntimeFolder(t *testing.T) {
	const exe = `\\?\C:\Program Files\Demo\demo.exe`
	for path, want := range map[string]string{
		"runtime":        `\\?\C:\Program Files\Demo\runtime`,
		"./a/../runtime": `\\?\C:\Program Files\Demo\runtime`, // a verbatim path has no . and .. and no slash
		`D:\runtime`:     `D:\runtime`,
	} {
		if got, ok := besideExe(exe, path); got != want || !ok {
			t.Errorf("%s: %q %t, want %q", path, got, ok, want)
		}
	}
	if got, ok := besideExe(`C:\`, "runtime"); ok {
		t.Errorf("a path without a parent gives %q", got)
	}
}

// Build tells the loader of WebView2 where the folder is, on Windows only and only for a fixed runtime.
func TestBuildSetsTheFixedRuntimeFolder(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	const name = "WEBVIEW2_BROWSER_EXECUTABLE_FOLDER"
	want := map[string]string{"fixedRuntime": "before", "skip": "before"}
	if runtime.GOOS == "windows" {
		exe, err := tauriutils.CurrentExe()
		if err != nil {
			t.Fatal(err)
		}
		want["fixedRuntime"] = filepath.Join(filepath.Dir(exe), "webview2")
	}
	for mode, want := range want {
		t.Setenv(name, "before")
		ctx := &Context{}
		ctx.Config.Bundle.Windows.WebviewInstallMode = tauriutils.WebviewInstallMode{Type: mode, Path: "webview2"}
		app, err := fakeBuilder().Build(ctx)
		if err != nil {
			t.Fatal(err)
		}
		app.Close()
		if got := os.Getenv(name); got != want {
			t.Errorf("%s: %q, want %q", mode, got, want)
		}
	}
}
