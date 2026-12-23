// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package android

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// TestM2OracleParity verifies Go outputs against values recorded from the real
// cargo-mobile2 0.22.5 crate via the external m2_oracle binary (with serde_json float_roundtrip).
func TestM2OracleParity(t *testing.T) {
	// Constants
	if Name != "android" ||
		DefaultActivity != "android.app.NativeActivity" ||
		DefaultThemeParent != "android:Theme.Material.Light.DarkActionBar" ||
		!DefaultVulkanValidation {
		t.Fatalf("constants mismatch")
	}

	// Targets table and lookups
	if DefaultTargetKey != "aarch64" {
		t.Fatalf("DefaultTargetKey = %q", DefaultTargetKey)
	}
	if !reflect.DeepEqual(NameList(), []string{"aarch64", "armv7", "i686", "x86_64"}) {
		t.Fatalf("NameList = %v", NameList())
	}
	wantTargets := []struct {
		key, triple, abi, arch, camel string
	}{
		{"aarch64", "aarch64-linux-android", "arm64-v8a", "arm64", "Arm64"},
		{"armv7", "armv7-linux-androideabi", "armeabi-v7a", "arm", "Arm"},
		{"i686", "i686-linux-android", "x86", "x86", "X86"},
		{"x86_64", "x86_64-linux-android", "x86_64", "x86_64", "X86_64"},
	}
	gotTargets := All()
	if len(gotTargets) != len(wantTargets) {
		t.Fatalf("len(All()) = %d", len(gotTargets))
	}
	for i, w := range wantTargets {
		g := gotTargets[i]
		if g.Key != w.key || g.Triple != w.triple || g.ABI != w.abi || g.Arch != w.arch || g.ArchUpperCamelCase() != w.camel {
			t.Fatalf("target[%d] = %+v, want %+v", i, g, w)
		}
	}
	if tgt, ok := ForABI("arm64-v8a"); !ok || tgt.Triple != "aarch64-linux-android" {
		t.Fatalf("ForABI arm64-v8a = %+v %v", tgt, ok)
	}
	if tgt, ok := ForABI("armeabi-v7a"); !ok || tgt.Triple != "armv7-linux-androideabi" {
		t.Fatalf("ForABI armeabi-v7a = %+v %v", tgt, ok)
	}
	if _, ok := ForABI("mips"); ok {
		t.Fatalf("ForABI mips should be false")
	}

	// NDK host tag & NdkVersion Display quirk
	if got := HostTagForOS("darwin", "arm64"); got != "darwin-x86_64" {
		t.Fatalf("darwin host_tag = %q", got)
	}
	for _, tc := range []struct {
		maj, min, pat uint32
		beta          *uint32
		wantRev       string
		wantNdk       string
	}{
		{19, 0, 0, nil, "19.0.0", "r19"},
		{21, 1, 6352462, nil, "21.1.6352462", "r21b"},
		{21, 2, 6472646, nil, "21.2.6472646", "r21c"},
		{25, 2, 9519653, nil, "25.2.9519653", "r25c"},
	} {
		rev := Revision{Triple: util.VersionTriple{Major: tc.maj, Minor: tc.min, Patch: tc.pat}, Beta: tc.beta}
		if rev.String() != tc.wantRev || NDKVersionFromRevision(rev).String() != tc.wantNdk {
			t.Fatalf("rev %s -> %s, want %s -> %s", rev.String(), NDKVersionFromRevision(rev).String(), tc.wantRev, tc.wantNdk)
		}
	}
	beta1 := uint32(1)
	betaRev := Revision{Triple: util.VersionTriple{Major: 26, Minor: 0, Patch: 0}, Beta: &beta1}
	if betaRev.String() != "26.0.0-beta1" || NDKVersionFromRevision(betaRev).String() != "r26" {
		t.Fatalf("beta revision mismatch: %s / %s", betaRev.String(), NDKVersionFromRevision(betaRev).String())
	}

	// Exact boundary NDK 19.0.0 accepted; 18.1.5063045 rejected with exact message.
	if _, err := NewNDKEnvFrom(
		func(string) (string, bool) { return "/ndk", true },
		func(string) bool { return true },
		func(string) bool { return true },
		func(string) (Revision, error) { return Revision{Triple: util.VersionTriple{Major: 19, Minor: 0}}, nil },
		"darwin", "arm64",
	); err != nil {
		t.Fatalf("NDK 19.0.0 must be accepted, got %v", err)
	}
	_, lowErr := NewNDKEnvFrom(
		func(string) (string, bool) { return "/ndk", true },
		func(string) bool { return true },
		func(string) bool { return true },
		func(string) (Revision, error) {
			return Revision{Triple: util.VersionTriple{Major: 18, Minor: 1, Patch: 5063045}}, nil
		},
		"darwin", "arm64",
	)
	if lowErr == nil || lowErr.Error() != "At least NDK r19 is required (you currently have NDK r18b)" {
		t.Fatalf("NDK lowErr = %v", lowErr)
	}

	// NDK 21, 22, 25 path rules matching real crate on darwin-x86_64
	armv7, _ := ForName("armv7")
	for _, tc := range []struct {
		major         uint32
		wantLibcxxRel string
		wantArRel     string
		wantClangRel  string
	}{
		{21, "sources/cxx-stl/llvm-libc++/libs/armeabi-v7a/libc++_shared.so", "toolchains/llvm/prebuilt/darwin-x86_64/bin/arm-linux-androideabi-ar", "toolchains/llvm/prebuilt/darwin-x86_64/bin/armv7a-linux-androideabi24-clang"},
		{22, "toolchains/llvm/prebuilt/darwin-x86_64/sysroot/usr/lib/arm-linux-androideabi/libc++_shared.so", "toolchains/llvm/prebuilt/darwin-x86_64/bin/arm-linux-androideabi-ar", "toolchains/llvm/prebuilt/darwin-x86_64/bin/armv7a-linux-androideabi24-clang"},
		{25, "toolchains/llvm/prebuilt/darwin-x86_64/sysroot/usr/lib/arm-linux-androideabi/libc++_shared.so", "toolchains/llvm/prebuilt/darwin-x86_64/bin/llvm-ar", "toolchains/llvm/prebuilt/darwin-x86_64/bin/armv7a-linux-androideabi24-clang"},
	} {
		nenv, err := NewNDKEnvFrom(
			func(string) (string, bool) { return "/ndk", true },
			func(string) bool { return true },
			func(string) bool { return true },
			func(string) (Revision, error) { return Revision{Triple: util.VersionTriple{Major: tc.major}}, nil },
			"darwin", "arm64",
		)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := nenv.LibcxxSharedPath(armv7); err != nil || got != "/ndk/"+tc.wantLibcxxRel {
			t.Fatalf("ndk %d libcxx = %q err %v", tc.major, got, err)
		}
		if got, err := nenv.ArPath("arm-linux-androideabi"); err != nil || got != "/ndk/"+tc.wantArRel {
			t.Fatalf("ndk %d ar = %q err %v", tc.major, got, err)
		}
		if got, err := nenv.CompilerPath(CompilerClang, "armv7a-linux-androideabi", 24); err != nil || got != "/ndk/"+tc.wantClangRel {
			t.Fatalf("ndk %d clang = %q err %v", tc.major, got, err)
		}
	}

	// Config defaults and errors
	root := t.TempDir()
	a, err := app.FromRaw(root, app.Raw{Name: "demo-app", Identifier: "com.example.demo_app"})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := FromRaw(a, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MinSDKVersion() != 24 || cfg.SoName() != "libdemo_app.so" || len(cfg.LogcatFilterSpecs()) != 0 || !strings.HasSuffix(cfg.ProjectDir(), "gen/android") && !strings.HasSuffix(cfg.ProjectDir(), `gen\android`) {
		t.Fatalf("config default mismatch: min=%d so=%q dir=%q specs=%v", cfg.MinSDKVersion(), cfg.SoName(), cfg.ProjectDir(), cfg.LogcatFilterSpecs())
	}

	badApp, _ := app.FromRaw(root, app.Raw{Name: "demo", Identifier: "com.example.bad-id"})
	if _, err := FromRaw(badApp, nil); err == nil || err.Error() != "Identifier cannot contain hyphens on Android" {
		t.Fatalf("hyphen err = %v", err)
	}
	okApp, _ := app.FromRaw(root, app.Raw{Name: "demo", Identifier: "com.example.demo"})
	spaceDir := "gen/my app"
	if _, err := FromRaw(okApp, &Raw{ProjectDir: &spaceDir}); err == nil || err.Error() != `android.project-dir invalid: "gen/my app" contains spaces, which the NDK is remarkably intolerant of` {
		t.Fatalf("space err = %v", err)
	}
	outDir := "../outside"
	if _, err := FromRaw(okApp, &Raw{ProjectDir: &outDir}); err == nil || err.Error() != fmt.Sprintf(`android.project-dir invalid: "../outside" is outside of the app root %q`, root) {
		t.Fatalf("outside err = %v", err)
	}

	// Output paths (debug & release, universal & arm64)
	for _, tc := range []struct {
		profile cm.Profile
		flavor  string
		aab     string
		apks    []string
	}{
		{cm.ProfileDebug, "universal", "app/build/outputs/bundle/universalDebug/app-universal-debug.aab", []string{"app/build/outputs/apk/universal/debug/app-universal-debug.apk"}},
		{cm.ProfileDebug, "arm64", "app/build/outputs/bundle/arm64Debug/app-arm64-debug.aab", []string{"app/build/outputs/apk/arm64/debug/app-arm64-debug.apk"}},
		{cm.ProfileRelease, "universal", "app/build/outputs/bundle/universalRelease/app-universal-release.aab", []string{"app/build/outputs/apk/universal/release/app-universal-release.apk", "app/build/outputs/apk/universal/release/app-universal-release-unsigned.apk"}},
		{cm.ProfileRelease, "arm64", "app/build/outputs/bundle/arm64Release/app-arm64-release.aab", []string{"app/build/outputs/apk/arm64/release/app-arm64-release.apk", "app/build/outputs/apk/arm64/release/app-arm64-release-unsigned.apk"}},
	} {
		prefix := util.PrefixPathForOS(cfg.ProjectDir(), tc.aab, "linux")
		if got := AABPath(cfg, tc.profile, tc.flavor, "linux"); got != prefix {
			t.Fatalf("AABPath(%v,%s) = %q, want %q", tc.profile, tc.flavor, got, prefix)
		}
		var wantApks []string
		for _, s := range tc.apks {
			wantApks = append(wantApks, util.PrefixPathForOS(cfg.ProjectDir(), s, "linux"))
		}
		if got := APKsPaths(cfg, tc.profile, tc.flavor, "linux"); !reflect.DeepEqual(got, wantApks) {
			t.Fatalf("APKsPaths = %v, want %v", got, wantApks)
		}
		if got := AllAPKsPaths(cfg, tc.profile, tc.flavor, "linux"); !reflect.DeepEqual(got, wantApks) {
			t.Fatalf("AllAPKsPaths = %v, want %v", got, wantApks)
		}
	}

	// Error strings matching real crate
	if got := (&EnvError{Kind: EnvErrAndroidHomeNotADir}); got.Error() != "Have you installed the Android SDK? The `ANDROID_HOME` environment variable is set, but doesn't point to an existing directory." || !got.SDKOrNDKIssue() {
		t.Fatalf("EnvErrAndroidHomeNotADir = %q", got.Error())
	}
	unauth := &RunCheckedError{Kind: RunCheckedErrUnauthorized}
	if unauth.Error() != `This device doesn't yet trust this computer. On the device, you should see a prompt like "Allow USB debugging?". Pressing "Allow" should fix this.` {
		t.Fatalf("unauthorized = %q", unauth.Error())
	}
	if got := (&DeviceListError{Kind: DeviceListErrABIInvalid, ABI: "mips"}).Error(); got != `"mips" isn't a valid target ABI.` {
		t.Fatalf("AbiInvalid = %q", got)
	}
	if got := (&DeviceNameError{Kind: DeviceNameErrNotMatched}).Error(); got != "Name regex didn't match anything." {
		t.Fatalf("NotMatched = %q", got)
	}
	if got := (&GetPropError{Kind: GetPropErrLookupFailed, Prop: "ro.product.model", Err: unauth}).Error(); got != "Failed to run `adb shell getprop ro.product.model`: "+unauth.Error() {
		t.Fatalf("GetProp unauth = %q", got)
	}
}
