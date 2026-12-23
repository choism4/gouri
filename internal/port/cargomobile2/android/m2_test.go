// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package android

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/doctor/section"
	"github.com/choism4/gouri/internal/port/cargomobile2/templating"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

type fakeRunner struct {
	calls []util.Command
	fn    func(util.Command) (util.CommandOutput, error)
}

func (f *fakeRunner) Run(cmd util.Command) (util.CommandOutput, error) {
	f.calls = append(f.calls, cmd)
	if f.fn != nil {
		out, err := f.fn(cmd)
		return util.CheckExitCode(cmd, out, err)
	}
	return util.CommandOutput{ExitCode: 0}, nil
}

func testCoreEnv(t *testing.T) *cm.Env {
	t.Helper()
	e, err := cm.NewEnvForOS(func(k string) (string, bool) {
		switch k {
		case "HOME":
			return "/home/dev", true
		case "PATH":
			return "/usr/bin:/bin", true
		default:
			return "", false
		}
	}, "linux")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func testEnv(t *testing.T, sdk, ndk, goos, goarch string) *Env {
	t.Helper()
	env, err := FromEnvWith(
		testCoreEnv(t),
		func(k string) (string, bool) {
			switch k {
			case "ANDROID_HOME":
				return sdk, true
			case "NDK_HOME":
				return ndk, true
			default:
				return "", false
			}
		},
		func(string) bool { return true },
		func(string) bool { return true },
		func(string) (Revision, error) {
			return Revision{Triple: util.VersionTriple{Major: 25, Minor: 2, Patch: 9519653}}, nil
		},
		goos, goarch,
	)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func testConfig(t *testing.T, root string) *Config {
	t.Helper()
	a, err := app.FromRaw(root, app.Raw{Name: "demo-app", Identifier: "com.example.demo_app"})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := FromRaw(a, nil)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// Carried over from upstream src/android/adb/device_list.rs::test::test_adb_output_regex.
func TestAdbOutputRegex(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		devices []string
	}{
		{
			name: "daemon_and_two_devices",
			input: "* daemon not running; starting now at tcp:5020\n" +
				"* daemon started successfully\n" +
				"List of devices attached\n" +
				"AB1234DEFG\tdevice\n" +
				"192.168.100.103:55555\tdevice\n",
			devices: []string{"AB1234DEFG", "192.168.100.103:55555"},
		},
		{
			name:    "empty_list",
			input:   "List of devices attached \n",
			devices: []string{},
		},
		{
			name: "emulators_and_usb",
			input: "** daemon not running; starting now at tcp:5037\n" +
				"* daemon started successfully\n" +
				"List of devices attached\n" +
				"emulator-5556\tdevice product:sdk_google_phone_x86_64 model:Android_SDK_built_for_x86_64 device:generic_x86_64\n" +
				"emulator-5554\tdevice product:sdk_google_phone_x86 model:Android_SDK_built_for_x86 device:generic_x86\n" +
				"0a388e93\tdevice usb:1-1 product:razor model:Nexus_7 device:flo\n",
			devices: []string{"emulator-5556", "emulator-5554", "0a388e93"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			matches := AdbDeviceRegex.FindAllStringSubmatch(tc.input, -1)
			got := make([]string, len(matches))
			for i, m := range matches {
				got[i] = m[1]
			}
			if !reflect.DeepEqual(got, tc.devices) {
				t.Fatalf("got %v, want %v", got, tc.devices)
			}
		})
	}
	// Space instead of tab must not match.
	if m := AdbDeviceRegex.FindAllStringSubmatch("AB1234DEFG device\n", -1); len(m) != 0 {
		t.Fatalf("expected space-separated row not to match, got %v", m)
	}
}

// Carried over from upstream src/android/device.rs::test::test_resolve_activity_name.
func TestResolveActivityName(t *testing.T) {
	debugSuffix := ".debug"
	cases := []struct {
		appID    string
		suffix   *string
		activity string
		want     string
	}{
		{"com.example.app", &debugSuffix, "com.example.app.MainActivity", "com.example.app.debug/com.example.app.MainActivity"},
		{"com.example.app", nil, ".MainActivity", "com.example.app/.MainActivity"},
		{"com.example.app", nil, "com.example.app.MainActivity", "com.example.app/com.example.app.MainActivity"},
	}
	for _, tc := range cases {
		id := ResolveApplicationID(tc.appID, tc.suffix)
		got := ResolveActivityName(id, tc.activity)
		if got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}

func TestSourceProps(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "source.properties")
	content := "# comment\nPkg.Desc = Android NDK\nPkg.Revision = 25.2.9519653\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	props, err := SourcePropsFromPath(p)
	if err != nil {
		t.Fatal(err)
	}
	if props.Pkg.Revision.String() != "25.2.9519653" {
		t.Fatalf("got %q", props.Pkg.Revision.String())
	}

	// Beta revision + line continuation + colon separator.
	pBeta := filepath.Join(dir, "beta.properties")
	if err := os.WriteFile(pBeta, []byte("Pkg.Revision: 26.0.0-\\\n  beta3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	props, err = SourcePropsFromPath(pBeta)
	if err != nil {
		t.Fatal(err)
	}
	if props.Pkg.Revision.String() != "26.0.0-beta3" {
		t.Fatalf("got beta %q", props.Pkg.Revision.String())
	}

	// Missing Pkg.Revision.
	pMiss := filepath.Join(dir, "miss.properties")
	if err := os.WriteFile(pMiss, []byte("Pkg.Desc = nope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SourcePropsFromPath(pMiss); err == nil || !strings.Contains(err.Error(), "`Pkg.Revision` missing.") {
		t.Fatalf("expected missing revision error, got %v", err)
	}

	// Invalid revision string.
	pBad := filepath.Join(dir, "bad.properties")
	if err := os.WriteFile(pBad, []byte("Pkg.Revision = not-a-version\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SourcePropsFromPath(pBad); err == nil || !strings.Contains(err.Error(), "Failed to match regex") {
		t.Fatalf("expected regex error, got %v", err)
	}
}

func TestNDKHostTagsVersionsAndPaths(t *testing.T) {
	if got := HostTagForOS("darwin", "arm64"); got != "darwin-x86_64" {
		t.Fatalf("darwin arm64 host tag = %q", got)
	}
	if got := HostTagForOS("linux", "amd64"); got != "linux-x86_64" {
		t.Fatalf("linux host tag = %q", got)
	}
	if got := HostTagForOS("windows", "386"); got != "windows" {
		t.Fatalf("windows 386 host tag = %q", got)
	}
	if got := HostTagForOS("windows", "amd64"); got != "windows-x86_64" {
		t.Fatalf("windows amd64 host tag = %q", got)
	}

	// Upstream 0-indexed minor letter quirk: 1 -> 'b', 2 -> 'c'.
	if got := (NDKVersion{util.VersionDouble{Major: 19, Minor: 0}}).String(); got != "r19" {
		t.Fatalf("r19 = %q", got)
	}
	if got := (NDKVersion{util.VersionDouble{Major: 21, Minor: 1}}).String(); got != "r21b" {
		t.Fatalf("r21b = %q", got)
	}
	if got := (NDKVersion{util.VersionDouble{Major: 25, Minor: 2}}).String(); got != "r25c" {
		t.Fatalf("r25c = %q", got)
	}

	// NDK < 19 rejected.
	_, err := NewNDKEnvFrom(
		func(string) (string, bool) { return "/ndk", true },
		func(string) bool { return true },
		func(string) bool { return true },
		func(string) (Revision, error) { return Revision{Triple: util.VersionTriple{Major: 18, Minor: 1}}, nil },
		"linux", "amd64",
	)
	if err == nil || !strings.Contains(err.Error(), "At least NDK r19 is required (you currently have NDK r18b)") {
		t.Fatalf("expected VersionTooLow, got %v", err)
	}

	// NDK 21 vs 22 vs 23 path rules.
	armv7, _ := ForName("armv7")
	makeNDK := func(major uint32, goos, goarch string) *NDKEnv {
		n, err := NewNDKEnvFrom(
			func(string) (string, bool) { return "/ndk", true },
			func(string) bool { return true },
			func(string) bool { return true },
			func(string) (Revision, error) { return Revision{Triple: util.VersionTriple{Major: major}}, nil },
			goos, goarch,
		)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	ndk21 := makeNDK(21, "linux", "amd64")
	if got, err := ndk21.LibcxxSharedPath(armv7); err != nil || got != "/ndk/sources/cxx-stl/llvm-libc++/libs/armeabi-v7a/libc++_shared.so" {
		t.Fatalf("ndk21 libcxx = %q err %v", got, err)
	}
	if got, err := ndk21.ArPath(armv7.BinutilsTriple()); err != nil || got != "/ndk/toolchains/llvm/prebuilt/linux-x86_64/bin/arm-linux-androideabi-ar" {
		t.Fatalf("ndk21 ar = %q err %v", got, err)
	}
	if got, err := ndk21.ReadelfPath(armv7.BinutilsTriple()); err != nil || got != "/ndk/toolchains/llvm/prebuilt/linux-x86_64/bin/arm-linux-androideabi-readelf" {
		t.Fatalf("ndk21 readelf = %q err %v", got, err)
	}

	ndk22 := makeNDK(22, "darwin", "arm64")
	if got, err := ndk22.LibcxxSharedPath(armv7); err != nil || got != "/ndk/toolchains/llvm/prebuilt/darwin-x86_64/sysroot/usr/lib/arm-linux-androideabi/libc++_shared.so" {
		t.Fatalf("ndk22 libcxx = %q err %v", got, err)
	}
	if got, err := ndk22.ReadelfPath(armv7.BinutilsTriple()); err != nil || got != "/ndk/toolchains/llvm/prebuilt/darwin-x86_64/bin/arm-linux-androideabi-readelf" {
		t.Fatalf("ndk22 readelf = %q err %v", got, err)
	}

	ndk25 := makeNDK(25, "windows", "amd64")
	if got, err := ndk25.ArPath(armv7.BinutilsTriple()); err != nil || !strings.HasSuffix(got, `\llvm-ar.exe`) {
		t.Fatalf("ndk25 win ar = %q err %v", got, err)
	}
	if got, err := ndk25.CompilerPath(CompilerClang, armv7.ClangTriple(), 24); err != nil || !strings.HasSuffix(got, `\armv7a-linux-androideabi24-clang.cmd`) {
		t.Fatalf("ndk25 win clang = %q err %v", got, err)
	}

	// RequiredLibs via fake runner + verbatim disk strip.
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte(" 0x00000001 (NEEDED) Shared library: [libc++_shared.so]\n 0x00000001 (NEEDED) Shared library: [liblog.so]\n")}, nil
	}}
	libs, err := ndk25.RequiredLibs(r, `\\?\C:\app\libdemo.so`, armv7.BinutilsTriple())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(libs, []string{"libc++_shared.so", "liblog.so"}) {
		t.Fatalf("libs = %v", libs)
	}
	if r.calls[0].Args[0] != "-d" || r.calls[0].Args[1] != `C:\app\libdemo.so` {
		t.Fatalf("readelf args = %v", r.calls[0].Args)
	}
}

func TestEnvAndSDKRootFallbackAndDoctor(t *testing.T) {
	base := testCoreEnv(t)
	// Fallback from missing ANDROID_HOME to ANDROID_SDK_ROOT.
	env, err := FromEnvWith(
		base,
		func(k string) (string, bool) {
			switch k {
			case "ANDROID_SDK_ROOT":
				return "/legacy-sdk", true
			case "NDK_HOME":
				return "/ndk", true
			default:
				return "", false
			}
		},
		func(string) bool { return true },
		func(string) bool { return true },
		func(p string) (Revision, error) {
			if strings.Contains(p, "platform-tools") {
				return Revision{Triple: util.VersionTriple{Major: 35, Minor: 0, Patch: 2}}, nil
			}
			return Revision{Triple: util.VersionTriple{Major: 25, Minor: 2, Patch: 9519653}}, nil
		},
		"linux", "amd64",
	)
	if err != nil {
		t.Fatal(err)
	}
	if env.AndroidHome() != "/legacy-sdk" {
		t.Fatalf("AndroidHome = %q", env.AndroidHome())
	}
	if got := env.ExplicitEnv(); got["ANDROID_HOME"] != "/legacy-sdk" || got["NDK_HOME"] != "/ndk" || got["HOME"] != "/home/dev" {
		t.Fatalf("ExplicitEnv = %v", got)
	}
	sec := section.CheckAndroid(DoctorAndroidStatus(env, nil), "/home/dev", "linux")
	formatted := sec.Format(util.DefaultTextWrapper())
	if !strings.Contains(formatted, "35.0.2") || !strings.Contains(formatted, "25.2.9519653") {
		t.Fatalf("unexpected doctor section: %s", formatted)
	}

	// Non-directory ANDROID_HOME without fallback returns sdk_or_ndk_issue = true.
	_, err = FromEnvWith(
		base,
		func(k string) (string, bool) {
			if k == "ANDROID_HOME" {
				return "/missing", true
			}
			return "", false
		},
		func(string) bool { return false },
		nil, nil, "linux", "amd64",
	)
	var eerr *EnvError
	if !errors.As(err, &eerr) || eerr.Kind != EnvErrAndroidHomeNotADir || !eerr.SDKOrNDKIssue() {
		t.Fatalf("expected AndroidHomeNotADir, got %v", err)
	}
}

func TestAABAndAPKAndBundletool(t *testing.T) {
	root := t.TempDir()
	cfg := testConfig(t, root)
	env := testEnv(t, "/sdk", "/ndk", "linux", "amd64")
	arm64, _ := ForName("aarch64")
	x64, _ := ForName("x86_64")

	r := &fakeRunner{}
	outs, err := BuildAAB(r, cfg, env, cm.NoiseLevelLoudAndProud, cm.ProfileRelease, []Target{arm64, x64}, false, func(string) bool { return true }, "linux")
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{
		"--project-dir", cfg.ProjectDir(),
		"bundleUniversalRelease",
		"-PabiList=arm64-v8a,x86_64",
		"-ParchList=arm64,x86_64",
		"-PtargetList=aarch64,x86_64",
		"--info",
	}
	if !reflect.DeepEqual(r.calls[0].Args, wantArgs) {
		t.Fatalf("AAB universal args = %v, want %v", r.calls[0].Args, wantArgs)
	}
	if !strings.HasSuffix(outs[0], "app/build/outputs/bundle/universalRelease/app-universal-release.aab") {
		t.Fatalf("AAB output = %q", outs[0])
	}

	r2 := &fakeRunner{}
	outs, err = BuildAPK(r2, cfg, env, cm.NoiseLevelFranklyQuitePedantic, cm.ProfileDebug, []Target{arm64}, true, func(string) bool { return true }, "linux")
	if err != nil {
		t.Fatal(err)
	}
	wantAPKArgs := []string{"--project-dir", cfg.ProjectDir(), "assembleArm64Debug", "--debug"}
	if !reflect.DeepEqual(r2.calls[0].Args, wantAPKArgs) {
		t.Fatalf("APK split args = %v, want %v", r2.calls[0].Args, wantAPKArgs)
	}
	if !strings.HasSuffix(outs[0], "app/build/outputs/apk/arm64/debug/app-arm64-debug.apk") {
		t.Fatalf("APK output = %q", outs[0])
	}

	// Non-zero exit code reports error.
	rFail := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{ExitCode: 2}, nil
	}}
	if _, err := BuildAAB(rFail, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, []Target{arm64}, true, func(string) bool { return true }, "linux"); err == nil {
		t.Fatal("expected AAB error on exit code 2")
	}

	// Bundletool OS dispatch.
	if cmd := BundletoolCommandForOS("/tools", "darwin"); cmd.Program != "bundletool" {
		t.Fatalf("darwin bundletool = %+v", cmd)
	}
	cmdLinux := BundletoolCommandForOS("/tools", "linux")
	if cmdLinux.Program != "java" || !reflect.DeepEqual(cmdLinux.Args, []string{"-jar", "/tools/bundletool-all-1.8.0.jar"}) {
		t.Fatalf("linux bundletool = %+v", cmdLinux)
	}
	if got := DefaultBundletoolJarInfo.DownloadURL(); got != "https://github.com/google/bundletool/releases/download/1.8.0/bundletool-all-1.8.0.jar" {
		t.Fatalf("bundletool URL = %q", got)
	}
}

func TestEmulatorAndAVDList(t *testing.T) {
	env := testEnv(t, "/sdk", "/ndk", "linux", "amd64")
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		if len(c.Args) == 1 && c.Args[0] == "-list-avds" {
			return util.CommandOutput{Stdout: []byte("INFO    | Storing crashdata\nWARNING | odd warning\nERROR   | bad line\nPixel_8\n\nPixel_7\nPixel_8\n")}, nil
		}
		return util.CommandOutput{ExitCode: 0}, nil
	}}
	avds, err := AVDList(r, env)
	if err != nil {
		t.Fatal(err)
	}
	if len(avds) != 2 || avds[0].Name() != "Pixel_7" || avds[1].Name() != "Pixel_8" {
		t.Fatalf("avds = %v", avds)
	}
	if err := avds[0].StartDetachedWithOptions(r, env, NewStartOptions().FullBoot()); err != nil {
		t.Fatal(err)
	}
	startCmd := r.calls[1]
	wantArgs := []string{"-avd", "Pixel_7", "-restart-when-stalled", "-no-snapshot-load"}
	if !startCmd.Detach || startCmd.Program != "/sdk/emulator/emulator" || !reflect.DeepEqual(startCmd.Args, wantArgs) {
		t.Fatalf("startCmd = %+v", startCmd)
	}
}

func TestADBDeviceNameAndListAndUnauthorized(t *testing.T) {
	env := testEnv(t, "/sdk", "/ndk", "linux", "amd64")
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		joined := strings.Join(c.Args, " ")
		switch joined {
		case "devices":
			return util.CommandOutput{Stdout: []byte("List of devices attached\nemulator-5554\tdevice\nABCD1234\tunauthorized\n")}, nil
		case "-s emulator-5554 shell getprop ro.product.model":
			return util.CommandOutput{Stdout: []byte("sdk_gphone64\n")}, nil
		case "-s emulator-5554 emu avd name":
			return util.CommandOutput{Stdout: []byte("\n")}, nil
		case "-s emulator-5554 shell getprop ro.product.cpu.abi":
			return util.CommandOutput{Stdout: []byte("arm64-v8a\n")}, nil
		case "-s ABCD1234 shell dumpsys bluetooth_manager":
			return util.CommandOutput{ExitCode: 1, Stderr: []byte("error: device unauthorized")}, nil
		default:
			return util.CommandOutput{ExitCode: 1, Stderr: []byte("unexpected: " + joined)}, nil
		}
	}}
	devices, err := DeviceList(r, env, func(port uint16) (string, bool) {
		if port == 5554 {
			return "Pixel_Console", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 2 {
		t.Fatalf("devices = %v", devices)
	}
	if devices[0].SerialNo() != "ABCD1234" || devices[0].Status() != StatusUnauthorized || devices[0].Name() != "unknown" {
		t.Fatalf("device[0] = %+v", devices[0])
	}
	if devices[1].SerialNo() != "emulator-5554" || devices[1].Name() != "Pixel_Console" || devices[1].Target().ABI != "arm64-v8a" {
		t.Fatalf("device[1] = %+v", devices[1])
	}

	// Physical device bluetooth_manager name regex.
	rPhys := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte("  enabled: true\n  name: Pixel 8 Pro\n")}, nil
	}}
	name, err := DeviceName(rPhys, env, "SER12345", nil)
	if err != nil || name != "Pixel 8 Pro" {
		t.Fatalf("DeviceName = %q err %v", name, err)
	}

	// ParseEmulatorConsoleResponse filters OK and Android Console lines.
	if got, ok := ParseEmulatorConsoleResponse("Android Console: type 'help'\r\nMy_AVD\r\nOK\r\n"); !ok || got != "My_AVD" {
		t.Fatalf("ParseEmulatorConsoleResponse = %q %v", got, ok)
	}

	// Unauthorized getprop error text.
	rUnauth := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{ExitCode: 1, Stderr: []byte("error: device unauthorized")}, nil
	}}
	if _, err := GetProp(rUnauth, env, "SER12345", "ro.product.model"); err == nil || !strings.Contains(err.Error(), "Allow USB debugging?") {
		t.Fatalf("expected unauthorized error, got %v", err)
	}
}

func TestDeviceRunLogcatStacktraceAndSelection(t *testing.T) {
	root := t.TempDir()
	cfg := testConfig(t, root)
	cfg.logcatFilterSpecs = []string{"*:S"}
	sdk, ndk := "/sdk", "/ndk"
	if runtime.GOOS == "windows" {
		sdk, ndk = `C:\sdk`, `C:\ndk`
	}
	env := testEnv(t, sdk, ndk, runtime.GOOS, "amd64")
	arm64, _ := ForName("aarch64")
	dev := newDevice("emulator-5554", "Pixel", "sdk_model", arm64, StatusConnected)

	if got := dev.String(); got != "Pixel (sdk_model)" {
		t.Fatalf("Display = %q", got)
	}
	if got := LogcatFilter("demo", cm.NoiseLevelPolite, nil); got != "demo:W" {
		t.Fatalf("LogcatFilter polite = %q", got)
	}
	if got := LogcatArgs("demo:W", "4242", []string{"*:S"}); !reflect.DeepEqual(got, []string{"logcat", "-v", "color", "-s", "demo:W", "--pid", "4242", "*:S"}) {
		t.Fatalf("LogcatArgs = %v", got)
	}

	var calls []string
	var getpropCalls int
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		calls = append(calls, c.Program+" "+strings.Join(c.Args, " "))
		if strings.Contains(strings.Join(c.Args, " "), "getprop") {
			getpropCalls++
			if getpropCalls > 5 {
				t.Errorf("unexpected unbounded getprop retries: %v", c.Args)
				return util.CommandOutput{ExitCode: 1}, nil
			}
		}
		if strings.Contains(strings.Join(c.Args, " "), "init.svc.bootanim") {
			return util.CommandOutput{Stdout: []byte("stopped\n")}, nil
		}
		if strings.Contains(strings.Join(c.Args, " "), "pidof") {
			return util.CommandOutput{Stdout: []byte("1234\n")}, nil
		}
		return util.CommandOutput{ExitCode: 0}, nil
	}}
	suffix := ".debug"
	if _, err := dev.RunWithApplicationIDSuffix(r, cfg, env, RunOptions{
		NoiseLevel:          cm.NoiseLevelLoudAndProud,
		Profile:             cm.ProfileDebug,
		BuildAppBundle:      false,
		Activity:            "com.example.demo_app.MainActivity",
		ApplicationIDSuffix: &suffix,
		GOOS:                runtime.GOOS,
		Exists:              func(string) bool { return true },
		SleepFn:             func(time.Duration) {},
	}); err != nil {
		t.Fatal(err)
	}
	lastCall := calls[len(calls)-1]
	if !strings.Contains(lastCall, "logcat -v color -s demo-app:I --pid 1234 *:S") {
		t.Fatalf("unexpected logcat call: %q (all: %v)", lastCall, calls)
	}
	if !strings.Contains(strings.Join(calls, "\n"), "init.svc.bootanim") {
		t.Fatalf("emulator APK run must wait for bootanim, calls: %v", calls)
	}

	logcatCmd, stackCmd, err := dev.StacktraceCommands(cfg, env)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(logcatCmd.Args, []string{"-s", "emulator-5554", "logcat", "-d"}) {
		t.Fatalf("stacktrace logcat args = %v", logcatCmd.Args)
	}
	wantStackProg := filepath.Join(ndk, OSConstsForOS(runtime.GOOS).NdkStack)
	wantSym := "gen/android/app/src/main/jniLibs/arm64-v8a"
	wantPathPrefix := ndk + ":"
	if runtime.GOOS == "windows" {
		// Upstream Path::join and strip_prefix preserve interior '/' from literals
		// and insert '\' between joined segments on Windows.
		wantSym = `gen/android\app/src/main/jniLibs/arm64-v8a`
		wantPathPrefix = ndk + ";"
	}
	if stackCmd.Program != wantStackProg ||
		!reflect.DeepEqual(stackCmd.Args, []string{"-sym", wantSym}) ||
		!strings.HasPrefix(stackCmd.Env["PATH"], wantPathPrefix) {
		t.Fatalf("stackCmd = %+v (want program=%q sym=%q pathPrefix=%q)", stackCmd, wantStackProg, wantSym, wantPathPrefix)
	}

	// Device selection through cargomobile2.PromptDevice.
	rList := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		switch strings.Join(c.Args, " ") {
		case "devices":
			return util.CommandOutput{Stdout: []byte("List of devices attached\nSER00001\tdevice\nSER00002\tdevice\n")}, nil
		case "-s SER00001 shell getprop ro.product.model":
			return util.CommandOutput{Stdout: []byte("ModelA\n")}, nil
		case "-s SER00002 shell getprop ro.product.model":
			return util.CommandOutput{Stdout: []byte("ModelB\n")}, nil
		case "-s SER00001 shell getprop ro.product.cpu.abi", "-s SER00002 shell getprop ro.product.cpu.abi":
			return util.CommandOutput{Stdout: []byte("arm64-v8a\n")}, nil
		default:
			return util.CommandOutput{ExitCode: 1}, nil
		}
	}}
	prompter := util.NewPrompter(bytes.NewBufferString("1\n"), &bytes.Buffer{})
	picked, err := PromptDevice(rList, env, prompter, nil)
	if err != nil || picked.SerialNo() != "SER00002" {
		t.Fatalf("PromptDevice = %+v err %v", picked, err)
	}
}

func TestJniLibsAndSymlinkLibsAndCLIRetiredHelpers(t *testing.T) {
	root := t.TempDir()
	cfg := testConfig(t, root)
	arm64, _ := ForName("aarch64")
	libs, err := NewJniLibs(cfg, arm64)
	if err != nil {
		t.Fatal(err)
	}
	// Broken symlink is removed; valid symlink stays.
	validTarget := filepath.Join(root, "real.so")
	if err := os.WriteFile(validTarget, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	brokenLink := filepath.Join(libs.Path(), "broken.so")
	validLink := filepath.Join(libs.Path(), "valid.so")
	if err := os.Symlink(filepath.Join(root, "nope.so"), brokenLink); err != nil {
		if runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege") {
			t.Logf("symlink privilege unavailable on Windows, skipping RemoveBrokenLinks check: %v", err)
		} else {
			t.Fatal(err)
		}
	} else {
		if err := os.Symlink(validTarget, validLink); err != nil {
			t.Fatal(err)
		}
		if err := RemoveBrokenLinks(cfg); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(brokenLink); !os.IsNotExist(err) {
			t.Fatalf("expected broken symlink removed")
		}
		if _, err := os.Lstat(validLink); err != nil {
			t.Fatalf("expected valid symlink kept: %v", err)
		}
	}

	// SymlinkLibs invokes ln for both app .so and libc++_shared.so when readelf lists it.
	ndkEnv := testEnv(t, "/sdk", "/ndk", "linux", "amd64").NDK
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		if strings.Contains(c.Program, "readelf") {
			return util.CommandOutput{Stdout: []byte(" (NEEDED) Shared library: [libc++_shared.so]\n")}, nil
		}
		return util.CommandOutput{ExitCode: 0}, nil
	}}
	// Use a real temp file for libc++_shared.so check.
	fakeLibcxx := filepath.Join(root, "ndk/toolchains/llvm/prebuilt/linux-x86_64/sysroot/usr/lib/aarch64-linux-android/libc++_shared.so")
	if err := os.MkdirAll(filepath.Dir(fakeLibcxx), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fakeLibcxx, []byte("cxx"), 0o644); err != nil {
		t.Fatal(err)
	}
	ndkEnv.ndkHome = filepath.Join(root, "ndk")
	symErr := arm64.SymlinkLibs(r, cfg, ndkEnv, validTarget)
	if runtime.GOOS != "windows" {
		if symErr != nil {
			t.Fatal(symErr)
		}
		if len(r.calls) != 3 {
			t.Fatalf("expected 3 runner calls (ln app, readelf, ln libcxx), got %d: %+v", len(r.calls), r.calls)
		}
		// App symlink must use lib<lib_name>.so and readelf must inspect src directly.
		if got := r.calls[0].Args[len(r.calls[0].Args)-1]; filepath.Base(got) != cfg.SoName() {
			t.Fatalf("app symlink dest = %q, want base %q", got, cfg.SoName())
		}
		if r.calls[1].Args[1] != validTarget {
			t.Fatalf("readelf must inspect real lib %q, got %q", validTarget, r.calls[1].Args[1])
		}
	} else {
		// On Windows ForceSymlink uses native os.Symlink without invoking `ln`.
		if symErr != nil {
			if strings.Contains(strings.ToLower(symErr.Error()), "privilege") {
				t.Logf("symlink privilege unavailable on Windows, skipping SymlinkLibs native symlink assertions: %v", symErr)
			} else {
				t.Fatal(symErr)
			}
		} else {
			if len(r.calls) != 1 {
				t.Fatalf("expected 1 runner call (readelf only on Windows), got %d: %+v", len(r.calls), r.calls)
			}
			if r.calls[0].Args[1] != validTarget {
				t.Fatalf("readelf must inspect real lib %q, got %q", validTarget, r.calls[0].Args[1])
			}
			for name, wantTarget := range map[string]string{
				cfg.SoName():       validTarget,
				"libc++_shared.so": fakeLibcxx,
			} {
				gotTarget, rerr := os.Readlink(filepath.Join(libs.Path(), name))
				if rerr != nil || gotTarget != wantTarget {
					t.Fatalf("windows symlink %s = (%q, %v), want %q", name, gotTarget, rerr, wantTarget)
				}
			}
			t.Logf("created native Windows symlinks for %s and libc++_shared.so", cfg.SoName())
		}
	}

	// CLI helpers.
	if _, err := GetTargetsOrAll([]string{"nope"}); err == nil {
		t.Fatal("expected TargetInvalid")
	}
	if err := EnsureInit(cfg); err != nil {
		t.Fatalf("expected EnsureInit ok after creating jniLibs inside project dir, got %v", err)
	}
	env := testEnv(t, "/sdk", "/ndk", "linux", "amd64")
	ApplyMetadataEnvVars(env, cfg, &Metadata{EnvVars: map[string]string{"PROJ": "<android-project-dir>/x"}})
	if env.Base.ExplicitEnv()["PROJ"] != cfg.ProjectDir()+"/x" {
		t.Fatalf("ApplyMetadataEnvVars = %q", env.Base.ExplicitEnv()["PROJ"])
	}
}

func TestGenProjectViaInitHooks(t *testing.T) {
	root := t.TempDir()
	tplDir := filepath.Join(root, "tpl")
	if err := os.MkdirAll(tplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tplDir, "settings.gradle.hbs"), []byte("root={{root-dir-rel}};win={{windows}};vk={{android-vulkan-validation}};packs={{#each asset-packs}}{{this}},{{/each}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	packTplDir := filepath.Join(root, "pack_tpl")
	if err := os.MkdirAll(packTplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packTplDir, "build.gradle.hbs"), []byte("{{pack-name}}:{{delivery-type}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "extra.kt"), []byte("class Extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t, appDir)
	meta := DefaultMetadata()
	meta.AppSources = []string{"extra.kt"}
	meta.AssetPacks = []AssetPackInfo{{Name: "pack1", DeliveryType: "install-time"}}
	vk := false
	meta.VulkanValidation = &vk

	baseTplDir := filepath.Join(root, "base_tpl")
	if err := os.MkdirAll(baseTplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseTplDir, "README.md.hbs"), []byte("base"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &fakeRunner{}
	bike := bicycle.New(nil, nil, bicycle.NewJsonMap())
	var out bytes.Buffer
	err := cm.ExecInit(cm.InitOptions{GOOS: runtime.GOOS, Cwd: appDir}, cm.InitHooks{
		RootDir:       appDir,
		AssetDir:      cfg.App().AssetDir(),
		FreshlyMinted: true,
		Pack:          templating.Pack{Kind: templating.PackSimple, Path: baseTplDir},
		Bike:          bike,
		Runner:        r,
		AndroidInit: InitHook(cfg, &meta, bike, r, GenOptions{
			TemplateDir:          tplDir,
			AssetPackTemplateDir: packTplDir,
			GOOS:                 runtime.GOOS,
			Out:                  &out,
		}),
	})
	if err != nil && !(runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege")) {
		t.Fatal(err)
	}
	got, rerr := os.ReadFile(filepath.Join(cfg.ProjectDir(), "settings.gradle"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	wantWin := "false"
	if runtime.GOOS == "windows" {
		wantWin = "true"
	}
	if want := "root=../../;win=" + wantWin + ";vk=false;packs=pack1,"; string(got) != want {
		t.Fatalf("settings.gradle = %q, want %q", string(got), want)
	}
	gotPack, rerr := os.ReadFile(filepath.Join(cfg.ProjectDir(), "pack1", "build.gradle"))
	if rerr != nil || string(gotPack) != "pack1:install-time" {
		t.Fatalf("pack build.gradle = %q err %v", string(gotPack), rerr)
	}
	gotSrc, rerr := os.ReadFile(filepath.Join(cfg.ProjectDir(), "app", "extra.kt"))
	if rerr != nil || string(gotSrc) != "class Extra" {
		t.Fatalf("copied app source = %q err %v", string(gotSrc), rerr)
	}
	if runtime.GOOS != "windows" {
		if !strings.Contains(out.String(), "APK from app bundle") {
			t.Fatalf("expected asset-pack action request report, got %q", out.String())
		}
		if len(r.calls) == 0 || r.calls[len(r.calls)-1].Program != "ln" {
			t.Fatalf("expected final relative ln call for asset dir, got %+v", r.calls)
		}
		lnCall := r.calls[len(r.calls)-1]
		wantLNArgs := []string{"-n", "-s", "-f", "../../../../../assets", filepath.Join(cfg.ProjectDir(), "app/src/main/assets")}
		if !reflect.DeepEqual(lnCall.Args, wantLNArgs) {
			t.Fatalf("ln args = %v, want %v", lnCall.Args, wantLNArgs)
		}
	} else if err != nil {
		t.Logf("symlink privilege unavailable on Windows, skipping asset dir symlink check: %v", err)
	} else {
		if !strings.Contains(out.String(), "APK from app bundle") {
			t.Fatalf("expected asset-pack action request report, got %q", out.String())
		}
		assetsLink := filepath.Join(cfg.ProjectDir(), "app", "src", "main", "assets")
		gotTarget, lerr := os.Readlink(assetsLink)
		if lerr != nil || gotTarget != `..\..\..\..\..\assets` {
			t.Fatalf("windows assets symlink = (%q, %v), want %q", gotTarget, lerr, `..\..\..\..\..\assets`)
		}
		t.Logf("created native Windows asset symlink %s -> %s", assetsLink, gotTarget)
	}
}

func TestADBDeviceStatusesInvalidABIAndDoctor(t *testing.T) {
	env := testEnv(t, "/sdk", "/ndk", "linux", "amd64")
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		switch strings.Join(c.Args, " ") {
		case "devices":
			return util.CommandOutput{Stdout: []byte("List of devices attached\nOFF00001\toffline\nAUTH0001\tauthorizing\nWEIRD001\trecovery\n")}, nil
		default:
			return util.CommandOutput{ExitCode: 1, Stderr: []byte("not available")}, nil
		}
	}}
	devs, err := DeviceList(r, env, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 3 {
		t.Fatalf("expected 3 devices, got %d", len(devs))
	}
	if devs[0].Status() != StatusAuthorizing || devs[1].Status() != StatusOffline || devs[2].Status() != StatusOffline {
		t.Fatalf("unexpected statuses: %+v", devs)
	}
	sec := section.CheckDeviceList(nil, DoctorAndroidDevices(r, env, nil))
	if !strings.Contains(sec.Format(util.DefaultTextWrapper()), "unknown") {
		t.Fatalf("unexpected device list doctor section: %s", sec.Format(util.DefaultTextWrapper()))
	}

	// Invalid ABI error.
	rBadABI := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		switch strings.Join(c.Args, " ") {
		case "devices":
			return util.CommandOutput{Stdout: []byte("List of devices attached\nSER00001\tdevice\n")}, nil
		case "-s SER00001 shell getprop ro.product.model":
			return util.CommandOutput{Stdout: []byte("OldPhone\n")}, nil
		case "-s SER00001 shell getprop ro.product.cpu.abi":
			return util.CommandOutput{Stdout: []byte("mips\n")}, nil
		default:
			return util.CommandOutput{ExitCode: 1}, nil
		}
	}}
	if _, err := DeviceList(rBadABI, env, nil); err == nil || !strings.Contains(err.Error(), `"mips" isn't a valid target ABI.`) {
		t.Fatalf("expected AbiInvalid, got %v", err)
	}

	// Bluetooth dumpsys regex miss.
	rNoMatch := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte("nothing here\n")}, nil
	}}
	if _, err := DeviceName(rNoMatch, env, "SER00001", nil); err == nil || !strings.Contains(err.Error(), "Name regex didn't match anything.") {
		t.Fatalf("expected NotMatched, got %v", err)
	}
}

func TestDeviceRunAppBundleAndCLIBuild(t *testing.T) {
	root := t.TempDir()
	cfg := testConfig(t, root)
	env := testEnv(t, "/sdk", "/ndk", "linux", "amd64")
	arm64, _ := ForName("aarch64")
	dev := newDevice("SER99999", "Phone", "Phone", arm64, StatusConnected)
	if dev.String() != "Phone" {
		t.Fatalf("Display when name==model = %q", dev.String())
	}

	var progs []string
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		progs = append(progs, c.Program+" "+strings.Join(c.Args, " "))
		if strings.Contains(strings.Join(c.Args, " "), "pidof") {
			return util.CommandOutput{Stdout: []byte("77\n")}, nil
		}
		return util.CommandOutput{ExitCode: 0}, nil
	}}
	fl := cm.FilterLevelError
	if _, err := dev.RunWithApplicationIDSuffix(r, cfg, env, RunOptions{
		NoiseLevel:     cm.NoiseLevelPolite,
		Profile:        cm.ProfileRelease,
		FilterLevel:    &fl,
		BuildAppBundle: true,
		Activity:       ".MainActivity",
		ToolsDir:       "/tools",
		GOOS:           "linux",
		Exists:         func(string) bool { return true },
		SleepFn:        func(time.Duration) {},
	}); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(progs, "\n")
	for _, want := range []string{"bundleUniversalRelease", "build-apks", "install-apks", "am start -n com.example.demo_app/.MainActivity", "demo-app:E --pid 77"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in calls:\n%s", want, joined)
		}
	}

	var buf bytes.Buffer
	if err := CLIBuildAAB(&fakeRunner{}, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, []Target{arm64}, true, func(string) bool { return true }, "linux", &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Building AAB(s) for aarch64 ...") || !strings.Contains(buf.String(), "Finished building AAB(s):") {
		t.Fatalf("CLIBuildAAB output = %q", buf.String())
	}
	buf.Reset()
	if err := CLIBuildAPK(&fakeRunner{}, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, []Target{arm64}, false, func(string) bool { return true }, "linux", &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Building universal APK for aarch64 ...") || !strings.Contains(buf.String(), "Finished building APK(s):") {
		t.Fatalf("CLIBuildAPK output = %q", buf.String())
	}

	// EnsureInit fails when project dir doesn't exist.
	if err := EnsureInit(cfg); err == nil || !strings.Contains(err.Error(), "doesn't exist") {
		t.Fatalf("expected ProjectDirAbsent, got %v", err)
	}
	// GetTargetsOrAll with empty slice returns all 4 targets.
	all, err := GetTargetsOrAll(nil)
	if err != nil || len(all) != 4 {
		t.Fatalf("GetTargetsOrAll(nil) = %v err %v", all, err)
	}
}

func isDupStdio(c util.Command) bool {
	return c.Stdin == util.Duplicate && c.Stdout == util.Duplicate && c.Stderr == util.Duplicate
}

func assertCmd(t *testing.T, got util.Command, wantProg string, wantArgs []string, wantEnv map[string]string, wantInherit bool) {
	t.Helper()
	if got.Program != wantProg {
		t.Fatalf("Program = %q, want %q", got.Program, wantProg)
	}
	if !reflect.DeepEqual(got.Args, wantArgs) {
		t.Fatalf("Args = %v, want %v", got.Args, wantArgs)
	}
	if got.ReplaceEnv {
		t.Fatalf("ReplaceEnv must be false (additive env) for %s %v", got.Program, got.Args)
	}
	gotInherit := got.InheritStdio || isDupStdio(got)
	if gotInherit != wantInherit {
		t.Fatalf("inherited stdio = %v (streams=%d/%d/%d), want %v for %s %v", gotInherit, got.Stdin, got.Stdout, got.Stderr, wantInherit, got.Program, got.Args)
	}
	if wantEnv != nil && !reflect.DeepEqual(got.Env, wantEnv) {
		t.Fatalf("Env = %v, want %v for %s %v", got.Env, wantEnv, got.Program, got.Args)
	}
}

func TestPR172Part1AdbFailuresAndBootWait(t *testing.T) {
	env := testEnv(t, "/sdk", "/ndk", "linux", "amd64")
	wantEnv := env.ExplicitEnv()

	// 1. Failing getprop ro.product.model returns error (not empty model).
	rModelFail := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		assertCmd(t, c, "/sdk/platform-tools/adb", c.Args, wantEnv, false)
		switch strings.Join(c.Args, " ") {
		case "devices":
			return util.CommandOutput{Stdout: []byte("List of devices attached\nSER00001\tdevice\n")}, nil
		case "-s SER00001 shell getprop ro.product.model":
			return util.CommandOutput{ExitCode: 1}, nil
		default:
			return util.CommandOutput{ExitCode: 1}, nil
		}
	}}
	if _, err := DeviceList(rModelFail, env, nil); err == nil {
		t.Fatal("expected error when ro.product.model exits 1")
	}

	// 2. Failing `emu avd name` must NOT call ro.boot.qemu.avd_name; DeviceList falls back to model.
	var calledBootProp bool
	rEmuFail := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		j := strings.Join(c.Args, " ")
		switch j {
		case "devices":
			return util.CommandOutput{Stdout: []byte("List of devices attached\nemulator-5554\tdevice\n")}, nil
		case "-s emulator-5554 shell getprop ro.product.model":
			return util.CommandOutput{Stdout: []byte("sdk_gphone\n")}, nil
		case "-s emulator-5554 emu avd name":
			return util.CommandOutput{ExitCode: 1, Stdout: []byte("ignored")}, nil
		case "-s emulator-5554 shell getprop ro.boot.qemu.avd_name":
			calledBootProp = true
			return util.CommandOutput{Stdout: []byte("WrongFallback\n")}, nil
		case "-s emulator-5554 shell getprop ro.product.cpu.abi":
			return util.CommandOutput{Stdout: []byte("arm64-v8a\n")}, nil
		default:
			return util.CommandOutput{ExitCode: 1}, nil
		}
	}}
	devs, err := DeviceList(rEmuFail, env, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calledBootProp {
		t.Fatal("emu avd name exit 1 must not query ro.boot.qemu.avd_name")
	}
	if len(devs) != 1 || devs[0].Name() != "sdk_gphone" || devs[0].Model() != "sdk_gphone" {
		t.Fatalf("unexpected fallback device: %+v", devs)
	}

	// 3. Empty `emu avd name` (exit 0) + failing ro.boot.qemu.avd_name falls back to model.
	rBootPropFail := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		switch strings.Join(c.Args, " ") {
		case "devices":
			return util.CommandOutput{Stdout: []byte("List of devices attached\nemulator-5554\tdevice\n")}, nil
		case "-s emulator-5554 shell getprop ro.product.model":
			return util.CommandOutput{Stdout: []byte("sdk_gphone\n")}, nil
		case "-s emulator-5554 emu avd name":
			return util.CommandOutput{Stdout: []byte("\n")}, nil
		case "-s emulator-5554 shell getprop ro.boot.qemu.avd_name":
			return util.CommandOutput{ExitCode: 1}, nil
		case "-s emulator-5554 shell getprop ro.product.cpu.abi":
			return util.CommandOutput{Stdout: []byte("arm64-v8a\n")}, nil
		default:
			return util.CommandOutput{ExitCode: 1}, nil
		}
	}}
	devs, err = DeviceList(rBootPropFail, env, nil)
	if err != nil || len(devs) != 1 || devs[0].Name() != "sdk_gphone" {
		t.Fatalf("expected fallback to model on failed boot prop, got %+v err %v", devs, err)
	}

	// 4. Failing dumpsys bluetooth_manager with text must NOT use the text.
	rDumpFail := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{ExitCode: 1, Stdout: []byte("  name: FakeName\n")}, nil
	}}
	if _, err := DeviceName(rDumpFail, env, "SER00001", nil); err == nil {
		t.Fatal("expected error when dumpsys exits 1 even with matching text")
	}

	// 5. WaitDeviceBoot ends immediately on non-zero exit (emulator gone).
	arm64, _ := ForName("aarch64")
	emu := newDevice("emulator-5554", "AVD", "sdk", arm64, StatusConnected)
	rGone := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{ExitCode: 1}, nil
	}}
	sleeps := 0
	emu.WaitDeviceBoot(rGone, env, func(time.Duration) { sleeps++ })
	if len(rGone.calls) != 1 || sleeps != 0 {
		t.Fatalf("WaitDeviceBoot should stop after 1 failing call, calls=%d sleeps=%d", len(rGone.calls), sleeps)
	}
	assertCmd(t, rGone.calls[0], "/sdk/platform-tools/adb", []string{"-s", "emulator-5554", "shell", "getprop", "init.svc.bootanim"}, wantEnv, false)

	// 6. WaitDeviceBoot retries when running, stops on stopped (bounded so a broken
	//    boot property mutation fails fast instead of looping indefinitely).
	attempts := 0
	rBoot := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		attempts++
		if attempts > 5 {
			t.Errorf("WaitDeviceBoot retried without end (%d attempts)", attempts)
			return util.CommandOutput{ExitCode: 1}, nil
		}
		if attempts == 1 {
			return util.CommandOutput{Stdout: []byte("running\n")}, nil
		}
		return util.CommandOutput{Stdout: []byte("stopped\n")}, nil
	}}
	sleeps = 0
	emu.WaitDeviceBoot(rBoot, env, func(time.Duration) { sleeps++ })
	if attempts != 2 || sleeps != 1 {
		t.Fatalf("WaitDeviceBoot attempts=%d sleeps=%d, want 2 and 1", attempts, sleeps)
	}
}

func TestPR172Part1ProjectSafetyAndMetadata(t *testing.T) {
	root := t.TempDir()
	tplDir := filepath.Join(root, "tpl")
	if err := os.MkdirAll(tplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tplDir, "README.md"), []byte("tpl"), 0o644); err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t, appDir)
	bike := bicycle.New(nil, nil, bicycle.NewJsonMap())

	// 1. nil filter returns error before anything is written.
	meta := DefaultMetadata()
	if err := GenProject(cfg, &meta, bike, nil, &fakeRunner{}, GenOptions{TemplateDir: tplDir, GOOS: "linux"}); err == nil {
		t.Fatal("expected error for nil filter")
	}
	if _, err := os.Stat(cfg.ProjectDir()); err == nil {
		t.Fatal("nil filter must fail before creating project dir")
	}

	// 2. Zero-value templating.Filter{} is Protected (not WildWest).
	var zeroFilter templating.Filter
	if zeroFilter.Kind != templating.FilterProtected {
		t.Fatalf("zero-value Filter.Kind = %v, want FilterProtected", zeroFilter.Kind)
	}
	if zeroFilter.Allow(bicycle.Action{Kind: bicycle.ActionCopyFile, Dest: filepath.Join(appDir, "x")}) {
		t.Fatal("zero-value Filter{} must not allow writes")
	}

	// 3. Folder in app-sources must NOT truncate an existing file of the same name.
	if err := os.MkdirAll(filepath.Join(appDir, "app-src", "res"), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(cfg.ProjectDir(), "app", "res")
	if err := os.MkdirAll(filepath.Dir(existing), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("MY FILE"), 0o644); err != nil {
		t.Fatal(err)
	}
	metaDir := DefaultMetadata()
	metaDir.AppSources = []string{"app-src/res"}
	if err := GenProject(cfg, &metaDir, bike, &templating.Filter{Kind: templating.FilterWildWest}, &fakeRunner{}, GenOptions{TemplateDir: tplDir, GOOS: "linux"}); err == nil {
		t.Fatal("expected error for directory in app-sources")
	}
	data, err := os.ReadFile(existing)
	if err != nil || string(data) != "MY FILE" {
		t.Fatalf("existing file damaged: %q err %v", string(data), err)
	}

	// 4. `src/..` in app-sources rejected.
	metaDots := DefaultMetadata()
	metaDots.AppSources = []string{"app-src/.."}
	if err := GenProject(cfg, &metaDots, bike, &templating.Filter{Kind: templating.FilterWildWest}, &fakeRunner{}, GenOptions{TemplateDir: tplDir, GOOS: "linux"}); err == nil {
		t.Fatal("expected error for src/.. in app-sources")
	}

	// 5. Absolute app-sources path copies and preserves 0755 mode.
	absSrc := filepath.Join(root, "tool.sh")
	if err := os.WriteFile(absSrc, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	metaAbs := DefaultMetadata()
	metaAbs.AppSources = []string{absSrc}
	if err := GenProject(cfg, &metaAbs, bike, &templating.Filter{Kind: templating.FilterWildWest}, &fakeRunner{}, GenOptions{TemplateDir: tplDir, GOOS: "linux"}); err != nil {
		t.Fatalf("absolute app-sources failed: %v", err)
	}
	copied := filepath.Join(cfg.ProjectDir(), "app", "tool.sh")
	info, err := os.Stat(copied)
	if err != nil {
		t.Fatalf("copied stat err %v", err)
	}
	if runtime.GOOS != "windows" {
		if info.Mode().Perm() != 0o755 {
			t.Fatalf("copied mode = %v, want 0755", info.Mode().Perm())
		}
	} else {
		t.Logf("NTFS does not preserve POSIX 0755 mode bit on Windows (got %v)", info.Mode().Perm())
	}

	// 6. Real non-empty app/src/main/assets dir stops with an error instead of deleting.
	assetsDir := filepath.Join(cfg.ProjectDir(), "app", "src", "main", "assets")
	// Remove any dangling symlink left by step 5 on symlink-capable Windows hosts.
	if fi, lerr := os.Lstat(assetsDir); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
		_ = os.Remove(assetsDir)
	}
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(assetsDir, "keep.txt")
	if err := os.WriteFile(keep, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	metaEmpty := DefaultMetadata()
	if err := GenProject(cfg, &metaEmpty, bike, &templating.Filter{Kind: templating.FilterWildWest}, &fakeRunner{}, GenOptions{TemplateDir: tplDir, GOOS: "linux"}); err == nil {
		t.Fatal("expected error refusing to delete non-empty assets dir")
	}
	if got, err := os.ReadFile(keep); err != nil || string(got) != "precious" {
		t.Fatalf("user asset lost: %q err %v", string(got), err)
	}

	// 7. app-sources naming the destination itself fails instead of truncating.
	sameDst := filepath.Join(cfg.ProjectDir(), "app", "same.kt")
	if err := os.WriteFile(sameDst, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	metaSame := DefaultMetadata()
	metaSame.AppSources = []string{sameDst}
	if err := GenProject(cfg, &metaSame, bike, &templating.Filter{Kind: templating.FilterWildWest}, &fakeRunner{}, GenOptions{TemplateDir: tplDir, GOOS: "linux"}); err == nil {
		t.Fatal("expected error for app-sources naming target itself")
	}
	if got, err := os.ReadFile(sameDst); err != nil || string(got) != "keep me" {
		t.Fatalf("same-file truncated: %q err %v", string(got), err)
	}

	// 8. AssetPackInfo required fields and Metadata JSON supported defaults.
	var ap AssetPackInfo
	if err := json.Unmarshal([]byte(`{}`), &ap); err == nil {
		t.Fatal("expected missing name/delivery_type error")
	}
	if err := json.Unmarshal([]byte(`{"name":"p"}`), &ap); err == nil {
		t.Fatal("expected missing delivery_type error")
	}
	if err := json.Unmarshal([]byte(`{"name":null,"delivery_type":"install-time"}`), &ap); err == nil {
		t.Fatal("expected null name error")
	}
	var m Metadata
	if err := json.Unmarshal([]byte(`{}`), &m); err != nil || !m.Supported {
		t.Fatalf("Metadata {} = %+v err %v, want Supported=true", m, err)
	}
	if err := json.Unmarshal([]byte(`{"supported":null}`), &m); err == nil {
		t.Fatal("expected error for supported: null")
	}
	var mFalse Metadata
	if err := json.Unmarshal([]byte(`{"supported":false}`), &mFalse); err != nil || mFalse.Supported {
		t.Fatalf("Metadata false = %+v err %v", mFalse, err)
	}
}

func TestPR172Part1FullCommandRecordersAndFollowUps(t *testing.T) {
	root := t.TempDir()
	cfg := testConfig(t, root)
	env := testEnv(t, "/sdk", "/ndk", "linux", "amd64")
	wantEnv := env.ExplicitEnv()
	arm64, _ := ForName("aarch64")
	dev := newDevice("emulator-5554", "AVD", "sdk", arm64, StatusConnected)

	// Verify exact Env, InheritStdio, and Args across all commands in RunWithApplicationIDSuffix.
	var getpropCalls int
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		j := strings.Join(c.Args, " ")
		if strings.Contains(j, "getprop") {
			getpropCalls++
			if getpropCalls > 5 {
				t.Errorf("unexpected unbounded getprop retries: %v", c.Args)
				return util.CommandOutput{ExitCode: 1}, nil
			}
		}
		if strings.Contains(j, "init.svc.bootanim") {
			return util.CommandOutput{Stdout: []byte("stopped\n")}, nil
		}
		if strings.Contains(j, "pidof") {
			return util.CommandOutput{Stdout: []byte("42\n")}, nil
		}
		return util.CommandOutput{}, nil
	}}
	// Use empty GOOS to confirm follow-up #3 defaults to runtime.GOOS.
	if _, err := dev.RunWithApplicationIDSuffix(r, cfg, env, RunOptions{
		NoiseLevel:     cm.NoiseLevelPolite,
		Profile:        cm.ProfileDebug,
		BuildAppBundle: true,
		Activity:       ".Main",
		ToolsDir:       "/tools",
		Exists:         func(string) bool { return true },
		SleepFn:        func(time.Duration) {},
	}); err != nil {
		t.Fatal(err)
	}
	var sawBuildAPKs, sawInstallAPKs, sawWake, sawPidof, sawBoot, sawStart, sawLogcat bool
	for _, c := range r.calls {
		j := strings.Join(c.Args, " ")
		switch {
		case strings.Contains(j, "build-apks"):
			sawBuildAPKs = true
			if !isDupStdio(c) || !strings.Contains(j, "--connected-device") {
				t.Fatalf("bad build-apks cmd: %+v", c)
			}
		case strings.Contains(j, "install-apks"):
			sawInstallAPKs = true
			if !isDupStdio(c) || !strings.Contains(j, "--apks=") {
				t.Fatalf("bad install-apks cmd: %+v", c)
			}
		case strings.Contains(j, "init.svc.bootanim"):
			sawBoot = true
			assertCmd(t, c, "/sdk/platform-tools/adb", []string{"-s", "emulator-5554", "shell", "getprop", "init.svc.bootanim"}, wantEnv, false)
		case strings.Contains(j, "am start"):
			sawStart = true
			assertCmd(t, c, "/sdk/platform-tools/adb", []string{"-s", "emulator-5554", "shell", "am", "start", "-n", "com.example.demo_app/.Main"}, wantEnv, true)
		case strings.Contains(j, "KEYCODE_WAKEUP"):
			sawWake = true
			assertCmd(t, c, "/sdk/platform-tools/adb", []string{"-s", "emulator-5554", "shell", "input", "keyevent", "KEYCODE_WAKEUP"}, wantEnv, true)
		case strings.Contains(j, "pidof"):
			sawPidof = true
			// Upstream src/android/device.rs:479 omits -s <serial> for pidof.
			assertCmd(t, c, "/sdk/platform-tools/adb", []string{"shell", "pidof", "-s", "com.example.demo_app"}, wantEnv, false)
		case strings.Contains(j, "logcat"):
			sawLogcat = true
			// Upstream src/android/device.rs:498 omits -s <serial> for logcat.
			assertCmd(t, c, "/sdk/platform-tools/adb", []string{"logcat", "-v", "color", "-s", "demo-app:W", "--pid", "42"}, wantEnv, true)
		}
	}
	if !sawBuildAPKs || !sawInstallAPKs || !sawBoot || !sawStart || !sawWake || !sawPidof || !sawLogcat {
		t.Fatalf("missing call(s): build=%v install=%v boot=%v start=%v wake=%v pidof=%v logcat=%v", sawBuildAPKs, sawInstallAPKs, sawBoot, sawStart, sawWake, sawPidof, sawLogcat)
	}

	// Verify InstallAPK uses `install -r` with InheritStdio and ExplicitEnv, AND picks newest APK.
	apkDir := filepath.Join(cfg.ProjectDir(), "app/build/outputs/apk/arm64/release")
	if err := os.MkdirAll(apkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	apkPaths := APKsPaths(cfg, cm.ProfileRelease, arm64.Arch, "linux")
	if len(apkPaths) < 2 {
		t.Fatalf("expected >=2 release APK candidate paths, got %v", apkPaths)
	}
	older := time.Now().Add(-10 * time.Minute)
	newer := time.Now()
	if err := os.WriteFile(apkPaths[0], []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(apkPaths[0], older, older)
	newestAPK := apkPaths[len(apkPaths)-1]
	if err := os.WriteFile(newestAPK, []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(newestAPK, newer, newer)
	rAPK := &fakeRunner{}
	if err := dev.InstallAPK(rAPK, cfg, env, cm.ProfileRelease, "linux"); err != nil {
		t.Fatal(err)
	}
	assertCmd(t, rAPK.calls[0], "/sdk/platform-tools/adb", []string{"-s", "emulator-5554", "install", "-r", newestAPK}, wantEnv, true)

	// Verify Stacktrace prints "-- no stacktrace --" and returns nil when logcat fails.
	nativeSDK, nativeNDK := "/sdk", "/ndk"
	wantNativeADB := "/sdk/platform-tools/adb"
	wantNativeStack := "/ndk/ndk-stack"
	if runtime.GOOS == "windows" {
		nativeSDK, nativeNDK = `C:\sdk`, `C:\ndk`
		wantNativeStack = filepath.Join(nativeNDK, OSConstsForOS("windows").NdkStack)
	}
	nativeEnv := testEnv(t, nativeSDK, nativeNDK, runtime.GOOS, "amd64")
	if runtime.GOOS == "windows" {
		wantNativeADB = ADBCommand(nativeEnv).Program
	}
	var stBuf bytes.Buffer
	rStFail := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{ExitCode: 1}, nil
	}}
	if err := dev.Stacktrace(rStFail, cfg, nativeEnv, &stBuf); err != nil || !strings.Contains(stBuf.String(), "no stacktrace") {
		t.Fatalf("Stacktrace on logcat fail: buf=%q err=%v", stBuf.String(), err)
	}
	assertCmd(t, rStFail.calls[0], wantNativeADB, []string{"-s", "emulator-5554", "logcat", "-d"}, nativeEnv.ExplicitEnv(), false)
	if rStFail.calls[0].PipeTo == nil || rStFail.calls[0].PipeTo.Program != wantNativeStack {
		t.Fatalf("Stacktrace must pipe to ndk-stack (%q), got PipeTo=%+v", wantNativeStack, rStFail.calls[0].PipeTo)
	}

	// Verify AVDList and RequiredLibs reject invalid UTF-8 output.
	rBadUTF := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte{0xff, 0xfe}}, nil
	}}
	if _, err := AVDList(rBadUTF, env); err == nil {
		t.Fatal("expected AVDList invalid utf-8 error")
	}
	if _, err := env.NDK.RequiredLibs(rBadUTF, "/x.so", arm64.BinutilsTriple()); err == nil {
		t.Fatal("expected RequiredLibs invalid utf-8 error")
	}

	// Verify BuildAPK/BuildAAB recognize exec.ErrNotFound.
	rNotFound := &fakeRunner{fn: func(util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{}, exec.ErrNotFound
	}}
	if _, err := BuildAPK(rNotFound, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, []Target{arm64}, true, func(string) bool { return false }, "linux"); err == nil {
		t.Fatal("expected BuildAPK error on exec.ErrNotFound")
	}

	// Verify source.properties BOM, CR line ends, and UTF-16 surrogate pairs.
	spPath := filepath.Join(root, "bom.properties")
	if err := os.WriteFile(spPath, []byte("\ufeffPkg.Desc = \\uD83D\\uDE00\rPkg.Revision = 25.2.9519653\r"), 0o644); err != nil {
		t.Fatal(err)
	}
	sp, err := SourcePropsFromPath(spPath)
	if err != nil || sp.Pkg.Revision.String() != "25.2.9519653" {
		t.Fatalf("BOM/CR source.properties = %+v err %v", sp, err)
	}
	spBad := filepath.Join(root, "bad_surr.properties")
	if err := os.WriteFile(spBad, []byte("Pkg.Desc = \\uD83D\nPkg.Revision = 25.2.9519653\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SourcePropsFromPath(spBad); err == nil {
		t.Fatal("expected unpaired surrogate error")
	}

	// Extra mutation-killers for review-172 Blocker 4:
	// 1. checkAuthorized: exit code 0 with "error: device unauthorized" on stderr is NOT unauthorized.
	if _, err := checkAuthorized(util.CommandOutput{ExitCode: 0, Stdout: []byte("ok\n"), Stderr: []byte("error: device unauthorized")}); err != nil {
		t.Fatalf("exit 0 must not trigger unauthorized error: %v", err)
	}
	// 2. Relative symlink inside jniLibs pointing to sibling file must be kept; dir source rejected; ELOOP kept.
	armDir, _ := NewJniLibs(cfg, arm64)
	sibFile := filepath.Join(armDir.Path(), "sibling.so")
	if err := os.WriteFile(sibFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	relLink := filepath.Join(armDir.Path(), "rel.so")
	if err := os.Symlink("sibling.so", relLink); err != nil {
		t.Fatal(err)
	}
	loopA := filepath.Join(armDir.Path(), "loopA.so")
	loopB := filepath.Join(armDir.Path(), "loopB.so")
	if err := os.Symlink("loopB.so", loopA); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loopA.so", loopB); err != nil {
		t.Fatal(err)
	}
	if err := RemoveBrokenLinks(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(relLink); err != nil {
		t.Fatalf("valid relative symlink inside jniLibs must be kept: %v", err)
	}
	if _, err := os.Lstat(loopA); err != nil {
		t.Fatalf("ELOOP symlink (non-ENOENT) must be kept: %v", err)
	}
	if err := armDir.SymlinkLib(&fakeRunner{}, armDir.Path()); err == nil {
		t.Fatal("SymlinkLib must reject a directory source")
	}
	// 3. BuildAPK calls RemoveBrokenLinks before Gradle.
	stale := filepath.Join(armDir.Path(), "stale.so")
	if err := os.Symlink(filepath.Join(root, "does-not-exist.so"), stale); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildAPK(&fakeRunner{}, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, []Target{arm64}, true, func(string) bool { return true }, "linux"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Fatal("BuildAPK must clean broken jniLibs symlink before Gradle")
	}
	// 4. ANDROID_SDK_ROOT non-directory rejected (must remain EnvErrAndroidHomeNotSet, not EnvErrNDKEnv).
	if _, err := FromEnvWith(
		testCoreEnv(t),
		func(k string) (string, bool) {
			if k == "ANDROID_SDK_ROOT" {
				return "/bad-root", true
			}
			return "", false
		},
		func(string) bool { return false },
		nil, nil, "linux", "amd64",
	); err == nil {
		t.Fatal("expected error when ANDROID_SDK_ROOT is not a directory")
	} else {
		var eerr *EnvError
		if !errors.As(err, &eerr) || eerr.Kind != EnvErrAndroidHomeNotSet {
			t.Fatalf("expected EnvErrAndroidHomeNotSet for non-dir ANDROID_SDK_ROOT, got %v", err)
		}
	}
	// 5. Emulator.Start (non-detached) uses DupStdio and Detach=false.
	rEmu := &fakeRunner{}
	if _, err := NewEmulator("Pixel_8").Start(rEmu, env); err != nil {
		t.Fatal(err)
	}
	if !isDupStdio(rEmu.calls[0]) || rEmu.calls[0].Detach || rEmu.calls[0].ReplaceEnv {
		t.Fatalf("Emulator.Start must use DupStdio=true Detach=false ReplaceEnv=false, got %+v", rEmu.calls[0])
	}
	// 6. NDK r19.0 accepted.
	if _, err := NewNDKEnvFrom(
		func(string) (string, bool) { return "/ndk", true },
		func(string) bool { return true },
		func(string) bool { return true },
		func(string) (Revision, error) { return Revision{Triple: util.VersionTriple{Major: 19, Minor: 0}}, nil },
		"linux", "amd64",
	); err != nil {
		t.Fatalf("NDK r19.0 must be accepted: %v", err)
	}
	// 7. armv7 SymlinkLibs invokes arm-linux-androideabi-readelf (binutils triple, not Triple).
	armv7, _ := ForName("armv7")
	ndk21, err := NewNDKEnvFrom(
		func(string) (string, bool) { return "/ndk", true },
		func(string) bool { return true },
		func(string) bool { return true },
		func(string) (Revision, error) { return Revision{Triple: util.VersionTriple{Major: 21, Minor: 0}}, nil },
		"linux", "amd64",
	)
	if err != nil {
		t.Fatal(err)
	}
	rArm := &fakeRunner{}
	if err := armv7.SymlinkLibs(rArm, cfg, ndk21, sibFile); err != nil {
		if runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege") {
			t.Logf("symlink privilege unavailable on Windows, skipping armv7 SymlinkLibs readelf check: %v", err)
		} else {
			t.Fatal(err)
		}
	} else {
		readelfIdx := 1
		if runtime.GOOS == "windows" {
			readelfIdx = 0
		}
		if len(rArm.calls) <= readelfIdx || !strings.HasSuffix(rArm.calls[readelfIdx].Program, "arm-linux-androideabi-readelf") {
			t.Fatalf("armv7 readelf = %+v, want arm-linux-androideabi-readelf at index %d", rArm.calls, readelfIdx)
		}
	}
}

func TestPR172Part2ExecutorTimeoutsLiveHandlesAndPipe(t *testing.T) {
	root := t.TempDir()
	cfg := testConfig(t, root)
	env := testEnv(t, "/sdk", "/ndk", "linux", "amd64")
	arm64, _ := ForName("aarch64")
	dev := newDevice("emulator-5554", "AVD", "sdk", arm64, StatusConnected)

	// 1. Timed queries (GetProp, DeviceName emu/dumpsys, WaitDeviceBoot, WakeScreen)
	//    use Start + WaitTimeout(3s) with additive env.
	var timedGetprop int
	rec := &util.Recorder{Respond: func(inv util.Invocation) util.Response {
		j := strings.Join(inv.Command.Args, " ")
		if strings.Contains(j, "getprop") {
			timedGetprop++
			if timedGetprop > 5 {
				t.Errorf("unexpected unbounded getprop retries: %v", inv.Command.Args)
				return util.Response{Output: util.CommandOutput{ExitCode: 1}}
			}
		}
		if strings.Contains(j, "init.svc.bootanim") {
			return util.Response{Output: util.CommandOutput{Stdout: []byte("stopped\n")}}
		}
		if strings.Contains(j, "dumpsys") {
			return util.Response{Output: util.CommandOutput{Stdout: []byte("  name: Pixel 9\n")}}
		}
		return util.Response{Output: util.CommandOutput{Stdout: []byte("ok\n")}}
	}}
	if _, err := GetProp(rec, env, "SER00001", "ro.product.model"); err != nil {
		t.Fatal(err)
	}
	if _, err := DeviceName(rec, env, "SER00001", nil); err != nil {
		t.Fatal(err)
	}
	dev.WaitDeviceBoot(rec, env, func(time.Duration) {})
	if err := dev.WakeScreen(rec, env); err != nil {
		t.Fatal(err)
	}
	events := rec.Events()
	var timedCount int
	for _, ev := range events {
		if ev.Operation == "wait-timeout" && ev.Timeout == 3*time.Second {
			timedCount++
		}
	}
	if timedCount != 4 {
		t.Fatalf("expected 4 wait-timeout(3s) calls, got %d (events=%v)", timedCount, events)
	}
	for _, inv := range rec.Calls() {
		if inv.Command.ReplaceEnv {
			t.Fatalf("ReplaceEnv must be false on %s %v", inv.Command.Program, inv.Command.Args)
		}
	}
	// Verify runTimed kills and errors on actual timeout.
	block := make(chan struct{})
	defer close(block)
	recTO := &util.Recorder{Respond: func(util.Invocation) util.Response {
		return util.Response{Until: block}
	}}
	if _, err := runTimed(recTO, ADBCommand(env, "shell", "getprop", "x"), 20*time.Millisecond); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error from runTimed, got %v", err)
	}
	sawKill := false
	for _, ev := range recTO.Events() {
		if ev.Operation == "kill" {
			sawKill = true
		}
	}
	if !sawKill {
		t.Fatalf("runTimed must call Kill on timeout, events=%v", recTO.Events())
	}

	// Verify apk.Build and aab.Build log the missing-program hint when StartError wraps os.ErrNotExist.
	var logBuf bytes.Buffer
	origLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(origLogger) })
	recMissing := &util.Recorder{Respond: func(util.Invocation) util.Response {
		return util.Response{StartErr: &util.StartError{Err: os.ErrNotExist}}
	}}
	if _, err := BuildAPK(recMissing, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, []Target{arm64}, false, func(string) bool { return true }, "linux"); err == nil {
		t.Fatal("expected BuildAPK error for missing gradlew")
	}
	if !strings.Contains(logBuf.String(), "`gradlew` not found") {
		t.Fatalf("BuildAPK missing-program hint not logged for wrapped os.ErrNotExist: %q", logBuf.String())
	}
	logBuf.Reset()
	if _, err := BuildAAB(recMissing, cfg, env, cm.NoiseLevelPolite, cm.ProfileDebug, []Target{arm64}, false, func(string) bool { return true }, "linux"); err == nil {
		t.Fatal("expected BuildAAB error for missing gradlew")
	}
	if !strings.Contains(logBuf.String(), "`gradlew` not found") {
		t.Fatalf("BuildAAB missing-program hint not logged for wrapped os.ErrNotExist: %q", logBuf.String())
	}

	// 2. Live handles: StartRunWithApplicationIDSuffix and Emulator.StartLive return while still running.
	liveDone := make(chan struct{})
	var liveGetprop int
	recLive := &util.Recorder{Respond: func(inv util.Invocation) util.Response {
		j := strings.Join(inv.Command.Args, " ")
		if strings.Contains(j, "getprop") {
			liveGetprop++
			if liveGetprop > 5 {
				t.Errorf("unexpected unbounded getprop retries: %v", inv.Command.Args)
				return util.Response{Output: util.CommandOutput{ExitCode: 1}}
			}
		}
		if strings.Contains(j, "init.svc.bootanim") {
			return util.Response{Output: util.CommandOutput{Stdout: []byte("stopped\n")}}
		}
		if strings.Contains(j, "pidof") {
			return util.Response{Output: util.CommandOutput{Stdout: []byte("99\n")}}
		}
		if strings.Contains(j, "logcat") || strings.Contains(inv.Command.Program, "emulator") {
			return util.Response{Until: liveDone}
		}
		return util.Response{}
	}}
	logH, err := dev.StartRunWithApplicationIDSuffix(recLive, cfg, env, RunOptions{
		NoiseLevel: cm.NoiseLevelPolite,
		Profile:    cm.ProfileDebug,
		Activity:   ".Main",
		GOOS:       "linux",
		Exists:     func(string) bool { return true },
		SleepFn:    func(time.Duration) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-logH.Done():
		t.Fatal("logcat handle finished before liveDone closed")
	default:
	}
	emuH, err := NewEmulator("Pixel_8").StartLive(recLive, env)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-emuH.Done():
		t.Fatal("emulator handle finished before liveDone closed")
	default:
	}
	close(liveDone)
	if _, err := logH.Wait(); err != nil {
		t.Fatalf("logH.Wait err = %v", err)
	}
	if _, err := emuH.Wait(); err != nil {
		t.Fatalf("emuH.Wait err = %v", err)
	}

	// 3. Real pipe in Stacktrace: logcat stdout -> ndk-stack stdin, additive env on both sides.
	nativeNDK := "/ndk"
	nativeSDK := "/sdk"
	wantSym := "gen/android/app/src/main/jniLibs/arm64-v8a"
	wantPathPrefix := "/ndk:"
	if runtime.GOOS == "windows" {
		nativeSDK, nativeNDK = `C:\sdk`, `C:\ndk`
		wantSym = `gen/android\app/src/main/jniLibs/arm64-v8a`
		wantPathPrefix = `C:\ndk;`
	}
	nativeEnv := testEnv(t, nativeSDK, nativeNDK, runtime.GOOS, "amd64")
	recPipe := &util.Recorder{Respond: func(util.Invocation) util.Response {
		return util.Response{Output: util.CommandOutput{PipeExitCodes: []int{0, 0}}}
	}}
	var stOut bytes.Buffer
	if err := dev.Stacktrace(recPipe, cfg, nativeEnv, &stOut); err != nil {
		t.Fatal(err)
	}
	pCalls := recPipe.Calls()
	if len(pCalls) != 1 || pCalls[0].Operation != "start" {
		t.Fatalf("expected single start pipe call, got %v", pCalls)
	}
	left := pCalls[0].Command
	if left.PipeTo == nil {
		t.Fatal("expected PipeTo to be set on logcat command")
	}
	right := *left.PipeTo
	if left.Stdout != util.Inherit || right.Stdin != util.Inherit {
		t.Fatalf("pipe must connect inherited endpoints (left.Stdout=%d right.Stdin=%d)", left.Stdout, right.Stdin)
	}
	if left.ReplaceEnv || right.ReplaceEnv {
		t.Fatal("pipe sides must use additive env (ReplaceEnv=false)")
	}
	if !reflect.DeepEqual(right.Args, []string{"-sym", wantSym}) || !strings.HasPrefix(right.Env["PATH"], wantPathPrefix) {
		t.Fatalf("bad ndk-stack side: args=%v path=%q (want sym=%q prefix=%q)", right.Args, right.Env["PATH"], wantSym, wantPathPrefix)
	}
	// Start failure returns *StacktraceError.
	recStartFail := &util.Recorder{Respond: func(util.Invocation) util.Response {
		return util.Response{StartErr: errors.New("no adb")}
	}}
	if err := dev.Stacktrace(recStartFail, cfg, nativeEnv, &stOut); err == nil {
		t.Fatal("expected StacktraceError on start failure")
	}
	// Exit failure prints "-- no stacktrace --" and returns nil.
	recExitFail := &util.Recorder{Respond: func(util.Invocation) util.Response {
		return util.Response{Output: util.CommandOutput{PipeExitCodes: []int{1, 0}}}
	}}
	stOut.Reset()
	if err := dev.Stacktrace(recExitFail, cfg, nativeEnv, &stOut); err != nil || !strings.Contains(stOut.String(), "no stacktrace") {
		t.Fatalf("Stacktrace exit failure: out=%q err=%v", stOut.String(), err)
	}
}
