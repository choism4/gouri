package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/choism4/gouri/pkg/core"
)

// copySmokeApp copies examples/smoke-app into a temp module that builds against this repo,
// merges cfgPatch into its gouri.conf.json, and returns the project dir.
func copySmokeApp(t *testing.T, name string, cfgPatch map[string]any) string {
	t.Helper()
	repoRoot := repoRootDir(t)
	projectDir := filepath.Join(t.TempDir(), name)
	copyDirTree(t, filepath.Join(repoRoot, "examples", "smoke-app"), projectDir)
	goMod := renderInitGoMod(name, repoRoot)
	if err := os.WriteFile(filepath.Join(projectDir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if sum, err := os.ReadFile(filepath.Join(repoRoot, "go.sum")); err == nil {
		if err := os.WriteFile(filepath.Join(projectDir, "go.sum"), sum, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if cfgPatch != nil {
		cfgPath := filepath.Join(projectDir, core.ConfigFileName)
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		patch, _ := json.Marshal(cfgPatch)
		merged, err := core.MergeConfigJSON(raw, patch)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfgPath, merged, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return projectDir
}

func writeTestPNG(t *testing.T, path string, size int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.Set(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// writeTestICO writes an .ico holding the given PNG images.
func writeTestICO(t *testing.T, path string, images ...[]byte) {
	t.Helper()
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, uint16(len(images))})
	off := 6 + 16*len(images)
	for _, img := range images {
		cfg, err := png.DecodeConfig(bytes.NewReader(img))
		if err != nil {
			t.Fatal(err)
		}
		b.Write([]byte{uint8(cfg.Width % 256), uint8(cfg.Height % 256), 0, 0})
		_ = binary.Write(&b, binary.LittleEndian, [2]uint16{1, 32})
		_ = binary.Write(&b, binary.LittleEndian, [2]uint32{uint32(len(img)), uint32(off)})
		off += len(img)
	}
	for _, img := range images {
		b.Write(img)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// peResources walks the .rsrc tree of a PE file and returns type -> id -> data, resolving
// each data entry's RVA, so it proves the .syso relocations were applied by the linker.
func peResources(t *testing.T, f *pe.File) map[uint32]map[uint32][]byte {
	t.Helper()
	sec := f.Section(".rsrc")
	if sec == nil {
		t.Fatal("PE has no .rsrc section")
	}
	data, err := sec.Data()
	if err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	entries := func(off uint32) [][2]uint32 {
		n := uint32(le.Uint16(data[off+12:])) + uint32(le.Uint16(data[off+14:]))
		out := make([][2]uint32, n)
		for i := uint32(0); i < n; i++ {
			e := off + 16 + 8*i
			out[i] = [2]uint32{le.Uint32(data[e:]), le.Uint32(data[e+4:])}
		}
		return out
	}
	res := map[uint32]map[uint32][]byte{}
	for _, typ := range entries(0) {
		res[typ[0]] = map[uint32][]byte{}
		for _, id := range entries(typ[1] &^ 0x80000000) {
			lang := entries(id[1] &^ 0x80000000)[0]
			de := lang[1]
			rva, size := le.Uint32(data[de:]), le.Uint32(data[de+4:])
			start := rva - sec.VirtualAddress
			if uint64(start)+uint64(size) > uint64(len(data)) {
				t.Fatalf("resource %d/%d RVA %#x out of .rsrc bounds (unrelocated?)", typ[0], id[0], rva)
			}
			res[typ[0]][id[0]] = data[start : start+size]
		}
	}
	return res
}

func utf16le(s string) []byte {
	var b bytes.Buffer
	for _, c := range utf16.Encode([]rune(s)) {
		_ = binary.Write(&b, binary.LittleEndian, c)
	}
	return b.Bytes()
}

func TestBuildWindowsExeIsGUIAppWithIconVersionManifestResourcesAndSidecars(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			projectDir := copySmokeApp(t, "win-res-"+arch, map[string]any{
				"version": "2.3.4",
				"bundle": map[string]any{
					"icon":        []string{"icons/32x32.png", "icons/icon.ico"},
					"resources":   []string{"assets/data.json"},
					"externalBin": []string{"binaries/tool"},
				},
			})
			png32 := writeTestPNG(t, filepath.Join(projectDir, "icons", "32x32.png"), 32)
			png16 := writeTestPNG(t, filepath.Join(projectDir, "icons", "16x16.png"), 16)
			writeTestICO(t, filepath.Join(projectDir, "icons", "icon.ico"), png32, png16)
			if err := os.MkdirAll(filepath.Join(projectDir, "assets"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(projectDir, "assets", "data.json"), []byte(`{"ok":true}`), 0o644); err != nil {
				t.Fatal(err)
			}
			triple, _ := goTargetTriple("windows", arch)
			sidecarSrc := filepath.Join(projectDir, "binaries", "tool-"+triple+".exe")
			if err := os.MkdirAll(filepath.Dir(sidecarSrc), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(sidecarSrc, []byte("MZ-sidecar"), 0o755); err != nil {
				t.Fatal(err)
			}

			t.Setenv("GOOS", "windows")
			t.Setenv("GOARCH", arch)
			outDir := filepath.Join(t.TempDir(), "out")
			var stdout, stderr bytes.Buffer
			if err := dispatch([]string{"build", "--dir", projectDir, "--out", outDir, "--json"}, &stdout, &stderr); err != nil {
				t.Fatalf("GOOS=windows GOARCH=%s gouri build failed: %v\n%s", arch, err, stderr.String())
			}
			var report BuildReport
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			if !report.IconBundled || !strings.Contains(report.WindowsResources, "icon.ico") {
				t.Fatalf("report.WindowsResources = %q", report.WindowsResources)
			}
			if _, err := os.Stat(filepath.Join(projectDir, winSysoName(arch))); !os.IsNotExist(err) {
				t.Fatalf("generated .syso must be removed after the build (stat err %v)", err)
			}

			f, err := pe.Open(report.BinaryPath)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			var subsystem uint16
			switch oh := f.OptionalHeader.(type) {
			case *pe.OptionalHeader64:
				subsystem = oh.Subsystem
			case *pe.OptionalHeader32:
				subsystem = oh.Subsystem
			}
			if subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI {
				t.Fatalf("release exe subsystem = %d, want IMAGE_SUBSYSTEM_WINDOWS_GUI (2): it would open a console window", subsystem)
			}

			res := peResources(t, f)
			group := res[rtGroupIcon][winAppIconResourceID]
			if len(group) != 6+14*2 || binary.LittleEndian.Uint16(group[4:]) != 2 {
				t.Fatalf("RT_GROUP_ICON %d = %x, want 2 images", winAppIconResourceID, group)
			}
			if !bytes.Equal(res[rtIcon][1], png32) || !bytes.Equal(res[rtIcon][2], png16) {
				t.Fatal("RT_ICON images do not match the .ico images")
			}
			ver := res[rtVersion][winVersionID]
			for _, want := range []string{"VS_VERSION_INFO", "ProductName", "Gouri Smoke App", "FileVersion", "2.3.4", "CompanyName", "github"} {
				if !bytes.Contains(ver, utf16le(want)) {
					t.Errorf("RT_VERSION missing %q", want)
				}
			}
			fixed := bytes.Index(ver, []byte{0xBD, 0x04, 0xEF, 0xFE})
			if fixed < 0 || binary.LittleEndian.Uint32(ver[fixed+8:]) != 2<<16|3 || binary.LittleEndian.Uint32(ver[fixed+12:]) != 4<<16 {
				t.Fatalf("VS_FIXEDFILEINFO file version is not 2.3.4.0")
			}
			if !bytes.Contains(res[rtManifest][winManifestID], []byte("Microsoft.Windows.Common-Controls")) {
				t.Fatal("RT_MANIFEST lacks the Common Controls v6 dependency")
			}

			if got, err := os.ReadFile(filepath.Join(outDir, "assets", "data.json")); err != nil || string(got) != `{"ok":true}` {
				t.Fatalf("resource not bundled next to the exe: %q, %v", got, err)
			}
			if got, err := os.ReadFile(filepath.Join(outDir, "tool.exe")); err != nil || string(got) != "MZ-sidecar" {
				t.Fatalf("sidecar not bundled as tool.exe: %q, %v", got, err)
			}
		})
	}
}

func TestWindowsIconFromPNGsAndExistingSyso(t *testing.T) {
	dir := t.TempDir()
	big := writeTestPNG(t, filepath.Join(dir, "icons", "icon.png"), 512)
	_ = big
	_, images, err := loadWindowsIcon(dir, []string{"icons/icon.png"})
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 || images[0].width != 0 {
		t.Fatalf("expected one 256px (width byte 0) image, got %+v", images)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(images[0].data))
	if err != nil || cfg.Width != 256 || cfg.Height != 256 {
		t.Fatalf("512px PNG must be downscaled to 256px, got %+v %v", cfg, err)
	}

	// A .syso for another architecture and a stale gouri .syso from an interrupted arm64
	// build do not link into an amd64 exe, so gouri still embeds its own resources.
	for _, name := range []string{"rsrc_windows_386.syso", winSysoName("arm64")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("other"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var ownSyso []byte
	if err := withWindowsResources(dir, core.Config{ProductName: "A", Identifier: "com.example.a", Version: "1.0.0"}, "amd64", func(s string) error {
		if strings.Contains(s, "app-provided") {
			t.Fatalf("a 386 .syso must not count as app-provided for amd64: %q", s)
		}
		var err error
		ownSyso, err = os.ReadFile(filepath.Join(dir, winSysoName("amd64")))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(ownSyso) == 0 {
		t.Fatal("gouri did not write its own .syso")
	}
	if _, err := os.Stat(filepath.Join(dir, winSysoName("arm64"))); !os.IsNotExist(err) {
		t.Fatal("a stale gouri .syso for another arch must be removed")
	}

	if err := os.WriteFile(filepath.Join(dir, "rsrc_windows_amd64.syso"), []byte("user"), 0o644); err != nil {
		t.Fatal(err)
	}
	var summary string
	if err := withWindowsResources(dir, core.Config{ProductName: "A", Identifier: "com.example.a", Version: "1.0.0"}, "amd64", func(s string) error {
		summary = s
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "rsrc_windows_amd64.syso") {
		t.Fatalf("an app-provided .syso must be reported, got %q", summary)
	}
	if _, err := os.Stat(filepath.Join(dir, winSysoName("amd64"))); !os.IsNotExist(err) {
		t.Fatal("gouri must not add a second .rsrc next to an app-provided .syso")
	}
}

func TestSysoLinksFor(t *testing.T) {
	for name, want := range map[string]bool{
		"rsrc.syso":                        true,
		"rsrc_windows.syso":                true,
		"rsrc_linux.syso":                  false,
		"rsrc_amd64.syso":                  true,
		"rsrc_386.syso":                    false,
		"rsrc_windows_amd64.syso":          true,
		"rsrc_windows_arm64.syso":          false,
		"windows_amd64.syso":               true, // text before the first "_" is ignored: arch-only
		"windows_386.syso":                 false,
		"my_icon_windows_amd64.syso":       true,
		"zz_gouri_rsrc_windows_arm64.syso": false,
	} {
		if got := sysoLinksFor(name, "windows", "amd64"); got != want {
			t.Errorf("sysoLinksFor(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestBuildLinuxBundlesResourcesAndSidecars(t *testing.T) {
	projectDir := copySmokeApp(t, "linux-res", map[string]any{
		"bundle": map[string]any{
			"resources":   map[string]string{"assets/model.bin": "models/model.bin"},
			"externalBin": []string{"binaries/helper"},
		},
	})
	if err := os.MkdirAll(filepath.Join(projectDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "assets", "model.bin"), []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	outDir := filepath.Join(t.TempDir(), "out")
	var stdout, stderr bytes.Buffer
	err := dispatch([]string{"build", "--dir", projectDir, "--out", outDir, "--json"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "helper-x86_64-unknown-linux-gnu") {
		t.Fatalf("a missing per-target sidecar must fail like tauri build, got %v", err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, "binaries"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "binaries", "helper-x86_64-unknown-linux-gnu"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if err := dispatch([]string{"build", "--dir", projectDir, "--out", outDir, "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("GOOS=linux gouri build failed: %v\n%s", err, stderr.String())
	}
	var report BuildReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	bundleDir := filepath.Dir(report.BinaryPath)
	if got, err := os.ReadFile(filepath.Join(bundleDir, "models", "model.bin")); err != nil || string(got) != "model" {
		t.Fatalf("resource not bundled next to the binary: %q, %v", got, err)
	}
	info, err := os.Stat(filepath.Join(bundleDir, "helper"))
	if err != nil {
		t.Fatalf("sidecar missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("sidecar must be executable, mode %v", info.Mode())
	}
	desktop, err := os.ReadFile(report.PlistPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(desktop), "Version=0.1.0") {
		t.Fatalf("Desktop Entry Version must be the spec version:\n%s", desktop)
	}
}

func TestDesktopExecQuoting(t *testing.T) {
	cases := map[string]string{
		"/opt/demo/Demo-App":            "/opt/demo/Demo-App",
		"/home/u/My Apps/Demo/Demo-App": `"/home/u/My Apps/Demo/Demo-App"`,
		"/opt/100%/app":                 "/opt/100%%/app",
		`/opt/a"b/app`:                  `"/opt/a\\"b/app"`,
		"/opt/$HOME/app":                `"/opt/\\$HOME/app"`,
	}
	for in, want := range cases {
		if got := desktopQuoteExecArg(in); got != want {
			t.Errorf("desktopQuoteExecArg(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMacOSSidecarIsSignedWithEntitlementsBeforeBundle(t *testing.T) {
	bundle := filepath.Join(t.TempDir(), "Demo.app")
	macOSDir := filepath.Join(bundle, "Contents", "MacOS")
	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		t.Fatal(err)
	}
	machO := []byte{0xcf, 0xfa, 0xed, 0xfe, 0, 0, 0, 0}
	for _, name := range []string{"Demo", "ffmpeg"} {
		if err := os.WriteFile(filepath.Join(macOSDir, name), machO, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>Demo</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(bundle, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	runner := func(name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		return nil, nil
	}
	cfg := macOSSignConfig{Identity: "Developer ID Application: Example (TEAM)", Entitlements: "app.entitlements", HardenedRuntime: true}
	if err := signMacOSBundle(bundle, cfg, runner); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 {
		t.Fatalf("codesign calls = %v, want sidecar, bundle, verify", calls)
	}
	sidecar := strings.Join(calls[0], " ")
	if !strings.HasSuffix(sidecar, filepath.Join(macOSDir, "ffmpeg")) || !strings.Contains(sidecar, "--options runtime --timestamp") || !strings.Contains(sidecar, "--entitlements app.entitlements") {
		t.Fatalf("sidecar must be signed first with hardened runtime and entitlements: %q", sidecar)
	}
	for _, c := range calls {
		if strings.HasSuffix(strings.Join(c, " "), filepath.Join(macOSDir, "Demo")) {
			t.Fatal("the main executable is signed with the bundle, not separately")
		}
	}
}

func TestBuildMacOSBundlesRealSidecarAndVerifiesSignature(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("codesign verification needs macOS")
	}
	if _, err := exec.LookPath("codesign"); err != nil {
		t.Skip("codesign not available")
	}
	projectDir := copySmokeApp(t, "mac-sidecar", map[string]any{
		"bundle": map[string]any{"externalBin": []string{"binaries/hello"}},
	})
	triple, _ := goTargetTriple("darwin", runtime.GOARCH)
	srcDir := filepath.Join(t.TempDir(), "hello")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "main.go"), []byte("package main\nfunc main() { println(\"hello\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "go.mod"), []byte("module hello\n\ngo 1.25.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, "binaries"), 0o755); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", filepath.Join(projectDir, "binaries", "hello-"+triple), ".")
	build.Dir = srcDir
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=darwin")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build sidecar: %v\n%s", err, out)
	}
	t.Setenv("GOOS", "darwin")
	outDir := filepath.Join(t.TempDir(), "out")
	var stdout, stderr bytes.Buffer
	if err := dispatch([]string{"build", "--dir", projectDir, "--out", outDir, "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("gouri build with sidecar failed (codesign --verify --deep --strict runs inside): %v\n%s", err, stderr.String())
	}
	var report BuildReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	sidecar := filepath.Join(filepath.Dir(report.BinaryPath), "hello")
	if len(report.SidecarsBundled) != 1 || report.SidecarsBundled[0] != sidecar {
		t.Fatalf("SidecarsBundled = %v, want %s", report.SidecarsBundled, sidecar)
	}
	if out, err := exec.Command("codesign", "--verify", "--strict", sidecar).CombinedOutput(); err != nil {
		t.Fatalf("sidecar is not validly signed: %v\n%s", err, out)
	}
	if out, err := exec.Command(sidecar).CombinedOutput(); err != nil || !strings.Contains(string(out), "hello") {
		t.Fatalf("bundled sidecar does not run: %v\n%s", err, out)
	}
}

// Resources and sidecars share the executable's directory on Windows and Linux; one that
// would overwrite a file the build wrote (or each other) is an error, not a silent clobber.
func TestBundleOutputCollisionsAreRejected(t *testing.T) {
	appDir := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	writeTestFile(t, filepath.Join(appDir, "assets", "loader.dll"), "resource bytes")
	writeTestFile(t, filepath.Join(appDir, "assets", "dir", "app.desktop"), "nested")
	writeTestFile(t, filepath.Join(appDir, "assets", "tree", "sub", "app"), "nested in a directory resource")
	triple, err := goTargetTriple("linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(appDir, "binaries", "loader.dll-"+triple), "sidecar")

	newClaims := func() outputClaims {
		c := outputClaims{}
		if err := c.claim(filepath.Join(out, "app"), "the app executable"); err != nil {
			t.Fatal(err)
		}
		if err := c.claim(filepath.Join(out, "app.desktop"), "the .desktop entry"); err != nil {
			t.Fatal(err)
		}
		if err := c.claimAll([]string{filepath.Join(out, "WebView2Loader.dll")}, "a bundled DLL"); err != nil {
			t.Fatal(err)
		}
		return c
	}

	// A file resource mapped onto a DLL the build bundled (case-insensitively).
	cfg := core.Config{Bundle: core.BundleConfig{Resources: core.BundleResources{{Source: "assets/loader.dll", Dest: "webview2loader.DLL"}}}}
	if _, err := bundleResourcesTo(appDir, cfg, out, newClaims()); err == nil || !strings.Contains(err.Error(), "would overwrite") {
		t.Fatalf("expected a collision with the bundled DLL, got %v", err)
	}
	// A glob resource whose match lands on the .desktop entry.
	cfg = core.Config{Bundle: core.BundleConfig{Resources: core.BundleResources{{Source: "assets/dir/*", Dest: "./"}}}}
	if _, err := bundleResourcesTo(appDir, cfg, out, newClaims()); err == nil || !strings.Contains(err.Error(), ".desktop entry") {
		t.Fatalf("expected a collision with the .desktop entry, got %v", err)
	}
	// A directory resource whose files land on the executable.
	cfg = core.Config{Bundle: core.BundleConfig{Resources: core.BundleResources{{Source: "assets/tree/sub", Dest: "."}}}}
	if _, err := bundleResourcesTo(appDir, cfg, filepath.Dir(out), newClaimsAt(t, filepath.Join(filepath.Dir(out), "sub"))); err == nil || !strings.Contains(err.Error(), "app executable") {
		t.Fatalf("expected a directory resource to collide with the executable, got %v", err)
	}
	// A sidecar with the same name as a resource.
	claims := newClaims()
	cfg = core.Config{Bundle: core.BundleConfig{
		Resources:   core.BundleResources{{Source: "assets/loader.dll", Dest: "loader.dll"}},
		ExternalBin: []string{"binaries/loader.dll"},
	}}
	if _, err := bundleResourcesTo(appDir, cfg, out, claims); err != nil {
		t.Fatal(err)
	}
	if _, err := bundleExternalBins(appDir, cfg, out, "app", "linux", "amd64", claims); err == nil || !strings.Contains(err.Error(), "bundle.resources") {
		t.Fatalf("expected the sidecar to collide with the resource, got %v", err)
	}
}

func newClaimsAt(t *testing.T, dir string) outputClaims {
	t.Helper()
	c := outputClaims{}
	if err := c.claim(filepath.Join(dir, "app"), "the app executable"); err != nil {
		t.Fatal(err)
	}
	return c
}

func writeTestFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gouri dev runs the app from a temp dir; like tauri dev (target/debug), resources and
// sidecars are copied next to that binary so resolveResource and sidecars work in dev.
func TestDevBuildCopiesResourcesAndSidecarsNextToBinary(t *testing.T) {
	projectDir := copySmokeApp(t, "dev-res", map[string]any{
		"bundle": map[string]any{
			"resources":   map[string]string{"assets/model.bin": "models/model.bin"},
			"externalBin": []string{"binaries/helper"},
		},
	})
	triple, err := goTargetTriple(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(projectDir, "assets", "model.bin"), "model")
	writeTestFile(t, filepath.Join(projectDir, "binaries", "helper-"+triple+hostExeSuffix()), "sidecar")
	t.Setenv("GOOS", "")
	t.Setenv("GOARCH", "")
	binPath := filepath.Join(t.TempDir(), "gouri-dev-app"+hostExeSuffix())
	if _, err := (devProject{dir: projectDir, requireDist: true}).build(binPath, io.Discard); err != nil {
		t.Fatalf("dev build: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(filepath.Dir(binPath), "models", "model.bin")); err != nil || string(got) != "model" {
		t.Fatalf("resource not next to the dev binary: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(binPath), "helper"+hostExeSuffix())); err != nil {
		t.Fatalf("sidecar not next to the dev binary: %v", err)
	}
}
