// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package ios

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

type fakeIOSRunner struct {
	calls []cmutil.Command
	fn    func(cmutil.Command) (cmutil.CommandOutput, error)
}

func allCmdArgs(cmd cmutil.Command) []string {
	out := append([]string(nil), cmd.Args...)
	for _, h := range cmd.Hooks {
		out = append(out, h...)
	}
	return out
}

func (f *fakeIOSRunner) Run(cmd cmutil.Command) (cmutil.CommandOutput, error) {
	f.calls = append(f.calls, cmd)
	if cmd.Program == "security" {
		if cmd.InheritStdio || cmd.Stdout != cmutil.Capture || cmd.Stderr != cmutil.Capture {
			return cmutil.CommandOutput{}, errors.New("signing output not captured")
		}
		// Mirror the most recent successful setter for restore verification.
		if len(cmd.Args) == 3 && (cmd.Args[0] == "list-keychain" || cmd.Args[0] == "default-keychain") {
			for i := len(f.calls) - 2; i >= 0; i-- {
				old := f.calls[i]
				if old.Program == "security" && len(old.Args) >= 4 && old.Args[0] == cmd.Args[0] && old.Args[3] == "-s" {
					var b strings.Builder
					for _, name := range old.Args[4:] {
						fmt.Fprintf(&b, "\"%s\"\n", name)
					}
					return cmutil.CommandOutput{Stdout: []byte(b.String())}, nil
				}
			}
		}
		if cmd.Args[0] == "default-keychain" && len(cmd.Args) == 3 {
			return cmutil.CommandOutput{Stdout: []byte(`"/fake/login.keychain-db"`)}, nil
		}
		if cmd.Args[0] == "-i" {
			cmd.Args = nil
			for line := strings.TrimSpace(string(cmd.Input)); line != ""; {
				token, err := strconv.QuotedPrefix(line)
				if err != nil {
					return cmutil.CommandOutput{}, err
				}
				value, err := strconv.Unquote(token)
				if err != nil {
					return cmutil.CommandOutput{}, err
				}
				cmd.Args = append(cmd.Args, value)
				line = strings.TrimSpace(line[len(token):])
			}
		}
	}
	if f.fn != nil {
		return f.fn(cmd)
	}
	return cmutil.CommandOutput{}, nil
}

func makeTestCertPEM(t *testing.T, cn, org, ou string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			CommonName:         cn,
			Organization:       []string{org},
			OrganizationalUnit: []string{ou},
		},
		NotBefore: time.Now().Add(-time.Hour),
		NotAfter:  time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func makeTestIOSConfig(t *testing.T, root string) (*cmapplecfg.Config, *app.App) {
	t.Helper()
	a, err := app.FromRaw(root, app.Raw{
		Name:       "Demo",
		Identifier: "com.example.demo",
	})
	if err != nil {
		t.Fatal(err)
	}
	team := "TEAM123456"
	raw := &cmapplecfg.Raw{
		DevelopmentTeam:    &team,
		BundleVersionShort: strPtr("1.2.3"),
		BundleVersion:      strPtr("1.2.3"),
	}
	cfg, err := cmapplecfg.FromRaw(a, raw)
	if err != nil {
		t.Fatal(err)
	}
	projDir := cfg.ProjectDir()
	schemeDir := filepath.Join(projDir, cfg.Scheme())
	pbxDir := filepath.Join(projDir, a.Name()+".xcodeproj")
	for _, d := range []string{schemeDir, pbxDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	infoXML, err := helpers.MarshalPlistXML(map[string]any{"CFBundleName": "Demo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(schemeDir, "Info.plist"), infoXML, 0o644); err != nil {
		t.Fatal(err)
	}
	pbx := `// !$*UTF8*$!
{
	objects = {
		CL1 /* Build configuration list for PBXNativeTarget "Demo_iOS" */ = {
			isa = XCConfigurationList;
			buildConfigurations = (
				C1 /* debug */,
				C2 /* release */,
			);
		};
		C1 /* debug */ = {
			isa = XCBuildConfiguration;
			buildSettings = {
				CODE_SIGN_STYLE = Automatic;
				DEVELOPMENT_TEAM = OLDTEAM;
			};
			name = debug;
		};
		C2 /* release */ = {
			isa = XCBuildConfiguration;
			buildSettings = {
				CODE_SIGN_STYLE = Automatic;
				DEVELOPMENT_TEAM = OLDTEAM;
			};
			name = release;
		};
	};
}
`
	if err := os.WriteFile(filepath.Join(pbxDir, "project.pbxproj"), []byte(pbx), 0o644); err != nil {
		t.Fatal(err)
	}
	return cfg, a
}

func makeFakeIOSEnv(t *testing.T, root string) (*cm.Env, func(string) ([]byte, error)) {
	t.Helper()
	fakeSDK := filepath.Join(root, "fake-sdk")
	if err := os.MkdirAll(fakeSDK, 0o755); err != nil {
		t.Fatal(err)
	}
	env, err := cm.NewEnvForOS(func(k string) (string, bool) {
		switch k {
		case "HOME":
			return root, true
		case "PATH":
			return os.Getenv("PATH"), true
		}
		return "", false
	}, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	readSDK := func(string) ([]byte, error) {
		return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Version</key><string>18.0</string></dict></plist>`), nil
	}
	return env, readSDK
}

func TestParseBuildArgs(t *testing.T) {
	opts, err := ParseBuildArgs([]string{
		"-d",
		"--target", "aarch64", "aarch64-sim",
		"-f", "feat1,feat2", "--features=feat3",
		"-c", `{"a":1}`,
		"--build-number", "42",
		"--export-method", "release-testing",
		"--ignore-version-mismatches",
		"--no-sign",
		"--archive-only",
		"--open",
		"--", "--runner-flag", "val",
	}, func(k string) (string, bool) {
		if k == "CI" {
			return "1", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.Debug || !opts.CI || !opts.Open || !opts.NoSign || !opts.ArchiveOnly || !opts.IgnoreVersionMismatches {
		t.Fatalf("unexpected bool flags: %+v", opts)
	}
	if !opts.HasTargets || !reflect.DeepEqual(opts.Targets, []string{"aarch64", "aarch64-sim"}) {
		t.Fatalf("targets = %v (has=%v)", opts.Targets, opts.HasTargets)
	}
	if !reflect.DeepEqual(opts.Features, []string{"feat1", "feat2", "feat3"}) {
		t.Fatalf("features = %v", opts.Features)
	}
	if !reflect.DeepEqual(opts.Config, []string{`{"a":1}`}) {
		t.Fatalf("config = %v", opts.Config)
	}
	if opts.BuildNumber == nil || *opts.BuildNumber != 42 {
		t.Fatalf("buildNumber = %v", opts.BuildNumber)
	}
	if opts.ExportMethod == nil || *opts.ExportMethod != ExportMethodReleaseTesting {
		t.Fatalf("exportMethod = %v", opts.ExportMethod)
	}
	if !reflect.DeepEqual(opts.Args, []string{"--runner-flag", "val"}) {
		t.Fatalf("args = %v", opts.Args)
	}
	rootOpts := opts.ToRootBuildOptions()
	if !rootOpts.Debug || !rootOpts.NoSign || !rootOpts.CI || !rootOpts.IgnoreVersionMismatches {
		t.Fatalf("unexpected root opts: %+v", rootOpts)
	}

	// Empty --target flag sets HasTargets=true with empty Targets (skips fallback).
	emptyOpts, err := ParseBuildArgs([]string{"--target"}, nil)
	if err != nil || !emptyOpts.HasTargets || len(emptyOpts.Targets) != 0 {
		t.Fatalf("empty --target got opts=%+v err=%v", emptyOpts, err)
	}

	// Invalid cases.
	for _, bad := range [][]string{
		{"--target", "armv7"},
		{"--export-method", "enterprise"},
		{"--build-number", "-1"},
		{"--build-number", "notanumber"},
		{"--unknown"},
	} {
		if _, err := ParseBuildArgs(bad, nil); err == nil {
			t.Errorf("expected error for args %v", bad)
		}
	}
}

func TestAuthCredentialsFromEnv(t *testing.T) {
	wantErr := "APPLE_API_KEY, APPLE_API_ISSUER and APPLE_API_KEY_PATH must be provided for code signing"
	mk := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	if c, err := AuthCredentialsFromEnv(mk(nil)); err != nil || c != nil {
		t.Fatalf("none: got (%v, %v)", c, err)
	}
	c, err := AuthCredentialsFromEnv(mk(map[string]string{
		"APPLE_API_KEY":      "KID",
		"APPLE_API_ISSUER":   "ISS",
		"APPLE_API_KEY_PATH": "/path/key.p8",
	}))
	if err != nil || c == nil || c.KeyID != "KID" || c.KeyIssuerID != "ISS" || c.KeyPath != "/path/key.p8" {
		t.Fatalf("all 3: got (%+v, %v)", c, err)
	}
	for _, partial := range []map[string]string{
		{"APPLE_API_KEY": "KID"},
		{"APPLE_API_KEY": "KID", "APPLE_API_ISSUER": "ISS"},
		{"APPLE_API_KEY_PATH": "/path/key.p8"},
	} {
		if _, err := AuthCredentialsFromEnv(mk(partial)); err == nil || err.Error() != wantErr {
			t.Fatalf("partial %v: got err=%v, want %q", partial, err, wantErr)
		}
	}
}

func TestSigningFromEnvAndKeychainLifecycle(t *testing.T) {
	home := t.TempDir()
	certPEM := makeTestCertPEM(t, "Apple Distribution: Acme Corp (TEAM999999)", "Acme Corp", "TEAM999999")
	certB64 := base64.StdEncoding.EncodeToString(certPEM)
	profileB64 := base64.StdEncoding.EncodeToString([]byte("PROFILE-BYTES"))
	profileXML, _ := helpers.MarshalPlistXML(map[string]any{"UUID": "11112222-3333-4444-5555-666677778888"})

	var debugLogs []string
	var warns []string
	var infos []string
	var certFileMode os.FileMode
	var certFileSeen string
	idSeq := 0
	runner := &fakeIOSRunner{fn: func(cmd cmutil.Command) (cmutil.CommandOutput, error) {
		if cmd.Program != "security" {
			return cmutil.CommandOutput{}, nil
		}
		if len(cmd.Args) >= 2 && cmd.Args[0] == "list-keychain" && len(cmd.Args) == 3 {
			return cmutil.CommandOutput{Stdout: []byte("    \"/fake/login.keychain-db\"\n")}, nil
		}
		if len(cmd.Args) >= 2 && cmd.Args[0] == "import" {
			certFileSeen = cmd.Args[1]
			if info, err := os.Stat(certFileSeen); err == nil {
				certFileMode = info.Mode().Perm()
			}
			// Ensure PEM sequence detected properly.
			if !slices.Contains(cmd.Args, "pemseq") {
				return cmutil.CommandOutput{}, errors.New("expected pemseq format")
			}
			return cmutil.CommandOutput{}, nil
		}
		if len(cmd.Args) >= 5 && cmd.Args[0] == "find-certificate" && cmd.Args[4] == "Apple Distribution:" {
			return cmutil.CommandOutput{Stdout: certPEM}, nil
		}
		if len(cmd.Args) >= 1 && cmd.Args[0] == "cms" {
			return cmutil.CommandOutput{Stdout: profileXML}, nil
		}
		return cmutil.CommandOutput{}, nil
	}}

	deps := SigningDeps{
		Runner: runner,
		EnvLookup: func(k string) (string, bool) {
			switch k {
			case "IOS_CERTIFICATE":
				return " " + certB64[:10] + "\n" + certB64[10:], true
			case "IOS_CERTIFICATE_PASSWORD":
				return "SUPER_SECRET_CERT_PW", true
			case "IOS_MOBILE_PROVISION":
				return profileB64, true
			}
			return "", false
		},
		HomeDir: func() (string, error) { return home, nil },
		RandomID: func(int) (string, error) {
			idSeq++
			if idSeq == 2 {
				return "SUPER_SECRET_KC_PW", nil
			}
			return fmt.Sprintf("RANDID%010d", idSeq), nil
		},
		LogDebug: func(m string) { debugLogs = append(debugLogs, m) },
		LogInfo:  func(m string) { infos = append(infos, m) },
		LogWarn:  func(m string) { warns = append(warns, m) },
	}

	kc, pp, err := SigningFromEnvWithDeps(deps)
	if err != nil {
		t.Fatal(err)
	}
	if certFileSeen == "" {
		t.Fatal("expected security import to receive decoded cert path")
	}
	if _, err := os.Stat(certFileSeen); !os.IsNotExist(err) {
		t.Fatalf("temp cert file must be removed immediately after import, err=%v", err)
	}
	if runtime.GOOS != "windows" && certFileMode != 0o600 {
		t.Fatalf("temp cert mode = %o, want 0600", certFileMode)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(pp.Path()); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("mobileprovision mode = %v, err = %v", info, err)
		}
	}

	// Passwords must never appear in debug logs.
	joinedLogs := strings.Join(debugLogs, "\n")
	for _, secret := range []string{"SUPER_SECRET_CERT_PW", "SUPER_SECRET_KC_PW"} {
		if strings.Contains(joinedLogs, secret) {
			t.Fatalf("secret %q leaked into debug logs:\n%s", secret, joinedLogs)
		}
	}

	pc := ProjectConfigFromSigning(kc, pp)
	if pc.CodeSignIdentity == nil || *pc.CodeSignIdentity != "Apple Distribution: Acme Corp (TEAM999999)" {
		t.Fatalf("CodeSignIdentity = %v", pc.CodeSignIdentity)
	}
	if pc.TeamID == nil || *pc.TeamID != "TEAM999999" {
		t.Fatalf("TeamID = %v", pc.TeamID)
	}
	if pc.ProvisioningProfileUUID == nil || *pc.ProvisioningProfileUUID != "11112222-3333-4444-5555-666677778888" {
		t.Fatalf("ProvisioningProfileUUID = %v", pc.ProvisioningProfileUUID)
	}

	// Close deletes both temporary keychain and mobileprovision file.
	kcPath, _ := kc.Path()
	ppPath := pp.Path()
	if err := kc.Close(); err != nil {
		t.Fatal(err)
	}
	if err := pp.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ppPath); !os.IsNotExist(err) {
		t.Fatalf("mobileprovision must be removed on Close, err=%v", err)
	}
	deleted := false
	for _, c := range runner.calls {
		if c.Program == "security" && len(c.Args) == 2 && c.Args[0] == "delete-keychain" && c.Args[1] == kcPath {
			deleted = true
		}
	}
	if !deleted {
		t.Fatalf("expected security delete-keychain %s", kcPath)
	}

	// Setup failure must delete keychain via defer and must not leak password.
	failRunner := &fakeIOSRunner{fn: func(cmd cmutil.Command) (cmutil.CommandOutput, error) {
		if cmd.Program == "security" && len(cmd.Args) > 0 && cmd.Args[0] == "import" {
			return cmutil.CommandOutput{}, errors.New("bad password")
		}
		return cmutil.CommandOutput{}, nil
	}}
	failDeps := deps
	failDeps.Runner = failRunner
	if _, _, err := SigningFromEnvWithDeps(failDeps); err == nil {
		t.Fatal("expected error when security import fails")
	} else if strings.Contains(err.Error(), "SUPER_SECRET_CERT_PW") || strings.Contains(err.Error(), "SUPER_SECRET_KC_PW") {
		t.Fatalf("secret leaked in error: %v", err)
	}
	failDeleted := false
	for _, c := range failRunner.calls {
		if c.Program == "security" && len(c.Args) > 0 && c.Args[0] == "delete-keychain" {
			failDeleted = true
		}
	}
	if !failDeleted {
		t.Fatal("expected delete-keychain cleanup when setup fails")
	}

	// Warning paths: cert without password, cert without profile.
	var warn2 []string
	kc2, pp2, err := SigningFromEnvWithDeps(SigningDeps{
		Runner:    runner,
		EnvLookup: func(k string) (string, bool) { return "x", k == "IOS_CERTIFICATE" },
		LogWarn:   func(m string) { warn2 = append(warn2, m) },
	})
	if err != nil || kc2 != nil || pp2 != nil || len(warn2) == 0 || !strings.Contains(warn2[0], "IOS_CERTIFICATE_PASSWORD") {
		t.Fatalf("expected password warning, got kc=%v pp=%v err=%v warns=%v", kc2, pp2, err, warn2)
	}
	var warn3 []string
	kc3, pp3, err := SigningFromEnvWithDeps(SigningDeps{
		Runner: runner,
		EnvLookup: func(k string) (string, bool) {
			if k == "IOS_CERTIFICATE" {
				return certB64, true
			}
			if k == "IOS_CERTIFICATE_PASSWORD" {
				return "pw", true
			}
			return "", false
		},
		HomeDir: func() (string, error) { return home, nil },
		LogWarn: func(m string) { warn3 = append(warn3, m) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer kc3.Close()
	if pp3 != nil || len(warn3) == 0 || !strings.Contains(warn3[0], "IOS_MOBILE_PROVISION") {
		t.Fatalf("expected mobileprovision warning, got pp=%v warns=%v", pp3, warn3)
	}
}

func TestKeychainJournalPolicyShortPassword(t *testing.T) {
	// Password "a" (and every character of alnumChars) must not be refused
	// solely because it appears in our generated random keychain name, fixed
	// suffix ".keychain-db", or JSON field names ("list", "default").
	for i := 0; i < len(alnumChars); i++ {
		pw := string(alnumChars[i])
		p := &signingPolicy{names: map[string]string{}}
		p.add("IOS_CERTIFICATE_PASSWORD", pw)
		ext := "/zzz/yyy"
		if pw == "z" || pw == "y" {
			ext = "/1/2"
		}
		state := keychainState{List: []string{ext}, Default: ext}
		if err := checkKeychainJournal(p, state, nil); err != nil {
			t.Fatalf("password %q falsely refused by journal check: %v", pw, err)
		}
	}

	// Fixed JSON field names in the journal format must not trigger refusal.
	for _, pw := range []string{"list", "default"} {
		p := &signingPolicy{names: map[string]string{}}
		p.add("IOS_CERTIFICATE_PASSWORD", pw)
		state := keychainState{List: []string{"/zzz/yyy"}, Default: "/zzz/yyy"}
		if err := checkKeychainJournal(p, state, nil); err != nil {
			t.Fatalf("password %q falsely refused by journal check: %v", pw, err)
		}
	}

	// A password of length 1 that actually appears in external journal values must still be refused.
	for name, tc := range map[string]struct {
		state   keychainState
		session *signingSession
	}{
		"list":             {keychainState{List: []string{"/tmp/a.kc"}, Default: "/tmp/b.kc"}, nil},
		"default":          {keychainState{List: []string{"/tmp/b.kc"}, Default: "/tmp/a.kc"}, nil},
		"session_original": {keychainState{List: []string{"/tmp/b.kc"}, Default: "/tmp/b.kc"}, &signingSession{original: &keychainState{List: []string{"/tmp/a.kc"}, Default: "/tmp/b.kc"}}},
	} {
		t.Run("refuse_"+name, func(t *testing.T) {
			p := &signingPolicy{names: map[string]string{}}
			p.add("IOS_CERTIFICATE_PASSWORD", "a")
			err := checkKeychainJournal(p, tc.state, tc.session)
			if err == nil || !strings.HasPrefix(err.Error(), "refusing private material from IOS_CERTIFICATE_PASSWORD in ") {
				t.Fatalf("expected refusal for %s leak, got %v", name, err)
			}
		})
	}

	// state.List's backing array must not be mutated.
	backing := []string{"/tmp/b.kc", "sentinel"}
	list := backing[:1]
	p := &signingPolicy{names: map[string]string{}}
	p.add("IOS_CERTIFICATE_PASSWORD", "z")
	if err := checkKeychainJournal(p, keychainState{List: list, Default: "/tmp/b.kc"}, nil); err != nil {
		t.Fatal(err)
	}
	if backing[1] != "sentinel" {
		t.Fatalf("state.List backing array mutated: %q", backing[1])
	}

	// End-to-end: reproduce the exact TestSigningFromEnvAndKeychainLifecycle flake
	// where certPassword "pw" appears in the random keychain name.
	home := t.TempDir()
	certPath := filepath.Join(home, "cert.p12")
	if err := os.WriteFile(certPath, []byte("cert"), 0600); err != nil {
		t.Fatal(err)
	}
	certPEM := makeTestCertPEM(t, "Apple Distribution: Acme Corp (TEAM999999)", "Acme Corp", "TEAM999999")
	runner := &fakeIOSRunner{fn: func(c cmutil.Command) (cmutil.CommandOutput, error) {
		if c.Program != "security" || len(c.Args) == 0 {
			return cmutil.CommandOutput{}, nil
		}
		switch c.Args[0] {
		case "list-keychain":
			if len(c.Args) == 3 {
				return cmutil.CommandOutput{Stdout: []byte("    \"/fake/login.keychain-db\"\n")}, nil
			}
		case "default-keychain":
			if len(c.Args) == 3 {
				return cmutil.CommandOutput{Stdout: []byte("    \"/fake/login.keychain-db\"\n")}, nil
			}
		case "find-certificate":
			return cmutil.CommandOutput{Stdout: certPEM}, nil
		}
		return cmutil.CommandOutput{}, nil
	}}
	seq := 0
	kc, err := NewKeychainWithCertificateFile(certPath, "pw", SigningDeps{
		Runner:  runner,
		HomeDir: func() (string, error) { return home, nil },
		RandomID: func(int) (string, error) {
			seq++
			switch seq {
			case 1:
				return "pwpwpwpwpwpwpwpw", nil
			case 2:
				return "generated_kc_pw_1234", nil
			default:
				return "safe0123456789ab", nil
			}
		},
	})
	if err != nil {
		t.Fatalf("password \"pw\" in random keychain name falsely refused: %v", err)
	}
	_ = kc.Close()

	// JSON-escaped form of a path element must also be checked without tripping on
	// JSON field names ("List", "Default").
	for _, tc := range []struct {
		name string
		pw   string
		path string
	}{
		{"quote_escape", `\"`, `/tmp/a"b.kc`},
		{"newline_escape", `\n`, "/tmp/a\nb.kc"},
		{"html_escape", `\u003c`, `/tmp/a<b.kc`},
	} {
		t.Run("json_escape_"+tc.name, func(t *testing.T) {
			p := &signingPolicy{names: map[string]string{}}
			p.add("IOS_CERTIFICATE_PASSWORD", tc.pw)
			err := checkKeychainJournal(p, keychainState{List: []string{tc.path}, Default: "/tmp/ok.kc"}, nil)
			if err == nil || !strings.HasPrefix(err.Error(), "refusing private material from IOS_CERTIFICATE_PASSWORD in ") {
				t.Fatalf("expected refusal for %s (%q in %q), got %v", tc.name, tc.pw, tc.path, err)
			}
		})
	}

	// If every generated random keychain name still contains the password, refuse
	// before creating the recovery journal or invoking security commands.
	home2 := t.TempDir()
	certPath2 := filepath.Join(home2, "cert.p12")
	if err := os.WriteFile(certPath2, []byte("cert"), 0600); err != nil {
		t.Fatal(err)
	}
	sessionDir := filepath.Join(home2, "session")
	if err := os.MkdirAll(sessionDir, 0700); err != nil {
		t.Fatal(err)
	}
	var securityCalls int
	runner2 := &fakeIOSRunner{fn: func(c cmutil.Command) (cmutil.CommandOutput, error) {
		if c.Program == "security" {
			securityCalls++
		}
		return cmutil.CommandOutput{}, nil
	}}
	calls := 0
	_, err = NewKeychainWithCertificateFile(certPath2, "pw", SigningDeps{
		Runner:  runner2,
		HomeDir: func() (string, error) { return home2, nil },
		session: &signingSession{dir: sessionDir},
		RandomID: func(int) (string, error) {
			calls++
			return fmt.Sprintf("pw_name_%02d_abcdef", calls), nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "temporary keychain name") {
		t.Fatalf("expected refusal when all random names contain password, got %v", err)
	}
	if calls != 18 {
		t.Fatalf("expected 1 initial randName + 1 keychainPassword + 16 retries (18 calls), got %d", calls)
	}
	if securityCalls != 0 {
		t.Fatalf("expected no security commands before refusing colliding name, got %d", securityCalls)
	}
	if entries, rerr := os.ReadDir(sessionDir); rerr != nil || len(entries) != 0 {
		t.Fatalf("expected no journal or keychain created in session dir, got entries=%v err=%v", entries, rerr)
	}
}

func TestRunBuildFlowsAndCleanup(t *testing.T) {
	// 1. Archive-only with build number & Xcode 15.4 export method.
	t.Run("archive_only", func(t *testing.T) {
		root := t.TempDir()
		cfg, a := makeTestIOSConfig(t, root)
		env, readSDK := makeFakeIOSEnv(t, root)
		var rawExp []byte
		var path string
		r := &fakeIOSRunner{fn: func(c cmutil.Command) (cmutil.CommandOutput, error) {
			if c.Program == "xcodebuild" {
				files, _ := filepath.Glob(filepath.Join(root, "tauri-export-options-*.plist"))
				for _, f := range files {
					if b, e := os.ReadFile(f); e == nil && bytes.Contains(b, []byte("app-store")) {
						rawExp = b
						path = f
					}
				}
			}
			return cmutil.CommandOutput{}, nil
		}}
		bn := uint32(99)
		em := ExportMethodAppStoreConnect
		var finished []string
		built, err := RunBuild(context.Background(), BuildOptions{
			HasTargets:   true,
			Targets:      []string{"aarch64"},
			ArchiveOnly:  true,
			BuildNumber:  &bn,
			ExportMethod: &em,
		}, cm.NoiseLevelPolite, BuildDirs{Tauri: root}, BuildDeps{
			Runner:          r,
			Env:             env,
			Config:          cfg,
			App:             a,
			ReadSDKSettings: readSDK,
			EnsureRuntime:   func() error { return nil },
			XcodeVersion:    func() (string, error) { return "15.3", nil },
			LogFinished:     func(outs []string, _ string) { finished = outs },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer built.Close()

		// ExportOptions.plist temp file has pre-15.4 name "app-store".
		if _, err := os.Stat(path); path == "" || !os.IsNotExist(err) {
			t.Fatal("export plist not cleaned")
		}
		expDict, err := helpers.ParsePlistXML(rawExp)
		if err != nil || expDict["method"] != "app-store" {
			t.Fatalf("export plist method = %v, err = %v", expDict["method"], err)
		}

		// Archive-only skips build & export, runs agvtool with 1.2.3.99.
		var sawAgv, sawArchive, sawBuild, sawExport bool
		for _, c := range r.calls {
			args := allCmdArgs(c)
			if c.Program == "xcrun" && slices.Contains(args, "1.2.3.99") {
				sawAgv = true
			}
			if c.Program == "xcodebuild" && slices.Contains(args, "archive") {
				sawArchive = true
			}
			if c.Program == "xcodebuild" && slices.Contains(args, "build") {
				sawBuild = true
			}
			if c.Program == "xcodebuild" && slices.Contains(args, "-exportArchive") {
				sawExport = true
			}
		}
		if !sawAgv || !sawArchive || sawBuild || sawExport {
			t.Fatalf("calls agv=%v archive=%v build=%v export=%v", sawAgv, sawArchive, sawBuild, sawExport)
		}
		if len(finished) != 1 || !strings.HasSuffix(finished[0], ".xcarchive") {
			t.Fatalf("finished = %v", finished)
		}
	})

	// 2. No-sign creates a real Payload/*.app ZIP IPA.
	t.Run("no_sign_ipa", func(t *testing.T) {
		root := t.TempDir()
		cfg, a := makeTestIOSConfig(t, root)
		env, readSDK := makeFakeIOSEnv(t, root)
		appDir := filepath.Join(cfg.ArchiveDir(), cfg.Scheme()+".xcarchive", "Products", "Applications", a.StylizedName()+".app")
		if err := os.MkdirAll(filepath.Join(appDir, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(appDir, "sub", "bin"), []byte("PAYLOAD"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := &fakeIOSRunner{}
		built, err := RunBuild(context.Background(), BuildOptions{
			HasTargets: true,
			Targets:    []string{"aarch64"},
			NoSign:     true,
		}, cm.NoiseLevelPolite, BuildDirs{Tauri: root}, BuildDeps{
			Runner:          r,
			Env:             env,
			Config:          cfg,
			App:             a,
			ReadSDKSettings: readSDK,
			EnsureRuntime:   func() error { return nil },
			LogFinished:     func([]string, string) {},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer built.Close()
		if len(built.OutFiles) != 1 || !strings.HasSuffix(built.OutFiles[0], ".ipa") {
			t.Fatalf("outFiles = %v", built.OutFiles)
		}
		zr, err := zip.OpenReader(built.OutFiles[0])
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		foundPayload := false
		for _, f := range zr.File {
			if f.Name == "Payload/"+a.StylizedName()+".app/sub/bin" {
				foundPayload = true
			}
		}
		if !foundPayload {
			t.Fatalf("IPA missing expected Payload entry")
		}
	})

	// 3. Failure & context cancellation remove temp keychain, mobileprovision, ExportOptions.plist, and options server.
	t.Run("cleanup_on_failure_and_cancel", func(t *testing.T) {
		for _, mode := range []string{"archive_fail", "cancel"} {
			root := t.TempDir()
			home := filepath.Join(root, "home")
			cfg, a := makeTestIOSConfig(t, root)
			env, readSDK := makeFakeIOSEnv(t, root)
			certPEM := makeTestCertPEM(t, "Apple Distribution: Acme (T123)", "Acme", "T123")
			certB64 := base64.StdEncoding.EncodeToString(certPEM)
			profileXML, _ := helpers.MarshalPlistXML(map[string]any{"UUID": "UUID-CLEANUP"})
			em := ExportMethodDebugging
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			r := &fakeIOSRunner{fn: func(cmd cmutil.Command) (cmutil.CommandOutput, error) {
				if cmd.Program == "security" && len(cmd.Args) >= 5 && cmd.Args[0] == "find-certificate" && cmd.Args[4] == "Apple Distribution:" {
					return cmutil.CommandOutput{Stdout: certPEM}, nil
				}
				if cmd.Program == "security" && len(cmd.Args) > 0 && cmd.Args[0] == "cms" {
					return cmutil.CommandOutput{Stdout: profileXML}, nil
				}
				args := allCmdArgs(cmd)
				if cmd.Program == "xcodebuild" && slices.Contains(args, "build") && mode == "cancel" {
					cancel()
					return cmutil.CommandOutput{}, nil
				}
				if cmd.Program == "xcodebuild" && slices.Contains(args, "archive") && mode == "archive_fail" {
					return cmutil.CommandOutput{}, errors.New("xcodebuild archive exploded")
				}
				return cmutil.CommandOutput{}, nil
			}}

			_, err := RunBuild(ctx, BuildOptions{
				HasTargets:   true,
				Targets:      []string{"aarch64"},
				ExportMethod: &em,
			}, cm.NoiseLevelPolite, BuildDirs{Tauri: root}, BuildDeps{
				Runner:          r,
				Env:             env,
				Config:          cfg,
				App:             a,
				ReadSDKSettings: readSDK,
				EnsureRuntime:   func() error { return nil },
				XcodeVersion:    func() (string, error) { return "16.0", nil },
				SigningDeps: SigningDeps{
					HomeDir: func() (string, error) { return home, nil },
					EnvLookup: func(k string) (string, bool) {
						switch k {
						case "IOS_CERTIFICATE":
							return certB64, true
						case "IOS_CERTIFICATE_PASSWORD":
							return "secret-pw", true
						case "IOS_MOBILE_PROVISION":
							return base64.StdEncoding.EncodeToString([]byte("TEST_PROFILE_BYTES")), true
						}
						return "", false
					},
				},
			})
			if err == nil {
				t.Fatalf("%s: expected error", mode)
			}
			// Options server file removed.
			if _, statErr := os.Stat(mobile.OptionsServerFile(mobile.TargetIos, root)); !os.IsNotExist(statErr) {
				t.Fatalf("%s: options server file leaked", mode)
			}
			// ExportOptions temp file removed.
			if _, statErr := os.Stat(cfg.ExportPlistPath()); !os.IsNotExist(statErr) {
				t.Fatalf("%s: ExportOptions.plist temp file leaked at %s", mode, cfg.ExportPlistPath())
			}
			// Mobileprovision removed.
			ppDir := filepath.Join(home, "Library", "MobileDevice", "Provisioning Profiles")
			if entries, _ := os.ReadDir(ppDir); len(entries) != 0 {
				t.Fatalf("%s: mobileprovision leaked: %v", mode, entries)
			}
			// Temporary keychain deleted via security delete-keychain.
			sawDelete := false
			for _, c := range r.calls {
				if c.Program == "security" && len(c.Args) > 0 && c.Args[0] == "delete-keychain" {
					sawDelete = true
				}
			}
			if !sawDelete {
				t.Fatalf("%s: expected security delete-keychain call", mode)
			}
		}
	})

	// 4. Open mode skips runtime check and keeps options server running until Close.
	t.Run("open_mode", func(t *testing.T) {
		root := t.TempDir()
		cfg, a := makeTestIOSConfig(t, root)
		env, readSDK := makeFakeIOSEnv(t, root)
		for name, text := range map[string]string{filepath.Join(cfg.ProjectDir(), "project.yml"): "        name: Build Go Code\n", filepath.Join(root, "go.mod"): "module example.com/test\n", filepath.Join(root, "main.go"): "package main\nfunc main(){}\n"} {
			if err := os.WriteFile(name, []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}
		opened := false
		runtimeChecked := false
		built, err := RunBuild(context.Background(), BuildOptions{
			Open: true,
		}, cm.NoiseLevelLoudAndProud, BuildDirs{Tauri: root}, BuildDeps{
			Runner:          &fakeIOSRunner{},
			Env:             env,
			Config:          cfg,
			App:             a,
			ReadSDKSettings: readSDK,
			EnsureRuntime:   func() error { runtimeChecked = true; return nil },
			OpenXcode: func(dir string, _ *cm.Env) error {
				opened = dir == cfg.ProjectDir() && fileExists(filepath.Join(dir, "Externals", "iphonesimulator", "go-sources.xcfilelist"))
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !opened || runtimeChecked {
			t.Fatalf("opened=%v runtimeChecked=%v", opened, runtimeChecked)
		}
		opts, _, err := mobile.ReadOptions(mobile.TargetIos, root)
		if err != nil || opts.NoiseLevel != cm.NoiseLevelLoudAndProud {
			t.Fatalf("ReadOptions = (%+v, %v)", opts, err)
		}
		if err := built.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := mobile.FetchOptions(mobile.TargetIos, root); err == nil {
			t.Fatal("expected FetchOptions to fail after built.Close()")
		}
	})

	// 5. API-key skip-signing uses dummy self-signed cert, signs with entitlements, cleans up, and exports.
	t.Run("api_key_dummy_cert_sign_and_export", func(t *testing.T) {
		root := t.TempDir()
		home := filepath.Join(root, "home")
		cfg, a := makeTestIOSConfig(t, root)
		env, readSDK := makeFakeIOSEnv(t, root)
		certPEM := makeTestCertPEM(t, "Apple Distribution: Tauri (unset)", "Tauri", "unset")
		if err := os.WriteFile(filepath.Join(root, "AuthKey.p8"), []byte("PRIVATE_FILE_MARKER"), 0600); err != nil {
			t.Fatal(err)
		}
		var dummyCertPath, staged string
		r := &fakeIOSRunner{fn: func(cmd cmutil.Command) (cmutil.CommandOutput, error) {
			if cmd.Program == "security" && len(cmd.Args) > 0 && cmd.Args[0] == "import" {
				dummyCertPath = cmd.Args[1]
				privateArtifact(t, dummyCertPath)
			}
			if i := slices.Index(cmd.Argv(), "-authenticationKeyPath"); i >= 0 {
				staged = cmd.Argv()[i+1]
				if staged == filepath.Join(root, "AuthKey.p8") {
					t.Fatal("used original key in child")
				}
				privateArtifact(t, staged)
				if data, e := os.ReadFile(staged); e != nil || string(data) != "PRIVATE_FILE_MARKER" {
					t.Fatal("incorrect staged key")
				}
			}
			if cmd.Program == "security" && len(cmd.Args) >= 5 && cmd.Args[0] == "find-certificate" && cmd.Args[4] == "Apple Distribution:" {
				return cmutil.CommandOutput{Stdout: certPEM}, nil
			}
			if cmd.Program == "xcodebuild" && slices.Contains(allCmdArgs(cmd), "-exportArchive") {
				// Produce a fake IPA for cfg.IpaPath().
				if err := os.MkdirAll(cfg.ExportDir(), 0o755); err != nil {
					return cmutil.CommandOutput{}, err
				}
				return cmutil.CommandOutput{}, os.WriteFile(filepath.Join(cfg.ExportDir(), a.StylizedName()+".ipa"), []byte("IPA"), 0o644)
			}
			return cmutil.CommandOutput{}, nil
		}}
		built, err := RunBuild(context.Background(), BuildOptions{
			HasTargets: true,
			Targets:    []string{"aarch64"},
		}, cm.NoiseLevelPolite, BuildDirs{Tauri: root}, BuildDeps{
			Runner:          r,
			Env:             env,
			Config:          cfg,
			App:             a,
			ReadSDKSettings: readSDK,
			EnsureRuntime:   func() error { return nil },
			EnvLookup: func(k string) (string, bool) {
				switch k {
				case "APPLE_API_KEY":
					return "KID", true
				case "APPLE_API_ISSUER":
					return "ISS", true
				case "APPLE_API_KEY_PATH":
					return filepath.Join(root, "AuthKey.p8"), true
				}
				return "", false
			},
			SigningDeps:           SigningDeps{HomeDir: func() (string, error) { return home, nil }},
			GenerateSelfSignedP12: func(pw string) ([]byte, error) { return certPEM, nil },
			LogFinished:           func([]string, string) {},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer built.Close()

		var sawCodesign, sawDeleteKC bool
		for _, c := range r.calls {
			if c.Program == "codesign" && slices.Contains(c.Args, "--entitlements") && slices.Contains(c.Args, "--keychain") {
				sawCodesign = true
			}
			if c.Program == "security" && len(c.Args) > 0 && c.Args[0] == "delete-keychain" {
				sawDeleteKC = true
			}
		}
		if _, e := os.Stat(staged); staged == "" || !os.IsNotExist(e) {
			t.Fatal("missing key staging or cleanup")
		}
		if data, e := os.ReadFile(filepath.Join(root, "AuthKey.p8")); e != nil || string(data) != "PRIVATE_FILE_MARKER" {
			t.Fatal("caller key changed")
		}
		if !sawCodesign || !sawDeleteKC {
			t.Fatalf("codesign=%v deleteKC=%v", sawCodesign, sawDeleteKC)
		}
		if dummyCertPath != "" {
			if _, err := os.Stat(dummyCertPath); !os.IsNotExist(err) {
				t.Fatalf("dummy cert leaked at %s", dummyCertPath)
			}
		}
	})
	// 6. Simulator target moves .app out of .xcarchive and replaces pre-existing .app directory.
	t.Run("simulator_app_replace", func(t *testing.T) {
		root := t.TempDir()
		cfg, a := makeTestIOSConfig(t, root)
		env, readSDK := makeFakeIOSEnv(t, root)
		appName := a.StylizedName() + ".app"
		srcApp := filepath.Join(cfg.ArchiveDir(), cfg.Scheme()+".xcarchive", "Products", "Applications", appName)
		if err := os.MkdirAll(srcApp, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(srcApp, "marker"), []byte("NEW"), 0o644); err != nil {
			t.Fatal(err)
		}
		destApp := filepath.Join(cfg.ExportDir(), "arm64-sim", appName)
		if err := os.MkdirAll(destApp, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(destApp, "stale"), []byte("OLD"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := &fakeIOSRunner{fn: func(cmd cmutil.Command) (cmutil.CommandOutput, error) {
			if cmd.Program == "xcrun" && slices.Contains(allCmdArgs(cmd), "runtimes") {
				return cmutil.CommandOutput{Stdout: []byte(`{"runtimes":[{"name":"iOS 18.0","version":"18.0","isAvailable":true,"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-18-0"}]}`)}, nil
			}
			return cmutil.CommandOutput{}, nil
		}}
		built, err := RunBuild(context.Background(), BuildOptions{
			HasTargets: true,
			Targets:    []string{"aarch64-sim"},
		}, cm.NoiseLevelPolite, BuildDirs{Tauri: root}, BuildDeps{
			Runner:          r,
			Env:             env,
			Config:          cfg,
			App:             a,
			ReadSDKSettings: readSDK,
			EnsureRuntime:   func() error { return nil },
			LogFinished:     func([]string, string) {},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer built.Close()
		if len(built.OutFiles) != 1 || built.OutFiles[0] != destApp {
			t.Fatalf("outFiles = %v, want [%s]", built.OutFiles, destApp)
		}
		if b, err := os.ReadFile(filepath.Join(destApp, "marker")); err != nil || string(b) != "NEW" {
			t.Fatalf("expected replaced app marker NEW, got %q err=%v", b, err)
		}
		if _, err := os.Stat(filepath.Join(destApp, "stale")); !os.IsNotExist(err) {
			t.Fatalf("stale file should be removed with previous .app")
		}
	})
}

func TestIOSOptionsServerSecurity(t *testing.T) {
	dir := t.TempDir()
	h, err := mobile.WriteOptions(mobile.TargetIos, dir, mobile.CliOptions{
		Dev:      false,
		Features: []string{"f1"},
		Vars: map[string]string{
			"MY_API_TOKEN":         "strip-me",
			"CARGO_REGISTRY_TOKEN": "keep-me",
		},
	}, []string{"TAURI_SIGNING_PRIVATE_KEY=strip-too", "TAURI_DEV_HOST=127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	host, _, err := net.SplitHostPort(h.Addr())
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("options server bound to %q, want 127.0.0.1", h.Addr())
	}
	opts, vars, err := mobile.ReadOptions(mobile.TargetIos, dir)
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
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(h.ServerFile()); !os.IsNotExist(err) {
		t.Fatalf("server file should be deleted on Close")
	}
}

func TestIOSBuildOracleRecordings(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "ios_build_oracle", "recordings.json"))
	if err != nil {
		t.Fatalf("read recordings.json: %v", err)
	}
	var rec struct {
		Base64Cases []struct {
			Input string `json:"input"`
			OK    bool   `json:"ok"`
			Len   int    `json:"len"`
		} `json:"base64_cases"`
		CertFormatCases []struct {
			Name           string `json:"name"`
			Bytes          []byte `json:"bytes"`
			SecurityFormat string `json:"security_format"`
		} `json:"cert_format_cases"`
		AppleDevCNCases []struct {
			CN       string  `json:"cn"`
			Captured *string `json:"captured"`
		} `json:"apple_dev_cn_cases"`
		PlistMergeCases []struct {
			Name        string         `json:"name"`
			BaseXML     string         `json:"base_xml"`
			OverrideXML string         `json:"override_xml"`
			MergedKeys  []string       `json:"merged_keys"`
			MergedJSON  map[string]any `json:"merged_json"`
		} `json:"plist_merge_cases"`
		ExportMethodCases []struct {
			Method       string `json:"method"`
			XcodeVersion string `json:"xcode_version"`
			OK           bool   `json:"ok"`
			Output       string `json:"output"`
		} `json:"export_method_cases"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	for i, tc := range rec.Base64Cases {
		outPath := filepath.Join(tmp, fmt.Sprintf("b64-%d", i))
		err := decodeBase64ToFile(tc.Input, outPath)
		if (err == nil) != tc.OK {
			t.Errorf("base64 %q ok=%v, want %v (err=%v)", tc.Input, err == nil, tc.OK, err)
			continue
		}
		if tc.OK {
			b, _ := os.ReadFile(outPath)
			if len(b) != tc.Len {
				t.Errorf("base64 %q len=%d, want %d", tc.Input, len(b), tc.Len)
			}
		}
	}

	for _, tc := range rec.CertFormatCases {
		got := DetectCertificateFormat(tc.Bytes).SecurityFormat()
		if got != tc.SecurityFormat {
			t.Errorf("cert_format %s = %q, want %q", tc.Name, got, tc.SecurityFormat)
		}
	}

	for _, tc := range rec.AppleDevCNCases {
		m := appleDevNameRegex.FindStringSubmatch(tc.CN)
		var got *string
		if len(m) >= 2 {
			got = &m[1]
		}
		if (got == nil) != (tc.Captured == nil) || (got != nil && *got != *tc.Captured) {
			t.Errorf("apple_dev_cn %q = %v, want %v", tc.CN, got, tc.Captured)
		}
	}

	for _, tc := range rec.PlistMergeCases {
		bp := filepath.Join(tmp, tc.Name+"-base.plist")
		op := filepath.Join(tmp, tc.Name+"-over.plist")
		_ = os.WriteFile(bp, []byte(tc.BaseXML), 0o644)
		_ = os.WriteFile(op, []byte(tc.OverrideXML), 0o644)
		merged, err := helpers.MergePlist([]helpers.PlistKind{helpers.PlistPath(bp), helpers.PlistPath(op)})
		if err != nil {
			t.Fatalf("plist merge %s: %v", tc.Name, err)
		}
		gotKeys := make([]string, 0, len(merged))
		for k := range merged {
			gotKeys = append(gotKeys, k)
		}
		slices.Sort(gotKeys)
		if !reflect.DeepEqual(gotKeys, tc.MergedKeys) {
			t.Errorf("plist merge %s keys=%v, want %v", tc.Name, gotKeys, tc.MergedKeys)
		}
		if b, ok := merged["Blob"].([]byte); ok {
			if !bytes.Equal(b, []byte("Hello")) {
				t.Errorf("plist Blob = %q, want Hello", b)
			}
		} else {
			t.Errorf("plist Blob missing or wrong type: %T", merged["Blob"])
		}
	}

	for _, tc := range rec.ExportMethodCases {
		m, err := ParseExportMethod(tc.Method)
		var got string
		var ok bool
		if err != nil {
			got, ok = err.Error(), false
		} else {
			res, err := ExportMethodNameForXcode(m, tc.XcodeVersion)
			if err != nil {
				got, ok = err.Error(), false
			} else {
				got, ok = res, true
			}
		}
		if ok != tc.OK || got != tc.Output {
			t.Errorf("export_method(%q, %q) = (%v, %q), want (%v, %q)", tc.Method, tc.XcodeVersion, ok, got, tc.OK, tc.Output)
		}
	}
}
