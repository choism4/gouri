package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/bundletype"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin/updater"
)

// newInstallerFixture lays out a built app folder the way runLinuxBuild/runWindowsBuild
// leave it: executable, sidecar, a nested resource and a bundled library, all claimed.
func newInstallerFixture(t *testing.T, exeName, libName string) (appDir string, app builtApp) {
	t.Helper()
	appDir = t.TempDir()
	writeTestPNG(t, filepath.Join(appDir, "icons", "32x32.png"), 32)
	writeTestPNG(t, filepath.Join(appDir, "icons", "128x128.png"), 128)
	dir := filepath.Join(t.TempDir(), "out")
	claims := outputClaims{}
	add := func(rel, content, owner string, mode os.FileMode) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		writeTestFile(t, p, content)
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		if err := claims.claim(p, owner); err != nil {
			t.Fatal(err)
		}
	}
	add(exeName, "main-binary "+bundletype.Mark(), "the app executable", 0o755)
	add("helper"+filepath.Ext(exeName), "sidecar", `externalBin "bin/helper"`, 0o755)
	add("assets/data/a$b.txt", "resource", `bundle.resources "assets"`, 0o644)
	add("lib/"+libName, "library", "a bundled shared library", 0o755)
	add(exeName+".desktop", "portable entry", "the .desktop entry", 0o644)
	return appDir, builtApp{dir: dir, binaryName: exeName, claims: claims}
}

func installerTestConfig() core.Config {
	return core.Config{
		ProductName: "Demo App",
		Version:     "1.2.3",
		Identifier:  "com.example.demo",
		Bundle: core.BundleConfig{
			Icon:             []string{"icons/32x32.png", "icons/128x128.png"},
			ShortDescription: "A demo",
			LongDescription:  "Line one\n\nLine two",
			Homepage:         "https://example.com/demo",
			Linux:            &core.LinuxBundleConfig{Deb: &core.DebConfig{Depends: []string{"libfoo1"}, Section: "utils"}},
		},
	}
}

type arMember struct {
	name string
	data []byte
}

func readAr(t *testing.T, data []byte) []arMember {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("!<arch>\n")) {
		t.Fatalf("not an ar archive")
	}
	var out []arMember
	rest := data[8:]
	for len(rest) > 0 {
		if len(rest) < 60 || string(rest[58:60]) != "`\n" {
			t.Fatalf("bad ar header %q", rest[:min(60, len(rest))])
		}
		size, err := strconv.Atoi(strings.TrimSpace(string(rest[48:58])))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, arMember{name: strings.TrimSpace(string(rest[0:16])), data: rest[60 : 60+size]})
		rest = rest[60+size+size%2:]
	}
	return out
}

type tarEntry struct {
	hdr  *tar.Header
	data []byte
}

func readTarGz(t *testing.T, data []byte) map[string]tarEntry {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]tarEntry{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		out[h.Name] = tarEntry{hdr: h, data: b}
	}
}

// The .deb is laid out like tauri-bundler's: binaries in usr/bin, resources in
// usr/lib/<productName> (Tauri's resource_dir for installed apps), libraries where
// core.ResolveFramework finds them, a desktop entry and hicolor icons, plus control and
// md5sums that match the payload.
func TestBuildDebLayoutAndControl(t *testing.T) {
	appDir, app := newInstallerFixture(t, "demo-app", "libx.so")
	cfg := installerTestConfig()
	t.Setenv("SOURCE_DATE_EPOCH", "1700000000")
	debPath, err := buildDeb(appDir, t.TempDir(), cfg, app, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(debPath) != "Demo App_1.2.3_amd64.deb" {
		t.Fatalf("deb name = %s", filepath.Base(debPath))
	}
	raw, err := os.ReadFile(debPath)
	if err != nil {
		t.Fatal(err)
	}
	members := readAr(t, raw)
	if len(members) != 3 || members[0].name != "debian-binary" || string(members[0].data) != "2.0\n" ||
		members[1].name != "control.tar.gz" || members[2].name != "data.tar.gz" {
		t.Fatalf("ar members = %v", members)
	}
	data := readTarGz(t, members[2].data)
	want := map[string]int64{
		"./usr/bin/demo-app":                                  0o755,
		"./usr/bin/helper":                                    0o755,
		"./usr/lib/Demo App/assets/data/a$b.txt":              0o644,
		"./usr/lib/demo-app/libx.so":                          0o755,
		"./usr/share/applications/Demo App.desktop":           0o644,
		"./usr/share/icons/hicolor/32x32/apps/demo-app.png":   0o644,
		"./usr/share/icons/hicolor/128x128/apps/demo-app.png": 0o644,
	}
	var files []string
	for name, e := range data {
		if e.hdr.Typeflag == tar.TypeReg {
			files = append(files, name)
		}
		if e.hdr.Uid != 0 || e.hdr.Gid != 0 || e.hdr.ModTime.Unix() != 1700000000 {
			t.Errorf("%s: uid/gid %d/%d mtime %d", name, e.hdr.Uid, e.hdr.Gid, e.hdr.ModTime.Unix())
		}
	}
	if len(files) != len(want) {
		t.Fatalf("data files = %v", files)
	}
	for name, mode := range want {
		e, ok := data[name]
		if !ok {
			t.Fatalf("missing %s in %v", name, files)
		}
		if e.hdr.Mode != mode {
			t.Errorf("%s mode = %o, want %o", name, e.hdr.Mode, mode)
		}
	}
	for _, d := range []string{"./", "./usr/", "./usr/lib/", "./usr/lib/Demo App/assets/data/"} {
		if e, ok := data[d]; !ok || e.hdr.Typeflag != tar.TypeDir {
			t.Errorf("missing directory entry %s", d)
		}
	}
	if string(data["./usr/lib/Demo App/assets/data/a$b.txt"].data) != "resource" {
		t.Error("resource content changed")
	}
	desktop := string(data["./usr/share/applications/Demo App.desktop"].data)
	for _, line := range []string{"Exec=demo-app\n", "Icon=demo-app\n", "Name=Demo App\n", "Comment=A demo\n", "Type=Application\n"} {
		if !strings.Contains(desktop, line) {
			t.Errorf("desktop entry lacks %q:\n%s", line, desktop)
		}
	}

	control := readTarGz(t, members[1].data)
	ctl := string(control["./control"].data)
	for _, line := range []string{
		"Package: demo-app\n", "Version: 1.2.3\n", "Architecture: amd64\n", "Maintainer: example\n",
		"Section: utils\n", "Priority: optional\n", "Homepage: https://example.com/demo\n",
		"Depends: libwebkit2gtk-4.1-0, libgtk-3-0, libfoo1\n", "Description: A demo\n Line one\n .\n Line two\n",
	} {
		if !strings.Contains(ctl, line) {
			t.Errorf("control lacks %q:\n%s", line, ctl)
		}
	}
	sums := string(control["./md5sums"].data)
	for name, e := range data {
		if e.hdr.Typeflag != tar.TypeReg {
			continue
		}
		sum := md5.Sum(e.data)
		if !strings.Contains(sums, hex.EncodeToString(sum[:])+"  "+strings.TrimPrefix(name, "./")+"\n") {
			t.Errorf("md5sums lacks %s:\n%s", name, sums)
		}
	}

	// dpkg-deb (on Debian/Ubuntu hosts and CI) must accept the package.
	if dpkg, err := exec.LookPath("dpkg-deb"); err == nil {
		for _, args := range [][]string{{"--info", debPath}, {"--contents", debPath}} {
			if out, err := exec.Command(dpkg, args...).CombinedOutput(); err != nil {
				t.Fatalf("dpkg-deb %s: %v\n%s", args[0], err, out)
			}
		}
		out, err := exec.Command(dpkg, "--field", debPath, "Package", "Version", "Architecture").CombinedOutput()
		if err != nil || !strings.Contains(string(out), "Package: demo-app") {
			t.Fatalf("dpkg-deb --field: %v\n%s", err, out)
		}
	}
}

func TestLinuxInstallTreeRejectsCollisions(t *testing.T) {
	appDir, app := newInstallerFixture(t, "demo-app", "libx.so")
	cfg := installerTestConfig()
	// productName equal to the binary name puts resources and libraries in one directory.
	cfg.ProductName = "demo-app"
	p := filepath.Join(app.dir, "libx.so")
	writeTestFile(t, p, "clash")
	if err := app.claims.claim(p, `bundle.resources "libx.so"`); err != nil {
		t.Fatal(err)
	}
	if _, err := linuxInstallTree(appDir, cfg, app, ""); err == nil || !strings.Contains(err.Error(), "/usr/lib/demo-app/libx.so") {
		t.Fatalf("expected a collision error, got %v", err)
	}
}

func TestDebPackageName(t *testing.T) {
	for in, want := range map[string]string{
		"Demo App": "demo-app", "MyApp": "my-app", "HTTPServer": "http-server", "app2Go": "app2-go",
		"my_tool v2": "my-tool-v2", "Ünïcode Äpp": "ncode-pp",
	} {
		if got := debPackageName(in); got != want {
			t.Errorf("debPackageName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRenderNSIS(t *testing.T) {
	appDir, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	payload, err := windowsPayload(app)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) != 4 {
		t.Fatalf("payload = %+v (the portable .desktop entry must not be installed)", payload)
	}
	writeTestFile(t, filepath.Join(appDir, "LICENSE"), "MIT")
	writeTestFile(t, filepath.Join(appDir, "hooks.nsh"), "!macro NSIS_HOOK_PREINSTALL\n!macroend\n")
	writeTestFile(t, filepath.Join(appDir, "Custom.nsh"), "LangString x ${LANG_KOREAN} y")
	cfg := installerTestConfig()
	cfg.Version = "1.2.3+42"
	cfg.Bundle.Copyright = "Line one\nLine \"two\"\t$x"
	cfg.Bundle.LicenseFile = "LICENSE"
	cfg.Bundle.Windows = &core.WindowsBundleConfig{
		AllowDowngrades: new(bool),
		NSIS: &core.NSISConfig{
			InstallMode:             core.NSISInstallBoth,
			Languages:               []string{"English", "Korean", "Persian"},
			CustomLanguageFiles:     map[string]string{"Korean": "Custom.nsh"},
			DisplayLanguageSelector: true,
			Compression:             "zlib",
			StartMenuFolder:         "Demo Tools",
			InstallerHooks:          "hooks.nsh",
			MinimumWebview2Version:  "110.0.1531.0",
		},
	}
	cfg.Plugins = &core.PluginsConfig{Other: map[string]json.RawMessage{"deep-link": json.RawMessage(`{"desktop":{"schemes":["demo"]}}`)}}
	opts, err := resolveNSISOptions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	var warn strings.Builder
	data, err := nsisTemplateData(appDir, work, cfg, app, "x64", opts, &warn)
	if err != nil {
		t.Fatal(err)
	}
	data["additional_plugins_paths"] = []string{`C:\plugins`}
	tpl, err := nsisTemplateFS.ReadFile("nsis_template/installer.nsi")
	if err != nil {
		t.Fatal(err)
	}
	script, err := renderNSISTemplate(string(tpl), data)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		// A raw line break would end the command and turn the rest into script.
		`!define COPYRIGHT "Line one$\nLine $\"two$\"$\t$$x"`,
		`!define VERSIONWITHBUILD "1.2.3.42"`,
		`!define INSTALLMODE "both"`,
		`!define ALLOWDOWNGRADES "false"`,
		`!define MAINBINARYNAME "Demo App"`,
		`!define MAINBINARYSRCPATH "main\Demo App.exe"`,
		`!define STARTMENUFOLDER "Demo Tools"`,
		`!define MINIMUMWEBVIEW2VERSION "110.0.1531.0"`,
		`!define INSTALLWEBVIEW2MODE "downloadBootstrapper"`,
		`!define WEBVIEW2INSTALLERARGS "/silent"`,
		`SetCompressor /SOLID "zlib"`,
		`!insertmacro MUI_LANGUAGE "Korean"`,
		`!insertmacro MUI_LANGUAGE "Farsi"`,
		`!include "Korean_custom.nsh"`,
		`!include "English.nsh"`,
		`!include "Farsi.nsh"`,
		`!include "` + filepath.Join(appDir, "hooks.nsh") + `"`,
		`!addplugindir "C:\plugins"`,
		`!define LICENSE "license_file"`,
		`!define INSTALLERICON "icon.ico"`,
		`File /a "/oname=assets\data\a$$b.txt" "payload\0001.bin"`,
		`File /a "/oname=helper.exe" "payload\0002.bin"`,
		`WriteRegStr SHCTX "Software\Classes\demo" "URL Protocol" ""`,
	} {
		if !strings.Contains(script, line) {
			t.Errorf("NSIS script lacks %q", line)
		}
	}
	if testing.Verbose() {
		t.Log(script)
	}
	for _, l := range strings.Split(script, "\n") {
		if strings.HasPrefix(l, "Line ") {
			t.Errorf("a config value broke out onto its own script line: %q", l)
		}
	}
	for _, f := range []string{"license_file", "Korean_custom.nsh", "English.nsh", "Farsi.nsh", "utils.nsh", "FileAssociation.nsh", "icon.ico", `main/Demo App.exe`} {
		b, err := os.ReadFile(filepath.Join(work, filepath.FromSlash(f)))
		if err != nil {
			t.Errorf("work dir lacks %s: %v", f, err)
			continue
		}
		if strings.HasSuffix(f, ".nsh") || f == "license_file" {
			if !bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}) {
				t.Errorf("%s is written without a UTF-8 BOM", f)
			}
		}
	}
	if warn.Len() != 0 {
		t.Errorf("unexpected warnings: %s", warn.String())
	}
	if got := data["resources_ancestors"].([]string); strings.Join(got, ",") != `assets\data,assets,lib` {
		t.Errorf("resources_ancestors = %q, want deepest first", got)
	}

	for mode, ok := range map[string]bool{"": true, "currentUser": true, "perMachine": true, "both": true, "PerMachine": false} {
		cfg.Bundle.Windows.NSIS.InstallMode = mode
		if _, err := resolveNSISOptions(cfg); (err == nil) != ok {
			t.Errorf("installMode %q: err = %v", mode, err)
		}
	}
	cfg.Bundle.Windows.NSIS.InstallMode = ""
	for name, mutate := range map[string]func(c *core.Config){
		"installerTarget":     func(c *core.Config) { c.Bundle.Windows.NSIS.InstallerTarget = "arm64" },
		"compression":         func(c *core.Config) { c.Bundle.Windows.NSIS.Compression = "zstd" },
		"language":            func(c *core.Config) { c.Bundle.Windows.NSIS.Languages = []string{"Eng lish"} },
		"customLanguageFiles": func(c *core.Config) { c.Bundle.Windows.NSIS.CustomLanguageFiles = map[string]string{"German": "x.nsh"} },
		"fixedRuntime": func(c *core.Config) {
			c.Bundle.Windows.WebviewInstallMode = &core.WebviewInstallMode{Type: core.WebviewInstallFixedRuntime}
		},
		"version": func(c *core.Config) { c.Version = "1.2" },
	} {
		c := cfg
		w := *cfg.Bundle.Windows
		n := *w.NSIS
		w.NSIS = &n
		c.Bundle.Windows = &w
		mutate(&c)
		if _, err := resolveNSISOptions(c); err == nil {
			t.Errorf("%s: invalid setting accepted", name)
		}
	}
}

func TestNSISVersionAndEscape(t *testing.T) {
	for in, want := range map[string]string{"1.2.3": "1.2.3.0", "1.2.3+7": "1.2.3.7", "1.2.3-beta.1+abc": "1.2.3.0", "0.1.0-rc": "0.1.0.0"} {
		if got, err := nsisVersionWithBuild(in); err != nil || got != want {
			t.Errorf("nsisVersionWithBuild(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if got, want := nsisEscape("a\"$`\n\t\r"), "a$\\\"$$$\\`$\\n$\\t$\\r"; got != want {
		t.Errorf("nsisEscape = %q, want %q", got, want)
	}
}

func TestUUIDv5(t *testing.T) {
	// RFC 4122 v5 vector (Python's uuid docs): uuid5(NAMESPACE_DNS, "python.org").
	if got := uuidV5(uuidNamespaceDNS, "python.org"); got != "886313e1-3b8a-5372-9b90-0c9aee199e5d" {
		t.Fatalf("uuidV5 = %s", got)
	}
}

func TestResolveInstallerTargets(t *testing.T) {
	cfg := core.Config{ProductName: "Demo App", Version: "1.2.3", Bundle: core.BundleConfig{Targets: core.BundleTargets{"all"}}}
	for goos, want := range map[string]string{"linux": "deb,rpm,appimage", "windows": "nsis,msi", "darwin": "app,dmg"} {
		got, err := resolveInstallerTargets(cfg, "", false, goos)
		if err != nil || strings.Join(got, ",") != want {
			t.Errorf("%s: %v %v", goos, got, err)
		}
	}
	cfg.Bundle.Targets = core.BundleTargets{"deb", "nsis", "dmg"}
	if got, _ := resolveInstallerTargets(cfg, "", false, "linux"); strings.Join(got, ",") != "deb" {
		t.Errorf("config targets for another OS must be dropped: %v", got)
	}
	if got, _ := resolveInstallerTargets(cfg, "appimage", false, "linux"); strings.Join(got, ",") != "appimage" {
		t.Errorf("--bundles must override bundle.targets: %v", got)
	}
	if _, err := resolveInstallerTargets(cfg, "msi", false, "linux"); err == nil {
		t.Error("--bundles msi on linux must be an error")
	}
	if got, err := resolveInstallerTargets(cfg, "", true, "linux"); err != nil || len(got) != 0 {
		t.Errorf("--no-bundle: %v %v", got, err)
	}
	if _, err := resolveInstallerTargets(cfg, "deb", true, "linux"); err == nil {
		t.Error("--bundles with --no-bundle must be an error")
	}
	if got, err := resolveInstallerTargets(cfg, "rpm", false, "linux"); err != nil || strings.Join(got, ",") != "rpm" {
		t.Errorf("--bundles rpm on linux = %v, %v", got, err)
	}

	// Settings a selected format cannot honour stop the build before it compiles.
	bad := cfg
	bad.Bundle.Windows = &core.WindowsBundleConfig{NSIS: &core.NSISConfig{InstallMode: "allUsers"}, Wix: &core.WixConfig{UpgradeCode: "nope"}}
	if _, err := resolveInstallerTargets(bad, "nsis", false, "windows"); err == nil || !strings.Contains(err.Error(), "installMode") {
		t.Errorf("nsis with an unknown installMode: err = %v", err)
	}
	if _, err := resolveInstallerTargets(bad, "msi", false, "windows"); err == nil || !strings.Contains(err.Error(), "upgradeCode") {
		t.Errorf("msi with a bad upgradeCode: err = %v", err)
	}
	if _, err := resolveInstallerTargets(bad, "deb", false, "linux"); err != nil {
		t.Errorf("Windows-only settings must not affect a .deb build: %v", err)
	}
	bad.Bundle.Linux = &core.LinuxBundleConfig{Deb: &core.DebConfig{Depends: []string{"libfoo\nEssential: yes"}}}
	if _, err := resolveInstallerTargets(bad, "deb", false, "linux"); err == nil || !strings.Contains(err.Error(), "depends") {
		t.Errorf("a depends entry with a line break: err = %v", err)
	}
}

// With createUpdaterArtifacts the installer itself is the Tauri v2 updater artifact: the
// .deb is signed and listed under linux-<arch>-deb, and Gouri's updater plugin finds it
// and verifies its signature.
// TestInstallersNameTheirKind: each installer has a program that knows it, and the portable one stays as it is.
func TestInstallersNameTheirKind(t *testing.T) {
	appDir, app := newInstallerFixture(t, "demo-app", "libx.so")
	t.Setenv("GOARCH", "amd64")
	built, _, err := buildInstallers(appDir, t.TempDir(), installerTestConfig(), app, "linux", platformBuildOpts{installers: []string{core.BundleTargetDeb}}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(built[0])
	if err != nil {
		t.Fatal(err)
	}
	program := readTarGz(t, readAr(t, raw)[2].data)["./usr/bin/demo-app"]
	if string(program.data) != "main-binary __TAURI_BUNDLE_TYPE_VAR_DEB" || program.hdr.Mode != 0o755 {
		t.Errorf("the program of the package: %q %o", program.data, program.hdr.Mode)
	}
	if raw, err := os.ReadFile(filepath.Join(app.dir, "demo-app")); err != nil || string(raw) != "main-binary "+bundletype.Mark() {
		t.Errorf("the portable program: %q, %v", raw, err)
	}

	_, app = newInstallerFixture(t, "demo.exe", "x.dll")
	for target, want := range map[string]string{core.BundleTargetNSIS: "NSS", core.BundleTargetMSI: "MSI"} {
		marked, err := app.markBinary(t.TempDir(), target, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := windowsPayload(marked)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range payload {
			raw, err := os.ReadFile(f.src)
			if err != nil {
				t.Fatal(err)
			}
			if f.rel == "demo.exe" && string(raw) != "main-binary __TAURI_BUNDLE_TYPE_VAR_"+want {
				t.Errorf("%s: %q", target, raw)
			}
		}
	}

	// an application with an older library
	writeTestFile(t, filepath.Join(app.dir, "demo.exe"), "old")
	var notes bytes.Buffer
	if marked, err := app.markBinary(t.TempDir(), core.BundleTargetNSIS, &notes); err != nil || marked.marked != "" || !strings.Contains(notes.String(), "warning") {
		t.Errorf("%v %q %v", marked.marked, &notes, err)
	}
}

func TestInstallersAreSignedUpdaterArtifacts(t *testing.T) {
	pubkey := newUpdaterKeyEnv(t, "pw")
	appDir, app := newInstallerFixture(t, "demo-app", "libx.so")
	cfg := installerTestConfig()
	cfg.Bundle.CreateUpdaterArtifacts = core.UpdaterArtifactsOn
	cfg.Plugins = &core.PluginsConfig{Updater: &core.UpdaterPluginConfig{PubKey: pubkey}}
	out := t.TempDir()
	t.Setenv("GOARCH", "amd64")
	built, rep, err := buildInstallers(appDir, out, cfg, app, "linux",
		platformBuildOpts{installers: []string{core.BundleTargetDeb}, updater: updaterFlags{baseURL: "https://dl.example.com/1.2.3"}}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(built) != 1 || rep == nil || len(rep.Artifacts) != 1 || rep.Artifacts[0].SigPath != built[0]+".sig" {
		t.Fatalf("built %v report %+v", built, rep)
	}
	var m updaterManifest
	raw, err := os.ReadFile(filepath.Join(out, "latest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	entry, ok := m.Platforms["linux-x86_64-deb"]
	if !ok || m.Platforms["linux-x86_64"] != entry || entry.URL != "https://dl.example.com/1.2.3/Demo%20App_1.2.3_amd64.deb" {
		t.Fatalf("manifest = %s", raw)
	}
	if err := updater.VerifyMinisignFile(pubkey, built[0], entry.Signature); err != nil {
		t.Fatalf("Gouri's updater rejects the .deb signature: %v", err)
	}
}

func TestV1CompatibleListsArchiveNotInstaller(t *testing.T) {
	dir := t.TempDir()
	inst := filepath.Join(dir, "Demo App_1.2.3_x64-setup.exe")
	writeTestFile(t, inst, "installer-bytes")
	zipPath := strings.TrimSuffix(inst, ".exe") + ".nsis.zip"
	if err := createSingleFileZip(inst, zipPath); err != nil {
		t.Fatal(err)
	}
	tgz := filepath.Join(dir, "x.AppImage.tar.gz")
	if err := createSingleFileTarGz(inst, tgz); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(tgz)
	if e := readTarGz(t, raw); string(e[filepath.Base(inst)].data) != "installer-bytes" {
		t.Fatalf("tar.gz entries = %v", e)
	}
	arts := []signedUpdaterArtifact{
		{Path: inst, Installer: "nsis", signature: "S1", unlisted: true},
		{Path: zipPath, Installer: "nsis", signature: "S2"},
	}
	manifest := filepath.Join(dir, "latest.json")
	if err := writeUpdaterManifest(manifest, "1.2.3", "", "https://dl.example.com", "windows", "amd64", arts, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(manifest)
	if !strings.Contains(string(data), "Demo%20App_1.2.3_x64-setup.nsis.zip") || strings.Contains(string(data), `"S1"`) {
		t.Fatalf("v1Compatible manifest must list the archive only:\n%s", data)
	}
	if !strings.Contains(string(data), `"windows-x86_64-nsis"`) || !strings.Contains(string(data), `"windows-x86_64"`) {
		t.Fatalf("manifest keys:\n%s", data)
	}
}

func TestEncodeICORoundTrip(t *testing.T) {
	appDir := t.TempDir()
	writeTestPNG(t, filepath.Join(appDir, "icons", "icon.png"), 64)
	_, images, err := loadWindowsIcon(appDir, []string{"icons/icon.png"})
	if err != nil || len(images) == 0 {
		t.Fatalf("load icon: %v", err)
	}
	back, err := parseICO(encodeICO(images))
	if err != nil || len(back) != len(images) || !bytes.Equal(back[0].data, images[0].data) {
		t.Fatalf("ico round trip: %v", err)
	}
}

func TestStagePayloadUsesNeutralSourceNames(t *testing.T) {
	_, app := newInstallerFixture(t, "Demo App.exe", "x.dll")
	payload, err := windowsPayload(app)
	if err != nil {
		t.Fatal(err)
	}
	staged, err := stagePayload(payload, filepath.Join(t.TempDir(), "payload"))
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range staged {
		if strings.ContainsAny(filepath.Base(f.src), "$ ") || f.rel != payload[i].rel {
			t.Fatalf("staged %+v from %+v", f, payload[i])
		}
		a, _ := os.ReadFile(f.src)
		b, _ := os.ReadFile(payload[i].src)
		if !bytes.Equal(a, b) {
			t.Fatalf("staged %s differs", f.rel)
		}
	}
}

func TestLinuxTrayCargoTargets(t *testing.T) {
	t.Setenv("TAURI_LINUX_AYATANA_APPINDICATOR", "true")
	t.Setenv("GOARCH", "amd64")
	cfg := core.Config{ProductName: "Demo", Build: core.BuildConfig{TauriTargets: map[string]core.TauriTarget{"arm64": {TrayIcon: true}, "386": {TrayIcon: true}}}}
	for _, tc := range []struct {
		goarch, deb string
		tray        bool
	}{
		{"amd64", "amd64", false}, {"arm64", "arm64", true}, {"386", "i386", true}, {"arm", "armhf", false},
	} {
		text, err := renderDebControl(cfg, tc.goarch, 1)
		if err != nil || !strings.Contains(text, "Architecture: "+tc.deb+"\n") || strings.Contains(text, "appindicator") != tc.tray {
			t.Errorf("%s: %q, %v", tc.goarch, text, err)
		}
		if libs := defaultRpmRequires(cfg, tc.goarch); strings.Contains(strings.Join(libs, ","), "appindicator") != tc.tray {
			t.Errorf("%s: %v", tc.goarch, libs)
		}
	}
}

func TestLinuxTrayDependencies(t *testing.T) {
	for _, tt := range []struct{ env, name string }{
		{"true", "libayatana-appindicator3"}, {"1", "libayatana-appindicator3"}, {"0", "libappindicator3"}, {"false", "libappindicator3"},
	} {
		t.Setenv("TAURI_LINUX_AYATANA_APPINDICATOR", tt.env)
		cfg := core.Config{ProductName: "Demo", Build: core.BuildConfig{CargoPackageName: "demo", CargoTrayIcon: true}}
		cfg.Bundle.Linux = &core.LinuxBundleConfig{Deb: &core.DebConfig{Depends: []string{"extra"}}}
		got, err := renderDebControl(cfg, "arm64", 10)
		if err != nil || !strings.Contains(got, "Depends: extra, "+tt.name+"-1, libwebkit2gtk-4.1-0, libgtk-3-0\n") {
			t.Errorf("deb: %s, %v", got, err)
		}
		for arch, suffix := range map[string]string{"amd64": "()(64bit)", "arm64": "()(64bit)", "riscv64": "()(64bit)", "arm": ""} {
			libs := defaultRpmRequires(cfg, arch)
			if len(libs) != 3 || libs[0] != tt.name+".so.1"+suffix {
				t.Errorf("%s: %v", arch, libs)
			}
		}
		cfg.Build.CargoTrayIcon = false
		if linuxTrayLibrary(cfg, "amd64") != "" {
			t.Fatal("a tray dependency without a tray")
		}
		cfg.App.TrayIcon = &core.TrayIconConfig{}
		if linuxTrayLibrary(cfg, "amd64") != tt.name {
			t.Fatal("missing dependency for configured tray")
		}
	}
}

func TestDebMaintainerOrder(t *testing.T) {
	cfg := core.Config{ProductName: "Viewer", Identifier: "org.example.viewer"}
	for _, tt := range []struct {
		authors             []string
		publisher, expected string
	}{
		{[]string{"A", "B <b@example.org>"}, "Company", "A, B <b@example.org>"},
		{[]string{"A\nField: extra"}, "Company", "A Field: extra"},
		{nil, "Company", "Company"}, {nil, "", "example"},
	} {
		cfg.Build.CargoAuthors = tt.authors
		cfg.Bundle.Publisher = tt.publisher
		control, err := renderDebControl(cfg, "amd64", 42)
		if err != nil || !strings.Contains(control, "\nMaintainer: "+tt.expected+"\n") {
			t.Errorf("control: %s, err: %v", control, err)
		}
	}
}

func TestTauriPackageActivation(t *testing.T) {
	for _, tt := range []struct{ raw, flag, expected string }{
		{`{"active":true}`, "", "deb,rpm,appimage"},
		{`{"active":true,"targets":[]}`, "", ""},
		{`{"active":false,"targets":"all"}`, "", ""},
		{`{"active":false,"targets":"all"}`, "deb", "deb"},
		{`{"active":true,"targets":["dmg","rpm"]}`, "", "rpm"},
		{`{"targets":["deb"]}`, "", "deb"},
		{`{}`, "", ""},
	} {
		cfg, err := core.ParseConfig([]byte(`{"productName":"Viewer","version":"0.1.0","identifier":"org.example.viewer","bundle":` + tt.raw + `}`))
		if err != nil {
			t.Fatal(err)
		}
		got, err := resolveInstallerTargets(cfg, tt.flag, false, "linux")
		if err != nil || strings.Join(got, ",") != tt.expected {
			t.Errorf("targets for %s with %q: %q %v", tt.raw, tt.flag, got, err)
		}
	}
}
