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
		got, ok := BaseDirectoryFromVariable(tc.v, "linux")
		if !ok || got != tc.dir {
			t.Errorf("FromVariable(%q) = (%v, %v), want (%v, true)", tc.v, got, ok, tc.dir)
		}
	}
	if _, ok := BaseDirectoryFromVariable("$NOPE", "linux"); ok {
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

func TestPR205ReviewFixesAndCoverage(t *testing.T) {
	// 1. SafePathBuf.String, MarshalJSON, FileName, ResolveDirectory, Resolve, IsAbsolute.
	sp, err := NewSafePathBuf("sub/file.txt")
	if err != nil || sp.String() != "sub/file.txt" {
		t.Fatalf("SafePathBuf.String = (%q, %v)", sp.String(), err)
	}
	if b, err := json.Marshal(sp); err != nil || string(b) != `"sub/file.txt"` {
		t.Fatalf("SafePathBuf.MarshalJSON = (%s, %v)", b, err)
	}
	if _, err := Resolve([]string{"."}); err != nil {
		t.Fatalf("Resolve(.) = %v", err)
	}
	if got := IsAbsoluteForOS("/abs", "linux"); !got {
		t.Fatal("IsAbsoluteForOS(/abs, linux) = false")
	}
	if got := IsAbsoluteForOS("rel", "linux"); got {
		t.Fatal("IsAbsoluteForOS(rel, linux) = true")
	}
	// Preserve raw separators in dirname (review smaller point).
	if got, err := DirnameForOS("C:/a//a/é", "linux"); err != nil || got != "C:/a//a" {
		t.Fatalf("DirnameForOS(C:/a//a/é, linux) = (%q, %v), want C:/a//a", got, err)
	}

	// 2. HOME missing falls back via LookupUserHome / os/user.LookupId.
	t.Setenv("HOME", "")
	rNoHome := &PathResolver{
		Identifier: "com.example.nohome",
		Env: OSEnv{
			GOOS:   runtime.GOOS,
			Getenv: os.LookupEnv,
		},
	}
	if runtime.GOOS != "windows" {
		h, err := rNoHome.HomeDir()
		if err != nil || h == "" {
			t.Fatalf("expected non-empty HOME fallback via os/user.LookupId, got (%q, %v)", h, err)
		}
	}
	rStubHome := &PathResolver{
		Identifier: "com.example.stub",
		Env: OSEnv{
			GOOS:           "linux",
			Getenv:         func(string) (string, bool) { return "", false },
			LookupUserHome: func() (string, bool) { return "/home/lookup", true },
		},
	}
	if h, err := rStubHome.HomeDir(); err != nil || h != "/home/lookup" {
		t.Fatalf("LookupUserHome = (%q, %v)", h, err)
	}

	// 3. macOS TempDir without TMPDIR returns user temp dir (/var/folders/...), not /tmp.
	if runtime.GOOS == "darwin" {
		t.Setenv("TMPDIR", "")
		macTmp := NewPathResolver("com.example.tmp", "Tmp")
		td, err := macTmp.TempDir()
		if err != nil || td == "" || td == "/tmp" || !strings.HasPrefix(td, "/var/folders/") {
			t.Fatalf("macOS TempDir without TMPDIR = (%q, %v), want /var/folders/...", td, err)
		}
	}

	// 4. AppImage relative override uses $APPIMAGE parent dir (not /tmp/.mount_...).
	relData := "data"
	appImg := &PathResolver{
		Identifier:  "com.example.ai",
		ProductName: "AI",
		Override:    &AppDirectoriesOverride{Directories: &AppDirectoryOverrides{Data: &relData}},
		Env: OSEnv{
			GOOS: "linux",
			Getenv: func(k string) (string, bool) {
				switch k {
				case "APPIMAGE":
					return "/home/u/App.AppImage", true
				case "APPDIR":
					return "/tmp/.mount_Appx", true
				}
				return "", false
			},
			CurrentBinary: func() (string, error) { return "/tmp/.mount_Appx/usr/bin/app", nil },
			TempDir:       func() string { return "/tmp" },
		},
	}
	if got, err := appImg.AppBinaryDir(); err != nil || got != "/home/u" {
		t.Fatalf("AppImage AppBinaryDir = (%q, %v), want /home/u", got, err)
	}
	if got, err := appImg.AppDataDir(); err != nil || got != "/home/u/data" {
		t.Fatalf("AppImage relative AppDataDir = (%q, %v), want /home/u/data", got, err)
	}

	// 5. Cover remaining ledger unit rows + kill all surviving mutations:
	//    - $APPLOG rejected as override
	//    - relative override rejected on iOS
	//    - root override log subdirectory is "logs" (not "log")
	//    - single directory overrides (AppConfigDir, AppLogDir)
	//    - .cargo-lock required for Cargo output dir detection
	//    - RuntimeDir does NOT fall back to HOME
	//    - XDG_PUBLICSHARE, macOS Movies, MacOSBundleParent non-.app
	//    - Resolve("", dir) adds trailing separator
	//    - ResolveDirectory, FileName, LocalDataDir, PictureDir, TemplateDir, TempDir
	badLog := "$APPLOG/x"
	lin := &PathResolver{
		Identifier: "com.example.lin",
		Override:   &AppDirectoriesOverride{Root: &badLog},
		Env: OSEnv{
			GOOS: "linux",
			Getenv: func(k string) (string, bool) {
				if k == "HOME" {
					return "/home/u", true
				}
				return "", false
			},
			ReadFile: func(p string) ([]byte, error) {
				if p == "/home/u/.config/user-dirs.dirs" {
					return []byte("XDG_PUBLICSHARE_DIR=\"$HOME/Shared\"\nXDG_PICTURES_DIR=\"$HOME/Pics\"\nXDG_TEMPLATES_DIR=\"$HOME/Tmpl\"\nXDG_VIDEOS_DIR=\"$HOME/Vids\"\nXDG_DESKTOP_DIR=\"$HOME/Desk\"\n"), nil
				}
				return nil, os.ErrNotExist
			},
			CurrentBinary: func() (string, error) { return "/opt/bin/app", nil },
			TempDir:       func() string { return "/tmp" },
		},
	}
	if _, err := lin.AppLogDir(); err == nil || !strings.Contains(err.Error(), "refers to an app directory") {
		t.Fatalf("expected $APPLOG override rejection, got %v", err)
	}
	if _, err := lin.RuntimeDir(); err != ErrUnknownPath {
		t.Fatalf("RuntimeDir without XDG_RUNTIME_DIR must return ErrUnknownPath (not HOME), got %v", err)
	}
	if g, err := lin.PublicDir(); err != nil || g != "/home/u/Shared" {
		t.Fatalf("linux PublicDir (XDG_PUBLICSHARE) = (%q, %v)", g, err)
	}
	if g, err := lin.PictureDir(); err != nil || g != "/home/u/Pics" {
		t.Fatalf("linux PictureDir = (%q, %v)", g, err)
	}
	if g, err := lin.TemplateDir(); err != nil || g != "/home/u/Tmpl" {
		t.Fatalf("linux TemplateDir = (%q, %v)", g, err)
	}
	if g, err := lin.LocalDataDir(); err != nil || g != "/home/u/.local/share" {
		t.Fatalf("linux LocalDataDir = (%q, %v)", g, err)
	}
	if g, err := lin.DesktopDir(); err != nil || g != "/home/u/Desk" {
		t.Fatalf("linux DesktopDir = (%q, %v)", g, err)
	}
	if g, err := lin.TempDir(); err != nil || g != "/tmp" {
		t.Fatalf("linux TempDir = (%q, %v)", g, err)
	}
	if fn, ok := lin.FileName("/a/b/c.txt"); !ok || fn != "c.txt" {
		t.Fatalf("FileName = (%q, %v)", fn, ok)
	}
	// Root override log subdir is "logs".
	rootDir := "/custom"
	lin.Override = &AppDirectoriesOverride{Root: &rootDir}
	if g, err := lin.AppLogDir(); err != nil || g != "/custom/logs" {
		t.Fatalf("AppLogDir root override = (%q, %v), want /custom/logs", g, err)
	}
	if g, err := lin.AppConfigDir(); err != nil || g != "/custom" {
		t.Fatalf("AppConfigDir root override = (%q, %v), want /custom", g, err)
	}
	// Single directory override for logs.
	lin.Override = &AppDirectoriesOverride{Directories: &AppDirectoryOverrides{Log: &relData}}
	if g, err := lin.AppLogDir(); err != nil || g != "/opt/bin/data" {
		t.Fatalf("AppLogDir dir override = (%q, %v), want /opt/bin/data", g, err)
	}
	lin.Override = nil
	// Default AppLogDir ends in /logs.
	if g, err := lin.AppLogDir(); err != nil || g != "/home/u/.local/share/com.example.lin/logs" {
		t.Fatalf("default linux AppLogDir = (%q, %v)", g, err)
	}
	if g, err := lin.AppLocalDataDir(); err != nil || g != "/home/u/.local/share/com.example.lin" {
		t.Fatalf("linux AppLocalDataDir = (%q, %v)", g, err)
	}
	// Resolve("", dir) adds trailing separator.
	if g, err := lin.Resolve("", BaseDirectoryData); err != nil || g != "/home/u/.local/share/" {
		t.Fatalf("Resolve(\"\", Data) = (%q, %v), want trailing slash", g, err)
	}
	relSub := "sub/file.txt"
	if g, err := ResolveDirectory(lin, BaseDirectoryData, &relSub); err != nil || g != "/home/u/.local/share/sub/file.txt" {
		t.Fatalf("ResolveDirectory = (%q, %v)", g, err)
	}
	if g, err := ResolveDirectory(lin, BaseDirectoryData, nil); err != nil || g != "/home/u/.local/share" {
		t.Fatalf("ResolveDirectory(nil) = (%q, %v)", g, err)
	}
	// Relative override rejected on iOS.
	relOvr := "data"
	ios := &PathResolver{
		Identifier: "com.example.ios",
		Override:   &AppDirectoriesOverride{Root: &relOvr},
		Env:        OSEnv{GOOS: "ios"},
	}
	if _, err := ios.AppDataDir(); err == nil || !strings.Contains(err.Error(), "not supported on Android and iOS") {
		t.Fatalf("expected iOS relative override rejection, got %v", err)
	}
	// macOS VideoDir resolves to Movies.
	mac := &PathResolver{
		Identifier: "com.example.mac",
		Env: OSEnv{
			GOOS:   "darwin",
			Getenv: func(k string) (string, bool) { return "/Users/demo", k == "HOME" },
		},
	}
	if g, err := mac.VideoDir(); err != nil || g != "/Users/demo/Movies" {
		t.Fatalf("mac VideoDir = (%q, %v), want /Users/demo/Movies", g, err)
	}
	// .cargo-lock is required when isCargoOutDir is nil.
	tmpTarget := filepath.Join(t.TempDir(), "target", "debug")
	if err := os.MkdirAll(tmpTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	testOS := "linux"
	if runtime.GOOS == "windows" {
		// On Windows, t.TempDir() uses backslashes; test Linux rules via Unix path or check .cargo-lock with real dir.
		testOS = "linux"
		if err := os.WriteFile(filepath.Join(tmpTarget, ".cargo-lock"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		noLockRes, err := ResourceDirFrom("/opt/target/debug/app", "MyApp", "", testOS, nil, func(string) (string, error) { return "", os.ErrNotExist })
		if err != nil || noLockRes != "/usr/lib/MyApp" {
			t.Fatalf("without .cargo-lock must NOT treat as cargo out dir, got (%q, %v)", noLockRes, err)
		}
	} else {
		noLockRes, err := ResourceDirFrom(filepath.Join(tmpTarget, "app"), "MyApp", "", testOS, nil, func(string) (string, error) { return "", os.ErrNotExist })
		if err != nil || noLockRes != "/usr/lib/MyApp" {
			t.Fatalf("without .cargo-lock must NOT treat as cargo out dir, got (%q, %v)", noLockRes, err)
		}
		if err := os.WriteFile(filepath.Join(tmpTarget, ".cargo-lock"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		withLockRes, err := ResourceDirFrom(filepath.Join(tmpTarget, "app"), "MyApp", "", testOS, nil, nil)
		if err != nil || withLockRes != tmpTarget {
			t.Fatalf("with .cargo-lock expected %q, got (%q, %v)", tmpTarget, withLockRes, err)
		}
	}
	// Check FolderIDLocalAppData GUID matches F1B32785-6FBA-4FCF-9D55-7B8E7F157091.
	wantLocal := [16]byte{0x85, 0x27, 0xb3, 0xf1, 0xba, 0x6f, 0xcf, 0x4f, 0x9d, 0x55, 0x7b, 0x8e, 0x7f, 0x15, 0x70, 0x91}
	if FolderIDLocalAppData != wantLocal {
		t.Fatalf("FolderIDLocalAppData mismatch: got %x want %x", FolderIDLocalAppData, wantLocal)
	}
}

func TestRustPathIntegrationPoints1To3(t *testing.T) {
	// Point 1: Windows SafePathBuf rejects backslash parent traversal.
	for _, bad := range []string{`..\secret`, `a\..\b`, `../secret`} {
		if _, err := NewSafePathBufForOS(bad, "windows"); err != ErrPathTraverse {
			t.Errorf("NewSafePathBufForOS(%q, windows) = %v, want ErrPathTraverse", bad, err)
		}
	}
	if _, err := NewSafePathBufForOS(`..\secret`, "linux"); err != nil {
		t.Errorf("NewSafePathBufForOS(..\\secret, linux) unexpected err = %v", err)
	}

	// Point 2: Windows UNC, device namespace, and VerbatimUNC prefixes.
	if got := NormalizeForOS(`\\server\share\app`, "windows"); got != `\\server\share\app` {
		t.Errorf("Normalize UNC = %q, want \\\\server\\share\\app", got)
	}
	if got := JoinForOS([]string{`\\server\share\app`, `f.txt`}, "windows"); got != `\\server\share\app\f.txt` {
		t.Errorf("Join UNC = %q, want \\\\server\\share\\app\\f.txt", got)
	}
	if got := ResolveFrom(`C:\cwd`, []string{`\\server\share\app`, `f.txt`}, "windows"); got != `\\server\share\app\f.txt` {
		t.Errorf("Resolve UNC = %q, want \\\\server\\share\\app\\f.txt", got)
	}
	for _, abs := range []string{`\\server\share\app`, `\\.\pipe\foo`, `\\?\UNC\server\share\app`} {
		if !IsAbsoluteForOS(abs, "windows") {
			t.Errorf("IsAbsoluteForOS(%q, windows) = false, want true", abs)
		}
	}
	uncRoot := `\\server\profiles\app`
	winUNC := &PathResolver{
		Identifier: "com.example.unc",
		Override:   &AppDirectoriesOverride{Root: &uncRoot},
		Env:        OSEnv{GOOS: "windows"},
	}
	if got, err := winUNC.AppDataDir(); err != nil || got != `\\server\profiles\app` {
		t.Errorf("UNC override AppDataDir = (%q, %v), want \\\\server\\profiles\\app", got, err)
	}

	// Point 3: dunce preserves verbatim prefix for reserved DOS names and keeps '/' literal.
	if got := dunceSimplified(`\\?\C:\x\con`, "windows"); got != `\\?\C:\x\con` {
		t.Errorf("dunceSimplified(\\\\?\\C:\\x\\con) = %q, want verbatim", got)
	}
	if got := NormalizeForOS(`\\?\C:\x\con`, "windows"); got != `\\?\C:\x\con` {
		t.Errorf("Normalize(\\\\?\\C:\\x\\con) = %q, want verbatim", got)
	}
	if fn, ok := rustFileName(`\\?\C:\x\a/b`, "windows"); !ok || fn != "a/b" {
		t.Errorf("verbatim FileName(\\\\?\\C:\\x\\a/b) = (%q, %v), want (\"a/b\", true)", fn, ok)
	}
}

func TestResolveExternalBin(t *testing.T) {
	for _, tc := range []struct {
		os, exe, name, want string
		cargo               bool
	}{
		{"linux", "/usr/bin/desk", "worker.exe", "/usr/bin/worker", false},
		{"linux", "/usr/bin/desk", "worker.EXE", "/usr/bin/worker.EXE", false},
		{"linux", "/usr/bin/desk", "./bin//작업.1.exe/", "/usr/bin/./bin//작업.1", false},
		{"linux", "/usr/bin/desk", "../worker", "/usr/bin/../worker", false},
		{"linux", "/usr/bin/desk", "/opt/w.exe", "/opt/w", false},
		{"linux", "/usr/bin/desk", ".exe", "/usr/bin/.exe", false},
		{"linux", "/usr/bin/desk", "", "/usr/bin/", false},
		{"linux", "/target/debug/deps/test", "task", "/target/debug/task", true},
		{"linux", "/target/debug/deps/test", "task", "/target/debug/deps/task", false},
		{"linux", "/opt/app/deps/test", "task", "/opt/app/deps/task", true},
		{"darwin", "/target/arm/profile/deps/test", "task", "/target/arm/profile/task", true},
		{"darwin", "/Desk.app/Contents/MacOS/Desk", "helper", "/Desk.app/Contents/MacOS/helper", false},
		{"android", "/target/debug/deps/test", "task", "/target/debug/deps/task", true},
		{"windows", `C:\App\app.exe`, "worker", `C:\App\worker.exe`, false},
		{"windows", `C:\App\app.exe`, "worker.exe", `C:\App\worker.exe`, false},
		{"windows", `C:\App\app.exe`, "worker.EXE", `C:\App\worker.EXE.exe`, false},
		{"windows", `C:\App\app.exe`, "worker.", `C:\App\worker..exe`, false},
		{"windows", `C:\App\app.exe`, `D:\bin\job.1`, `D:\bin\job.1.exe`, false},
		{"windows", `\\?\C:\App\app.exe`, "worker", `C:\App\worker.exe`, false},
		{"windows", `C:\target\win\debug\deps\a.exe`, "task", `C:\target\win\debug\task.exe`, true},
	} {
		r := &PathResolver{Env: OSEnv{GOOS: tc.os, CurrentBinary: func() (string, error) { return tc.exe, nil }, IsCargoOutDir: func(string) bool { return tc.cargo }}}
		if got, err := ResolveExternalBin(r, tc.name); err != nil || got != tc.want {
			t.Errorf("%s %q %q = %q, %v, want %q", tc.os, tc.exe, tc.name, got, err, tc.want)
		}
	}
	for _, err := range []error{os.ErrNotExist, nil} {
		r := &PathResolver{Env: OSEnv{GOOS: "linux", CurrentBinary: func() (string, error) { return "/", err }}}
		if _, got := ResolveExternalBin(r, "worker"); got != ErrUnknownPath {
			t.Errorf("no executable directory: %v", got)
		}
	}
}
