package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/minisign"
	"github.com/choism4/gouri/pkg/plugin/updater"
)

// newUpdaterKeyEnv generates a password-protected key pair, exports it through the
// TAURI_SIGNING_* variables the Tauri CLI reads, and returns the Tauri-encoded public key.
func newUpdaterKeyEnv(t *testing.T, password string) string {
	t.Helper()
	pub, _, box, err := minisign.GenerateKeyPair(password)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range append(append([]string{}, signingKeyEnvs...), signingKeyPasswordEnvs...) {
		t.Setenv(n, "")
	}
	t.Setenv("TAURI_SIGNING_PRIVATE_KEY", base64.StdEncoding.EncodeToString(box))
	t.Setenv("TAURI_SIGNING_PRIVATE_KEY_PASSWORD", password)
	return pub.TauriString()
}

// writeFakeAppBundle creates a minimal .app tree with an executable and a framework-style
// symlink, which the updater archive must preserve.
func writeFakeAppBundle(t *testing.T, dir, name, marker string) string {
	t.Helper()
	app := filepath.Join(dir, name+".app")
	macos := filepath.Join(app, "Contents", "MacOS")
	if err := os.MkdirAll(macos, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(app, "Contents", "Info.plist"), "<plist>"+marker+"</plist>")
	if err := os.WriteFile(filepath.Join(macos, name), []byte("#!/bin/sh\necho "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("MacOS/"+name, filepath.Join(app, "Contents", "current")); err != nil {
		t.Fatal(err)
	}
	return app
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func updaterTestConfig(pubkey, version string) core.Config {
	return core.Config{
		ProductName: "Update Demo",
		Version:     version,
		Identifier:  "com.example.updatedemo",
		Bundle:      core.BundleConfig{CreateUpdaterArtifacts: core.UpdaterArtifactsOn},
		Plugins:     &core.PluginsConfig{Updater: &core.UpdaterPluginConfig{PubKey: pubkey}},
	}
}

// The macOS updater artifact, its .sig and latest.json are consumed end to end by Gouri's
// updater plugin: check finds the release, download verifies the minisign signature with the
// configured public key, and install swaps the .app from the archive.
func TestUpdaterArtifactsInstallThroughGouriUpdater(t *testing.T) {
	pubkey := newUpdaterKeyEnv(t, "s3cret")
	work := t.TempDir()
	out := filepath.Join(work, "out")
	app := writeFakeAppBundle(t, out, "Update Demo", "v2-marker")
	archive := app + ".tar.gz"
	if err := createTarGz(app, archive); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.Handle("/releases/", http.StripPrefix("/releases/", http.FileServer(http.Dir(out))))

	cfg := updaterTestConfig(pubkey, "2.0.0")
	flags := updaterFlags{baseURL: srv.URL + "/releases", notes: "Second release"}
	if err := checkUpdaterConfig(cfg, flags); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	rep, err := produceUpdaterArtifacts(work, out, cfg, flags, "darwin", runtime.GOARCH,
		[]updaterArtifact{{Path: archive, Installer: "app"}}, &warn)
	if err != nil {
		t.Fatal(err)
	}
	if warn.Len() != 0 {
		t.Fatalf("unexpected warning: %s", warn.String())
	}
	sigBytes, err := os.ReadFile(archive + ".sig")
	if err != nil {
		t.Fatal(err)
	}
	sig, err := minisign.ParseTauriSignature(string(sigBytes))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sig.TrustedComment, "timestamp:") || !strings.HasSuffix(sig.TrustedComment, "\tfile:Update Demo.app.tar.gz\tversion:2.0.0") {
		t.Fatalf("trusted comment = %q", sig.TrustedComment)
	}

	var manifest updaterManifest
	data, err := os.ReadFile(rep.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	arch, _ := updaterArch(runtime.GOARCH)
	target := "darwin-" + arch
	for _, key := range []string{target, target + "-app"} {
		p, ok := manifest.Platforms[key]
		if !ok || p.Signature != string(sigBytes) || p.URL != srv.URL+"/releases/Update%20Demo.app.tar.gz" {
			t.Fatalf("platform %s = %+v (ok=%v)", key, p, ok)
		}
	}
	if manifest.Version != "2.0.0" || manifest.Notes != "Second release" {
		t.Fatalf("manifest = %+v", manifest)
	}
	if _, err := time.Parse(time.RFC3339, manifest.PubDate); err != nil {
		t.Fatalf("pub_date %q: %v", manifest.PubDate, err)
	}

	// Gouri's updater plugin, configured like a v1.0.0 app with the same public key.
	installed := filepath.Join(work, "Applications", "Update Demo.app")
	writeFakeAppBundle(t, filepath.Dir(installed), "Update Demo", "v1-marker")
	p := updater.New(
		updater.WithEndpoints(srv.URL+"/releases/latest.json"),
		updater.WithCurrentVersion("1.0.0"),
		updater.WithTarget(target),
		updater.WithPublicKey(pubkey),
		updater.WithDownloadDir(t.TempDir()),
		updater.WithInstaller(updater.NewBundleInstaller(installed, false)),
	)
	ctx := context.Background()
	info, err := p.Check(ctx, updater.CheckOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !info.Available || info.Version != "2.0.0" {
		t.Fatalf("check = %+v", info)
	}
	if err := p.DownloadAndInstall(ctx, info.RID, nil, nil); err != nil {
		t.Fatalf("download and install: %v", err)
	}
	plist, err := os.ReadFile(filepath.Join(installed, "Contents", "Info.plist"))
	if err != nil || !strings.Contains(string(plist), "v2-marker") {
		t.Fatalf("installed bundle was not replaced: %q %v", plist, err)
	}
	if link, err := os.Readlink(filepath.Join(installed, "Contents", "current")); err != nil || link != "MacOS/Update Demo" {
		t.Fatalf("symlink not preserved: %q %v", link, err)
	}

	// A tampered archive is rejected by the same updater.
	if err := os.WriteFile(archive, append(mustRead(t, archive), 0), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err = p.Check(ctx, updater.CheckOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.DownloadAndInstall(ctx, info.RID, nil, nil); err == nil {
		t.Fatal("tampered archive was installed")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Builds on other OSes add their platforms to the same latest.json; a new version starts a
// fresh manifest.
func TestUpdaterManifestMergesPlatformsForSameVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "latest.json")
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	mac := []signedUpdaterArtifact{{Path: "/x/App.app.tar.gz", Installer: "app", signature: "sig-mac"}}
	if err := writeUpdaterManifest(path, "1.2.0", "notes", "https://example.com/dl/", "darwin", "arm64", mac, now); err != nil {
		t.Fatal(err)
	}
	linux := []signedUpdaterArtifact{
		{Path: "/x/app_1.2.0_amd64.deb", Installer: "deb", signature: "sig-deb"},
		{Path: "/x/app_1.2.0_amd64.AppImage", Installer: "appimage", signature: "sig-appimage"},
	}
	if err := writeUpdaterManifest(path, "v1.2.0", "", "https://example.com/dl", "linux", "amd64", linux, now); err != nil {
		t.Fatal(err)
	}
	var m updaterManifest
	if err := json.Unmarshal(mustRead(t, path), &m); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"darwin-aarch64":        "sig-mac",
		"darwin-aarch64-app":    "sig-mac",
		"linux-x86_64":          "sig-appimage", // AppImage is preferred for the plain key
		"linux-x86_64-appimage": "sig-appimage",
		"linux-x86_64-deb":      "sig-deb",
	}
	if len(m.Platforms) != len(want) || m.Notes != "notes" {
		t.Fatalf("manifest = %+v", m)
	}
	for k, sig := range want {
		if m.Platforms[k].Signature != sig {
			t.Errorf("%s signature = %q, want %q", k, m.Platforms[k].Signature, sig)
		}
	}
	if m.Platforms["linux-x86_64-deb"].URL != "https://example.com/dl/app_1.2.0_amd64.deb" {
		t.Fatalf("deb url = %q", m.Platforms["linux-x86_64-deb"].URL)
	}

	if err := writeUpdaterManifest(path, "1.3.0", "", "https://example.com/dl", "windows", "amd64",
		[]signedUpdaterArtifact{{Path: "/x/App_1.3.0_x64-setup.exe", Installer: "nsis", signature: "sig-nsis"}}, now); err != nil {
		t.Fatal(err)
	}
	m = updaterManifest{}
	if err := json.Unmarshal(mustRead(t, path), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Platforms) != 2 || m.Platforms["windows-x86_64-nsis"].Signature != "sig-nsis" || m.Version != "1.3.0" {
		t.Fatalf("new version manifest = %+v", m)
	}
}

func TestCheckUpdaterConfigErrors(t *testing.T) {
	for _, n := range append(append([]string{}, signingKeyEnvs...), signingKeyPasswordEnvs...) {
		t.Setenv(n, "")
	}
	cfg := updaterTestConfig("", "1.0.0")
	if err := checkUpdaterConfig(cfg, updaterFlags{}); err == nil || !strings.Contains(err.Error(), "plugins.updater.pubkey") {
		t.Fatalf("missing pubkey: %v", err)
	}
	cfg.Plugins.Updater.PubKey = "x"
	if err := checkUpdaterConfig(cfg, updaterFlags{}); err == nil || !strings.Contains(err.Error(), "TAURI_SIGNING_PRIVATE_KEY") {
		t.Fatalf("missing private key: %v", err)
	}
	t.Setenv("TAURI_SIGNING_PRIVATE_KEY", "x")
	if err := checkUpdaterConfig(cfg, updaterFlags{baseURL: "releases/"}); err == nil || !strings.Contains(err.Error(), "absolute URL") {
		t.Fatalf("relative base URL: %v", err)
	}
	off := cfg
	off.Bundle.CreateUpdaterArtifacts = core.UpdaterArtifactsOff
	if err := checkUpdaterConfig(off, updaterFlags{baseURL: "https://x"}); err == nil {
		t.Fatal("expected --updater-base-url without createUpdaterArtifacts to fail")
	}
}

// A signing key that does not match plugins.updater.pubkey still signs (key rotation) but
// warns, like tauri-cli.
func TestUpdaterKeyMismatchWarns(t *testing.T) {
	newUpdaterKeyEnv(t, "")
	other, _, _, err := minisign.GenerateKeyPair("")
	if err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	if _, err := loadUpdaterKeys(t.TempDir(), updaterTestConfig(other.TauriString(), "1.0.0"), &warn); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warn.String(), "does not match plugins.updater.pubkey") {
		t.Fatalf("expected a key mismatch warning, got %q", warn.String())
	}
}

// `gouri signer generate` and `gouri signer sign` produce files tauri-plugin-updater and
// Gouri's updater accept.
func TestSignerCommands(t *testing.T) {
	for _, n := range append(append([]string{}, signingKeyEnvs...), signingKeyPasswordEnvs...) {
		t.Setenv(n, "")
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "keys", "updater.key")
	var stdout, stderr bytes.Buffer
	if err := dispatch([]string{"signer", "generate", "-w", keyPath, "-p", "pw"}, &stdout, &stderr); err != nil {
		t.Fatalf("generate: %v\n%s", err, stderr.String())
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(keyPath); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("private key mode = %v, %v", info.Mode().Perm(), err)
		}
	}
	if err := dispatch([]string{"signer", "generate", "-w", keyPath}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected refusal to overwrite, got %v", err)
	}
	pubkey := strings.TrimSpace(string(mustRead(t, keyPath+".pub")))

	file := filepath.Join(dir, "App_1.0.0_x64-setup.exe")
	writeFile(t, file, "installer bytes")
	stdout.Reset()
	if err := dispatch([]string{"signer", "sign", "-f", keyPath, "-p", "pw", "--app-version", "1.0.0", file}, &stdout, &stderr); err != nil {
		t.Fatalf("sign: %v\n%s", err, stderr.String())
	}
	sig := string(mustRead(t, file+".sig"))
	if !strings.Contains(stdout.String(), sig) {
		t.Fatalf("stdout does not show the signature:\n%s", stdout.String())
	}
	if err := updater.VerifyMinisignFile(pubkey, file, sig); err != nil {
		t.Fatalf("Gouri updater rejected the signature: %v", err)
	}
	if err := dispatch([]string{"signer", "sign", "-f", keyPath, "-p", "wrong", file}, &stdout, &stderr); err == nil {
		t.Fatal("expected a wrong password to fail")
	}
}

func TestBuildNoBundleSkipsUpdaterPackaging(t *testing.T) {
	for _, name := range signingKeyEnvs {
		t.Setenv(name, "")
	}
	dir := pageApp(t, "reader")
	const config = `{
		"productName":"Reader","version":"1.0.0","identifier":"org.example.reader",
		"build":{"frontendDist":"dist","cargoPackageName":"reader-lib","cargoBinaryName":"reader-cli"},
		"bundle":{"targets":"all","createUpdaterArtifacts":true},
		"plugins":{"updater":{"pubkey":"test-public-key"}}
	}`
	writeFiles(t, dir, map[string]string{core.ConfigFileName: config})
	args := []string{"build", "--dir", dir, "--out", filepath.Join(t.TempDir(), "out"), "--json"}
	var stdout, stderr bytes.Buffer
	if err := dispatch(append(args, "--no-bundle"), &stdout, &stderr); err != nil {
		t.Fatalf("build without packaging: %v\n%s", err, stderr.String())
	}
	var report BuildReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(report.BinaryPath) != "reader-cli"+hostExeSuffix() || report.ProductName != "Reader" {
		t.Fatalf("display and executable names: %+v", report)
	}
	if !exists(report.BinaryPath) || report.Updater != nil || len(report.Installers) != 0 || report.DMGPath != "" {
		t.Fatalf("expected only the app, got %+v", report)
	}
	if got := string(mustRead(t, filepath.Join(dir, core.ConfigFileName))); got != config {
		t.Fatalf("config changed: %s", got)
	}
	for _, flag := range []string{"--updater-base-url", "--updater-notes", "--updater-manifest"} {
		if err := dispatch(append(args, "--no-bundle", flag, "value"), &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--no-bundle") {
			t.Errorf("%s with --no-bundle: %v", flag, err)
		}
	}
	if err := dispatch(args, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "TAURI_SIGNING_PRIVATE_KEY") {
		t.Fatalf("a packaged build must still require a signing key: %v", err)
	}
	if err := dispatch(append(args, "--no-bundle", "--dmg"), &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--dmg") {
		t.Fatalf("conflicting flags: %v", err)
	}
	inactive := args
	writeFiles(t, dir, map[string]string{core.ConfigFileName: strings.Replace(config, `"targets":"all"`, `"active":false,"targets":"all"`, 1)})
	stdout.Reset()
	if err := dispatch(inactive, &stdout, &stderr); err != nil {
		t.Fatalf("inactive bundle: %v", err)
	}
	var disabled BuildReport
	if err := json.Unmarshal(stdout.Bytes(), &disabled); err != nil || disabled.BinaryPath == "" || len(disabled.Installers) != 0 || disabled.Updater != nil {
		t.Fatalf("inactive build %v: %s", err, stdout.String())
	}
	if err := dispatch(append(inactive, "--bundles", "all"), &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "TAURI_SIGNING_PRIVATE_KEY") {
		t.Fatalf("explicit --bundles should restore updater checks: %v", err)
	}
}

func TestBuildNoSignDoesNotRequireReleaseCredentials(t *testing.T) {
	for _, name := range signingKeyEnvs {
		t.Setenv(name, "")
	}
	// Local packaging must not try the configured distribution identity.
	t.Setenv("GOURI_CODESIGN_IDENTITY", "Uninstalled Test Identity")
	t.Setenv("TAURI_SIGNING_RPM_KEY", "unused-for-this-build")
	dir := pageApp(t, "local build")
	const config = `{
		"productName":"Reader","version":"1.0.0","identifier":"org.example.reader",
		"build":{"frontendDist":"dist"},
		"bundle":{"createUpdaterArtifacts":true,"macOS":{"entitlements":"missing.plist"}},
		"plugins":{"updater":{"pubkey":"test-public-key"}}
	}`
	writeFiles(t, dir, map[string]string{core.ConfigFileName: config})
	out := t.TempDir()
	args := []string{"build", "--dir", dir, "--out", out, "--no-sign", "--json"}
	if resolveTargetOS() == "linux" {
		args = append(args, "--bundles", "deb,rpm")
	}
	var stdout, stderr bytes.Buffer
	if err := dispatch(args, &stdout, &stderr); err != nil {
		t.Fatalf("local build: %v\n%s", err, stderr.String())
	}
	var report BuildReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !exists(report.BinaryPath) || report.Signed || report.SigningIdentity != "" || report.Updater != nil || report.Notarized {
		t.Fatalf("unexpected signing result %+v", report)
	}
	if !strings.Contains(stderr.String(), "--no-sign") {
		t.Errorf("missing unsigned build warning: %s", stderr.String())
	}
	if resolveTargetOS() == "linux" && len(report.Installers) != 2 {
		t.Errorf("missing installers: %+v", report.Installers)
	}
	for _, file := range report.Installers {
		if !exists(file) || exists(file+".sig") {
			t.Errorf("missing installer or unexpected signature for %q", file)
		}
	}
	if exists(filepath.Join(out, "latest.json")) || string(mustRead(t, filepath.Join(dir, core.ConfigFileName))) != config {
		t.Error("unexpected updater manifest or modified config")
	}
	for _, extra := range [][]string{{"--notarize"}, {"--sign-identity", "id"}, {"--entitlements", "file"}, {"--hardened-runtime"}, {"--notary-profile", "profile"}, {"--updater-base-url", "https://example.org"}, {"--updater-manifest", "latest.json"}, {"--updater-notes", "notes"}} {
		if err := dispatch(append(args, extra...), &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--no-sign") {
			t.Errorf("%v with --no-sign: %v", extra, err)
		}
	}
}
