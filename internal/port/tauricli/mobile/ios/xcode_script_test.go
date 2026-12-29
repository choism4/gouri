// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package ios

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	applecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

func TestParseXcodeScriptArgs(t *testing.T) {
	opts, err := ParseXcodeScriptArgs([]string{
		"--platform", "iOS",
		"--sdk-root", "/Xcode/iPhoneOS.sdk",
		"--framework-search-paths", "/fw1", "/fw2",
		"--gcc-preprocessor-definitions", "DEBUG=1",
		"--header-search-paths", "/hdr1",
		"--configuration", "release",
		"--force-color",
		"arm64", "x86_64",
	})
	if err != nil {
		t.Fatal(err)
	}
	if opts.Platform != "iOS" || opts.SDKRoot != "/Xcode/iPhoneOS.sdk" || opts.Configuration != "release" || !opts.ForceColor {
		t.Fatalf("unexpected opts: %+v", opts)
	}
	if !reflect.DeepEqual(opts.FrameworkSearchPaths, []string{"/fw1", "/fw2"}) {
		t.Fatalf("frameworks = %v", opts.FrameworkSearchPaths)
	}
	if !reflect.DeepEqual(opts.Arches, []string{"arm64", "x86_64"}) {
		t.Fatalf("arches = %v", opts.Arches)
	}

	for _, bad := range [][]string{
		{"--sdk-root", "/x", "--configuration", "debug", "arm64"},
		{"--platform", "iOS", "--configuration", "debug", "arm64"},
		{"--platform", "iOS", "--sdk-root", "/x", "arm64"},
		{"--platform", "iOS", "--sdk-root", "/x", "--configuration", "debug"},
	} {
		if _, err := ParseXcodeScriptArgs(bad); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
}

func TestRunXcodeScriptPathsEnvAndArches(t *testing.T) {
	t.Setenv("IOS_CERTIFICATE_PASSWORD", "FAKE_SIGNING_INPUT")
	t.Setenv("NODE_OPTIONS", "--max-old-space-size=4096")
	// Keep the intended overlap with NODE_OPTIONS without matching a
	// random numeric suffix in the SDK path under t.TempDir.
	t.Setenv("KEYCHAIN_PASSWORD", "space-size=4096")
	t.Setenv("NPM_TOKEN", "npm-test")
	root := t.TempDir()
	cfg, a := makeTestIOSConfig(t, root)
	// Init can refresh lists without replacing an existing Rust phase.
	if err := os.WriteFile(filepath.Join(cfg.ProjectDir(), "project.yml"), []byte("        name: Build Rust Code\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(cfg.ProjectDir(), "Externals", "iphoneos")
	if err := os.MkdirAll(stale, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "go-sources.xcfilelist"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	sdkRoot := filepath.Join(root, "Platforms", "iPhoneOS.platform", "Developer", "SDKs", "iPhoneOS.sdk")
	includeDir := filepath.Join(sdkRoot, "usr", "include")
	macosSDK := filepath.Join(root, "Platforms", "MacOSX.platform", "Developer", "SDKs", "MacOSX.sdk")
	for _, d := range []string{includeDir, macosSDK} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Device build with multiple arches + gen/apple cwd hop + config reload/merge + libapp.a compat.
	var chdirTo string
	var reloaded, merged []string
	var requests []XcodeScriptBuildRequest
	pbxPath := filepath.Join(cfg.ProjectDir(), a.Name()+".xcodeproj", "project.pbxproj")
	pbxData, _ := os.ReadFile(pbxPath)
	_ = os.WriteFile(pbxPath, append(pbxData, []byte("// libapp.a\n")...), 0o644)

	env, err := cm.NewEnvForOS(func(k string) (string, bool) {
		switch k {
		case "PATH":
			return "/usr/bin", true
		case "HOME":
			return root, true
		}
		return "", false
	}, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	err = RunXcodeScript(XcodeScriptOptions{
		Platform:                   "iOS",
		SDKRoot:                    sdkRoot,
		FrameworkSearchPaths:       []string{"/fw/a", "/fw/b"},
		GCCPreprocessorDefinitions: []string{"FOO=1", "BAR=2"},
		HeaderSearchPaths:          []string{"/inc/a"},
		Configuration:              "release",
		Arches:                     []string{"arm64", "x86_64"},
	}, XcodeScriptDeps{
		Cwd:             func() (string, error) { return filepath.Join(root, "gen", "apple"), nil },
		Chdir:           func(d string) error { chdirTo = d; return nil },
		ResolveTauriDir: func() (string, bool) { return "", false },
		ReadOptions: func(string) (mobile.CliOptions, map[string]string, error) {
			return mobile.CliOptions{
				Features: []string{"sample"}, Args: []string{"--example"}, Config: []json.RawMessage{json.RawMessage(`{"x":1}`)},
			}, map[string]string{"CUSTOM": "1"}, nil
		},
		ReloadConfig: func(ov []string) error { reloaded = ov; return nil },
		GetConfig: func(o mobile.CliOptions) (*applecfg.Config, applecfg.Metadata, error) {
			if len(reloaded) != 1 || len(merged) != 0 {
				t.Fatal("config order")
			}
			return cfg, applecfg.Metadata{Supported: true, IOS: applecfg.Platform{Features: o.Features, CargoArgs: o.Args}}, nil
		},
		EnsureInit: func(c *applecfg.Config) error {
			if c != cfg || len(merged) != 0 {
				t.Fatal("ensure order")
			}
			return nil
		},
		MergeConfig: func(ov []string) error { merged = ov; return nil },
		Config:      cfg,
		App:         a,
		Env:         env,
		OutDir:      func(p cm.Profile, triple string) string { return filepath.Join(root, "out", triple, p.String()) },
		BuildGoLib: func(req XcodeScriptBuildRequest) error {
			if !req.Metadata.Supported || len(merged) != 1 || !reflect.DeepEqual(req.Metadata.IOS.Features, []string{"sample"}) || !reflect.DeepEqual(req.Metadata.IOS.CargoArgs, []string{"--example"}) {
				t.Fatal("lost options or metadata")
			}
			requests = append(requests, req)
			if err := os.MkdirAll(filepath.Dir(req.LibPath), 0o755); err != nil {
				return err
			}
			return os.WriteFile(req.LibPath, []byte("FAKE_LIB"), 0o644)
		},
		ValidateLib: func(string) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if chdirTo != root {
		t.Fatalf("chdirTo = %q, want %q", chdirTo, root)
	}
	if len(reloaded) != 1 || len(merged) != 1 {
		t.Fatalf("expected ReloadConfig & MergeConfig called, got %v %v", reloaded, merged)
	}
	if len(requests) != 2 || requests[0].RustTriple != "aarch64-apple-ios" || requests[1].RustTriple != "x86_64-apple-ios" {
		t.Fatal("wrong Xcode build requests")
	}
	if requests[0].TargetEnv["FRAMEWORK_SEARCH_PATHS"] != "/fw/a /fw/b" {
		t.Fatalf("FRAMEWORK_SEARCH_PATHS = %q", requests[0].TargetEnv["FRAMEWORK_SEARCH_PATHS"])
	}
	if requests[0].TargetEnv["GCC_PREPROCESSOR_DEFINITIONS"] != "FOO=1 BAR=2" {
		t.Fatalf("GCC_PREPROCESSOR_DEFINITIONS = %q", requests[0].TargetEnv["GCC_PREPROCESSOR_DEFINITIONS"])
	}
	if requests[0].TargetEnv["CFLAGS_aarch64_apple_ios"] != "-isysroot "+sdkRoot {
		t.Fatalf("CFLAGS = %q", requests[0].TargetEnv["CFLAGS_aarch64_apple_ios"])
	}
	if c := requests[0].GoCommand; !c.ReplaceEnv || c.InheritStdio || c.Env["IOS_CERTIFICATE_PASSWORD"] != "" || c.Env["NODE_OPTIONS"] != "--max-old-space-size=4096" || c.Env["NPM_TOKEN"] != "npm-test" || c.Env["KEYCHAIN_PASSWORD"] != "" {
		t.Fatal("Xcode command inherited signing material")
	}
	if requests[0].GoCommand.Env["GOOS"] != "ios" || requests[0].GoCommand.Env["GOARCH"] != "arm64" || requests[0].GoCommand.Env["CGO_ENABLED"] != "1" {
		t.Fatal("wrong Go target environment")
	}
	// Backwards-compat libapp.a copied for both arches.
	for _, arch := range []string{"arm64", "x86_64"} {
		dest := filepath.Join(cfg.ProjectDir(), "Externals", arch, "release", "libapp.a")
		if b, err := os.ReadFile(dest); err != nil || string(b) != "FAKE_LIB" {
			t.Fatalf("missing copied lib at %s: %v", dest, err)
		}
	}

	// Simulator collapses multiple arches to host arch only.
	var simReqs []XcodeScriptBuildRequest
	err = RunXcodeScript(XcodeScriptOptions{
		Platform:      "iOS Simulator",
		SDKRoot:       sdkRoot,
		Configuration: "debug",
		Arches:        []string{"arm64", "x86_64"},
	}, XcodeScriptDeps{
		Cwd:         func() (string, error) { return root, nil },
		TauriDir:    root,
		HostGOARCH:  "arm64",
		ReadOptions: func(string) (mobile.CliOptions, map[string]string, error) { return mobile.CliOptions{}, nil, nil },
		Config:      cfg,
		OutDir:      func(p cm.Profile, triple string) string { return filepath.Join(root, "sim-out", triple, p.String()) },
		BuildGoLib: func(req XcodeScriptBuildRequest) error {
			simReqs = append(simReqs, req)
			_ = os.MkdirAll(filepath.Dir(req.LibPath), 0o755)
			return os.WriteFile(req.LibPath, []byte("SIM"), 0o644)
		},
		ValidateLib: func(string) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(simReqs) != 1 || simReqs[0].RustTriple != "aarch64-apple-ios-sim" || simReqs[0].GoCommand.Env["GOURI_IOS_SIMULATOR"] != "1" {
		t.Fatal("wrong simulator target or environment")
	}

	// Invalid arch error matches upstream.
	err = RunXcodeScript(XcodeScriptOptions{
		Platform:      "iOS",
		SDKRoot:       sdkRoot,
		Configuration: "debug",
		Arches:        []string{"armv7s"},
	}, XcodeScriptDeps{
		Cwd:         func() (string, error) { return root, nil },
		TauriDir:    root,
		ReadOptions: func(string) (mobile.CliOptions, map[string]string, error) { return mobile.CliOptions{}, nil, nil },
	})
	if err == nil || !strings.Contains(err.Error(), "Arch specified by Xcode was invalid. armv7s isn't a known arch") {
		t.Fatalf("expected invalid arch error, got %v", err)
	}
}

// buildMinimalMachO64 returns a valid 64-bit little-endian Mach-O object file
// containing a single symbol table entry with the given name (pure Go).
func buildMinimalMachO64(symName string) []byte {
	const (
		headerSize = 32
		symtabSize = 24
		nlistSize  = 16
	)
	strtab := append([]byte{0}, []byte(symName)...)
	strtab = append(strtab, 0)
	symoff := uint32(headerSize + symtabSize)
	stroff := symoff + nlistSize

	var b bytes.Buffer
	writeU32 := func(v uint32) { _ = binary.Write(&b, binary.LittleEndian, v) }
	writeU64 := func(v uint64) { _ = binary.Write(&b, binary.LittleEndian, v) }

	// mach_header_64
	writeU32(0xfeedfacf) // Magic64
	writeU32(0x0100000c) // CpuArm64
	writeU32(0)          // SubCpu
	writeU32(1)          // TypeObj
	writeU32(1)          // Ncmd
	writeU32(symtabSize) // Cmdsz
	writeU32(0)          // Flags
	writeU32(0)          // Reserved

	// LC_SYMTAB (0x2)
	writeU32(0x2)
	writeU32(symtabSize)
	writeU32(symoff)
	writeU32(1) // Nsyms
	writeU32(stroff)
	writeU32(uint32(len(strtab)))

	// nlist_64
	writeU32(1) // Nstrx -> index 1
	b.WriteByte(0x0f)
	b.WriteByte(1)
	_ = binary.Write(&b, binary.LittleEndian, uint16(0))
	writeU64(0)

	b.Write(strtab)
	return b.Bytes()
}

func wrapUnixAr(name string, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteString("!<arch>\n")
	appendEntry := func(entryName string, data []byte) {
		hdr := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8o%-10d`\n", entryName, 0, 0, 0, 0o100644, len(data))
		b.WriteString(hdr)
		b.Write(data)
		if len(data)%2 == 1 {
			b.WriteByte('\n')
		}
	}
	// Include a BSD symdef index entry to verify skipping works.
	appendEntry("__.SYMDEF", []byte{0, 0, 0, 0})
	// Use BSD extended filename `#1/<len>` as macOS `ar` produces.
	nameBytes := append([]byte(name), 0, 0)
	appendEntry(fmt.Sprintf("#1/%d", len(nameBytes)), append(nameBytes, payload...))
	return b.Bytes()
}

func TestValidateStaticLibMachO(t *testing.T) {
	dir := t.TempDir()

	good := filepath.Join(dir, "libgood.a")
	if err := os.WriteFile(good, wrapUnixAr("entry.o", buildMinimalMachO64("_start_app")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateStaticLib(good); err != nil {
		t.Fatalf("expected valid Mach-O archive to pass: %v", err)
	}

	missing := filepath.Join(dir, "libmissing.a")
	if err := os.WriteFile(missing, wrapUnixAr("entry.o", buildMinimalMachO64("_other_fn")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateStaticLib(missing); err == nil || !strings.Contains(err.Error(), "does not include required runtime symbols") {
		t.Fatalf("expected missing runtime symbol error, got %v", err)
	}

	notAr := filepath.Join(dir, "notar.a")
	if err := os.WriteFile(notAr, []byte("not an archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateStaticLib(notAr); err == nil || !strings.Contains(err.Error(), "does not include required runtime symbols") {
		t.Fatalf("expected error for non-archive, got %v", err)
	}
}

// Exercise the generated file lists as Xcode would. Only the native producer
// and the format validator are replaced. Read options from the real server.
func TestInitThroughXcodeScript(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{"go.mod": "module example.com/archive\n\ngo 1.26\n", "main.go": "package main\nfunc main() {}\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, err := app.FromRaw(root, app.Raw{Name: "archive", Identifier: "com.example.archive"})
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	config := TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{DevelopmentTeam: strPtr("TESTTEAM01")}}}
	if err = Init(InitCommandOptions{App: a, TauriConfig: config, TauriDir: root, Runner: runner, Wrapper: cmutil.DefaultTextWrapper(), GOOS: "darwin", GOARCH: "amd64", DeviceCtlAvailable: true, CI: true, SkipTargetsInstall: true, BuildPhaseMode: BuildPhaseGoCArchive}); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := GetConfig(a, config, nil, mobile.CliOptions{}, root, GetConfigEnv{Runner: runner})
	if err != nil {
		t.Fatal(err)
	}
	h, err := mobile.WriteOptions(mobile.TargetIos, root, mobile.CliOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	project := cfg.ProjectDir()
	if err := InjectResources(cfg, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := DetectTargetOK(nil, DeviceHooks{}); ok {
		t.Fatal("detected device with no prompt")
	}
	check := map[string]string{}
	for _, tc := range []struct{ platform, sdk, archs, configuration string }{
		{"iOS", "iphoneos", "arm64", "release"},
		{"iOS Simulator", "iphonesimulator", "arm64 x86_64", "release"},
		{"iOS Simulator", "iphonesimulator", "x86_64 arm64", "Debug"},
	} {
		args := []string{"-v", "--platform", tc.platform, "--sdk-root", filepath.Join(root, tc.sdk+".sdk"), "--framework-search-paths", "/frameworks", "--header-search-paths", "/headers", "--gcc-preprocessor-definitions", "", "--configuration", tc.configuration}
		opts, err := ParseXcodeScriptArgs(append(args, strings.Fields(tc.archs)...))
		if err != nil {
			t.Fatal(err)
		}
		inputs := filepath.Join(project, "Externals", tc.sdk, "go-outputs-"+tc.archs+".xcfilelist")
		manifest, err := os.ReadFile(inputs)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(project, "Externals", tc.sdk, "go-sources.xcfilelist")); err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(manifest)), "\n") {
			dst := filepath.FromSlash(strings.NewReplacer("$(SRCROOT)", project, "$(CONFIGURATION)", tc.configuration).Replace(line))
			check[dst] = tc.sdk + "/" + filepath.Base(filepath.Dir(filepath.Dir(dst))) + filepath.Ext(dst)
		}
		deps := XcodeScriptDeps{Cwd: func() (string, error) { return project, nil }, Chdir: func(string) error { return nil }, Config: cfg, HostGOARCH: "arm64", IsDir: func(string) bool { return true }, ValidateLib: func(string) error { return nil }, BuildGoLib: func(req XcodeScriptBuildRequest) error {
			if req.Simulator != (tc.sdk == "iphonesimulator") {
				t.Fatal("wrong SDK")
			}
			if err := os.MkdirAll(filepath.Dir(req.LibPath), 0755); err != nil {
				return err
			}
			for _, ext := range []string{".a", ".h"} {
				if err := os.WriteFile(strings.TrimSuffix(req.LibPath, ".a")+ext, []byte(tc.sdk+"/"+req.Arch+ext), 0600); err != nil {
					return err
				}
			}
			return nil
		}}
		if err = RunXcodeScript(opts, deps); err != nil {
			t.Fatal(err)
		}
		for dst, want := range check {
			if data, e := os.ReadFile(dst); e != nil || string(data) != want {
				t.Fatalf("%s got %q, want %q (%v)", dst, data, want, e)
			}
		}
		deps.BuildGoLib = func(req XcodeScriptBuildRequest) error {
			return os.WriteFile(req.LibPath, []byte("archive only"), 0600)
		}
		if err = RunXcodeScript(opts, deps); err == nil {
			t.Fatal("accepted missing header")
		}
	}
}
