// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/init.rs (tests), plus:
//   - byte-for-byte parity tests against real Rust fixtures in testdata/fixtures
//   - determinism tests
//   - re-init edit preservation tests mirroring android/project.rs and ios/project.rs

package mobile

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	cmapple "github.com/choism4/gouri/internal/port/cargomobile2/apple"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	cmos "github.com/choism4/gouri/internal/port/cargomobile2/os"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/heck"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/templates"
)

// nativeAbs converts a slash-rooted test path such as "/work/app" into an
// OS-absolute path ("C:\work\app" on Windows, "/work/app" on Unix) so tests run
// on Windows CI without skipping.
func nativeAbs(unixAbs string) string {
	if runtime.GOOS == "windows" {
		return `C:` + strings.ReplaceAll(unixAbs, "/", `\`)
	}
	return unixAbs
}

func embeddedSub(t *testing.T, sub string) fs.FS {
	t.Helper()
	fsys, err := fs.Sub(templates.Mobile, sub)
	if err != nil {
		t.Fatal(err)
	}
	return fsys
}

func TestShellEscapeWords(t *testing.T) {
	// Carried over from tauri-cli 2.12.6 src/mobile/init.rs::tests::shell_escape_words.
	cases := []struct {
		in   string
		want string
	}{
		{"cargo", "cargo"},
		{"xcode-script", "xcode-script"},
		{"/opt/app/node_modules/.bin/tauri", "/opt/app/node_modules/.bin/tauri"},
		{"/opt/app/My Projects/tauri", "'/opt/app/My Projects/tauri'"},
		{"it's $HOME", `'it'\''s $HOME'`},
		{"", "''"},
	}
	for _, tc := range cases {
		if got := ShellEscape(tc.in); got != tc.want {
			t.Errorf("ShellEscape(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestResolveBinaryAndArgs(t *testing.T) {
	noEnv := func(string) (string, bool) { return "", false }

	bin, args, argsStr := ResolveBinaryAndArgs(TargetAndroid, nil, noEnv, false)
	if bin != "cargo" || strings.Join(args, " ") != "tauri android android-studio-script" || argsStr != "tauri android android-studio-script" {
		t.Errorf("empty args: %q %v %q", bin, args, argsStr)
	}

	bin, args, _ = ResolveBinaryAndArgs(TargetIos, []string{"/bin/node"}, func(k string) (string, bool) {
		if k == "PNPM_PACKAGE_NAME" {
			return "my-pkg", true
		}
		return "", false
	}, false)
	if bin != "pnpm" || strings.Join(args, " ") != "tauri ios xcode-script" {
		t.Errorf("pnpm pkg: %q %v", bin, args)
	}

	// Upstream regex `(nodejs|node)\-?([1-9]*)*$` matches node22 but not node20 (digit 0 excluded).
	bin, args, _ = ResolveBinaryAndArgs(TargetIos, []string{"/bin/node22"}, func(k string) (string, bool) {
		if k == "NODE_PATH" {
			return "/cache/pnpm/dlx/abc/node_modules", true
		}
		return "", false
	}, false)
	if bin != "pnpm" || strings.Join(args, " ") != "dlx @tauri-apps/cli ios xcode-script" {
		t.Errorf("pnpm dlx: %q %v", bin, args)
	}
	bin, _, _ = ResolveBinaryAndArgs(TargetIos, []string{"/bin/node20"}, func(k string) (string, bool) {
		if k == "NODE_PATH" {
			return "/cache/pnpm/dlx/abc/node_modules", true
		}
		return "", false
	}, false)
	if bin != "/bin/node20" {
		t.Errorf("upstream quirk: node20 should not match [1-9]*, got %q", bin)
	}

	bin, args, _ = ResolveBinaryAndArgs(TargetAndroid, []string{"/bin/nodejs"}, func(k string) (string, bool) {
		if k == "npm_config_user_agent" {
			return "pnpm/11.0.0 npm/? node/v22", true
		}
		return "", false
	}, false)
	if bin != "pnpm" || strings.Join(args, " ") != "tauri android android-studio-script" {
		t.Errorf("pnpm run: %q %v", bin, args)
	}

	bin, args, _ = ResolveBinaryAndArgs(TargetAndroid, []string{"/bin/node"}, func(k string) (string, bool) {
		if k == "npm_execpath" {
			return "/usr/lib/node_modules/npm/bin/npm-cli.js", true
		}
		return "", false
	}, false)
	if bin != "npm" || strings.Join(args, " ") != "run -- tauri android android-studio-script" {
		t.Errorf("npm: %q %v", bin, args)
	}

	bin, args, _ = ResolveBinaryAndArgs(TargetAndroid, []string{"/bin/node"}, func(k string) (string, bool) {
		if k == "npm_execpath" {
			return "/usr/lib/node_modules/npm/bin/npx-cli.js", true
		}
		return "", false
	}, false)
	if bin != "npx" || strings.Join(args, " ") != "tauri android android-studio-script" {
		t.Errorf("npx: %q %v", bin, args)
	}

	bin, args, _ = ResolveBinaryAndArgs(TargetIos, []string{"/usr/bin/deno"}, noEnv, false)
	if bin != "deno" || strings.Join(args, " ") != "task tauri ios xcode-script" {
		t.Errorf("deno: %q %v", bin, args)
	}

	bin, _, _ = ResolveBinaryAndArgs(TargetAndroid, []string{"/usr/bin/cargo-tauri.exe"}, noEnv, false)
	if bin != "cargo" {
		t.Errorf("cargo-tauri release: got %q, want cargo", bin)
	}

	bin, _, _ = ResolveBinaryAndArgs(TargetAndroid, []string{"/opt/mytool.cmd"}, noEnv, true)
	if bin != "/opt/mytool" {
		t.Errorf("windows ext strip: got %q, want /opt/mytool", bin)
	}
	// Negative pnpm dlx checks (must contain both "pnpm" and adjacent "dlx").
	if isPnpmDlxForOS(func(k string) (string, bool) {
		if k == "NODE_PATH" {
			return "/cache/pnpm/other/node_modules", true
		}
		return "", false
	}, "linux") {
		t.Error("pnpm without dlx should return false")
	}
	if isPnpmDlxForOS(func(k string) (string, bool) {
		if k == "NODE_PATH" {
			return "/cache/pnpm:dlx/node_modules", true
		}
		return "", false
	}, "linux") {
		t.Error("upstream does not split NODE_PATH on PathListSeparator; pnpm:dlx should return false")
	}
	if !isPnpmDlxForOS(func(k string) (string, bool) {
		if k == "NODE_PATH" {
			return `C:\cache\pnpm\dlx\node_modules`, true
		}
		return "", false
	}, "windows") {
		t.Error("windows pnpm\\dlx should return true")
	}
}

func TestHandlebarsHelpers(t *testing.T) {
	root := nativeAbs("/work/app")
	a, err := app.FromRaw(root, app.Raw{Name: "my-app", Identifier: "com.example.my_app"})
	if err != nil {
		t.Fatal(err)
	}
	h, m := NewHandlebars(a)
	m.Insert("items", []string{"a", "b"})
	m.Insert("text", `<a>&"'`+"`=x")
	m.Insert("kw", "com.in.object.app")
	m.Insert("rel", "sub/dir")
	m.Insert("abs", cmutil.PrefixPath(root, "sub/dir"))
	m.Insert("outside", nativeAbs("/other/dir"))

	cases := []struct {
		tmpl string
		want string
	}{
		{`{{html-escape text}}`, `&lt;a&gt;&amp;&quot;&#x27;&#x60;&#x3D;x`},
		{`{{join items}}`, `a, b`},
		{`{{quote-and-join items}}`, `"a", "b"`},
		{`{{quote-and-join-colon-prefix items}}`, `":a", ":b"`},
		{`{{snake-case app.name}}`, `my_app`},
		{`{{escape-kotlin-keyword kw}}`, "com.`in`.`object`.app"},
		{`{{prefix-path rel}}`, cmutil.PrefixPath(root, "sub/dir")},
		{`{{unprefix-path abs}}`, `sub/dir`},
	}
	for _, tc := range cases {
		got, err := h.RenderTemplate(tc.tmpl, m.Inner())
		if err != nil {
			t.Errorf("%s: unexpected err: %v", tc.tmpl, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.tmpl, got, tc.want)
		}
	}

	if _, err := h.RenderTemplate(`{{unprefix-path outside}}`, m.Inner()); err == nil {
		t.Error("expected unprefix-path outside app root to fail")
	}
	if _, err := h.RenderTemplate(`{{join text}}`, m.Inner()); err == nil {
		t.Error("expected join on non-array to fail")
	}
}

// --- Fixture parity helpers mirroring src/mobile/{android,ios}/project.rs ---
// These live only in init_test.go; full android/ios project generators are C2/C3.

func mapAndroidOutPath(rel, packagePath string) string {
	parts := strings.Split(rel, "/")
	if len(parts) >= 4 && (parts[0] == "app" || parts[0] == "buildSrc") && path.Ext(rel) == ".kt" && parts[1] == "src" && parts[2] == "main" {
		rest := parts[3:]
		parent := rest[:len(rest)-1]
		fileName := rest[len(rest)-1]
		joined := append([]string{parts[0], "src", "main"}, strings.Split(packagePath, "/")...)
		joined = append(joined, parent...)
		joined = append(joined, fileName)
		return strings.Join(joined, "/")
	}
	return rel
}

func mapIOSOutPath(rel, appName string) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		if strings.Contains(p, "{{app.name}}") {
			parts[i] = strings.ReplaceAll(p, "{{app.name}}", appName)
		}
	}
	return strings.Join(parts, "/")
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }
func u32Ptr(u uint32) *uint32 { return &u }

func renderAndroidToDir(t *testing.T, tmplFS fs.FS, outDir, rootDir, appName, stylized, idIn string, minSDK uint32, debugSuffix *string, binary string, buildArgs []string, meta cmandroid.Metadata) {
	t.Helper()
	libName := heck.ToSnekCase(appName)
	id := strings.ReplaceAll(idIn, "-", "_")
	a, err := app.FromRaw(rootDir, app.Raw{
		Name:         appName,
		LibName:      &libName,
		StylizedName: &stylized,
		Identifier:   id,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := cmandroid.FromRaw(a, &cmandroid.Raw{MinSDKVersion: u32Ptr(minSDK)})
	if err != nil {
		t.Fatal(err)
	}
	hbs, m := NewHandlebars(a)
	m.Insert("tauri-binary", binary)
	m.Insert("tauri-binary-args", buildArgs)
	escaped := make([]string, len(buildArgs))
	for i, arg := range buildArgs {
		escaped[i] = ShellEscape(arg)
	}
	m.Insert("tauri-binary-args-str", strings.Join(escaped, " "))
	m.Insert("android", cfg)
	if debugSuffix != nil {
		m.Insert("android-debug-application-id-suffix", *debugSuffix)
	}

	targets := cmandroid.All()
	abis := make([]string, len(targets))
	keys := make([]string, len(targets))
	archs := make([]string, len(targets))
	for i, tg := range targets {
		abis[i] = tg.ABI
		keys[i] = tg.Key
		archs[i] = tg.Arch
	}
	packNames := make([]string, len(meta.AssetPacks))
	for i, p := range meta.AssetPacks {
		packNames[i] = p.Name
	}

	m.Insert("root-dir-rel", cmos.ReplacePathSeparator(cmutil.RelativizePath(cfg.App().RootDir(), filepath.Join(cfg.ProjectDir(), cfg.App().NameSnake()))))
	m.Insert("root-dir", cfg.App().RootDir())
	m.Insert("abi-list", abis)
	m.Insert("target-list", keys)
	m.Insert("arch-list", archs)
	m.Insert("android-app-plugins", meta.AppPlugins)
	m.Insert("android-project-dependencies", meta.ProjectDependencies)
	m.Insert("android-app-dependencies", meta.AppDependencies)
	m.Insert("android-app-dependencies-platform", meta.AppDependenciesPlatform)
	m.Insert("has-code", len(meta.ProjectDependencies) > 0 || len(meta.AppDependencies) > 0 || len(meta.AppDependenciesPlatform) > 0)
	m.Insert("has-asset-packs", len(meta.AssetPacks) > 0)
	m.Insert("asset-packs", packNames)
	m.Insert("windows", false)

	packagePath := "java/" + strings.ReplaceAll(cfg.App().Identifier(), ".", "/")
	m.Insert("package-path", packagePath)

	createdDirs := map[string]struct{}{}
	err = helpers.RenderWithGenerator(hbs, m.Inner(), tmplFS, ".", outDir, func(rel string) (io.WriteCloser, error) {
		mapped := mapAndroidOutPath(rel, packagePath)
		full := filepath.Join(outDir, filepath.FromSlash(mapped))
		parent := filepath.Dir(full)
		if _, ok := createdDirs[parent]; !ok {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return nil, err
			}
			createdDirs[parent] = struct{}{}
		}
		mode := os.FileMode(0o644)
		if filepath.Base(full) == "gradlew" {
			mode = 0o755
		}
		// Match android/project.rs: BuildTask.kt is always overwritten; all other
		// existing files are left untouched.
		if filepath.Base(full) == "BuildTask.kt" {
			return os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
		}
		if _, err := os.Stat(full); err == nil {
			return nil, nil
		}
		return os.OpenFile(full, os.O_WRONLY|os.O_CREATE, mode)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func renderIOSToDir(t *testing.T, tmplFS fs.FS, outDir, rootDir, appName, stylized, idIn string, rawApple cmapplecfg.Raw, binary string, buildArgs []string, meta cmapplecfg.Metadata) {
	t.Helper()
	libName := heck.ToSnekCase(appName)
	id := strings.ReplaceAll(idIn, "_", "-")
	a, err := app.FromRaw(rootDir, app.Raw{
		Name:         appName,
		LibName:      &libName,
		StylizedName: &stylized,
		Identifier:   id,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := cmapplecfg.FromRaw(a, &rawApple)
	if err != nil {
		t.Fatal(err)
	}
	hbs, m := NewHandlebars(a)
	m.Insert("tauri-binary", binary)
	m.Insert("tauri-binary-args", buildArgs)
	escaped := make([]string, len(buildArgs))
	for i, arg := range buildArgs {
		escaped[i] = ShellEscape(arg)
	}
	m.Insert("tauri-binary-args-str", strings.Join(escaped, " "))
	m.Insert("apple", cfg)

	relPrefix := cmos.ReplacePathSeparator(cmutil.RelativizePath(cfg.App().RootDir(), cfg.ProjectDir()))
	m.Insert("lib-output-file-name", "libapp.a")
	m.Insert("file-groups", []string{path.Join(relPrefix, "src")})
	m.Insert("ios-frameworks", meta.IOS.Frameworks)
	m.Insert("ios-valid-archs", []string{"arm64"})
	m.Insert("ios-vendor-frameworks", meta.IOS.VendorFrameworks)
	m.Insert("ios-vendor-sdks", meta.IOS.VendorSDKs)
	m.Insert("macos-frameworks", meta.MacOS.Frameworks)
	m.Insert("macos-vendor-frameworks", meta.MacOS.VendorFrameworks)
	m.Insert("macos-vendor-sdks", meta.MacOS.VendorFrameworks)
	m.Insert("asset-catalogs", meta.IOS.AssetCatalogs)
	m.Insert("ios-pods", meta.IOS.Pods)
	m.Insert("macos-pods", meta.MacOS.Pods)
	m.Insert("ios-additional-targets", meta.IOS.AdditionalTargets)
	m.Insert("macos-additional-targets", meta.MacOS.AdditionalTargets)
	m.Insert("ios-pre-build-scripts", meta.IOS.PreBuildScripts)
	m.Insert("ios-post-compile-scripts", meta.IOS.PostCompileScripts)
	m.Insert("ios-post-build-scripts", meta.IOS.PostBuildScripts)
	m.Insert("macos-pre-build-scripts", meta.MacOS.PreBuildScripts)
	m.Insert("macos-post-compile-scripts", meta.MacOS.PostCompileScripts)
	m.Insert("macos-post-build-scripts", meta.MacOS.PostBuildScripts)
	m.Insert("ios-command-line-arguments", meta.IOS.CommandLineArguments)
	m.Insert("macos-command-line-arguments", meta.MacOS.CommandLineArguments)

	createdDirs := map[string]struct{}{}
	err = helpers.RenderWithGenerator(hbs, m.Inner(), tmplFS, ".", outDir, func(rel string) (io.WriteCloser, error) {
		mapped := mapIOSOutPath(rel, cfg.App().Name())
		full := filepath.Join(outDir, filepath.FromSlash(mapped))
		parent := filepath.Dir(full)
		if _, ok := createdDirs[parent]; !ok {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return nil, err
			}
			createdDirs[parent] = struct{}{}
		}
		// Match ios/project.rs: existing files are never overwritten.
		if _, err := os.Stat(full); err == nil {
			return nil, nil
		}
		return os.OpenFile(full, os.O_WRONLY|os.O_CREATE, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = cmapple.All()
}

func compareTreesByteForByte(t *testing.T, fixtureDir, renderedDir string, skipBinary bool) {
	t.Helper()
	expected := map[string][]byte{}
	if err := filepath.WalkDir(fixtureDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(fixtureDir, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		expected[filepath.ToSlash(rel)] = data
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	gotFiles := map[string][]byte{}
	if err := filepath.WalkDir(renderedDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(renderedDir, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if skipBinary && !utf8.Valid(data) {
			return nil // binary templates verified separately
		}
		gotFiles[filepath.ToSlash(rel)] = data
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	for rel, want := range expected {
		got, ok := gotFiles[rel]
		if !ok {
			t.Errorf("missing rendered file: %s", rel)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("file mismatch: %s\n--- GOT (%d bytes) ---\n%s\n--- WANT (%d bytes) ---\n%s", rel, len(got), string(got), len(want), string(want))
		}
	}
	for rel := range gotFiles {
		if _, ok := expected[rel]; !ok {
			t.Errorf("unexpected extra rendered text file: %s", rel)
		}
	}
}

func TestByteForByteMatchesUpstreamFixtures(t *testing.T) {
	fixturesRoot := filepath.Join("..", "testdata", "fixtures")
	androidFS := embeddedSub(t, "mobile/android")
	iosFS := embeddedSub(t, "mobile/ios")

	t.Run("android-basic", func(t *testing.T) {
		out := t.TempDir()
		renderAndroidToDir(t, androidFS, out, nativeAbs("/work/my-app/src-tauri"), "my-app", "My App", "com.example.my-app", 24, nil, "cargo", []string{"tauri", "android", "android-studio-script"}, cmandroid.DefaultMetadata())
		compareTreesByteForByte(t, filepath.Join(fixturesRoot, "android-basic"), out, true)
	})

	t.Run("android-nonascii-and-plugins", func(t *testing.T) {
		out := t.TempDir()
		meta := cmandroid.Metadata{
			Supported:               true,
			AppPlugins:              []string{"com.example.plugin"},
			ProjectDependencies:     []string{"com.example:gradle-plugin:1.0.0"},
			AppDependencies:         []string{"com.example:lib:2.0.0"},
			AppDependenciesPlatform: []string{"com.example:bom:3.0.0"},
			AssetPacks:              []cmandroid.AssetPackInfo{{Name: "pack_one", DeliveryType: "install-time"}},
		}
		renderAndroidToDir(t, androidFS, out, nativeAbs("/work/sample app/src-tauri"), "DemoApp", `こんにちは & <My> "App's" = `+"`x`", "com.in.object.val.demo-app", 26, strPtr(".debug"), "pnpm", []string{"tauri", "android", "android-studio-script"}, meta)
		compareTreesByteForByte(t, filepath.Join(fixturesRoot, "android-nonascii-and-plugins"), out, true)
	})

	t.Run("ios-basic", func(t *testing.T) {
		out := t.TempDir()
		renderIOSToDir(t, iosFS, out, nativeAbs("/work/my-app/src-tauri"), "my-app", "My App", "com.example.my_app", cmapplecfg.Raw{
			DevelopmentTeam: strPtr("ABCDE12345"),
		}, "cargo", []string{"tauri", "ios", "xcode-script"}, cmapplecfg.DefaultMetadata())
		compareTreesByteForByte(t, filepath.Join(fixturesRoot, "ios-basic"), out, true)
	})

	t.Run("ios-full", func(t *testing.T) {
		out := t.TempDir()
		bs := cmapplecfg.BuildScript{
			Script:                    strPtr("echo hi"),
			Name:                      strPtr("Custom Step"),
			InputFiles:                []string{"in.txt"},
			OutputFiles:               []string{"out.txt"},
			InputFileLists:            []string{"in.xcfilelist"},
			OutputFileLists:           []string{"out.xcfilelist"},
			Shell:                     strPtr("/bin/sh"),
			ShowEnvVars:               boolPtr(true),
			RunOnlyWhenInstalling:     boolPtr(false),
			BasedOnDependencyAnalysis: boolPtr(false),
			DiscoveredDependencyFile:  strPtr("deps.d"),
		}
		meta := cmapplecfg.Metadata{
			Supported: true,
			IOS: cmapplecfg.Platform{
				Libraries:            []string{"libextra.a"},
				Frameworks:           []string{"AudioToolbox"},
				VendorFrameworks:     []string{"Vendor.xcframework"},
				VendorSDKs:           []string{"vendor/Custom.framework"},
				AssetCatalogs:        []string{"extra/Assets.xcassets"},
				Pods:                 []cmutil.Pod{{Name: "PodA"}, {Name: "PodB", Version: strPtr("~> 1.0")}},
				AdditionalTargets:    []string{"widgets/Widget"},
				PreBuildScripts:      []cmapplecfg.BuildScript{bs},
				PostCompileScripts:   []cmapplecfg.BuildScript{bs},
				PostBuildScripts:     []cmapplecfg.BuildScript{bs},
				CommandLineArguments: []string{"-FIRDebugEnabled"},
			},
			MacOS: cmapplecfg.Platform{
				Pods: []cmutil.Pod{{Name: "MacPod", Version: strPtr("2.0")}},
			},
		}
		pairs := []cmapplecfg.PListPair{
			{Key: "NSCameraUsageDescription", Value: cmapplecfg.PlistString("Camera access")},
			{Key: "ITSAppUsesNonExemptEncryption", Value: cmapplecfg.PlistBool(false)},
			{Key: "LSApplicationQueriesSchemes", Value: cmapplecfg.PlistArray{cmapplecfg.PlistString("https"), cmapplecfg.PlistString("mailto")}},
			{Key: "NestedDict", Value: cmapplecfg.PlistDictionary{Dictionary: []cmapplecfg.PListPair{{Key: "k", Value: cmapplecfg.PlistString("v")}}}},
		}
		renderIOSToDir(t, iosFS, out, nativeAbs("/work/my app/src-tauri"), "demo-app", "アプリ & <App>", "com.example.demo_app", cmapplecfg.Raw{
			DevelopmentTeam:      strPtr("XYZ9876543"),
			IOSVersion:           strPtr("15.0"),
			MacOSVersion:         strPtr("13"),
			BundleVersion:        strPtr("2.3.4.5"),
			UseLegacyBuildSystem: boolPtr(false),
			PlistPairs:           pairs,
		}, "/opt/My Tools/it's tauri/tauri", []string{"tauri", "ios", "xcode-script"}, meta)
		// Normalize only the Windows root prefix when comparing against the Unix-generated fixture;
		// do not replace all backslashes, or shell-escaped `'\''` becomes `'/''`.
		if runtime.GOOS == "windows" {
			ymlPath := filepath.Join(out, "project.yml")
			raw, err := os.ReadFile(ymlPath)
			if err != nil {
				t.Fatal(err)
			}
			norm := strings.ReplaceAll(string(raw), `C:\work\my app\src-tauri\`, `/work/my app/src-tauri/`)
			if err := os.WriteFile(ymlPath, []byte(norm), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		compareTreesByteForByte(t, filepath.Join(fixturesRoot, "ios-full"), out, true)
	})
}

func TestMatchesRealPublishedCLIFixtures(t *testing.T) {
	realRoot := filepath.Join("..", "testdata", "real_cli")
	androidFS := embeddedSub(t, "mobile/android")
	iosFS := embeddedSub(t, "mobile/ios")

	cases := []struct {
		name        string
		appName     string
		stylized    string
		id          string
		minSDK      uint32
		debugSuffix *string
		rawApple    cmapplecfg.Raw
	}{
		// Raw Apple configs below mirror what tauri-cli 2.12.6's ios::get_config
		// (part of slice C3) computes from tauri.conf.json: default minimumSystemVersion
		// "15.0" and prerelease-stripped bundle versions (e.g. "2.3.4-beta.5" -> "2.3.4.5" / "2.3.4").
		{
			name:     "basic",
			appName:  "my-app",
			stylized: "My App",
			id:       "com.acme.my-app",
			minSDK:   24,
			rawApple: cmapplecfg.Raw{
				IOSVersion:         strPtr("15.0"),
				BundleVersion:      strPtr("1.2.3"),
				BundleVersionShort: strPtr("1.2.3"),
			},
		},
		{
			name:        "sp-ace-dir",
			appName:     "DemoApp",
			stylized:    "こんにちは & My App's = `x` $y",
			id:          "com.in.object.val.demo-app",
			minSDK:      26,
			debugSuffix: strPtr(".debug"),
			rawApple: cmapplecfg.Raw{
				DevelopmentTeam:    strPtr("XYZ9876543"),
				IOSVersion:         strPtr("15"),
				BundleVersion:      strPtr("2.3.4.5"),
				BundleVersionShort: strPtr("2.3.4"),
			},
		},
		{
			name:     "noprod",
			appName:  "größe_App2",
			stylized: "größe_App2",
			id:       "com.acme.x_y",
			minSDK:   24,
			rawApple: cmapplecfg.Raw{
				IOSVersion: strPtr("15.0"),
			},
		},
		{
			name:     "digit",
			appName:  "a",
			stylized: "9 Lives",
			id:       "Com.Acme.A1",
			minSDK:   24,
			rawApple: cmapplecfg.Raw{
				IOSVersion:         strPtr("15.0"),
				BundleVersion:      strPtr("7.0.0"),
				BundleVersionShort: strPtr("7.0.0"),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/android", func(t *testing.T) {
			out := t.TempDir()
			renderAndroidToDir(t, androidFS, out, nativeAbs("/work/"+tc.name+"/src-tauri"), tc.appName, tc.stylized, tc.id, tc.minSDK, tc.debugSuffix, "node", []string{"tauri", "android", "android-studio-script"}, cmandroid.DefaultMetadata())
			compareTreesByteForByte(t, filepath.Join(realRoot, tc.name, "android"), out, true)
		})
		t.Run(tc.name+"/apple", func(t *testing.T) {
			out := t.TempDir()
			renderIOSToDir(t, iosFS, out, nativeAbs("/work/"+tc.name+"/src-tauri"), tc.appName, tc.stylized, tc.id, tc.rawApple, "node", []string{"tauri", "ios", "xcode-script"}, cmapplecfg.DefaultMetadata())
			compareTreesByteForByte(t, filepath.Join(realRoot, tc.name, "apple"), out, true)
		})
	}

	t.Run("custom-ios-template", func(t *testing.T) {
		tplBytes, err := os.ReadFile(filepath.Join(realRoot, "tmpl", "tpl.yml"))
		if err != nil {
			t.Fatal(err)
		}
		wantBytes, err := os.ReadFile(filepath.Join(realRoot, "tmpl", "project.yml"))
		if err != nil {
			t.Fatal(err)
		}
		a, err := app.FromRaw(nativeAbs("/work/tmpl/src-tauri"), app.Raw{
			Name:         "my-app",
			StylizedName: strPtr("My App"),
			Identifier:   "com.acme.my-app",
		})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := cmapplecfg.FromRaw(a, &cmapplecfg.Raw{})
		if err != nil {
			t.Fatal(err)
		}
		hbs, m := NewHandlebars(a)
		m.Insert("apple", cfg)
		got, err := hbs.RenderTemplate(string(tplBytes), m.Inner())
		if err != nil {
			t.Fatal(err)
		}
		if got != string(wantBytes) {
			t.Errorf("custom template mismatch:\nGOT:  %q\nWANT: %q", got, string(wantBytes))
		}
	})
}

func TestValidationMatchesUpstreamFixture(t *testing.T) {
	type vcase struct {
		Input string `json:"input"`
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	var report struct {
		Identifiers  []vcase     `json:"identifiers"`
		AppNames     []vcase     `json:"app_names"`
		LibNames     []vcase     `json:"lib_names"`
		QuoteAndJoin [][2]string `json:"quote_and_join"`
	}
	data, err := os.ReadFile(filepath.Join("..", "testdata", "fixtures", "validation.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}

	for _, tc := range report.Identifiers {
		err := app.CheckIdentifierSyntax(tc.Input)
		if (err == nil) != tc.OK {
			t.Errorf("identifier %q: ok=%v, want %v (err=%v, want=%q)", tc.Input, err == nil, tc.OK, err, tc.Error)
		} else if err != nil && err.Error() != tc.Error {
			t.Errorf("identifier %q:\n  got:  %q\n  want: %q", tc.Input, err.Error(), tc.Error)
		}
	}
	for _, tc := range report.AppNames {
		_, err := app.ValidateName(tc.Input)
		if (err == nil) != tc.OK {
			t.Errorf("app name %q: ok=%v, want %v (err=%v, want=%q)", tc.Input, err == nil, tc.OK, err, tc.Error)
		} else if err != nil && err.Error() != tc.Error {
			t.Errorf("app name %q:\n  got:  %q\n  want: %q", tc.Input, err.Error(), tc.Error)
		}
	}
	for _, tc := range report.LibNames {
		_, err := app.ValidateLibName(tc.Input)
		if (err == nil) != tc.OK {
			t.Errorf("lib name %q: ok=%v, want %v (err=%v, want=%q)", tc.Input, err == nil, tc.OK, err, tc.Error)
		} else if err != nil && err.Error() != tc.Error {
			t.Errorf("lib name %q:\n  got:  %q\n  want: %q", tc.Input, err.Error(), tc.Error)
		}
	}
	for _, pair := range report.QuoteAndJoin {
		if got := rustDebugQuote(pair[0]); got != pair[1] {
			t.Errorf("rustDebugQuote(%q) = %q, want %q", pair[0], got, pair[1])
		}
	}
	if got, want := rustDebugQuote("cafe\u0301"), `"cafe\u{301}"`; got != want {
		t.Errorf("rustDebugQuote combining mark = %q, want %q", got, want)
	}
}

func TestRenderingIsDeterministic(t *testing.T) {
	androidFS := embeddedSub(t, "mobile/android")
	iosFS := embeddedSub(t, "mobile/ios")

	a1, a2 := t.TempDir(), t.TempDir()
	renderAndroidToDir(t, androidFS, a1, nativeAbs("/work/det/src-tauri"), "det-app", "Det App", "com.example.det", 24, nil, "cargo", []string{"tauri", "android", "android-studio-script"}, cmandroid.DefaultMetadata())
	renderAndroidToDir(t, androidFS, a2, nativeAbs("/work/det/src-tauri"), "det-app", "Det App", "com.example.det", 24, nil, "cargo", []string{"tauri", "android", "android-studio-script"}, cmandroid.DefaultMetadata())
	compareTreesByteForByte(t, a1, a2, false)

	// Confirm dotfiles are embedded and rendered.
	if _, err := os.Stat(filepath.Join(a1, ".editorconfig")); err != nil {
		t.Errorf("embedded android .editorconfig missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(a1, ".gitignore")); err != nil {
		t.Errorf("embedded android .gitignore missing: %v", err)
	}

	i1, i2 := t.TempDir(), t.TempDir()
	renderIOSToDir(t, iosFS, i1, nativeAbs("/work/det/src-tauri"), "det-app", "Det App", "com.example.det", cmapplecfg.Raw{DevelopmentTeam: strPtr("TEAM123")}, "cargo", []string{"tauri", "ios", "xcode-script"}, cmapplecfg.DefaultMetadata())
	renderIOSToDir(t, iosFS, i2, nativeAbs("/work/det/src-tauri"), "det-app", "Det App", "com.example.det", cmapplecfg.Raw{DevelopmentTeam: strPtr("TEAM123")}, "cargo", []string{"tauri", "ios", "xcode-script"}, cmapplecfg.DefaultMetadata())
	compareTreesByteForByte(t, i1, i2, false)

	if _, err := os.Stat(filepath.Join(i1, ".gitignore")); err != nil {
		t.Errorf("embedded ios .gitignore missing: %v", err)
	}
}

func TestReinitPreservesDeveloperEdits(t *testing.T) {
	androidFS := embeddedSub(t, "mobile/android")
	iosFS := embeddedSub(t, "mobile/ios")

	// Android: edited MainActivity.kt and strings.xml stay untouched; BuildTask.kt is overwritten.
	androidDir := t.TempDir()
	renderAndroidToDir(t, androidFS, androidDir, nativeAbs("/work/app/src-tauri"), "my-app", "My App", "com.example.app", 24, nil, "cargo", []string{"tauri", "android", "android-studio-script"}, cmandroid.DefaultMetadata())

	mainActivity := filepath.Join(androidDir, "app", "src", "main", "java", "com", "example", "app", "MainActivity.kt")
	stringsXML := filepath.Join(androidDir, "app", "src", "main", "res", "values", "strings.xml")
	buildTask := filepath.Join(androidDir, "buildSrc", "src", "main", "java", "com", "example", "app", "kotlin", "BuildTask.kt")

	if err := os.WriteFile(mainActivity, []byte("// user edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stringsXML, []byte("<resources><!-- custom --></resources>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(buildTask, []byte("// stale build task\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	renderAndroidToDir(t, androidFS, androidDir, nativeAbs("/work/app/src-tauri"), "my-app", "Updated Name", "com.example.app", 24, nil, "pnpm", []string{"tauri", "android", "android-studio-script"}, cmandroid.DefaultMetadata())

	if got, _ := os.ReadFile(mainActivity); string(got) != "// user edit\n" {
		t.Errorf("MainActivity.kt overwritten: %q", string(got))
	}
	if got, _ := os.ReadFile(stringsXML); string(got) != "<resources><!-- custom --></resources>" {
		t.Errorf("strings.xml overwritten: %q", string(got))
	}
	if got, _ := os.ReadFile(buildTask); !strings.Contains(string(got), `val executable = """pnpm""";`) {
		t.Errorf("BuildTask.kt should have been overwritten with pnpm binary, got: %q", string(got))
	}

	// iOS: edited project.yml and main.mm stay untouched on re-init.
	iosDir := t.TempDir()
	renderIOSToDir(t, iosFS, iosDir, nativeAbs("/work/app/src-tauri"), "my-app", "My App", "com.example.app", cmapplecfg.Raw{DevelopmentTeam: strPtr("TEAM1")}, "cargo", []string{"tauri", "ios", "xcode-script"}, cmapplecfg.DefaultMetadata())

	projectYML := filepath.Join(iosDir, "project.yml")
	mainMM := filepath.Join(iosDir, "Sources", "my-app", "main.mm")
	if err := os.WriteFile(projectYML, []byte("# user project.yml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainMM, []byte("// user main.mm\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	renderIOSToDir(t, iosFS, iosDir, nativeAbs("/work/app/src-tauri"), "my-app", "Updated Name", "com.example.app", cmapplecfg.Raw{DevelopmentTeam: strPtr("TEAM2")}, "pnpm", []string{"tauri", "ios", "xcode-script"}, cmapplecfg.DefaultMetadata())

	if got, _ := os.ReadFile(projectYML); string(got) != "# user project.yml\n" {
		t.Errorf("project.yml overwritten: %q", string(got))
	}
	if got, _ := os.ReadFile(mainMM); string(got) != "// user main.mm\n" {
		t.Errorf("main.mm overwritten: %q", string(got))
	}
}
