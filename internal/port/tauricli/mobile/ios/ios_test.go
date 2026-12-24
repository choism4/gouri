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
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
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
					MinimumSystemVersion: strPtr("16.0"),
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

	// Explicit empty minimumSystemVersion must fail like upstream instead of defaulting to 15.0.
	if _, _, err := GetConfig(a, TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{MinimumSystemVersion: strPtr("")}}}, nil, mobile.CliOptions{}, root, GetConfigEnv{}); err == nil || !strings.Contains(err.Error(), `apple.ios-version`) || !strings.Contains(err.Error(), "empty string") {
		t.Fatalf("empty MinimumSystemVersion = %v, want apple.ios-version empty string error", err)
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
	// of ONLY the _iOS configuration list, leaving other lists untouched.
	root := t.TempDir()
	a, _ := app.FromRaw(root, app.Raw{Name: "demo", StylizedName: strPtr("Demo"), Identifier: "com.example.test"})
	cfg, _ := cmapplecfg.FromRaw(a, &cmapplecfg.Raw{DevelopmentTeam: strPtr("TESTTEAM01")})
	multiListPbx := strings.Replace(samplePbxproj,
		"/* Begin XCBuildConfiguration section */\n",
		"/* Begin XCBuildConfiguration section */\n\t\tAA_MAC_DEBUG /* debug */ = {\n\t\t\tisa = XCBuildConfiguration;\n\t\t\tbuildSettings = {\n\t\t\t\tPRODUCT_BUNDLE_IDENTIFIER = com.example.mac;\n\t\t\t};\n\t\t\tname = debug;\n\t\t};\n",
		1,
	)
	multiListPbx = strings.Replace(multiListPbx,
		"/* Begin XCConfigurationList section */\n",
		"/* Begin XCConfigurationList section */\n\t\tAA_MAC_LIST /* Build configuration list for PBXNativeTarget \"demo_macOS\" */ = {\n\t\t\tisa = XCConfigurationList;\n\t\t\tbuildConfigurations = (\n\t\t\t\tAA_MAC_DEBUG /* debug */,\n\t\t\t);\n\t\t};\n",
		1,
	)
	// Base team (no projCfg overrides) must sync DEVELOPMENT_TEAM and PRODUCT_BUNDLE_IDENTIFIER.
	pbxBase := ParsePbxprojBytes("project.pbxproj", []byte(multiListPbx))
	SynchronizeProjectConfig(cfg, ConfigMetadata{ProductName: strPtr("Demo")}, pbxBase, map[string]any{}, ProjectConfig{}, false)
	for _, cid := range []string{"DB_DEBUG", "DB_RELEASE"} {
		bc := pbxBase.XCBuildConfiguration[cid]
		if v, ok := bc.GetBuildSetting("DEVELOPMENT_TEAM"); !ok || v.Value != `"TESTTEAM01"` {
			t.Fatalf("%s DEVELOPMENT_TEAM = (%v, %v), want \"TESTTEAM01\"", cid, v, ok)
		}
		if v, ok := bc.GetBuildSetting("PRODUCT_BUNDLE_IDENTIFIER"); !ok || v.Value != "com.example.test" {
			t.Fatalf("%s PRODUCT_BUNDLE_IDENTIFIER = (%v, %v), want com.example.test", cid, v, ok)
		}
	}
	if v, ok := pbxBase.XCBuildConfiguration["AA_MAC_DEBUG"].GetBuildSetting("PRODUCT_BUNDLE_IDENTIFIER"); !ok || v.Value != "com.example.mac" {
		t.Fatalf("non-iOS config list modified: (%v, %v)", v, ok)
	}
	if _, ok := pbxBase.XCBuildConfiguration["AA_MAC_DEBUG"].GetBuildSetting("DEVELOPMENT_TEAM"); ok {
		t.Fatalf("non-iOS config list gained DEVELOPMENT_TEAM")
	}

	// Explicit ProjectConfig overrides must write all three [sdk=iphoneos*] settings.
	pbxOverride := ParsePbxprojBytes("project.pbxproj", []byte(multiListPbx))
	fullOpts := map[string]any{}
	SynchronizeProjectConfig(cfg, ConfigMetadata{ProductName: strPtr("Demo")}, pbxOverride, fullOpts, ProjectConfig{
		CodeSignIdentity:        &envID,
		TeamID:                  &envTeam,
		ProvisioningProfileUUID: &envProfile,
	}, false)
	if !strings.Contains(pbxOverride.Serialize(), "CODE_SIGN_STYLE = Manual;") {
		t.Fatalf("expected Manual style written to pbxproj")
	}
	for _, cid := range []string{"DB_DEBUG", "DB_RELEASE"} {
		bc := pbxOverride.XCBuildConfiguration[cid]
		for k, want := range map[string]string{
			"CODE_SIGN_IDENTITY":                              PbxprojQuote(envID),
			`"CODE_SIGN_IDENTITY[sdk=iphoneos*]"`:             PbxprojQuote(envID),
			"DEVELOPMENT_TEAM":                                PbxprojQuote(envTeam),
			`"DEVELOPMENT_TEAM[sdk=iphoneos*]"`:               PbxprojQuote(envTeam),
			"PROVISIONING_PROFILE_SPECIFIER":                  PbxprojQuote(envProfile),
			`"PROVISIONING_PROFILE_SPECIFIER[sdk=iphoneos*]"`: PbxprojQuote(envProfile),
		} {
			if v, ok := bc.GetBuildSetting(k); !ok || v.Value != want {
				t.Fatalf("%s %s = (%q, %v), want %q", cid, k, v.Value, ok, want)
			}
		}
	}

	// debug=true vs debug=false must read from the matching build configuration.
	distinctPbx := strings.Replace(samplePbxproj,
		"DB_DEBUG /* debug */ = {\n\t\t\tisa = XCBuildConfiguration;\n\t\t\tbuildSettings = {\n\t\t\t\tARCHS = (\n\t\t\t\t\tarm64,\n\t\t\t\t\tx86_64,\n\t\t\t\t);\n\t\t\t\tCODE_SIGN_IDENTITY = \"iPhone Developer\";\n\t\t\t\tDEVELOPMENT_TEAM = TESTTEAM01;",
		"DB_DEBUG /* debug */ = {\n\t\t\tisa = XCBuildConfiguration;\n\t\t\tbuildSettings = {\n\t\t\t\tCODE_SIGN_IDENTITY = \"iPhone Developer\";\n\t\t\t\tDEVELOPMENT_TEAM = DEBUGTEAM1;",
		1,
	)
	distinctPbx = strings.Replace(distinctPbx,
		"DB_RELEASE /* release */ = {\n\t\t\tisa = XCBuildConfiguration;\n\t\t\tbuildSettings = {\n\t\t\t\tCODE_SIGN_IDENTITY = \"iPhone Developer\";\n\t\t\t\tDEVELOPMENT_TEAM = TESTTEAM01;",
		"DB_RELEASE /* release */ = {\n\t\t\tisa = XCBuildConfiguration;\n\t\t\tbuildSettings = {\n\t\t\t\tCODE_SIGN_IDENTITY = \"iPhone Developer\";\n\t\t\t\tDEVELOPMENT_TEAM = RELEASETM2;",
		1,
	)
	cfgNoTeam, _ := cmapplecfg.FromRaw(a, &cmapplecfg.Raw{})
	debugOpts, releaseOpts := map[string]any{}, map[string]any{}
	SynchronizeProjectConfig(cfgNoTeam, ConfigMetadata{}, ParsePbxprojBytes("project.pbxproj", []byte(distinctPbx)), debugOpts, ProjectConfig{}, true)
	SynchronizeProjectConfig(cfgNoTeam, ConfigMetadata{}, ParsePbxprojBytes("project.pbxproj", []byte(distinctPbx)), releaseOpts, ProjectConfig{}, false)
	if debugOpts["teamID"] != "DEBUGTEAM1" || releaseOpts["teamID"] != "RELEASETM2" {
		t.Fatalf("debug/release teamID mismatch: debug=%#v release=%#v", debugOpts["teamID"], releaseOpts["teamID"])
	}
}

func TestEnsureRuntimeAndFrameworkPaths(t *testing.T) {
	// Strict typed JSON runtime detection (matches mod.rs:334-342, 416-448).
	for _, okJSON := range []string{
		`[[{"name":"iOS 18"}]]`, `{"runtimes":[["iOS"]]}`, `[[["iOS"]]]`,
		`{"runtimes":[{"name" : "iOS 18"}]}`,
		`{"runtimes":[{"name":"iOS 18","extra":false,"extra":true}]}`,
		`{"runtimes":[{"name":"watchOS 10"},{"name":"iOS 17.5"}]}`,
	} {
		r := &fakeRunner{fn: func(cmutil.Command) (cmutil.CommandOutput, error) {
			return cmutil.CommandOutput{Stdout: []byte(okJSON)}, nil
		}}
		if err := EnsureIOSRuntimeInstalled(r, nil); err != nil {
			t.Fatalf("expected installed for %s, got %v", okJSON, err)
		}
	}
	for _, badJSON := range []string{
		`[[["iOS","extra"]]]`, `[[["iOS"]],null]`, `{"runtimes":[[null]]}`,
		`{"runtimes":[{"name":"iOS","unused":"\uD800"}]}`,
		`{"runtimes":[{"name":"iOS\uD800"}]}`,
		`{"runtimes":[],"extra":{"name":"iOS 17"}}`,
		`{"runtimes":[{"name":"iOS 18"},{}]}`,
		`{"runtimes":[{"name":123},{"name":"iOS 18"}]}`,
		`{"runtimes":[{"Name":"iOS 18"}]}`,
		`{"runtimes":[{"name":"iOS 18"}],"runtimes":[]}`,
		`{"runtimes":null}`,
		`{}`,
		`{"runtimes":[{"name":"iOS 18","name":"watchOS 10"}]}`,
		`{malformed "name":"iOS 18"`,
	} {
		r := &fakeRunner{fn: func(cmutil.Command) (cmutil.CommandOutput, error) {
			return cmutil.CommandOutput{Stdout: []byte(badJSON)}, nil
		}}
		if err := EnsureIOSRuntimeInstalled(r, func(string, bool) bool { return false }); err == nil {
			t.Fatalf("expected not-installed for %s", badJSON)
		}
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

	// Framework path edge cases (matches mod.rs:247-265 / std::path::Path semantics).
	root := t.TempDir()
	a, err := app.FromRaw(root, app.Raw{Name: "fw-app", StylizedName: strPtr("FW App"), Identifier: "com.example.fw"})
	if err != nil {
		t.Fatal(err)
	}
	_, meta, err := GetConfig(
		a,
		TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{
			DevelopmentTeam: strPtr("TESTTEAM01"),
			Frameworks:      []string{".hidden", "foo.", "Thing.framework/", "vendor/Kit.framework/.", "vendor/Kit", "vendor/Other.xcframework"},
		}}},
		nil,
		mobile.CliOptions{},
		root,
		GetConfigEnv{
			EnvLookup: func(string) (string, bool) { return "", false },
			EnvSetter: func(string, string) {},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	wantFW := []string{".hidden", "foo.", "Thing", "Kit", "vendor/Kit"}
	if strings.Join(meta.IOS.Frameworks, ",") != strings.Join(wantFW, ",") {
		t.Fatalf("IOS.Frameworks = %v, want %v", meta.IOS.Frameworks, wantFW)
	}
	if len(meta.IOS.VendorFrameworks) != 1 || !strings.HasSuffix(meta.IOS.VendorFrameworks[0], "Other.xcframework") {
		t.Fatalf("IOS.VendorFrameworks = %v, want Other.xcframework", meta.IOS.VendorFrameworks)
	}
}

func TestFreshGoProjectInputsAndActiveOutputs(t *testing.T) {
	for _, goarch := range []string{"arm64", "amd64"} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/fresh\n\ngo 1.26\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Intentionally NO go.sum.
		a, err := app.FromRaw(root, app.Raw{Name: "fresh-app", StylizedName: strPtr("Fresh"), Identifier: "com.example.fresh"})
		if err != nil {
			t.Fatal(err)
		}
		r := &fakeRunner{}
		if err := Init(InitCommandOptions{
			App:                a,
			TauriConfig:        TauriConfig{Version: strPtr("1.0.0"), Bundle: BundleConfig{IOS: IOSBundleConfig{DevelopmentTeam: strPtr("TESTTEAM01")}}},
			TauriDir:           root,
			Runner:             r,
			Wrapper:            cmutil.DefaultTextWrapper(),
			GOOS:               "darwin",
			GOARCH:             goarch,
			DeviceCtlAvailable: true,
			CI:                 true,
			SkipTargetsInstall: true,
			BuildPhaseMode:     BuildPhaseGoCArchive,
		}); err != nil {
			t.Fatalf("goarch=%s Init failed: %v", goarch, err)
		}
		genDir := filepath.Join(root, "gen", "apple")
		// 1. main.mm uses generated libapp.h (never bindings/bindings.h).
		mainMM, err := os.ReadFile(filepath.Join(genDir, "Sources", "fresh-app", "main.mm"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(mainMM), `#include "libapp.h"`) || strings.Contains(string(mainMM), "bindings.h") {
			t.Fatalf("goarch=%s unexpected main.mm:\n%s", goarch, mainMM)
		}
		// 2. Both xcfilelist files exist with mode 0644 and EVERY entry resolves to a real file; go.sum is absent.
		for _, sdk := range []string{"iphoneos", "iphonesimulator"} {
			listPath := filepath.Join(genDir, "Externals", sdk, "go-sources.xcfilelist")
			if fi, err := os.Stat(listPath); err != nil {
				t.Fatalf("stat %s: %v", listPath, err)
			} else if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o644 {
				t.Fatalf("%s mode = %o, want 0644", listPath, fi.Mode().Perm())
			}
			raw, err := os.ReadFile(listPath)
			if err != nil {
				t.Fatalf("goarch=%s missing %s: %v", goarch, listPath, err)
			}
			text := string(raw)
			if !strings.Contains(text, "go.mod") || !strings.Contains(text, "main.go") || strings.Contains(text, "go.sum") {
				t.Fatalf("goarch=%s %s unexpected content:\n%s", goarch, sdk, text)
			}
			for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
				resolved := filepath.Join(genDir, filepath.FromSlash(strings.TrimPrefix(line, "$(SRCROOT)/")))
				if _, err := os.Stat(resolved); err != nil {
					t.Fatalf("goarch=%s %s entry %q missing (%s): %v", goarch, sdk, line, resolved, err)
				}
			}
		}
		// 3. project.yml checks: never iphoneos/x86_64, excludes *.h/*.xcfilelist, writable caches, go.sum absent.
		ymlBytes, err := os.ReadFile(filepath.Join(genDir, "project.yml"))
		if err != nil {
			t.Fatal(err)
		}
		yml := string(ymlBytes)
		for _, want := range []string{
			`excludes: ["**/*.a", "**/*.h", "**/*.xcfilelist"]`,
			`GOCACHE="${TARGET_TEMP_DIR:-${TMPDIR:-/tmp}}/go-cache/build"`,
			`GOMODCACHE="${TARGET_TEMP_DIR:-${TMPDIR:-/tmp}}/go-cache/mod"`,
			`GOPATH="${TARGET_TEMP_DIR:-${TMPDIR:-/tmp}}/go-cache/gopath"`,
		} {
			if !strings.Contains(yml, want) {
				t.Fatalf("goarch=%s project.yml missing %q:\n%s", goarch, want, yml)
			}
		}
		for _, forbidden := range []string{"go.mod", "go.sum", "Externals/iphoneos/x86_64", "Externals/${PLATFORM_NAME}/x86_64"} {
			if strings.Contains(yml, forbidden) {
				t.Fatalf("goarch=%s project.yml must not contain %q:\n%s", goarch, forbidden, yml)
			}
		}
		// 4. Adding go.sum and calling PrepareGoBuild refreshes both xcfilelist files.
		if err := os.WriteFile(filepath.Join(root, "go.sum"), []byte(""), 0o644); err != nil {
			t.Fatal(err)
		}
		manifest, err := PrepareGoBuild(root, genDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(manifest) != 2 || !strings.HasSuffix(manifest[0], "go.mod") || !strings.HasSuffix(manifest[1], "go.sum") {
			t.Fatalf("goarch=%s PrepareGoBuild manifest = %v", goarch, manifest)
		}
	}
}

func writeMinimalGoModule(t *testing.T, root string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/testapp\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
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
		{"sp-ace-dir", "DemoApp", "", strPtr("こんにちは & My App's = `x` $y"), "com.in.object.val.demo-app", strPtr("2.3.4-beta.5"), IOSBundleConfig{DevelopmentTeam: strPtr("XYZ9876543"), MinimumSystemVersion: strPtr("15")}},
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
				writeMinimalGoModule(t, root)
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
			if info, err := os.Stat(filepath.Join(genDir, tc.appName+"_iOS")); err != nil || !info.IsDir() {
				t.Fatalf("%s: expected %s_iOS directory to be created (info=%v err=%v)", tc.name, tc.appName, info, err)
			}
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
				if mode == BuildPhaseGoCArchive && filepath.ToSlash(rel) == "Sources/"+tc.appName+"/main.mm" {
					gotStr := string(got)
					if !strings.Contains(gotStr, `#include "libapp.h"`) || strings.Contains(gotStr, "bindings.h") {
						t.Errorf("%s/main.mm (Go mode) unexpected:\n%s", tc.name, gotStr)
					}
					return nil
				}
				if mode == BuildPhaseGoCArchive && filepath.ToSlash(rel) == "project.yml" {
					gotStr := string(got)
					// Go mode separates device and simulator archives/headers on arm64, omits x86_64 outputs on arm64-only hosts, and declares sandbox inputs.
					for _, wantSub := range []string{
						"gouri ios xcode-script",
						"name: Build Go Code",
						`excludes: ["**/*.a", "**/*.h", "**/*.xcfilelist"]`,
						"Externals/iphonesimulator/arm64/$(CONFIGURATION)",
						"Externals/iphoneos/arm64/$(CONFIGURATION)",
						"HEADER_SEARCH_PATHS[arch=arm64][sdk=iphonesimulator*]",
						"HEADER_SEARCH_PATHS[arch=arm64][sdk=iphoneos*]",
						`GOCACHE="${TARGET_TEMP_DIR:-${TMPDIR:-/tmp}}/go-cache/build"`,
						"inputFileLists:",
						"go-sources.xcfilelist",
						"outputFileLists:",
						"$(SRCROOT)/Externals/${PLATFORM_NAME}/go-outputs-$(ARCHS).xcfilelist",
					} {
						if !strings.Contains(gotStr, wantSub) {
							t.Errorf("%s/project.yml (Go mode) missing %q:\n%s", tc.name, wantSub, gotStr)
						}
					}
					for _, badSub := range []string{
						"fileGroups:",
						"Externals/x86_64",
						"Externals/${PLATFORM_NAME}/x86_64",
						"LIBRARY_SEARCH_PATHS[arch=x86_64]",
						"HEADER_SEARCH_PATHS[arch=x86_64]",
						"Externals/arm64/",
					} {
						if strings.Contains(gotStr, badSub) {
							t.Errorf("%s/project.yml (Go mode on arm64 host) unexpectedly contains %q:\n%s", tc.name, badSub, gotStr)
						}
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

func TestDepartureMissingSrcFileGroups(t *testing.T) {
	newApp := func(t *testing.T, root string) *app.App {
		t.Helper()
		lib := "my_app"
		a, err := app.FromRaw(root, app.Raw{
			Name:         "my-app",
			LibName:      &lib,
			StylizedName: strPtr("My App"),
			Identifier:   "com.acme.my-app",
		})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	writeNoise := func(t *testing.T, root string) {
		t.Helper()
		for _, p := range []string{"node_modules/pkg/index.js", "build/out.txt", ".env"} {
			full := filepath.Join(root, p)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte("ignored"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	runInit := func(t *testing.T, root string, mode BuildPhaseMode, tpl *string) string {
		t.Helper()
		ver := "1.2.3"
		bin, args := "", []string(nil)
		if mode == BuildPhaseUpstreamRust {
			bin, args = "node", []string{"tauri", "ios", "xcode-script"}
		}
		if err := Init(InitCommandOptions{
			App:                newApp(t, root),
			TauriConfig:        TauriConfig{Version: &ver, Bundle: BundleConfig{IOS: IOSBundleConfig{Template: tpl}}},
			TauriDir:           root,
			Runner:             &fakeRunner{},
			Wrapper:            cmutil.DefaultTextWrapper(),
			GOOS:               "darwin",
			GOARCH:             "arm64",
			DeviceCtlAvailable: true,
			CI:                 true,
			SkipTargetsInstall: true,
			BuildPhaseMode:     mode,
			Binary:             bin,
			BuildArgs:          args,
		}); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(root, "gen", "apple", "project.yml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// 1. Go mode without src/: fileGroups omitted; noise excluded from xcfilelist.
	t.Run("go_without_src", func(t *testing.T) {
		root := t.TempDir()
		writeMinimalGoModule(t, root)
		writeNoise(t, root)
		yml := runInit(t, root, BuildPhaseGoCArchive, nil)
		if strings.Contains(yml, "fileGroups:") || strings.Contains(yml, "../../src") {
			t.Fatalf("expected fileGroups omitted without src/:\n%s", yml)
		}
		if !strings.Contains(yml, "iOS: 15.0\nconfigs:\n") {
			t.Fatalf("expected clean configs block right after options:\n%s", yml)
		}
		for _, sdk := range []string{"iphoneos", "iphonesimulator"} {
			raw, err := os.ReadFile(filepath.Join(root, "gen", "apple", "Externals", sdk, "go-sources.xcfilelist"))
			if err != nil {
				t.Fatal(err)
			}
			list := string(raw)
			for _, bad := range []string{"node_modules", "build/out.txt", ".env"} {
				if strings.Contains(list, bad) {
					t.Fatalf("%s go-sources.xcfilelist leaked %q:\n%s", sdk, bad, list)
				}
			}
		}
	})

	// 2. Go mode with src/ directory: fileGroups: [../../src] preserved verbatim.
	t.Run("go_with_src", func(t *testing.T) {
		root := t.TempDir()
		writeMinimalGoModule(t, root)
		writeNoise(t, root)
		if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "src", "main.ts"), []byte("export {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		yml := runInit(t, root, BuildPhaseGoCArchive, nil)
		if !strings.Contains(yml, "fileGroups: [../../src]\n") {
			t.Fatalf("expected fileGroups: [../../src] when src/ exists:\n%s", yml)
		}
		for _, sdk := range []string{"iphoneos", "iphonesimulator"} {
			raw, err := os.ReadFile(filepath.Join(root, "gen", "apple", "Externals", sdk, "go-sources.xcfilelist"))
			if err != nil {
				t.Fatal(err)
			}
			list := string(raw)
			for _, bad := range []string{"main.ts", "node_modules", "build/out.txt", ".env"} {
				if strings.Contains(list, bad) {
					t.Fatalf("%s go-sources.xcfilelist leaked %q:\n%s", sdk, bad, list)
				}
			}
		}
	})

	// 3. Upstream mode with src/: project.yml is byte-for-byte identical to upstream fixture.
	t.Run("upstream_with_src_exact", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		got := runInit(t, root, BuildPhaseUpstreamRust, nil)
		want, err := os.ReadFile(filepath.Join("..", "..", "testdata", "real_cli", "basic", "apple", "project.yml"))
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Fatalf("upstream project.yml mismatch with src/:\nGOT:\n%s\nWANT:\n%s", got, want)
		}
	})

	// 4. Regular file named src (not a dir): omit fileGroups.
	t.Run("go_with_src_file", func(t *testing.T) {
		root := t.TempDir()
		writeMinimalGoModule(t, root)
		if err := os.WriteFile(filepath.Join(root, "src"), []byte("not a dir"), 0o644); err != nil {
			t.Fatal(err)
		}
		yml := runInit(t, root, BuildPhaseGoCArchive, nil)
		if strings.Contains(yml, "fileGroups:") {
			t.Fatalf("expected fileGroups omitted when src is a file:\n%s", yml)
		}
	})

	// 5. Symlinked src: broken symlink omits fileGroups; valid symlink to dir keeps it.
	if runtime.GOOS != "windows" {
		t.Run("go_with_src_symlinks", func(t *testing.T) {
			broken := t.TempDir()
			writeMinimalGoModule(t, broken)
			if err := os.Symlink(filepath.Join(broken, "missing"), filepath.Join(broken, "src")); err != nil {
				t.Fatal(err)
			}
			if yml := runInit(t, broken, BuildPhaseGoCArchive, nil); strings.Contains(yml, "fileGroups:") {
				t.Fatalf("expected fileGroups omitted for broken src symlink:\n%s", yml)
			}

			valid := t.TempDir()
			writeMinimalGoModule(t, valid)
			realDir := filepath.Join(valid, "frontend")
			if err := os.MkdirAll(realDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(realDir, filepath.Join(valid, "src")); err != nil {
				t.Fatal(err)
			}
			if yml := runInit(t, valid, BuildPhaseGoCArchive, nil); !strings.Contains(yml, "fileGroups: [../../src]\n") {
				t.Fatalf("expected fileGroups: [../../src] for valid src symlink:\n%s", yml)
			}
		})
	}

	// 6. Custom templates in Go mode: upstream placeholder omitted without src/, preserved with src/, custom literal kept.
	t.Run("go_custom_templates", func(t *testing.T) {
		upRaw, err := os.ReadFile(filepath.Join("..", "..", "templates", "mobile", "ios", "project.yml"))
		if err != nil {
			t.Fatal(err)
		}
		customPath := filepath.Join(t.TempDir(), "custom.yml")
		customLiteral := strings.Replace(string(upRaw), UpstreamFileGroupsLine, "fileGroups: [docs]", 1)
		if err := os.WriteFile(customPath, []byte(customLiteral), 0o644); err != nil {
			t.Fatal(err)
		}
		rootNoSrc := t.TempDir()
		writeMinimalGoModule(t, rootNoSrc)
		if yml := runInit(t, rootNoSrc, BuildPhaseGoCArchive, &customPath); !strings.Contains(yml, "fileGroups: [docs]\n") {
			t.Fatalf("expected custom literal fileGroups preserved:\n%s", yml)
		}

		noFGPath := filepath.Join(t.TempDir(), "no_fg.yml")
		noFG := strings.Replace(string(upRaw), UpstreamFileGroupsLine+"\n", "", 1)
		if err := os.WriteFile(noFGPath, []byte(noFG), 0o644); err != nil {
			t.Fatal(err)
		}
		rootNoFG := t.TempDir()
		writeMinimalGoModule(t, rootNoFG)
		if yml := runInit(t, rootNoFG, BuildPhaseGoCArchive, &noFGPath); strings.Contains(yml, "fileGroups:") {
			t.Fatalf("expected template without fileGroups to succeed unchanged:\n%s", yml)
		}

		crlfPath := filepath.Join(t.TempDir(), "crlf.yml")
		crlf := strings.Replace(string(upRaw), UpstreamFileGroupsLine+"\n", UpstreamFileGroupsLine+"\r\n", 1)
		if err := os.WriteFile(crlfPath, []byte(crlf), 0o644); err != nil {
			t.Fatal(err)
		}
		rootCRLF := t.TempDir()
		writeMinimalGoModule(t, rootCRLF)
		if yml := runInit(t, rootCRLF, BuildPhaseGoCArchive, &crlfPath); strings.Contains(yml, "fileGroups:") {
			t.Fatalf("expected CRLF fileGroups line omitted without src/:\n%s", yml)
		}
	})
}

func TestReinitPreservesEditsAndCustomTemplateAndPods(t *testing.T) {
	root := t.TempDir()
	writeMinimalGoModule(t, root)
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

	// Custom template DOES overwrite project.yml (upstream mode verifies macos-vendor-sdks quirk).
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
		BuildPhaseMode:     BuildPhaseUpstreamRust,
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

	// Go mode with an incompatible custom template must error without overwriting project.yml.
	writeMinimalGoModule(t, root)
	if err := os.WriteFile(yml, []byte("KEEP_GO"), 0o644); err != nil {
		t.Fatal(err)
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
		BuildPhaseMode:     BuildPhaseGoCArchive,
	}); err == nil || !strings.Contains(err.Error(), "incompatible with Go builds") {
		t.Fatalf("expected incompatible custom template error in Go mode, got %v", err)
	}
	if b, _ := os.ReadFile(yml); string(b) != "KEEP_GO" {
		t.Fatalf("incompatible template overwrote project.yml: %q", b)
	}
	for _, c := range r.calls {
		if c.Program == "xcodegen" || c.Program == "pod" {
			t.Fatalf("generator must not run on incompatible Go template: %+v", r.calls)
		}
	}

	// Go mode with the published upstream project.yml as custom template applies Go changes cleanly.
	upTpl := filepath.Join("..", "..", "templates", "mobile", "ios", "project.yml")
	if err := Generate(GenerateOptions{
		TauriConfig:        TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{Template: &upTpl}}},
		Config:             cfg,
		Metadata:           meta,
		Runner:             r,
		Wrapper:            cmutil.DefaultTextWrapper(),
		GOOS:               "darwin",
		GOARCH:             "arm64",
		DeviceCtlAvailable: true,
		NonInteractive:     true,
		SkipTargetsInstall: true,
		BuildPhaseMode:     BuildPhaseGoCArchive,
	}); err != nil {
		t.Fatalf("Go mode with upstream project.yml custom template failed: %v", err)
	}
	patchedYML, _ := os.ReadFile(yml)
	for _, want := range []string{"name: Build Go Code", "HEADER_SEARCH_PATHS[arch=arm64][sdk=iphoneos*]", `excludes: ["**/*.a", "**/*.h", "**/*.xcfilelist"]`, "Foundation.framework", "CoreFoundation.framework"} {
		if !strings.Contains(string(patchedYML), want) {
			t.Fatalf("patched custom template missing %q:\n%s", want, patchedYML)
		}
	}
	if strings.Contains(string(patchedYML), "Build Rust Code") || strings.Contains(string(patchedYML), "Externals/arm64/") {
		t.Fatalf("patched custom template kept Rust blocks:\n%s", patchedYML)
	}

	// Invalid UTF-8 custom template must error BEFORE truncating/overwriting project.yml.
	badTpl := filepath.Join(root, "bad_utf8.yml")
	if err := os.WriteFile(badTpl, []byte{0x61, 0x62, 0x63, 0xff}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(yml, []byte("KEEP"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.calls = nil
	if err := Generate(GenerateOptions{
		TauriConfig:        TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{Template: &badTpl}}},
		Config:             cfg,
		Metadata:           meta,
		Runner:             r,
		Wrapper:            cmutil.DefaultTextWrapper(),
		GOOS:               "darwin",
		GOARCH:             "arm64",
		DeviceCtlAvailable: true,
		NonInteractive:     true,
		SkipTargetsInstall: true,
	}); err == nil || !strings.Contains(err.Error(), "valid UTF-8") {
		t.Fatalf("expected invalid UTF-8 error, got %v", err)
	}
	if b, _ := os.ReadFile(yml); string(b) != "KEEP" {
		t.Fatalf("invalid UTF-8 template overwrote project.yml: %q", b)
	}
	for _, c := range r.calls {
		if c.Program == "xcodegen" || c.Program == "pod" {
			t.Fatalf("generator must not run on invalid UTF-8 template: %+v", r.calls)
		}
	}

	// ReplaceRustBuildPhase error on missing marker.
	if _, err := ReplaceRustBuildPhase("no build phase here"); err == nil {
		t.Fatal("expected error on missing build phase marker")
	}
}

func TestInitGoTarget(t *testing.T) {
	for _, tc := range []struct {
		host, sdk       string
		active          []string
		want, platforms string
	}{
		{"amd64", "", nil, "arm64, x86_64", "iphoneos iphonesimulator"},
		{"arm64", "", nil, "arm64", "iphoneos iphonesimulator"},
		{"amd64", "iphoneos", []string{"arm64", "x86_64"}, "arm64", "iphoneos"},
		{"arm64", "iphonesimulator", []string{"x86_64"}, "x86_64", "iphonesimulator"},
		{"amd64", "iphonesimulator", []string{"arm64"}, "arm64", "iphonesimulator"},
		{"arm64", "iphoneos", []string{"x86_64"}, "", ""},
	} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/demo\n\ngo 1.26\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "pkg", "gen"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "pkg", "gen", "types.go"), []byte("package gen\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "web"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "web", "index.html"), []byte("<h1>hi</h1>\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		mainSrc := "package main\n\nimport (\n\t_ \"embed\"\n\t_ \"example.com/demo/pkg/gen\"\n)\n\n//go:embed web/index.html\nvar html string\n\nfunc main() { _ = html }\n"
		if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(mainSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		// Unrelated files must not appear in go-sources.xcfilelist.
		for _, ignored := range []string{".env.private", "signing.p12", "app.mobileprovision", "target/unused.txt", "gen/other/data"} {
			p := filepath.Join(root, ignored)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("secret"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		expected := []string{"go.mod", "main.go", "pkg/gen/types.go", "web/index.html"}
		a, err := app.FromRaw(root, app.Raw{Name: "demo", Identifier: "com.example.demo"})
		if err != nil {
			t.Fatal(err)
		}
		err = Init(InitCommandOptions{
			App: a, TauriDir: root, Runner: &fakeRunner{},
			TauriConfig: TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{DevelopmentTeam: strPtr("TESTTEAM01")}}},
			Wrapper:     cmutil.DefaultTextWrapper(), GOOS: "darwin", GOARCH: tc.host,
			ActiveSDK: tc.sdk, ActiveArchs: tc.active, CI: true,
			DeviceCtlAvailable: true, SkipTargetsInstall: true, BuildPhaseMode: BuildPhaseGoCArchive,
		})
		if tc.want == "" {
			if err == nil {
				t.Fatal("accepted x86_64 device")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, "gen", "apple")
		read := func(n string) string {
			t.Helper()
			b, e := os.ReadFile(filepath.Join(dir, n))
			if e != nil {
				t.Fatal(e)
			}
			return string(b)
		}
		y := read("project.yml")
		for _, v := range []string{
			"ARCHS: [" + tc.want + "]",
			"VALID_ARCHS: " + strings.ReplaceAll(tc.want, ", ", "  ") + " \n",
			"SUPPORTED_PLATFORMS: " + tc.platforms + "\n",
			"${ARCHS:?}", "go-outputs-$(ARCHS).xcfilelist",
			`--platform "${PLATFORM_DISPLAY_NAME:?}"`,
			`--configuration "${CONFIGURATION:?}"`,
			"basedOnDependencyAnalysis: false",
			"-lobjc", "sdk: Foundation.framework", "sdk: CoreFoundation.framework",
		} {
			if !strings.Contains(y, v) {
				t.Fatalf("%+v missing %s in %s", tc, v, y)
			}
		}
		for _, sdk := range strings.Fields(tc.platforms) {
			prefix := "Externals/" + sdk + "/"
			selections := []string{tc.want}
			if strings.Contains(tc.want, ",") {
				selections = []string{"arm64"}
				if sdk == "iphonesimulator" {
					selections = append(selections, "x86_64", "arm64 x86_64", "x86_64 arm64")
				}
			}
			for _, sel := range selections {
				list := read(prefix + "go-outputs-" + sel + ".xcfilelist")
				var want string
				for _, arch := range strings.Fields(sel) {
					wantDir := "$(PROJECT_DIR)/Externals/" + sdk + "/" + arch + "/$(CONFIGURATION)"
					for _, key := range []string{"LIBRARY_SEARCH_PATHS", "HEADER_SEARCH_PATHS"} {
						prefixLine := key + "[arch=" + arch + "][sdk=" + sdk + "*]:"
						found := false
						for _, line := range strings.Split(y, "\n") {
							if strings.Contains(line, prefixLine) && strings.Contains(line, wantDir) {
								found = true
								break
							}
						}
						if !found {
							t.Fatalf("%+v missing %s pointing to %s in:\n%s", tc, prefixLine, wantDir, y)
						}
					}
					for _, file := range []string{"libapp.a", "libapp.h"} {
						want += "$(SRCROOT)/" + prefix + arch + "/$(CONFIGURATION)/" + file + "\n"
					}
				}
				if list != want {
					t.Fatalf("%q != %q", list, want)
				}
			}
		}
		for _, sdk := range []string{"iphoneos", "iphonesimulator"} {
			list := read("Externals/" + sdk + "/go-sources.xcfilelist")
			var got []string
			for _, entry := range strings.Split(strings.TrimSuffix(list, "\n"), "\n") {
				path := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(entry, "$(SRCROOT)/")))
				if _, err := os.Stat(path); err != nil {
					t.Fatal(err)
				}
				rel, err := filepath.Rel(root, path)
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, filepath.ToSlash(rel))
			}
			if len(got) != len(expected) {
				t.Fatalf("got %v, want %v", got, expected)
			}
			for _, input := range expected {
				if !slices.Contains(got, input) {
					t.Fatalf("missing %s in %v", input, got)
				}
			}
		}
		if err := os.Symlink("missing", filepath.Join(root, "broken.go")); err == nil {
			if _, err := PrepareGoBuild(root, dir); err == nil || !strings.Contains(err.Error(), "broken.go") {
				t.Fatalf("dangling .go symlink should surface go list error, got: %v", err)
			}
		}
	}

	// Reject unknown SDK and unknown architecture.
	rawTpl, err := os.ReadFile(filepath.Join("..", "..", "templates", "mobile", "ios", "project.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyGoBuildContractFor(string(rawTpl), "tvos", []string{"arm64"}, nil); err == nil {
		t.Fatal("accepted unknown SDK tvos")
	}
	if _, err := ApplyGoBuildContractFor(string(rawTpl), "", []string{"armv7"}, nil); err == nil {
		t.Fatal("accepted unknown arch armv7")
	}
}

func TestPrepareGoBuildRestoresExternals(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/restore\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := app.FromRaw(root, app.Raw{Name: "restore-app", Identifier: "com.example.restore"})
	if err != nil {
		t.Fatal(err)
	}
	if err := Init(InitCommandOptions{
		App: a, TauriDir: root, Runner: &fakeRunner{},
		TauriConfig: TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{DevelopmentTeam: strPtr("TESTTEAM01")}}},
		Wrapper:     cmutil.DefaultTextWrapper(), GOOS: "darwin", GOARCH: "amd64",
		CI: true, DeviceCtlAvailable: true, SkipTargetsInstall: true, BuildPhaseMode: BuildPhaseGoCArchive,
	}); err != nil {
		t.Fatal(err)
	}
	genDir := filepath.Join(root, "gen", "apple")
	extDir := filepath.Join(genDir, "Externals")
	if err := os.RemoveAll(extDir); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareGoBuild(root, genDir); err != nil {
		t.Fatalf("PrepareGoBuild after deleting Externals failed: %v", err)
	}
	for _, rel := range []string{
		"Externals/iphoneos/go-sources.xcfilelist",
		"Externals/iphonesimulator/go-sources.xcfilelist",
		"Externals/iphoneos/go-outputs-arm64.xcfilelist",
		"Externals/iphonesimulator/go-outputs-arm64.xcfilelist",
		"Externals/iphonesimulator/go-outputs-x86_64.xcfilelist",
		"Externals/iphonesimulator/go-outputs-arm64 x86_64.xcfilelist",
		"Externals/iphonesimulator/go-outputs-x86_64 arm64.xcfilelist",
	} {
		data, err := os.ReadFile(filepath.Join(genDir, rel))
		if err != nil {
			t.Fatalf("missing restored file %s: %v", rel, err)
		}
		if strings.Contains(rel, "go-outputs-") && (!strings.Contains(string(data), "libapp.a") || !strings.Contains(string(data), "libapp.h")) {
			t.Fatalf("%s missing libapp.a/libapp.h: %q", rel, data)
		}
	}
}

func TestWriteGoBuildInputsEdgeCases(t *testing.T) {
	// Only go list build inputs, go.{mod,sum,work}, and Tauri config files are listed.
	// Private files, worktree .git files, dangling links, and links leaving root are excluded.
	base := t.TempDir()
	root := filepath.Join(base, "app")
	localDep := filepath.Join(base, "localdep")
	outside := filepath.Join(base, "outside-secret.txt")
	genDir := filepath.Join(root, "gen", "apple")
	if err := os.MkdirAll(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(localDep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDep, "go.mod"), []byte("module example.com/localdep\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDep, "dep.go"), []byte("package localdep\nconst V = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/edge\n\ngo 1.26\n\nrequire example.com/localdep v0.0.0\n\nreplace example.com/localdep => ../localdep\n"
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.26\n\nuse .\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nimport (_ \"embed\"\n \"example.com/localdep\")\n//go:embed web/embedded.txt\nvar e string\nfunc main() { _ = e; _ = localdep.V }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ios_only.go"), []byte("//go:build ios\n\npackage main\nfunc iosOnly() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "desktop_only.go"), []byte("//go:build !ios\n\npackage main\nfunc desktopOnly() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "web", "embedded.txt"), []byte("embedded"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{
		"tauri.conf.json",
		"tauri.ios.conf.json",
		".env.private",
		"signing.p12",
		"app.mobileprovision",
		".git", // worktree .git file
		".gitdir/config",
		"web/node_modules/pkg/index.js",
		"gen/android/build/out.apk",
	} {
		p := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	symlinkOK := os.Symlink("missing", filepath.Join(root, ".#main.go")) == nil
	if symlinkOK {
		_ = os.Symlink(outside, filepath.Join(root, "outside-link"))
	}
	if _, err := WriteGoBuildInputs(root, genDir); err != nil {
		t.Fatalf("WriteGoBuildInputs failed: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(genDir, "Externals", "iphoneos", "go-sources.xcfilelist"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"go.mod", "go.work", "main.go", "ios_only.go", "web/embedded.txt", "tauri.conf.json", "tauri.ios.conf.json", "localdep/dep.go", "localdep/go.mod"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing expected input %q in:\n%s", want, text)
		}
	}
	for _, bad := range []string{".env.private", "signing.p12", "app.mobileprovision", ".git", "node_modules", "gen/android", ".#main.go", "outside-link", "outside-secret.txt", "desktop_only.go"} {
		if strings.Contains(text, bad) {
			t.Fatalf("forbidden entry %q leaked into:\n%s", bad, text)
		}
	}

	// Symlinked appRoot must still resolve and list Go inputs.
	if symlinkOK {
		realRoot := filepath.Join(t.TempDir(), "real")
		linkRoot := filepath.Join(t.TempDir(), "link")
		if err := os.MkdirAll(realRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(realRoot, "go.mod"), []byte("module example.com/sym\n\ngo 1.26\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(realRoot, "app.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realRoot, linkRoot); err != nil {
			t.Fatal(err)
		}
		linkGen := filepath.Join(linkRoot, "gen", "apple")
		if _, err := WriteGoBuildInputs(linkRoot, linkGen); err != nil {
			t.Fatalf("symlinked appRoot failed: %v", err)
		}
		listBytes, err := os.ReadFile(filepath.Join(linkGen, "Externals", "iphoneos", "go-sources.xcfilelist"))
		if err != nil || !strings.Contains(string(listBytes), "app.go") {
			t.Fatalf("symlinked appRoot produced %q (err=%v)", listBytes, err)
		}
	}

	// Failing go list must stop and surface its error message.
	badRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(badRoot, "go.mod"), []byte("module example.com/bad\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badRoot, "main.go"), []byte("not valid go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteGoBuildInputs(badRoot, filepath.Join(badRoot, "gen", "apple")); err == nil || !strings.Contains(err.Error(), "main.go") {
		t.Fatalf("expected go list error mentioning main.go, got %v", err)
	}

	// Unrepresentable embedded filenames (Xcode var expansion, trailing space).
	for _, badName := range []string{"web/$(HOME)/a", "web/${HOME}/a", "trailing.txt "} {
		unrepRoot := t.TempDir()
		if err := os.WriteFile(filepath.Join(unrepRoot, "go.mod"), []byte("module example.com/unrep\n\ngo 1.26\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(unrepRoot, badName)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			continue
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			continue
		}
		// Skip when the host OS normalizes the filename (e.g. Windows strips trailing spaces).
		entries, err := os.ReadDir(filepath.Dir(p))
		if err != nil {
			continue
		}
		stored := false
		for _, e := range entries {
			if e.Name() == filepath.Base(p) {
				stored = true
				break
			}
		}
		if !stored {
			continue
		}
		mainSrc := "package main\nimport _ \"embed\"\n//go:embed \"" + filepath.ToSlash(badName) + "\"\nvar s string\nfunc main() { _ = s }\n"
		if err := os.WriteFile(filepath.Join(unrepRoot, "main.go"), []byte(mainSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := WriteGoBuildInputs(unrepRoot, filepath.Join(unrepRoot, "gen", "apple")); err == nil {
			t.Fatalf("expected error for unrepresentable embedded filename %q", badName)
		}
	}
}

func TestWorkflowStubArgChecks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX /bin/sh stub test runs on Unix")
	}
	wfBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", ".github", "workflows", "mobile-ios-init.yml"))
	if err != nil {
		t.Fatal(err)
	}
	wf := string(wfBytes)
	start := strings.Index(wf, `script := "#!/bin/sh\n`)
	if start < 0 {
		t.Fatal("build_stub.sh script literal not found in workflow")
	}
	end := strings.Index(wf[start:], `for arch in ${ARCHS:?}; do`)
	if end < 0 {
		t.Fatal("for arch loop marker not found in workflow stub")
	}
	// Reconstruct the shell script lines from the Go concatenated string literal up to the build loop.
	var sb strings.Builder
	for _, rawLine := range strings.Split(wf[start:start+end], "\n") {
		line := strings.TrimSpace(rawLine)
		line = strings.TrimPrefix(line, "script := ")
		line = strings.TrimSuffix(line, " +")
		if len(line) >= 2 && line[0] == '"' && line[len(line)-1] == '"' {
			unesc := strings.ReplaceAll(line[1:len(line)-1], `\"`, `"`)
			unesc = strings.ReplaceAll(unesc, `\n`, "\n")
			sb.WriteString(unesc)
		}
	}
	stubPath := filepath.Join(t.TempDir(), "stub.sh")
	if err := os.WriteFile(stubPath, []byte(sb.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	baseEnv := func(archs string) []string {
		return append(os.Environ(),
			"PLATFORM_DISPLAY_NAME=iOS Simulator",
			"SDKROOT=/fake/sdk",
			"FRAMEWORK_SEARCH_PATHS=/fake/fw",
			"HEADER_SEARCH_PATHS=/fake/hdr",
			"GCC_PREPROCESSOR_DEFINITIONS=DEBUG=1",
			"CONFIGURATION=debug",
			"ARCHS="+archs,
		)
	}
	runStub := func(archs string, args ...string) error {
		cmd := exec.Command("/bin/sh", append([]string{stubPath}, args...)...)
		cmd.Env = baseEnv(archs)
		return cmd.Run()
	}
	common := []string{
		"--platform", "iOS Simulator",
		"--sdk-root", "/fake/sdk",
		"--framework-search-paths", "/fake/fw",
		"--header-search-paths", "/fake/hdr",
		"--gcc-preprocessor-definitions", "DEBUG=1",
		"--configuration", "debug",
	}
	// Valid cases
	if err := runStub("arm64", append(append([]string{"ios", "xcode-script", "-v"}, common...), "arm64")...); err != nil {
		t.Fatalf("valid single-arch stub failed: %v", err)
	}
	if err := runStub("arm64 x86_64", append(append([]string{"ios", "xcode-script", "-v"}, common...), "arm64", "x86_64")...); err != nil {
		t.Fatalf("valid dual-arch stub failed: %v", err)
	}
	// Invalid cases
	if err := runStub("arm64", append(append([]string{"--", "-v"}, common...), "arm64")...); err == nil {
		t.Fatal("stub accepted '--' instead of 'ios xcode-script'")
	}
	if err := runStub("arm64", append(append([]string{"ios", "xcode-script", "-v", "--platform", "wrong"}, common...), "arm64")...); err == nil {
		t.Fatal("stub accepted duplicate --platform flag")
	}
	if err := runStub("arm64 x86_64", append(append([]string{"ios", "xcode-script", "-v"}, common...), "arm64 x86_64")...); err == nil {
		t.Fatal("stub accepted combined 'arm64 x86_64' as a single argument")
	}
	if err := runStub("arm64", "ios", "xcode-script", "-v", "--configuration"); err == nil {
		t.Fatal("stub accepted dangling --configuration flag")
	}
}

func TestReinitWarningsInGoMode(t *testing.T) {
	// 1. Second Init with a different ActiveSDK keeps project.yml and warns clearly.
	root := t.TempDir()
	writeMinimalGoModule(t, root)
	a, err := app.FromRaw(root, app.Raw{Name: "warn-app", Identifier: "com.example.warn"})
	if err != nil {
		t.Fatal(err)
	}
	var errBuf bytes.Buffer
	base := InitCommandOptions{
		App: a, TauriDir: root, Runner: &fakeRunner{},
		TauriConfig: TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{DevelopmentTeam: strPtr("TESTTEAM01")}}},
		Wrapper:     cmutil.DefaultTextWrapper(), ErrOut: &errBuf,
		GOOS: "darwin", GOARCH: "arm64", ActiveSDK: "iphonesimulator",
		CI: true, DeviceCtlAvailable: true, SkipTargetsInstall: true, BuildPhaseMode: BuildPhaseGoCArchive,
	}
	if err := Init(base); err != nil {
		t.Fatal(err)
	}
	errBuf.Reset()
	base.ActiveSDK = "iphoneos"
	if err := Init(base); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errBuf.String(), "SUPPORTED_PLATFORMS") || !strings.Contains(errBuf.String(), "iphoneos") {
		t.Fatalf("expected ActiveSDK warning, got %q", errBuf.String())
	}
	yml, _ := os.ReadFile(filepath.Join(root, "gen", "apple", "project.yml"))
	if !strings.Contains(string(yml), "SUPPORTED_PLATFORMS: iphonesimulator") {
		t.Fatalf("expected existing SUPPORTED_PLATFORMS kept:\n%s", yml)
	}

	// 2. Go Init over an existing Rust project keeps project.yml and warns clearly.
	rustRoot := t.TempDir()
	writeMinimalGoModule(t, rustRoot)
	a2, err := app.FromRaw(rustRoot, app.Raw{Name: "rust-app", Identifier: "com.example.rust"})
	if err != nil {
		t.Fatal(err)
	}
	errBuf.Reset()
	rustOpts := InitCommandOptions{
		App: a2, TauriDir: rustRoot, Runner: &fakeRunner{},
		TauriConfig: TauriConfig{Bundle: BundleConfig{IOS: IOSBundleConfig{DevelopmentTeam: strPtr("TESTTEAM01")}}},
		Wrapper:     cmutil.DefaultTextWrapper(), ErrOut: &errBuf,
		GOOS: "darwin", GOARCH: "arm64",
		CI: true, DeviceCtlAvailable: true, SkipTargetsInstall: true, BuildPhaseMode: BuildPhaseUpstreamRust,
	}
	if err := Init(rustOpts); err != nil {
		t.Fatal(err)
	}
	errBuf.Reset()
	rustOpts.BuildPhaseMode = BuildPhaseGoCArchive
	if err := Init(rustOpts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errBuf.String(), "Build Rust Code") {
		t.Fatalf("expected Rust project warning, got %q", errBuf.String())
	}
	rustYML, _ := os.ReadFile(filepath.Join(rustRoot, "gen", "apple", "project.yml"))
	if !strings.Contains(string(rustYML), "name: Build Rust Code") {
		t.Fatalf("expected existing Rust project.yml kept:\n%s", rustYML)
	}
}

func TestGoBuildInputsPerArchTagsAndVendor(t *testing.T) {
	// Verify goListEnv matches GoStaticLibCommand (preserves GOFLAGS, sets GOOS/GOARCH/CGO_ENABLED/GOURI_IOS_SIMULATOR).
	simEnv := goListEnv([]string{"GOFLAGS=-tags=feature", "GOOS=linux", "GOARCH=386", "CGO_ENABLED=0"}, "amd64", true)
	devEnv := goListEnv([]string{"GOFLAGS=-tags=feature", "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOURI_IOS_SIMULATOR=1"}, "arm64", false)
	for _, want := range []string{"GOFLAGS=-tags=feature", "GOOS=ios", "GOARCH=amd64", "CGO_ENABLED=1", "GOURI_IOS_SIMULATOR=1"} {
		if !slices.Contains(simEnv, want) {
			t.Fatalf("simEnv missing %q: %v", want, simEnv)
		}
	}
	for _, want := range []string{"GOFLAGS=-tags=feature", "GOOS=ios", "GOARCH=arm64", "CGO_ENABLED=1"} {
		if !slices.Contains(devEnv, want) {
			t.Fatalf("devEnv missing %q: %v", want, devEnv)
		}
	}
	for _, e := range devEnv {
		if strings.HasPrefix(e, "GOURI_IOS_SIMULATOR=") {
			t.Fatalf("devEnv must not contain %q: %v", e, devEnv)
		}
	}

	root := t.TempDir()
	genDir := filepath.Join(root, "gen", "apple")
	goMod := "module example.com/perarch\n\ngo 1.26\n\nrequire example.com/vlib v1.0.0\n"
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	mainSrc := "package main\n\nimport \"example.com/vlib\"\n\nfunc main() { _ = vlib.Val }\n"
	files := map[string]string{
		"main.go":                      mainSrc,
		"arch_arm64.go":                "//go:build ios && arm64\n\npackage main\nfunc armOnly() {}\n",
		"sim_amd64.go":                 "//go:build ios && amd64\n\npackage main\nfunc simOnly() {}\n",
		"tagged_feature.go":            "//go:build feature\n\npackage main\nfunc featOnly() {}\n",
		"untagged_off.go":              "//go:build othertag\n\npackage main\nfunc offOnly() {}\n",
		"desktop_only.go":              "//go:build !ios\n\npackage main\nfunc deskOnly() {}\n",
		"vendor/modules.txt":           "# example.com/vlib v1.0.0\n## explicit; go 1.26\nexample.com/vlib\n",
		"vendor/example.com/vlib/v.go": "package vlib\nconst Val = 1\n",
		".env.private":                 "SECRET=1\n",
		"signing.p12":                  "key\n",
		"app.mobileprovision":          "profile\n",
	}
	for rel, content := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Test under BOTH caller GOARCH=arm64 and GOARCH=amd64 with inherited GOFLAGS=-tags=feature.
	t.Setenv("GOFLAGS", "-tags=feature")
	for _, hostGOARCH := range []string{"arm64", "amd64"} {
		t.Setenv("GOARCH", hostGOARCH)
		if _, err := WriteGoBuildInputs(root, genDir); err != nil {
			t.Fatalf("GOARCH=%s WriteGoBuildInputs failed: %v", hostGOARCH, err)
		}
		devBytes, err := os.ReadFile(filepath.Join(genDir, "Externals", "iphoneos", "go-sources.xcfilelist"))
		if err != nil {
			t.Fatal(err)
		}
		simBytes, err := os.ReadFile(filepath.Join(genDir, "Externals", "iphonesimulator", "go-sources.xcfilelist"))
		if err != nil {
			t.Fatal(err)
		}
		devList := string(devBytes)
		simList := string(simBytes)

		for _, want := range []string{"main.go", "arch_arm64.go", "tagged_feature.go", "vendor/example.com/vlib/v.go"} {
			if !strings.Contains(devList, want) {
				t.Errorf("GOARCH=%s device list missing %q:\n%s", hostGOARCH, want, devList)
			}
			if !strings.Contains(simList, want) {
				t.Errorf("GOARCH=%s simulator list missing %q:\n%s", hostGOARCH, want, simList)
			}
		}
		if strings.Contains(devList, "sim_amd64.go") {
			t.Errorf("GOARCH=%s device list must not include simulator-only sim_amd64.go:\n%s", hostGOARCH, devList)
		}
		if !strings.Contains(simList, "sim_amd64.go") {
			t.Errorf("GOARCH=%s simulator list missing sim_amd64.go:\n%s", hostGOARCH, simList)
		}
		for _, forbidden := range []string{"untagged_off.go", "desktop_only.go", ".env.private", "signing.p12", "app.mobileprovision"} {
			if strings.Contains(devList, forbidden) || strings.Contains(simList, forbidden) {
				t.Errorf("GOARCH=%s forbidden entry %q leaked into lists (dev=%q sim=%q)", hostGOARCH, forbidden, devList, simList)
			}
		}
	}

	// Workspace mode: go.work and vendor/ beside go.work (parent of appRoot).
	t.Setenv("GOFLAGS", "-mod=vendor")
	wsRoot := t.TempDir()
	wsApp := filepath.Join(wsRoot, "app")
	wsGen := filepath.Join(wsApp, "gen", "apple")
	wsFiles := map[string]string{
		"go.work":                         "go 1.26\n\nuse ./app\n",
		"vendor/modules.txt":              "# example.com/wslib v1.0.0\n## explicit; go 1.26\nexample.com/wslib\n",
		"vendor/example.com/wslib/lib.go": "package wslib\nconst Val = 42\n",
		"app/go.mod":                      "module example.com/wsapp\n\ngo 1.26\n\nrequire example.com/wslib v1.0.0\n",
		"app/main.go":                     "package main\n\nimport \"example.com/wslib\"\n\nfunc main() { _ = wslib.Val }\n",
		"app/.env.private":                "SECRET=1\n",
	}
	for rel, content := range wsFiles {
		p := filepath.Join(wsRoot, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := WriteGoBuildInputs(wsApp, wsGen); err != nil {
		t.Fatalf("workspace WriteGoBuildInputs failed: %v", err)
	}
	for _, sdk := range []string{"iphoneos", "iphonesimulator"} {
		raw, err := os.ReadFile(filepath.Join(wsGen, "Externals", sdk, "go-sources.xcfilelist"))
		if err != nil {
			t.Fatal(err)
		}
		list := string(raw)
		for _, want := range []string{"go.mod", "main.go", "vendor/example.com/wslib/lib.go"} {
			if !strings.Contains(list, want) {
				t.Errorf("workspace %s list missing %q:\n%s", sdk, want, list)
			}
		}
		if strings.Contains(list, ".env.private") {
			t.Errorf("workspace %s list leaked .env.private:\n%s", sdk, list)
		}
		for _, line := range strings.Split(strings.TrimSpace(list), "\n") {
			resolved := filepath.Join(wsGen, filepath.FromSlash(strings.TrimPrefix(line, "$(SRCROOT)/")))
			if _, err := os.Stat(resolved); err != nil {
				t.Errorf("workspace %s entry %q does not resolve (%s): %v", sdk, line, resolved, err)
			}
		}
	}
}

func TestGoBuildInputsNativeSourceWithoutCgo(t *testing.T) {
	// A real project whose import "C" file is excluded by build tags fails with
	// an actionable hint explaining what to check or move.
	root := t.TempDir()
	genDir := filepath.Join(root, "gen", "apple")
	files := map[string]string{
		"go.mod":            "module example.com/objcnotag\n\ngo 1.26\n",
		"app.go":            "package main\n\nfunc main() {}\n",
		"cgo_only_linux.go": "//go:build linux\n\npackage main\n\nimport \"C\"\n",
		"helper.m":          "void helper(void) {}\n",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := WriteGoBuildInputs(root, genDir)
	if err == nil {
		t.Fatal("expected WriteGoBuildInputs to fail for .m file without active import \"C\"")
	}
	msg := err.Error()
	for _, want := range []string{
		"Objective-C source files not allowed when not using cgo or SWIG: helper.m",
		"even with CGO_ENABLED=1",
		"import \"C\"",
		"check build tags",
		"move standalone native files",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q: %s", want, msg)
		}
	}

	// Moving the standalone native file outside the Go package directory
	// (matching the fixed CI sample layout) succeeds cleanly for both SDKs.
	subDir := filepath.Join(root, "ci_stub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "helper.m"), filepath.Join(subDir, "helper.m")); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteGoBuildInputs(root, genDir); err != nil {
		t.Fatalf("expected WriteGoBuildInputs to succeed with helper.m in subdir: %v", err)
	}
	for _, sdk := range []string{"iphoneos", "iphonesimulator"} {
		raw, err := os.ReadFile(filepath.Join(genDir, "Externals", sdk, "go-sources.xcfilelist"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "helper.m") {
			t.Errorf("%s list must not include unimported ci_stub/helper.m:\n%s", sdk, raw)
		}
	}
}
