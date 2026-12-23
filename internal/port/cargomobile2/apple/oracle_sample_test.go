package apple

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device/devicectl"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device/ios_deploy"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device/simctl"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// TestSDKSettingsPlistSamples verifies XML and binary (bplist00) SDKSettings.plist
// samples generated with Rust's plist 1.10.0 crate (no Rust required at test time).
func TestSDKSettingsPlistSamples(t *testing.T) {
	bplistCases := []struct {
		name    string
		b64     string
		want    string
		wantErr SdkErrorKind
		hasErr  bool
	}{
		{"simple", "YnBsaXN0MDDRAQJXVmVyc2lvblQxNy4yCAsTAAAAAAAAAQEAAAAAAAAAAwAAAAAAAAAAAAAAAAAAABg=", "17.2", 0, false},
		{"long_version", "YnBsaXN0MDDRAQJXVmVyc2lvbl8QGjE3LjIuMy40LjUuNi43LjguOS4xMC1iZXRhCAsTAAAAAAAAAQEAAAAAAAAAAwAAAAAAAAAAAAAAAAAAADA=", "17.2.3.4.5.6.7.8.9.10-beta", 0, false},
		{"unicode_version", "YnBsaXN0MDDRAQJXVmVyc2lvbmoAMQA3AC4AMgAt1VyuAAAt2DzfiQgLEwAAAAAAAAEBAAAAAAAAAAMAAAAAAAAAAAAAAAAAAAAo", "17.2-한글-🎉", 0, false},
		{"nested_only", "YnBsaXN0MDDRAQJWTmVzdGVk0QMEV1ZlcnNpb25UOTkuOQgLEhUdAAAAAAAAAQEAAAAAAAAABQAAAAAAAAAAAAAAAAAAACI=", "", SdkErrMissingSdkVersion, true},
		{"nested_and_root", "YnBsaXN0MDDSAQIDBFZOZXN0ZWRXVmVyc2lvbtECBVQ5OS45VDE3LjQIDRQcJB8AAAAAAAABAQAAAAAAAAAGAAAAAAAAAAAAAAAAAAAAKQ==", "17.4", 0, false},
		{"non_string_int", "YnBsaXN0MDDRAQJXVmVyc2lvbhARCAsTAAAAAAAAAQEAAAAAAAAAAwAAAAAAAAAAAAAAAAAAABU=", "", SdkErrMissingSdkVersion, true},
		{"empty_dict", "YnBsaXN0MDDQCAAAAAAAAAEBAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAAJ", "", SdkErrMissingSdkVersion, true},
		{"empty_string", "YnBsaXN0MDDRAQJXVmVyc2lvblAICxMAAAAAAAABAQAAAAAAAAADAAAAAAAAAAAAAAAAAAAAFA==", "", 0, false},
	}

	for _, tc := range bplistCases {
		raw, err := base64.StdEncoding.DecodeString(tc.b64)
		if err != nil {
			t.Fatalf("%s: bad base64: %v", tc.name, err)
		}
		got, err := ParseSDKSettingsVersion(raw)
		if tc.hasErr {
			var se *SdkError
			if !errors.As(err, &se) || se.Kind != tc.wantErr {
				t.Fatalf("%s: got (%q, %v), want SdkError kind %v", tc.name, got, err, tc.wantErr)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("%s: got (%q, %v), want %q", tc.name, got, err, tc.want)
		}
	}

	// Truncated binary plist samples must return SdkErrParseSdkSettings.
	simpleBytes, _ := base64.StdEncoding.DecodeString(bplistCases[0].b64)
	for _, cut := range []int{8, 20, 39, len(simpleBytes) - 1} {
		_, err := ParseSDKSettingsVersion(simpleBytes[:cut])
		var se *SdkError
		if !errors.As(err, &se) || se.Kind != SdkErrParseSdkSettings {
			t.Fatalf("trunc[%d]: got %v, want SdkErrParseSdkSettings", cut, err)
		}
	}

	// XML plist edge cases matching plist 1.10.0.
	xmlCases := []struct {
		name    string
		xml     string
		want    string
		wantErr SdkErrorKind
		hasErr  bool
	}{
		{"nested_first", `<plist><dict><key>DefaultProperties</key><dict><key>Version</key><string>1.0</string></dict><key>Version</key><string>18.1</string></dict></plist>`, "18.1", 0, false},
		{"nested_only", `<plist><dict><key>DefaultProperties</key><dict><key>Version</key><string>1.0</string></dict></dict></plist>`, "", SdkErrMissingSdkVersion, true},
		{"dup_last_wins", `<plist><dict><key>Version</key><string>16.0</string><key>Version</key><string>17.5</string></dict></plist>`, "17.5", 0, false},
		{"dup_int_then_str", `<plist><dict><key>Version</key><integer>1</integer><key>Version</key><string>17.0</string></dict></plist>`, "17.0", 0, false},
		{"entity", `<plist><dict><key>Version</key><string>17.2 &amp; beta</string></dict></plist>`, "17.2 & beta", 0, false},
		{"array_root", `<plist><array><string>17.2</string></array></plist>`, "", SdkErrMissingSdkVersion, true},
		{"empty_file", ``, "", SdkErrParseSdkSettings, true},
		{"invalid_xml", `<plist><dict><key>Version`, "", SdkErrParseSdkSettings, true},
		{"no_value", `<plist/>`, "", SdkErrParseSdkSettings, true},
	}
	for _, tc := range xmlCases {
		got, err := ParseSDKSettingsVersion([]byte(tc.xml))
		if tc.hasErr {
			var se *SdkError
			if !errors.As(err, &se) || se.Kind != tc.wantErr {
				t.Fatalf("xml %s: got (%q, %v), want SdkError kind %v", tc.name, got, err, tc.wantErr)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("xml %s: got (%q, %v), want %q", tc.name, got, err, tc.want)
		}
	}
}

// TestSerdeRequiredFieldsFromOracle covers the 3 mismatches caught by the
// 4,989-case visibility-opened cargo-mobile2 0.22.5 differential run.
func TestSerdeRequiredFieldsFromOracle(t *testing.T) {
	if _, err := simctl.ParseDeviceList([]byte(`{"devices":null}`)); err == nil {
		t.Fatal("simctl.ParseDeviceList accepted null devices")
	}
	if _, err := simctl.ParseDeviceList([]byte(`{}`)); err == nil {
		t.Fatal("simctl.ParseDeviceList accepted missing devices")
	}
	if _, err := devicectl.ParseDeviceList([]byte(`{"result":{"devices":null}}`)); err == nil {
		t.Fatal("devicectl.ParseDeviceList accepted null devices")
	}
	if _, err := devicectl.ParseDeviceList([]byte(`{"bad":true}`)); err == nil {
		t.Fatal("devicectl.ParseDeviceList accepted missing result")
	}
	if _, err := devicectl.ParseInstallOutput([]byte(`{"result":{"installedApplications":null}}`)); err == nil {
		t.Fatal("devicectl.ParseInstallOutput accepted null installedApplications")
	} else {
		var re *devicectl.RunError
		if !errors.As(err, &re) || re.Kind != devicectl.ErrInvalidDevicectlJSON {
			t.Fatalf("null installedApplications err = %v, want ErrInvalidDevicectlJSON", err)
		}
	}
	if _, err := devicectl.ParseInstallOutput([]byte(`{}`)); err == nil {
		t.Fatal("devicectl.ParseInstallOutput accepted missing result")
	} else {
		var re *devicectl.RunError
		if !errors.As(err, &re) || re.Kind != devicectl.ErrInvalidDevicectlJSON {
			t.Fatalf("missing result err = %v, want ErrInvalidDevicectlJSON", err)
		}
	}

	// Verify ios-deploy }{ delimiter quirk inside JSON string matches upstream.
	raw := `{"Event":"DeviceDetected","Device":{"DeviceIdentifier":"U1","DeviceName":"A","modelArch":"arm64","modelName":"M","extra":"}{"}}`
	got, err := ios_deploy.ParseDeviceList([]byte(raw), func(a string) bool { _, ok := ForArch(a); return ok })
	if err != nil || len(got) != 0 {
		t.Fatalf("ios_deploy }{ quirk = (%+v, %v), want empty slice", got, err)
	}
}

// TestCommandMetadataAndInheritStdio verifies cwd, env, and InheritStdio match
// upstream duct `.dup_stdio()` / `.full_env()` / `with_working_dir`.
func TestCommandMetadataAndInheritStdio(t *testing.T) {
	cfg := testConfig(t)
	env := testEnv(t)
	target := DefaultTarget()
	newVer := "2.0.1"
	r := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, nil
	}}
	if err := target.Archive(r, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, &newVer, NewArchiveConfig(), "arm64"); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 2 {
		t.Fatalf("expected 2 calls (agvtool + xcodebuild), got %d", len(r.calls))
	}
	if r.calls[0].Program != "xcrun" || r.calls[0].Dir != cfg.ProjectDir() || r.calls[0].ReplaceEnv || r.calls[0].Stdout != util.Duplicate || r.calls[0].Stderr != util.Duplicate {
		t.Fatalf("unexpected agvtool call: %s dir=%q replace=%v out=%v err=%v", r.calls[0].Program, r.calls[0].Dir, r.calls[0].ReplaceEnv, r.calls[0].Stdout, r.calls[0].Stderr)
	}
	if r.calls[1].Program != "xcodebuild" || len(r.calls[1].Args) != 0 || !r.calls[1].ReplaceEnv || r.calls[1].Stdout != util.Duplicate || r.calls[1].Stderr != util.Duplicate || !strings.Contains(strings.Join(r.calls[1].Argv(), " "), "-quiet") {
		t.Fatalf("unexpected xcodebuild archive call: %s replace=%v out=%v err=%v", r.calls[1].Program, r.calls[1].ReplaceEnv, r.calls[1].Stdout, r.calls[1].Stderr)
	}
	if err := target.Export(r, cfg, env, cm.NoiseLevelPolite, NewExportConfig()); err != nil {
		t.Fatal(err)
	}
	exp := r.calls[len(r.calls)-1]
	if exp.Program != "xcodebuild" || !exp.ReplaceEnv || exp.Stdout != util.Duplicate || exp.Stderr != util.Duplicate {
		t.Fatalf("unexpected xcodebuild export call: %s replace=%v out=%v err=%v", exp.Program, exp.ReplaceEnv, exp.Stdout, exp.Stderr)
	}
}
