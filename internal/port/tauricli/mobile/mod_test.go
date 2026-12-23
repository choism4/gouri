// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/mod.rs (tests), plus tests for
// GetApp, EnsureInit, EnsureGradlew, DevHost, and EnvVars.

package mobile

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
)

func TestDetectsLocalhostDevURLs(t *testing.T) {
	for _, raw := range []string{
		"http://localhost:1420",
		"http://LOCALHOST:1420",
		"HTTP://LOCALHOST",
		"http://127.0.0.1:1420",
		"http://127.0.0.1.:1420",
		"http://127.1:1420",
		"http://0:1420",
		"http://0x7f.1:1420",
		"http://0x7f000001:1420",
		"http://2130706433:1420",
		"http://017700000001:1420",
		"http://0.0.0.0:1420",
		"http://[::1]:1420",
		"http://[::]:1420",
		"tauri://[::1]",
		"tauri://[::]",
		"http://\uff4cocalhost:1420",
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !IsLocalhostURL(u) {
			t.Errorf("expected IsLocalhostURL(%q) = true", raw)
		}
	}

	for _, raw := range []string{
		"http://192.168.0.10:1420",
		"http://example.com",
		"http://[fe80::1]:1420",
		"tauri://127.0.0.1",
		"tauri://0.0.0.0",
		"http://[::ffff:127.0.0.1]:1420",
		"http://[::ffff:0.0.0.0]:1420",
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if IsLocalhostURL(u) {
			t.Errorf("expected IsLocalhostURL(%q) = false", raw)
		}
	}
}

func TestCliOptionsJSON(t *testing.T) {
	opts := CliOptions{
		Dev:        true,
		Features:   []string{"f1"},
		Args:       []string{"--flag"},
		NoiseLevel: cm.NoiseLevelFranklyQuitePedantic,
		Vars:       map[string]string{"K": "V"},
		Config:     []json.RawMessage{json.RawMessage(`{"app":{"windows":[]}}`)},
	}
	b, err := json.Marshal(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"noise_level":"FranklyQuitePedantic"`) {
		t.Errorf("expected serde string noise_level, got %s", string(b))
	}
	if !strings.Contains(string(b), `"config":[{"app":{"windows":[]}}]`) {
		t.Errorf("expected raw JSON config array, got %s", string(b))
	}
	var round CliOptions
	if err := json.Unmarshal(b, &round); err != nil {
		t.Fatal(err)
	}
	if round.NoiseLevel != cm.NoiseLevelFranklyQuitePedantic || len(round.Config) != 1 {
		t.Errorf("roundtrip mismatch: %+v", round)
	}
}

func TestDetectsSecretEnvVars(t *testing.T) {
	notSecrets := []string{
		"CARGO_TARGET_DIR",
		"CARGO_PKG_AUTHORS",
		"TAURI_DEV_HOST",
		"TAURI_DEV_ROOT_CERTIFICATE",
		"RUST_LOG",
		"PATH",
		"CARGO_REGISTRY_TOKEN",
		"CARGO_REGISTRIES_MY_REGISTRY_TOKEN",
		"CARGO_REGISTRY_CREDENTIAL_PROVIDER",
		"CARGO_REGISTRIES_MY_REGISTRY_CREDENTIAL_PROVIDER",
		"CARGO_REGISTRY_GLOBAL_CREDENTIAL_PROVIDERS",
		"CARGO_CREDENTIAL_ALIAS_MY_PROVIDER",
		"CARGO_REGISTRIES_MY_REGISTRY_SECRET_KEY_SUBJECT",
	}
	for _, name := range notSecrets {
		if IsSecretEnvVar(name) {
			t.Errorf("%s is not a secret", name)
		}
	}

	secrets := []string{
		"CARGO_REGISTRY_SECRET_KEY",
		"CARGO_REGISTRIES_MY_REGISTRY_SECRET_KEY",
		"TAURI_SIGNING_PRIVATE_KEY_PASSWORD",
		"TAURI_CLOUD_Secret",
		"RUST_api_token",
		"APPLE_API_KEY",
		"APPLE_API_KEY_PATH",
		"APPLE_CERTIFICATE_PASSWORD",
		"TAURI_PRIVATE_KEY",
		"TAURI_SIGNING_PRIVATE_KEY_PATH",
		"TAURI_SIGNING_RPM_KEY",
		"TAURI_SIGNING_RPM_KEY_PASSPHRASE",
		"AWS_SECRET_ACCESS_KEY",
		"AWS_ACCESS_KEY_ID",
		"ANDROID_KEYSTORE_PASSWD",
	}
	for _, name := range secrets {
		if !IsSecretEnvVar(name) {
			t.Errorf("%s is a secret", name)
		}
	}
}

func TestTokenMatches(t *testing.T) {
	if !TokenMatches("abc123", "abc123") {
		t.Error("expected matching tokens to return true")
	}
	if TokenMatches("abc123", "abc124") {
		t.Error("expected differing tokens to return false")
	}
	if TokenMatches("abc123", "abc12") {
		t.Error("expected different-length tokens to return false")
	}
}

func TestOptionsServerFileDoesNotFollowSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test is unix-only, matching upstream #[cfg(unix)]")
	}
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".tauri", "cli-options-server.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, path); err != nil {
		t.Fatal(err)
	}

	if err := WriteOptionsServerFile(path, "contents"); err != nil {
		t.Fatal(err)
	}

	gotVictim, err := os.ReadFile(victim)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotVictim) != "untouched" {
		t.Errorf("victim was modified: %q", string(gotVictim))
	}
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		t.Error("path should no longer be a symlink")
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 0600", fi.Mode().Perm())
	}
	gotContents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotContents) != "contents" {
		t.Errorf("path contents = %q, want contents", string(gotContents))
	}
	gi, err := os.ReadFile(filepath.Join(dir, ".tauri", ".gitignore"))
	if err != nil || string(gi) != "*\n" {
		t.Errorf(".gitignore = %q err=%v, want *\\n", string(gi), err)
	}
}

type fakeAppSettings struct {
	appName string
	hasApp  bool
	libName string
	hasLib  bool
	outDir  string
}

func (f fakeAppSettings) AppName() (string, bool) { return f.appName, f.hasApp }
func (f fakeAppSettings) LibName() (string, bool) { return f.libName, f.hasLib }
func (f fakeAppSettings) OutDir(debug bool, target, tauriDir string) (string, error) {
	mode := "release"
	if debug {
		mode = "debug"
	}
	return filepath.Join(f.outDir, target, mode), nil
}

func TestGetApp(t *testing.T) {
	root := t.TempDir()
	product := "My Product"

	// Android replaces '-' with '_'
	a, err := GetApp(TargetAndroid, TauriConfig{
		Identifier:  "com.example.my-app",
		ProductName: &product,
	}, fakeAppSettings{appName: "MyApp", hasApp: true, outDir: filepath.Join(root, "out")}, root)
	if err != nil {
		t.Fatal(err)
	}
	if a.Identifier() != "com.example.my_app" {
		t.Errorf("android identifier = %q, want com.example.my_app", a.Identifier())
	}
	if a.Name() != "MyApp" {
		t.Errorf("name = %q, want MyApp", a.Name())
	}
	if a.LibName() != "my_app" {
		t.Errorf("libName = %q, want my_app", a.LibName())
	}
	if a.StylizedName() != "My Product" {
		t.Errorf("stylized = %q, want My Product", a.StylizedName())
	}
	if got := a.TargetDir("aarch64-linux-android", cm.ProfileDebug); !strings.HasSuffix(got, filepath.Join("aarch64-linux-android", "debug")) {
		t.Errorf("TargetDir = %q", got)
	}

	// iOS replaces '_' with '-'
	iosApp, err := GetApp(TargetIos, TauriConfig{
		Identifier: "com.example.my_app",
	}, fakeAppSettings{}, root)
	if err != nil {
		t.Fatal(err)
	}
	if iosApp.Identifier() != "com.example.my-app" {
		t.Errorf("ios identifier = %q, want com.example.my-app", iosApp.Identifier())
	}
	if iosApp.Name() != "app" {
		t.Errorf("default app name = %q, want app", iosApp.Name())
	}
	if iosApp.StylizedName() != "app" {
		t.Errorf("default stylized = %q, want app", iosApp.StylizedName())
	}

	// Empty identifier returns ErrEmptyIdentifier instead of os.Exit(1)
	if _, err := GetApp(TargetAndroid, TauriConfig{Identifier: ""}, fakeAppSettings{}, root); err != ErrEmptyIdentifier {
		t.Errorf("empty identifier err = %v, want ErrEmptyIdentifier", err)
	}
}

func TestDevHost(t *testing.T) {
	if TargetIos.PlatformTarget() != "ios" || TargetAndroid.PlatformTarget() != "android" {
		t.Fatal("wrong platform")
	}
	if h := DefaultDevHost(); h.HasOuter != (runtime.GOOS == "windows") || h.IP != nil {
		t.Fatal(h)
	}
	if got, err := ParseDevHost(""); err != nil || got.String() != "<public network address>" {
		t.Errorf("empty: %v %v", got, err)
	}
	if got, err := ParseDevHost("<public network address>"); err != nil || got.String() != "<public network address>" {
		t.Errorf("public: %v %v", got, err)
	}
	if got, err := ParseDevHost("<none>"); err != nil || got.String() != "<none>" {
		t.Errorf("none: %v %v", got, err)
	}
	got, err := ParseDevHost("192.168.1.5")
	if err != nil || !got.IP.Equal(net.ParseIP("192.168.1.5")) || got.String() != "192.168.1.5" {
		t.Errorf("ip: %v %v", got, err)
	}
	if _, err := ParseDevHost("not-an-ip"); err == nil {
		t.Error("expected error for invalid IP")
	}
	if DefaultDevHostForOS("windows").String() != "<public network address>" {
		t.Error("windows default should be <public network address>")
	}
	if DefaultDevHostForOS("darwin").String() != "<none>" {
		t.Error("darwin default should be <none>")
	}
}

func TestEnvVars(t *testing.T) {
	env := []string{
		"TAURI_ENV_DEBUG=1",
		"TAURI_SIGNING_PRIVATE_KEY=secret",
		"TAURI_SIGNING_PRIVATE_KEY_PASSWORD=secret",
		"WRY_WEBVIEW=1",
		"CARGO_TARGET_DIR=/tmp/t",
		"RUST_LOG=info",
		"TMPDIR=/tmp",
		"PATH=/usr/bin",
		"UNRELATED=ignored",
		"MALFORMED",
	}
	got := EnvVars(env)
	if got["RUST_LOG_STYLE"] != "always" {
		t.Error("missing RUST_LOG_STYLE=always")
	}
	for _, want := range []string{"TAURI_ENV_DEBUG", "WRY_WEBVIEW", "CARGO_TARGET_DIR", "RUST_LOG", "TMPDIR", "PATH"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %s", want)
		}
	}
	for _, drop := range []string{"TAURI_SIGNING_PRIVATE_KEY", "TAURI_SIGNING_PRIVATE_KEY_PASSWORD", "UNRELATED"} {
		if _, ok := got[drop]; ok {
			t.Errorf("should exclude %s", drop)
		}
	}
}

func TestEnsureInitAndGradlew(t *testing.T) {
	root := t.TempDir()

	// Missing project dir
	err := EnsureInit("com.example.app", nil, filepath.Join(root, "missing"), TargetAndroid, true, nil)
	if err == nil || !strings.Contains(err.Error(), "doesn't exist") {
		t.Fatalf("expected missing dir error, got %v", err)
	}

	// Android valid + gradlew chmod + CRLF->LF
	androidDir := filepath.Join(root, "android")
	javaDir := filepath.Join(androidDir, "app", "src", "main", "java", "com", "example", "my_app")
	if err := os.MkdirAll(javaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gradlew := filepath.Join(androidDir, "gradlew")
	if err := os.WriteFile(gradlew, []byte("#!/bin/sh\r\necho ok\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureInit("com.example.my-app", nil, androidDir, TargetAndroid, true, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(gradlew)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "#!/bin/sh\necho ok\n" {
		t.Errorf("gradlew CRLF not normalized: %q", string(raw))
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(gradlew)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode()&0o111 == 0 {
			t.Error("gradlew should be marked executable on unix")
		}
	}

	// Android mismatched identifier
	err = EnsureInit("com.other.app", nil, androidDir, TargetAndroid, true, nil)
	if err == nil || !strings.Contains(err.Error(), "outdated") {
		t.Errorf("expected outdated error, got %v", err)
	}

	// iOS rename flow (noninteractive -> error; confirm=false -> error; confirm=true -> renames + updates pbxproj)
	iosDir := filepath.Join(root, "apple")
	oldScheme := filepath.Join(iosDir, "oldapp_iOS")
	oldProj := filepath.Join(iosDir, "oldapp.xcodeproj")
	if err := os.MkdirAll(oldScheme, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(oldProj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldScheme, "oldapp_iOS.entitlements"), []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldProj, "project.pbxproj"), []byte("name = oldapp_iOS;"), 0o644); err != nil {
		t.Fatal(err)
	}
	newApp, err := app.FromRaw(root, app.Raw{Name: "newapp", Identifier: "com.example.newapp"})
	if err != nil {
		t.Fatal(err)
	}
	if err := EnsureInit("com.example.newapp", newApp, iosDir, TargetIos, true, nil); err == nil || !strings.Contains(err.Error(), "outdated") {
		t.Fatalf("expected outdated error in noninteractive mode, got %v", err)
	}
	if err := EnsureInit("com.example.newapp", newApp, iosDir, TargetIos, false, func(string, bool) bool { return false }); err == nil || !strings.Contains(err.Error(), "outdated") {
		t.Fatalf("expected outdated error when confirm=false, got %v", err)
	}
	if err := EnsureInit("com.example.newapp", newApp, iosDir, TargetIos, false, func(string, bool) bool { return true }); err != nil {
		t.Fatalf("unexpected error when confirm=true: %v", err)
	}
	pbx, err := os.ReadFile(filepath.Join(iosDir, "newapp.xcodeproj", "project.pbxproj"))
	if err != nil {
		t.Fatal(err)
	}
	if string(pbx) != "name = newapp_iOS;" {
		t.Errorf("pbxproj = %q, want name = newapp_iOS;", string(pbx))
	}
	if _, err := os.Stat(filepath.Join(iosDir, "newapp_iOS", "newapp_iOS.entitlements")); err != nil {
		t.Errorf("expected renamed entitlements: %v", err)
	}
}

func TestOptionsServerSecurityAndLifecycle(t *testing.T) {
	tauriDir := t.TempDir()
	h, err := WriteOptions(TargetIos, tauriDir, CliOptions{
		Features: []string{"f1"},
		Vars: map[string]string{
			"MY_API_TOKEN":         "strip-me",
			"CARGO_REGISTRY_TOKEN": "keep-me",
		},
	}, []string{"TAURI_SIGNING_PRIVATE_KEY=strip-too", "TAURI_DEV_HOST=127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	host, _, err := net.SplitHostPort(h.Addr())
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("options server bound to %q, want 127.0.0.1", h.Addr())
	}
	serverFile := h.ServerFile()
	if runtime.GOOS != "windows" {
		info, err := os.Stat(serverFile)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("server file mode = %o, want 0600", info.Mode().Perm())
		}
	}
	raw, err := os.ReadFile(serverFile)
	if err != nil {
		t.Fatal(err)
	}
	var srvInfo OptionsServerInfo
	if err := json.Unmarshal(raw, &srvInfo); err != nil {
		t.Fatal(err)
	}
	if len(srvInfo.Token) != 32 {
		t.Fatalf("token length = %d, want 32", len(srvInfo.Token))
	}

	opts, vars, err := ReadOptions(TargetIos, tauriDir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(opts.Features, []string{"f1"}) {
		t.Fatalf("features = %v", opts.Features)
	}
	if _, ok := vars["MY_API_TOKEN"]; ok {
		t.Fatal("MY_API_TOKEN must be stripped")
	}
	if _, ok := vars["TAURI_SIGNING_PRIVATE_KEY"]; ok {
		t.Fatal("TAURI_SIGNING_PRIVATE_KEY must be stripped")
	}
	if vars["CARGO_REGISTRY_TOKEN"] != "keep-me" {
		t.Fatalf("CARGO_REGISTRY_TOKEN = %q, want keep-me", vars["CARGO_REGISTRY_TOKEN"])
	}

	if _, err := requestOptionsWS(srvInfo.Addr, strings.Repeat("A", 32), nil, nil); err == nil || !strings.Contains(err.Error(), "-32001") {
		t.Fatalf("expected -32001 for wrong token, got %v", err)
	}
	if _, err := requestOptionsWS(srvInfo.Addr, srvInfo.Token, map[string]string{"Origin": "https://example.com"}, nil); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected 403 for Origin header, got %v", err)
	}

	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(serverFile); !os.IsNotExist(err) {
		t.Fatalf("expected server file removed after Close, err=%v", err)
	}
	if _, err := FetchOptions(TargetIos, tauriDir); err == nil {
		t.Fatal("FetchOptions must fail after Close")
	}

	h2, err := WriteOptions(TargetIos, tauriDir, CliOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sentinel := `{"addr":"127.0.0.1:1","token":"other"}`
	if err := os.WriteFile(h2.ServerFile(), []byte(sentinel), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h2.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(h2.ServerFile())
	if err != nil || string(got) != sentinel {
		t.Fatalf("Close overwrote/removed replaced server file: got=%q err=%v", got, err)
	}
}

func TestOptionsConnections(t *testing.T) {
	root := t.TempDir()
	h, e := WriteOptions(TargetIos, root, CliOptions{}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	c, e := net.DialTimeout("tcp", h.Addr(), time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	if _, e = fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", h.Addr()); e != nil {
		t.Fatal(e)
	}
	reader := bufio.NewReader(c)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		line, e := reader.ReadString('\n')
		if e != nil {
			t.Fatal(e)
		}
		if line == "\r\n" {
			break
		}
	}
	if e = h.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e = reader.ReadByte(); !errors.Is(e, io.EOF) {
		t.Fatalf("open connection after Close: %v", e)
	}
	if other, e := WriteOptions(TargetIos, root, CliOptions{Config: []json.RawMessage{[]byte("missing.json")}}, nil); e == nil {
		other.Close()
		t.Fatal("accepted unserializable options")
	}
}

func TestDevChildKillAndRealProcessCleanup(t *testing.T) {
	prog, execErr := os.Executable()
	if execErr != nil {
		panic(execErr)
	}
	args := []string{"-test.run=^TestDevSleepingChild$"}
	h, err := StartOSProcess(prog, args, t.TempDir(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	dc := NewDevChild(h)
	if dc.ManuallyKilledProcess() {
		t.Fatal("ManuallyKilledProcess must start false")
	}
	if err := dc.Kill(); err != nil {
		t.Fatal(err)
	}
	if !dc.ManuallyKilledProcess() {
		t.Fatal("ManuallyKilledProcess must be true after Kill")
	}
	if _, err := dc.Wait(); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && ProcessAlive(h.PID()) {
		t.Fatalf("child pid %d still alive after Kill+Wait", h.PID())
	}
}

func TestLocalIPAddressAndDevURLReplacement(t *testing.T) {
	// 0 external IPs -> error (no panic).
	_, err := LocalIPAddress(true, LocalIPDeps{
		ListNetIfas: func() ([]net.IP, error) {
			return []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("fe80::1")}, nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "No external IP detected.") {
		t.Fatalf("0 external IPs err = %v", err)
	}

	// 1 external IP (including IPv6 ::2).
	ip, err := LocalIPAddress(false, LocalIPDeps{
		DetectLocalIP: func() (net.IP, error) { return nil, errors.New("no route") },
		ListNetIfas: func() ([]net.IP, error) {
			return []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("fe80::2")}, nil
		},
	})
	if err != nil || ip.String() != "fe80::2" {
		t.Fatalf("single ipv6 ::2 = (%v, %v)", ip, err)
	}

	// >1 external IPs prompts with exact upstream text.
	var gotPrompt string
	ip, err = LocalIPAddress(true, LocalIPDeps{
		ListNetIfas: func() ([]net.IP, error) {
			return []net.IP{net.ParseIP("10.0.0.5"), net.ParseIP("192.168.1.9")}, nil
		},
		SelectIP: func(prompt string, addrs []net.IP) (int, error) {
			gotPrompt = prompt
			if len(addrs) != 2 {
				t.Fatalf("expected 2 addresses, got %v", addrs)
			}
			return 1, nil
		},
	})
	if err != nil || ip.String() != "192.168.1.9" || gotPrompt != "Failed to detect external IP, What IP should we use to access your development server?" {
		t.Fatalf("multi IP = (%v, %v) prompt=%q", ip, err, gotPrompt)
	}

	// UseNetworkAddressForDevURL preserves port, path, query, fragment and sets env.
	u, _ := url.Parse("http://[::1]:5173/app/index.html?foo=bar#/route")
	host := net.ParseIP("192.168.0.10")
	reloaded := false
	cfg, envAdd, err := UseNetworkAddressForDevURL(u, &host, false, false, LocalIPDeps{}, func(nu *url.URL) error {
		reloaded = true
		if nu.String() != "http://192.168.0.10:5173/app/index.html?foo=bar#/route" {
			t.Fatalf("reload saw %s", nu)
		}
		return nil
	})
	if err != nil || !reloaded || cfg.NoDevServerWait || envAdd["TAURI_DEV_HOST"] != "192.168.0.10" || envAdd["TRUNK_SERVE_ADDRESS"] != "192.168.0.10" {
		t.Fatalf("replace v4: u=%s cfg=%+v env=%+v err=%v", u, cfg, envAdd, err)
	}

	// IPv6 sets NoDevServerWait=true.
	u6, _ := url.Parse("http://localhost:1420")
	host6 := net.ParseIP("fe80::2")
	cfg6, _, err := UseNetworkAddressForDevURL(u6, &host6, false, false, LocalIPDeps{}, nil)
	if err != nil || !cfg6.NoDevServerWait || u6.String() != "http://[fe80::2]:1420" {
		t.Fatalf("replace v6: u=%s cfg=%+v err=%v", u6, cfg6, err)
	}

	// Non-localhost URL left untouched.
	uExt, _ := url.Parse("http://example.com:8080")
	_, envExt, err := UseNetworkAddressForDevURL(uExt, nil, false, false, LocalIPDeps{}, nil)
	if err != nil || len(envExt) != 0 || uExt.String() != "http://example.com:8080" {
		t.Fatalf("external URL changed: u=%s env=%+v err=%v", uExt, envExt, err)
	}
}

// Carried over from src/mobile/mod.rs::tests::options_server_requires_token_and_rejects_origin
// and options_server_file_does_not_follow_symlinks.
func TestAndroidOptionsServer(t *testing.T) {
	tauriDir := t.TempDir()
	target := TargetAndroid
	serverFile := OptionsServerFile(target, tauriDir)

	h, err := WriteOptions(target, tauriDir, CliOptions{
		Args: []string{"--test-arg"},
		Vars: map[string]string{
			"CARGO_REGISTRY_TOKEN":  "registry-token",
			"AWS_SECRET_ACCESS_KEY": "secret",
			"TAURI_TEST_VAR":        "value",
		},
	}, []string{"TAURI_FROM_ENV=yes", "TAURI_SIGNING_PRIVATE_KEY=drop-me"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h.Addr(), "127.0.0.1:") {
		t.Fatalf("options server must bind loopback only, got %q", h.Addr())
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(serverFile)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("server file perm = %v err=%v, want 0600", fi.Mode().Perm(), err)
		}
	}

	opts, vars, err := ReadOptions(target, tauriDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Args) != 1 || opts.Args[0] != "--test-arg" {
		t.Fatalf("opts.Args = %v", opts.Args)
	}
	if vars["TAURI_TEST_VAR"] != "value" || vars["CARGO_REGISTRY_TOKEN"] != "registry-token" || vars["TAURI_FROM_ENV"] != "yes" {
		t.Fatalf("missing expected vars: %+v", vars)
	}
	if _, ok := vars["AWS_SECRET_ACCESS_KEY"]; ok {
		t.Fatal("AWS_SECRET_ACCESS_KEY leaked through options server")
	}
	if _, ok := vars["TAURI_SIGNING_PRIVATE_KEY"]; ok {
		t.Fatal("TAURI_SIGNING_PRIVATE_KEY leaked through options server")
	}

	// Wrong token and empty params rejected.
	raw, err := os.ReadFile(serverFile)
	if err != nil {
		t.Fatal(err)
	}
	var info OptionsServerInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatal(err)
	}
	wrongToken := strings.Repeat("x", len(info.Token))
	if _, err := requestOptionsWS(info.Addr, wrongToken, nil, nil); err == nil || !strings.Contains(err.Error(), "-32001") {
		t.Fatalf("expected invalid token -32001, got %v", err)
	}
	if _, err := requestOptionsWSParams(info.Addr, []string{}, nil, nil); err == nil {
		t.Fatal("expected error for empty params")
	}
	// Origin header rejected (403 Forbidden).
	if _, err := requestOptionsWS(info.Addr, info.Token, map[string]string{"Origin": "https://example.com"}, nil); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected 403 for Origin header, got %v", err)
	}

	// Closing removes server file and stops listener.
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(serverFile); !os.IsNotExist(err) {
		t.Fatalf("expected server file removed after Close, err=%v", err)
	}
	if _, err := FetchOptions(target, tauriDir); err == nil {
		t.Fatal("FetchOptions must fail after Close")
	}

	// Close must leave server file alone if another session replaced it.
	h2, err := WriteOptions(target, tauriDir, CliOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(serverFile, []byte(`{"addr":"127.0.0.1:1","token":"other"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h2.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(serverFile); err != nil || !strings.Contains(string(got), "other") {
		t.Fatalf("Close removed replaced server file: got=%q err=%v", got, err)
	}
}

func TestDevSleepingChild(t *testing.T) {
	if len(os.Args) == 2 && os.Args[1] == "-test.run=^TestDevSleepingChild$" {
		time.Sleep(30 * time.Second)
	}
}

func TestNativeOptionsWire(t *testing.T) {
	data, err := json.Marshal(CliOptions{Vars: map[string]string{"K": "Aé"}})
	if err != nil {
		t.Fatal(err)
	}
	native := `"K":{"Unix":[65,195,169]}`
	if runtime.GOOS == "windows" {
		native = `"K":{"Windows":[65,233]}`
	}
	for _, part := range []string{native, `"config":[]`, `"args":[]`, `"features":[]`} {
		if !strings.Contains(string(data), part) {
			t.Errorf("missing %s in %s", part, data)
		}
	}
	var opt CliOptions
	if err := json.Unmarshal(data, &opt); err != nil || opt.Vars["K"] != "Aé" {
		t.Fatalf("decode: %v", err)
	}
}

func TestDevOverlays(t *testing.T) {
	got, err := ResolveDevConfig([]string{"one.toml", "two.json", "three.json5", `{"a":null}`}, func(name string) ([]byte, error) {
		if name == "one.toml" {
			return []byte("a = 1"), nil
		}
		return []byte("{a:2,}"), nil
	})
	if err != nil || strings.Join(got, ";") != `{"a":1};{"a":2};{"a":2};{"a":null}` {
		t.Fatalf("overlays %v %v", got, err)
	}
}
