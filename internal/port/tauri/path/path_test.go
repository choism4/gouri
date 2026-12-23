// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package path

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBaseDirectoryValuesAndVariables(t *testing.T) {
	want := []struct {
		dir BaseDirectory
		num uint16
		v   string
	}{
		{BaseDirectoryAudio, 1, "$AUDIO"},
		{BaseDirectoryCache, 2, "$CACHE"},
		{BaseDirectoryConfig, 3, "$CONFIG"},
		{BaseDirectoryData, 4, "$DATA"},
		{BaseDirectoryLocalData, 5, "$LOCALDATA"},
		{BaseDirectoryDocument, 6, "$DOCUMENT"},
		{BaseDirectoryDownload, 7, "$DOWNLOAD"},
		{BaseDirectoryPicture, 8, "$PICTURE"},
		{BaseDirectoryPublic, 9, "$PUBLIC"},
		{BaseDirectoryVideo, 10, "$VIDEO"},
		{BaseDirectoryResource, 11, "$RESOURCE"},
		{BaseDirectoryTemp, 12, "$TEMP"},
		{BaseDirectoryAppConfig, 13, "$APPCONFIG"},
		{BaseDirectoryAppData, 14, "$APPDATA"},
		{BaseDirectoryAppLocalData, 15, "$APPLOCALDATA"},
		{BaseDirectoryAppCache, 16, "$APPCACHE"},
		{BaseDirectoryAppLog, 17, "$APPLOG"},
		{BaseDirectoryDesktop, 18, "$DESKTOP"},
		{BaseDirectoryExecutable, 19, "$EXE"},
		{BaseDirectoryFont, 20, "$FONT"},
		{BaseDirectoryHome, 21, "$HOME"},
		{BaseDirectoryRuntime, 22, "$RUNTIME"},
		{BaseDirectoryTemplate, 23, "$TEMPLATE"},
	}
	for _, tc := range want {
		if uint16(tc.dir) != tc.num {
			t.Errorf("%v numeric value = %d, want %d", tc.dir, uint16(tc.dir), tc.num)
		}
		if tc.dir.Variable() != tc.v {
			t.Errorf("%v.Variable() = %q, want %q", tc.dir, tc.dir.Variable(), tc.v)
		}
		got, ok := BaseDirectoryFromVariable(tc.v)
		if !ok || got != tc.dir {
			t.Errorf("FromVariable(%q) = (%v, %v), want (%v, true)", tc.v, got, ok, tc.dir)
		}
	}
	if _, ok := BaseDirectoryFromVariable("$NOPE"); ok {
		t.Fatal("expected false for unknown variable")
	}
}

func TestSafePathBufAndResolveAndParse(t *testing.T) {
	for _, bad := range []string{"../secret.txt", "/home/user/stuff/../secret.txt"} {
		if _, err := NewSafePathBuf(bad); err == nil || err.Error() != "cannot traverse directory, rewrite the path without the use of `../`" {
			t.Fatalf("NewSafePathBuf(%q) = %v", bad, err)
		}
	}
	for _, okP := range []string{"./file.txt", "/home/user/secret.txt"} {
		if _, err := NewSafePathBuf(okP); err != nil {
			t.Fatalf("NewSafePathBuf(%q) err = %v", okP, err)
		}
	}
	var sp SafePathBuf
	if err := json.Unmarshal([]byte(`"../bad"`), &sp); err == nil {
		t.Fatal("expected JSON traversal rejection")
	}

	r := &PathResolver{
		Identifier:  "com.example.app",
		ProductName: "ExampleApp",
		Env: OSEnv{
			GOOS: "darwin",
			Getenv: func(k string) (string, bool) {
				if k == "HOME" {
					return "/Users/example", true
				}
				return "", false
			},
			CurrentBinary: func() (string, error) { return "/Applications/Example.app/Contents/MacOS/example", nil },
			Canonicalize:  func(p string) (string, error) { return "/Applications/Example.app/Contents/Resources", nil },
			IsCargoOutDir: func(string) bool { return false },
		},
	}
	// Resolve with Resource transforms / -> _root_ and .. -> _up_.
	res, err := r.Resolve("/abs/../sub/file.txt", BaseDirectoryResource)
	if err != nil || res != "/Applications/Example.app/Contents/Resources/_root_/abs/_up_/sub/file.txt" {
		t.Fatalf("Resolve(Resource) = (%q, %v)", res, err)
	}
	// Parse drops .. components.
	parsed, err := r.Parse("$HOME/../.config/app.toml")
	if err != nil || parsed != "/Users/example/.config/app.toml" {
		t.Fatalf("Parse = (%q, %v)", parsed, err)
	}
	// AppDirectoriesOverride rejects app dir variables and unknown variables.
	badApp := "$APPDATA/x"
	r.Override = &AppDirectoriesOverride{Root: &badApp}
	if _, err := r.AppDataDir(); err == nil || !strings.Contains(err.Error(), "refers to an app directory") {
		t.Fatalf("expected app dir override rejection, got %v", err)
	}
	badUnk := "$UNKNOWN/x"
	r.Override = &AppDirectoriesOverride{Root: &badUnk}
	if _, err := r.AppDataDir(); err == nil || !strings.Contains(err.Error(), "unknown base directory variable") {
		t.Fatalf("expected unknown var rejection, got %v", err)
	}
	// Valid root override keeps .. and adds caches/logs subdirs.
	rootOvr := "$DATA/../custom"
	r.Override = &AppDirectoriesOverride{Root: &rootOvr}
	if got, err := r.AppCacheDir(); err != nil || got != "/Users/example/Library/Application Support/../custom/caches" {
		t.Fatalf("AppCacheDir override = (%q, %v)", got, err)
	}
}

func TestDirsResolutionAllPlatforms(t *testing.T) {
	// macOS
	mac := &PathResolver{
		Identifier: "com.example.mac",
		Env: OSEnv{
			GOOS:   "darwin",
			Getenv: func(k string) (string, bool) { return "/Users/demo", k == "HOME" },
		},
	}
	if g, err := mac.ConfigDir(); err != nil || g != "/Users/demo/Library/Application Support" {
		t.Fatalf("mac ConfigDir = (%q, %v)", g, err)
	}
	if g, err := mac.AppLogDir(); err != nil || g != "/Users/demo/Library/Logs/com.example.mac" {
		t.Fatalf("mac AppLogDir = (%q, %v)", g, err)
	}
	if _, err := mac.ExecutableDir(); err != ErrUnknownPath {
		t.Fatalf("mac ExecutableDir = %v, want ErrUnknownPath", err)
	}
	if _, err := mac.RuntimeDir(); err != ErrUnknownPath {
		t.Fatalf("mac RuntimeDir = %v, want ErrUnknownPath", err)
	}
	if _, err := mac.TemplateDir(); err != ErrUnknownPath {
		t.Fatalf("mac TemplateDir = %v, want ErrUnknownPath", err)
	}

	// Linux + XDG user-dirs.dirs
	xdgFile := []byte("XDG_MUSIC_DIR=\"$HOME/Audio\"\nXDG_DOCUMENTS_DIR=\"$HOME/\"\nXDG_PICTURES_DIR=\"/srv/pics\"\nXDG_VIDEOS_DIR=\"rel/ignored\"\nXDG_DOWNLOAD_DIR=\"$HOME/My\\ Downloads\"\n")
	lin := &PathResolver{
		Identifier: "com.example.lin",
		Env: OSEnv{
			GOOS: "linux",
			Getenv: func(k string) (string, bool) {
				switch k {
				case "HOME":
					return "/home/demo", true
				case "XDG_CONFIG_HOME":
					return "relative/ignored", true
				case "XDG_RUNTIME_DIR":
					return "/run/user/1000", true
				}
				return "", false
			},
			ReadFile: func(p string) ([]byte, error) {
				if p == "/home/demo/.config/user-dirs.dirs" {
					return xdgFile, nil
				}
				return nil, os.ErrNotExist
			},
		},
	}
	if g, err := lin.ConfigDir(); err != nil || g != "/home/demo/.config" {
		t.Fatalf("linux relative XDG_CONFIG_HOME should fall back, got (%q, %v)", g, err)
	}
	if g, err := lin.AudioDir(); err != nil || g != "/home/demo/Audio" {
		t.Fatalf("linux AudioDir = (%q, %v)", g, err)
	}
	if _, err := lin.DocumentDir(); err != ErrUnknownPath {
		t.Fatalf("linux disabled $HOME/ DocumentDir = %v, want ErrUnknownPath", err)
	}
	if g, err := lin.PictureDir(); err != nil || g != "/srv/pics" {
		t.Fatalf("linux PictureDir = (%q, %v)", g, err)
	}
	if g, err := lin.DownloadDir(); err != nil || g != "/home/demo/My Downloads" {
		t.Fatalf("linux DownloadDir unescape = (%q, %v)", g, err)
	}
	if g, err := lin.RuntimeDir(); err != nil || g != "/run/user/1000" {
		t.Fatalf("linux RuntimeDir = (%q, %v)", g, err)
	}
	if g, err := lin.FontDir(); err != nil || g != "/home/demo/.local/share/fonts" {
		t.Fatalf("linux FontDir = (%q, %v)", g, err)
	}

	// Windows known folders (synthetic OSEnv on non-Windows)
	win := &PathResolver{
		Identifier: "com.example.win",
		Env: OSEnv{
			GOOS: "windows",
			KnownFolder: func(id [16]byte) (string, bool) {
				switch id {
				case FolderIDProfile:
					return `C:\Users\Demo`, true
				case FolderIDRoamingAppData:
					return `C:\Users\Demo\AppData\Roaming`, true
				case FolderIDLocalAppData:
					return `C:\Users\Demo\AppData\Local`, true
				case FolderIDTemplates:
					return `C:\Users\Demo\AppData\Roaming\Microsoft\Windows\Templates`, true
				}
				return "", false
			},
		},
	}
	if g, err := win.CacheDir(); err != nil || g != `C:\Users\Demo\AppData\Local` {
		t.Fatalf("win CacheDir = (%q, %v)", g, err)
	}
	if g, err := win.ConfigDir(); err != nil || g != `C:\Users\Demo\AppData\Roaming` {
		t.Fatalf("win ConfigDir = (%q, %v)", g, err)
	}
	if g, err := win.AppLogDir(); err != nil || g != `C:\Users\Demo\AppData\Local\com.example.win\logs` {
		t.Fatalf("win AppLogDir = (%q, %v)", g, err)
	}
	if _, err := win.FontDir(); err != ErrUnknownPath {
		t.Fatalf("win FontDir = %v, want ErrUnknownPath", err)
	}
	if _, err := win.ExecutableDir(); err != ErrUnknownPath {
		t.Fatalf("win ExecutableDir = %v, want ErrUnknownPath", err)
	}
	// Windows root-relative and drive-relative overrides rejected.
	for _, bad := range []string{`\my-app`, `C:my-app`} {
		b := bad
		win.Override = &AppDirectoriesOverride{Root: &b}
		if _, err := win.AppDataDir(); err == nil || !strings.Contains(err.Error(), "root-relative and drive-relative") {
			t.Fatalf("win override %q err = %v", bad, err)
		}
	}
}

func TestResourceDirFromAndBundleParent(t *testing.T) {
	if g, err := ResourceDirFrom("/opt/target/debug/app", "MyApp", "", "linux", func(string) bool { return true }, nil); err != nil || g != "/opt/target/debug" {
		t.Fatalf("linux cargo dir = (%q, %v)", g, err)
	}
	if g, err := ResourceDirFrom("/usr/bin/app", "MyApp", "", "linux", func(string) bool { return false }, func(string) (string, error) { return "", os.ErrNotExist }); err != nil || g != "/usr/lib/MyApp" {
		t.Fatalf("linux deb/rpm = (%q, %v)", g, err)
	}
	if g, err := ResourceDirFrom("/tmp/.mount_x/usr/bin/app", "MyApp", "/tmp/.mount_x", "linux", func(string) bool { return false }, func(string) (string, error) { return "", os.ErrNotExist }); err != nil || g != "/tmp/.mount_x/usr/lib/MyApp" {
		t.Fatalf("linux AppImage = (%q, %v)", g, err)
	}
	if g, err := ResourceDirFrom(`C:\Apps\app.exe`, "MyApp", "", "windows", nil, nil); err != nil || g != `C:\Apps` {
		t.Fatalf("windows = (%q, %v)", g, err)
	}
	if g, err := ResourceDirFrom("anything", "MyApp", "", "android", nil, nil); err != nil || g != "asset://localhost/" {
		t.Fatalf("android = (%q, %v)", g, err)
	}
	if p, ok := MacOSBundleParent("/Applications/My App.app/Contents/MacOS"); !ok || p != "/Applications" {
		t.Fatalf("MacOSBundleParent = (%q, %v)", p, ok)
	}
	if _, ok := MacOSBundleParent("/Applications/MyApp/Contents/MacOS"); ok {
		t.Fatal("non-.app must return false")
	}
	if js := InitScript("windows"); !strings.Contains(js, `sep: "\\"`) || !strings.Contains(js, `delimiter: ";"`) {
		t.Fatalf("unexpected windows init script: %s", js)
	}
}

func TestPathPluginMatchesRustOracle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("recordings.json was generated on macOS POSIX rules")
	}
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "recordings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		PathNormalize []struct{ Input, Output string } `json:"path_normalize"`
		PathJoin      []struct {
			Inputs []string
			Output string
		} `json:"path_join"`
		PathDirname []struct {
			Input  string
			Output *string
		} `json:"path_dirname"`
		PathExtname []struct {
			Input  string
			Output *string
		} `json:"path_extname"`
		PathBasename []struct {
			Input  string
			Ext    *string
			Output *string
		} `json:"path_basename"`
		PathIsAbsolute []struct {
			Input  string
			Output bool
		} `json:"path_is_absolute"`
		PathResolveSample []struct {
			Inputs []string
			Output string
		} `json:"path_resolve_sample"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	for _, tc := range rec.PathNormalize {
		if got := NormalizeForOS(tc.Input, "darwin"); got != tc.Output {
			t.Errorf("Normalize(%q) = %q, want %q", tc.Input, got, tc.Output)
		}
	}
	for _, tc := range rec.PathJoin {
		if got := JoinForOS(tc.Inputs, "darwin"); got != tc.Output {
			t.Errorf("Join(%v) = %q, want %q", tc.Inputs, got, tc.Output)
		}
	}
	for _, tc := range rec.PathDirname {
		got, err := DirnameForOS(tc.Input, "darwin")
		if tc.Output == nil {
			if err != ErrNoParent {
				t.Errorf("Dirname(%q) = (%q, %v), want ErrNoParent", tc.Input, got, err)
			}
		} else if err != nil || got != *tc.Output {
			t.Errorf("Dirname(%q) = (%q, %v), want %q", tc.Input, got, err, *tc.Output)
		}
	}
	r := &PathResolver{Env: OSEnv{GOOS: "darwin"}}
	for _, tc := range rec.PathExtname {
		got, err := Extname(r, tc.Input)
		if tc.Output == nil {
			if err != ErrNoExtension {
				t.Errorf("Extname(%q) = (%q, %v), want ErrNoExtension", tc.Input, got, err)
			}
		} else if err != nil || got != *tc.Output {
			t.Errorf("Extname(%q) = (%q, %v), want %q", tc.Input, got, err, *tc.Output)
		}
	}
	for _, tc := range rec.PathBasename {
		got, err := Basename(r, tc.Input, tc.Ext)
		if tc.Output == nil {
			if err != ErrNoBasename {
				t.Errorf("Basename(%q, %v) = (%q, %v), want ErrNoBasename", tc.Input, tc.Ext, got, err)
			}
		} else if err != nil || got != *tc.Output {
			t.Errorf("Basename(%q, %v) = (%q, %v), want %q", tc.Input, tc.Ext, got, err, *tc.Output)
		}
	}
	for _, tc := range rec.PathIsAbsolute {
		if got := IsAbsoluteForOS(tc.Input, "darwin"); got != tc.Output {
			t.Errorf("IsAbsolute(%q) = %v, want %v", tc.Input, got, tc.Output)
		}
	}
	for _, tc := range rec.PathResolveSample {
		if got := ResolveFrom("/fake-cwd", tc.Inputs, "darwin"); got != tc.Output {
			t.Errorf("ResolveFrom(%v) = %q, want %q", tc.Inputs, got, tc.Output)
		}
	}
}
