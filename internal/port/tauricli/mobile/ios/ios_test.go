// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package ios

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io/fs"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/heck"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

type fakeRunner struct {
	calls []cmutil.Command
	fn    func(cmutil.Command) (cmutil.CommandOutput, error)
}

func (f *fakeRunner) Run(cmd cmutil.Command) (cmutil.CommandOutput, error) {
	f.calls = append(f.calls, cmd)
	if f.fn == nil {
		if cmd.Program == "brew" && len(cmd.Args) > 0 && cmd.Args[0] == "outdated" {
			return cmutil.CommandOutput{Stdout: []byte(`{"formulae":[]}`)}, nil
		}
		return cmutil.CommandOutput{}, nil
	}
	out, err := f.fn(cmd)
	return cmutil.CheckExitCode(cmd, out, err)
}

func strPtr(s string) *string { return &s }

func makeSyntheticCertPEM(t *testing.T, org, cn, ou string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			CommonName:         cn,
			Organization:       []string{org},
			OrganizationalUnit: []string{ou},
		},
		NotBefore: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:  time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestStripSemverPrereleaseTag(t *testing.T) {
	cases := []struct {
		in, want string
		wantErr  bool
	}{
		{"1.2.3", "1.2.3", false},
		{"2.3.4-beta.5", "2.3.4.5", false},
		{"1.0.0+42", "1.0.0.42", false},
		{"1.0.0-rc.1+7", "", true}, // upstream `.{build}{number}` produces invalid leading-dot build metadata
		{"1.2", "", true},
		{"not-semver", "", true},
		{"01.2.3", "", true},
	}
	for _, tc := range cases {
		got, err := StripSemverPrereleaseTag(tc.in)
		if (err != nil) != tc.wantErr || (!tc.wantErr && got != tc.want) {
			t.Errorf("StripSemverPrereleaseTag(%q) = (%q, %v), want (%q, err=%v)", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestGetConfig(t *testing.T) {
	root := t.TempDir()
	a, err := app.FromRaw(root, app.Raw{
		Name:         "demo-app",
		StylizedName: strPtr("Demo App"),
		Identifier:   "com.example.demo-app",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Team precedence: env > config > nil (even with 1 or 2 certs)
	envSet := map[string]string{}
	cfg, meta, err := GetConfig(
		a,
		TauriConfig{
			Version: strPtr("2.3.4-beta.5"),
			Bundle: BundleConfig{
				IOS: IOSBundleConfig{
					DevelopmentTeam:      strPtr("CFGTEAM01"),
					Frameworks:           []string{"AudioToolbox", "CoreBluetooth.framework", "vendor/Demo.xcframework"},
					MinimumSystemVersion: "16.0",
				},
			},
		},
		[]string{"feat-b"},
		mobile.CliOptions{Features: []string{"feat-a"}, Args: []string{"--locked"}},
		root,
		GetConfigEnv{
			EnvLookup: func(k string) (string, bool) {
				if k == AppleDevelopmentTeamEnvVarName {
					return "ENVTEAM99", true
				}
				return "", false
			},
			EnvSetter: func(k, v string) { envSet[k] = v },
		},
	)
	if err != nil {
		t.Fatalf("GetConfig error: %v", err)
	}
	if cfg.DevelopmentTeam() == nil || *cfg.DevelopmentTeam() != "ENVTEAM99" {
		t.Fatalf("DevelopmentTeam = %v, want ENVTEAM99", cfg.DevelopmentTeam())
	}
	if cfg.BundleVersion() != "2.3.4.5" || cfg.BundleVersionShort() != "2.3.4" {
		t.Fatalf("versions = (%q, %q), want (2.3.4.5, 2.3.4)", cfg.BundleVersion(), cfg.BundleVersionShort())
	}
	if cfg.IOSVersion() != "16.0" {
		t.Fatalf("IOSVersion = %q, want 16.0", cfg.IOSVersion())
	}
	if strings.Join(meta.IOS.Features, ",") != "feat-a,feat-b" {
		t.Fatalf("features = %v", meta.IOS.Features)
	}
	if strings.Join(meta.IOS.Frameworks, ",") != "AudioToolbox,CoreBluetooth" {
		t.Fatalf("frameworks = %v", meta.IOS.Frameworks)
	}
	if len(meta.IOS.VendorFrameworks) != 1 || !strings.HasSuffix(filepath.ToSlash(meta.IOS.VendorFrameworks[0]), "vendor/Demo.xcframework") {
		t.Fatalf("vendorFrameworks = %v", meta.IOS.VendorFrameworks)
	}
	if envSet["TAURI_IOS_PROJECT_PATH"] != cfg.ProjectDir() || envSet["TAURI_IOS_APP_NAME"] != "demo-app" {
		t.Fatalf("envSet = %+v", envSet)
	}

	// Non-semver bundleVersion "3.4" pads short version to "3.4.0".
	cfg2, _, err := GetConfig(a, TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{BundleVersion: strPtr("3.4")}}}, nil, mobile.CliOptions{}, root, GetConfigEnv{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.BundleVersion() != "3.4" || cfg2.BundleVersionShort() != "3.4.0" {
		t.Fatalf("non-semver versions = (%q, %q)", cfg2.BundleVersion(), cfg2.BundleVersionShort())
	}
	if cfg2.IOSVersion() != DefaultMinSystemVersion {
		t.Fatalf("default IOSVersion = %q, want %q", cfg2.IOSVersion(), DefaultMinSystemVersion)
	}

	// Config team fallback when env unset; teams lookup leaves team nil for 0, 1, or 2 certs.
	cfg3, _, err := GetConfig(a, TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{DevelopmentTeam: strPtr("CFGTEAM01")}}}, nil, mobile.CliOptions{}, root, GetConfigEnv{})
	if err != nil || cfg3.DevelopmentTeam() == nil || *cfg3.DevelopmentTeam() != "CFGTEAM01" {
		t.Fatalf("config team fallback = (%v, %v)", cfg3.DevelopmentTeam(), err)
	}
	cert := makeSyntheticCertPEM(t, "Example Org", "Apple Development: Example (TESTTEAM01)", "TESTTEAM01")
	rTeams := &fakeRunner{fn: func(cmd cmutil.Command) (cmutil.CommandOutput, error) {
		if len(cmd.Args) == 5 && cmd.Args[4] == "Development:" {
			return cmutil.CommandOutput{Stdout: cert}, nil
		}
		return cmutil.CommandOutput{}, nil
	}}
	cfg4, _, err := GetConfig(a, TauriConfig{}, nil, mobile.CliOptions{}, root, GetConfigEnv{Runner: rTeams})
	if err != nil || cfg4.DevelopmentTeam() != nil {
		t.Fatalf("1 cert should leave team nil, got (%v, %v)", cfg4.DevelopmentTeam(), err)
	}
}

func TestSigningFromEnvAndMerging(t *testing.T) {
	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	defer slog.SetDefault(prev)

	se := SigningFromEnv(func(k string) (string, bool) {
		if k == "IOS_CERTIFICATE" {
			return "fake", true
		}
		return "", false
	})
	if se.HasCertificate || !strings.Contains(logBuf.String(), "IOS_CERTIFICATE_PASSWORD") {
		t.Fatalf("cert without password must warn and be ignored (se=%+v log=%q)", se, logBuf.String())
	}
	se = SigningFromEnv(func(k string) (string, bool) {
		if k == "IOS_CERTIFICATE" || k == "IOS_CERTIFICATE_PASSWORD" {
			return "fake", true
		}
		return "", false
	})
	if !se.HasCertificate || se.HasMobileProvision {
		t.Fatalf("unexpected SigningEnv: %+v", se)
	}

	merged := MergeEntitlements(
		map[string]any{"a": 1, "nested": map[string]any{"keep": true, "over": "old"}},
		map[string]any{"b": 2, "nested": map[string]any{"over": "new"}},
	)
	n := merged["nested"].(map[string]any)
	if merged["a"] != 1 || merged["b"] != 2 || n["keep"] != true || n["over"] != "new" {
		t.Fatalf("MergeEntitlements = %#v", merged)
	}
}

const samplePbxproj = `// !$*UTF8*$!
{
	objects = {
/* Begin XCBuildConfiguration section */
		DB_DEBUG /* debug */ = {
			isa = XCBuildConfiguration;
			buildSettings = {
				ARCHS = (
					arm64,
					x86_64,
				);
				CODE_SIGN_IDENTITY = "iPhone Developer";
				DEVELOPMENT_TEAM = TESTTEAM01;
			};
			name = debug;
		};
		DB_RELEASE /* release */ = {
			isa = XCBuildConfiguration;
			buildSettings = {
				CODE_SIGN_IDENTITY = "iPhone Developer";
				DEVELOPMENT_TEAM = TESTTEAM01;
			};
			name = release;
		};
/* End XCBuildConfiguration section */
/* Begin XCConfigurationList section */
		CL_IOS /* Build configuration list for PBXNativeTarget "demo_iOS" */ = {
			isa = XCConfigurationList;
			buildConfigurations = (
				DB_DEBUG /* debug */,
				DB_RELEASE /* release */,
			);
		};
/* End XCConfigurationList section */
	};
}
`

func TestPbxprojAndSynchronizeExportOptions(t *testing.T) {
	// Quote/unquote roundtrip
	name := `My "App" \ Name`
	quoted := PbxprojQuote(name)
	if quoted != `"My \"App\" \\ Name"` || PbxprojUnquote(quoted) != name {
		t.Fatalf("quote/unquote mismatch: %q -> %q", quoted, PbxprojUnquote(quoted))
	}

	// Multiline update
	pbx := ParsePbxprojBytes("project.pbxproj", []byte(samplePbxproj))
	pbx.SetBuildSetting("DB_DEBUG", "ARCHS", "arm64")
	ser := pbx.Serialize()
	if !strings.Contains(ser, "ARCHS = arm64;") || strings.Contains(ser, "x86_64,") || !pbx.HasChanges() {
		t.Fatalf("multiline update failed:\n%s", ser)
	}

	// 1. Manual signing settings from pbxproj exported to ExportOptions.plist
	manual := strings.Replace(samplePbxproj,
		"\t\t\t\tCODE_SIGN_IDENTITY = \"iPhone Developer\";\n\t\t\t\tDEVELOPMENT_TEAM = TESTTEAM01;\n\t\t\t};\n\t\t\tname = release;",
		"\t\t\t\tCODE_SIGN_IDENTITY = \"Apple Distribution: Example (TESTTEAM01)\";\n\t\t\t\tCODE_SIGN_STYLE = Manual;\n\t\t\t\tPROVISIONING_PROFILE_SPECIFIER = \"Profile Name With Spaces\";\n\t\t\t\tDEVELOPMENT_TEAM = TESTTEAM01;\n\t\t\t};\n\t\t\tname = release;",
		1,
	)
	pbxManual := ParsePbxprojBytes("project.pbxproj", []byte(manual))
	exportOpts := map[string]any{}
	SynchronizeExportOptions("com.example.test", pbxManual.XCBuildConfiguration["DB_RELEASE"], exportOpts, ProjectConfig{})
	if exportOpts["signingStyle"] != "manual" ||
		exportOpts["signingCertificate"] != "Apple Distribution: Example (TESTTEAM01)" ||
		exportOpts["teamID"] != "TESTTEAM01" ||
		exportOpts["provisioningProfiles"].(map[string]any)["com.example.test"] != "Profile Name With Spaces" {
		t.Fatalf("manual exportOpts = %#v", exportOpts)
	}

	// 2. pbxproj signing does not override user ExportOptions.plist
	userOpts := map[string]any{
		"signingCertificate": "iOS Distribution",
		"provisioningProfiles": map[string]any{
			"com.example.test":        "User App Profile",
			"com.example.test.widget": "User Widget Profile",
		},
	}
	SynchronizeExportOptions("com.example.test", pbxManual.XCBuildConfiguration["DB_RELEASE"], userOpts, ProjectConfig{})
	if userOpts["signingCertificate"] != "iOS Distribution" ||
		userOpts["provisioningProfiles"].(map[string]any)["com.example.test"] != "User App Profile" ||
		userOpts["provisioningProfiles"].(map[string]any)["com.example.test.widget"] != "User Widget Profile" {
		t.Fatalf("user exportOpts overwritten: %#v", userOpts)
	}

	// 2b. sdk-specific CODE_SIGN_IDENTITY[sdk=iphoneos*] must also not overwrite user ExportOptions.plist
	pbxManual.SetBuildSetting("DB_RELEASE", `"CODE_SIGN_IDENTITY[sdk=iphoneos*]"`, PbxprojQuote("Apple Distribution: SDK (TESTTEAM01)"))
	SynchronizeExportOptions("com.example.test", pbxManual.XCBuildConfiguration["DB_RELEASE"], userOpts, ProjectConfig{})
	if userOpts["signingCertificate"] != "iOS Distribution" {
		t.Fatalf("sdk-specific identity overwrote user signingCertificate: %#v", userOpts)
	}

	// 3. Env signing overrides user ExportOptions.plist while keeping widget profile
	envID := "Apple Distribution: Env (TESTTEAM02)"
	envProfile := "env-profile-uuid"
	envTeam := "TESTTEAM02"
	pbxManual.SetBuildSetting("DB_RELEASE", "CODE_SIGN_IDENTITY", PbxprojQuote(envID))
	pbxManual.SetBuildSetting("DB_RELEASE", `"CODE_SIGN_IDENTITY[sdk=iphoneos*]"`, PbxprojQuote(envID))
	SynchronizeExportOptions("com.example.test", pbxManual.XCBuildConfiguration["DB_RELEASE"], userOpts, ProjectConfig{
		CodeSignIdentity:        &envID,
		TeamID:                  &envTeam,
		ProvisioningProfileUUID: &envProfile,
	})
	if userOpts["signingCertificate"] != envID ||
		userOpts["provisioningProfiles"].(map[string]any)["com.example.test"] != envProfile ||
		userOpts["provisioningProfiles"].(map[string]any)["com.example.test.widget"] != "User Widget Profile" {
		t.Fatalf("env exportOpts = %#v", userOpts)
	}

	// 4. Automatic signing omits certificate and profiles
	pbxAuto := ParsePbxprojBytes("project.pbxproj", []byte(samplePbxproj))
	autoOpts := map[string]any{}
	SynchronizeExportOptions("com.example.test", pbxAuto.XCBuildConfiguration["DB_RELEASE"], autoOpts, ProjectConfig{})
	if autoOpts["signingStyle"] != "automatic" || autoOpts["teamID"] != "TESTTEAM01" {
		t.Fatalf("autoOpts = %#v", autoOpts)
	}
	if _, hasCert := autoOpts["signingCertificate"]; hasCert {
		t.Fatalf("automatic signing must omit signingCertificate")
	}
	if _, hasProf := autoOpts["provisioningProfiles"]; hasProf {
		t.Fatalf("automatic signing must omit provisioningProfiles")
	}

	// Full SynchronizeProjectConfig writes settings into both debug & release configs
	root := t.TempDir()
	a, _ := app.FromRaw(root, app.Raw{Name: "demo", StylizedName: strPtr("Demo"), Identifier: "com.example.test"})
	cfg, _ := cmapplecfg.FromRaw(a, &cmapplecfg.Raw{DevelopmentTeam: strPtr("TESTTEAM01")})
	fullOpts := map[string]any{}
	SynchronizeProjectConfig(cfg, ConfigMetadata{ProductName: strPtr("Demo")}, pbxAuto, fullOpts, ProjectConfig{
		CodeSignIdentity: &envID,
		TeamID:           &envTeam,
	}, false)
	if !strings.Contains(pbxAuto.Serialize(), "CODE_SIGN_STYLE = Manual;") {
		t.Fatalf("expected Manual style written to pbxproj")
	}
}

func TestInjectResourcesAndEnsureRuntime(t *testing.T) {
	root := t.TempDir()
	srcFile := filepath.Join(root, "data.txt")
	if err := os.WriteFile(srcFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := app.FromRaw(root, app.Raw{Name: "demo", StylizedName: strPtr("Demo"), Identifier: "com.example.demo"})
	cfg, _ := cmapplecfg.FromRaw(a, &cmapplecfg.Raw{DevelopmentTeam: strPtr("TESTTEAM01")})
	tcfg := TauriConfig{Bundle: BundleConfig{Resources: &BundleResources{
		List: []string{"data.txt"},
		Map:  map[string]string{"data.txt": "sub/mapped.txt"},
	}}}
	if err := InjectResources(cfg, tcfg, root); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"assets/data.txt", "assets/sub/mapped.txt"} {
		data, err := os.ReadFile(filepath.Join(cfg.ProjectDir(), filepath.FromSlash(rel)))
		if err != nil || string(data) != "hello" {
			t.Fatalf("resource %s = (%q, %v)", rel, data, err)
		}
	}

	rOK := &fakeRunner{fn: func(cmutil.Command) (cmutil.CommandOutput, error) {
		return cmutil.CommandOutput{Stdout: []byte(`{"runtimes":[{"name":"iOS 17.2"}]}`)}, nil
	}}
	if err := EnsureIOSRuntimeInstalled(rOK, nil); err != nil {
		t.Fatal(err)
	}
	rMiss := &fakeRunner{fn: func(cmutil.Command) (cmutil.CommandOutput, error) {
		return cmutil.CommandOutput{Stdout: []byte(`{"runtimes":[{"name":"watchOS 10"}]}`)}, nil
	}}
	if err := EnsureIOSRuntimeInstalled(rMiss, func(string, bool) bool { return false }); err == nil {
		t.Fatal("expected error when runtime missing and declined")
	}
	if err := EnsureIOSRuntimeInstalled(rMiss, func(string, bool) bool { return true }); err != nil {
		t.Fatal(err)
	}
	last := rMiss.calls[len(rMiss.calls)-1]
	if last.Program != "xcodebuild" || strings.Join(last.Args, " ") != "-downloadPlatform iOS" || !last.InheritStdio {
		t.Fatalf("unexpected download call: %+v", last)
	}
}

func TestGenerateRealCLIFixturesAndGoBuildPhase(t *testing.T) {
	// SkipTargetsInstall=false returns explicit RetiredError.
	var retired *deps.RetiredError
	if err := Generate(GenerateOptions{SkipTargetsInstall: false}); !errors.As(err, &retired) {
		t.Fatalf("expected RetiredError, got %v", err)
	}

	realRoot := filepath.Join("..", "..", "testdata", "real_cli")
	cases := []struct {
		name     string
		appName  string
		libName  string
		stylized *string
		id       string
		version  *string
		ios      IOSBundleConfig
	}{
		{"basic", "my-app", "", strPtr("My App"), "com.acme.my-app", strPtr("1.2.3"), IOSBundleConfig{}},
		{"sp-ace-dir", "DemoApp", "", strPtr("こんにちは & My App's = `x` $y"), "com.in.object.val.demo-app", strPtr("2.3.4-beta.5"), IOSBundleConfig{DevelopmentTeam: strPtr("XYZ9876543"), MinimumSystemVersion: "15"}},
		{"noprod", "größe_App2", "grosse", nil, "com.acme.x_y", nil, IOSBundleConfig{}},
		{"digit", "a", "fn_", strPtr("9 Lives"), "Com.Acme.A1", strPtr("7.0.0"), IOSBundleConfig{}},
	}

	for _, tc := range cases {
		for _, mode := range []BuildPhaseMode{BuildPhaseUpstreamRust, BuildPhaseGoCArchive} {
			root := t.TempDir()
			lib := heck.ToSnekCase(tc.appName)
			if tc.libName != "" {
				lib = tc.libName
			}
			a, err := app.FromRaw(root, app.Raw{
				Name:         tc.appName,
				LibName:      &lib,
				StylizedName: tc.stylized,
				Identifier:   strings.ReplaceAll(tc.id, "_", "-"),
			})
			if err != nil {
				t.Fatal(err)
			}
			r := &fakeRunner{}
			bin, args := "node", []string{"tauri", "ios", "xcode-script"}
			if mode == BuildPhaseGoCArchive {
				bin, args = "", nil
			}
			err = Init(InitCommandOptions{
				App:                a,
				TauriConfig:        TauriConfig{Version: tc.version, Bundle: BundleConfig{IOS: tc.ios}},
				TauriDir:           root,
				Runner:             r,
				Wrapper:            cmutil.DefaultTextWrapper(),
				GOOS:               "darwin",
				GOARCH:             "arm64",
				DeviceCtlAvailable: true,
				CI:                 true,
				SkipTargetsInstall: true,
				BuildPhaseMode:     mode,
				Binary:             bin,
				BuildArgs:          args,
			})
			if err != nil {
				t.Fatalf("%s mode=%d: %v", tc.name, mode, err)
			}

			// Verify xcodegen called with InheritStdio and exact --spec path.
			foundXcodegen := false
			for _, c := range r.calls {
				if c.Program == "xcodegen" && len(c.Args) == 3 && c.Args[0] == "generate" && c.Args[1] == "--spec" && c.InheritStdio {
					foundXcodegen = true
				}
			}
			if !foundXcodegen {
				t.Fatalf("%s: expected xcodegen call, got %+v", tc.name, r.calls)
			}

			// Compare every file present in real_cli fixture dir.
			fixDir := filepath.Join(realRoot, tc.name, "apple")
			genDir := filepath.Join(root, "gen", "apple")
			if err := filepath.WalkDir(fixDir, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(fixDir, p)
				want, _ := os.ReadFile(p)
				got, err := os.ReadFile(filepath.Join(genDir, rel))
				if err != nil {
					t.Errorf("%s/%s: missing generated file: %v", tc.name, rel, err)
					return nil
				}
				if mode == BuildPhaseGoCArchive && filepath.ToSlash(rel) == "project.yml" {
					expectedGo := strings.Replace(string(want), "node tauri ios xcode-script", "gouri ios xcode-script", 1)
					expectedGo = strings.Replace(expectedGo, "name: Build Rust Code", "name: Build Go Code", 1)
					if string(got) != expectedGo {
						t.Errorf("%s/project.yml (Go mode) unexpected diff:\nGOT:\n%s\nWANT:\n%s", tc.name, got, expectedGo)
					}
					return nil
				}
				if !bytes.Equal(got, want) {
					t.Errorf("%s/%s (mode=%d) mismatch:\nGOT:\n%s\nWANT:\n%s", tc.name, rel, mode, got, want)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestReinitPreservesEditsAndCustomTemplateAndPods(t *testing.T) {
	root := t.TempDir()
	a, _ := app.FromRaw(root, app.Raw{Name: "edit-app", StylizedName: strPtr("Edit App"), Identifier: "com.example.edit"})
	r := &fakeRunner{}
	opts := InitCommandOptions{
		App:                a,
		TauriConfig:        TauriConfig{Version: strPtr("1.0.0"), Bundle: BundleConfig{IOS: IOSBundleConfig{DevelopmentTeam: strPtr("TESTTEAM01")}}},
		TauriDir:           root,
		Runner:             r,
		Wrapper:            cmutil.DefaultTextWrapper(),
		GOOS:               "darwin",
		GOARCH:             "arm64",
		DeviceCtlAvailable: true,
		CI:                 true,
		SkipTargetsInstall: true,
	}
	if err := Init(opts); err != nil {
		t.Fatal(err)
	}
	genDir := filepath.Join(root, "gen", "apple")
	sb := filepath.Join(genDir, "LaunchScreen.storyboard")
	yml := filepath.Join(genDir, "project.yml")
	mm := filepath.Join(genDir, "Sources", "edit-app", "main.mm")
	_ = os.WriteFile(sb, []byte("<!-- user edit -->\n"), 0o644)
	_ = os.WriteFile(yml, []byte("# user yml\n"), 0o644)
	_ = os.WriteFile(mm, []byte("// user mm\n"), 0o644)

	if err := Init(opts); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(sb); string(b) != "<!-- user edit -->\n" {
		t.Fatalf("storyboard overwritten: %q", b)
	}
	if b, _ := os.ReadFile(yml); string(b) != "# user yml\n" {
		t.Fatalf("project.yml overwritten: %q", b)
	}
	if b, _ := os.ReadFile(mm); string(b) != "// user mm\n" {
		t.Fatalf("main.mm overwritten: %q", b)
	}

	// Custom template DOES overwrite project.yml (and verifies macos-vendor-sdks quirk).
	tpl := filepath.Join(root, "custom.yml")
	_ = os.WriteFile(tpl, []byte("name: {{app.name}}\ncustom: true\nmacsdks: {{join macos-vendor-sdks}}\n"), 0o644)
	cfg, _ := cmapplecfg.FromRaw(a, &cmapplecfg.Raw{DevelopmentTeam: strPtr("TESTTEAM01")})
	podVer := "1.0"
	meta := cmapplecfg.Metadata{
		Supported: true,
		IOS:       cmapplecfg.Platform{Pods: []cmutil.Pod{{Name: "DemoPod", Version: &podVer}}},
		MacOS:     cmapplecfg.Platform{VendorFrameworks: []string{"MacFw.xcframework"}, VendorSDKs: []string{"MacSdk.framework"}},
	}
	r.calls = nil
	if err := Generate(GenerateOptions{
		TauriConfig:        TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{Template: &tpl}}},
		Config:             cfg,
		Metadata:           meta,
		Runner:             r,
		Wrapper:            cmutil.DefaultTextWrapper(),
		GOOS:               "darwin",
		GOARCH:             "arm64",
		DeviceCtlAvailable: true,
		NonInteractive:     true,
		SkipTargetsInstall: true,
	}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(yml); string(b) != "name: edit-app\ncustom: true\nmacsdks: MacFw.xcframework\n" {
		t.Fatalf("custom template not written / quirk broken: %q", b)
	}
	sawPod := false
	for _, c := range r.calls {
		if c.Program == "pod" && len(c.Args) == 2 && c.Args[0] == "install" && c.InheritStdio {
			sawPod = true
		}
	}
	if !sawPod {
		t.Fatalf("expected pod install call: %+v", r.calls)
	}

	// ReplaceRustBuildPhase error on missing marker.
	if _, err := ReplaceRustBuildPhase("no build phase here"); err == nil {
		t.Fatal("expected error on missing build phase marker")
	}
}
