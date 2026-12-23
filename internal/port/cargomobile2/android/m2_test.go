// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package android

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
	env := testEnv(t, "/sdk", "/ndk", "linux", "amd64")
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
	r := &fakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		calls = append(calls, c.Program+" "+strings.Join(c.Args, " "))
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
		GOOS:                "linux",
		Exists:              func(string) bool { return true },
		SleepFn:             func(time.Duration) {},
	}); err != nil {
		t.Fatal(err)
	}
	lastCall := calls[len(calls)-1]
	if !strings.Contains(lastCall, "logcat -v color -s demo-app:I --pid 1234 *:S") {
		t.Fatalf("unexpected logcat call: %q (all: %v)", lastCall, calls)
	}

	logcatCmd, stackCmd, err := dev.StacktraceCommands(cfg, env)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(logcatCmd.Args, []string{"-s", "emulator-5554", "logcat", "-d", "-sym", "gen/android/app/src/main/jniLibs/arm64-v8a"}) {
		t.Fatalf("stacktrace logcat args = %v", logcatCmd.Args)
	}
	if stackCmd.Program != "/ndk/ndk-stack" || !strings.HasPrefix(stackCmd.Env["PATH"], "/ndk:") {
		t.Fatalf("stackCmd = %+v", stackCmd)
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
		t.Fatal(err)
	}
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
	if err := arm64.SymlinkLibs(r, cfg, ndkEnv, validTarget); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 3 {
		t.Fatalf("expected 3 runner calls (ln app, readelf, ln libcxx), got %d: %+v", len(r.calls), r.calls)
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
	err := cm.ExecInit(cm.InitOptions{GOOS: "linux", Cwd: appDir}, cm.InitHooks{
		RootDir:       appDir,
		AssetDir:      cfg.App().AssetDir(),
		FreshlyMinted: true,
		Pack:          templating.Pack{Kind: templating.PackSimple, Path: baseTplDir},
		Bike:          bike,
		Runner:        r,
		AndroidInit: InitHook(cfg, &meta, bike, r, GenOptions{
			TemplateDir:          tplDir,
			AssetPackTemplateDir: packTplDir,
			GOOS:                 "linux",
			Out:                  &out,
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(cfg.ProjectDir(), "settings.gradle"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "root=../../;win=false;vk=false;packs=pack1,"; string(got) != want {
		t.Fatalf("settings.gradle = %q, want %q", string(got), want)
	}
	gotPack, err := os.ReadFile(filepath.Join(cfg.ProjectDir(), "pack1", "build.gradle"))
	if err != nil || string(gotPack) != "pack1:install-time" {
		t.Fatalf("pack build.gradle = %q err %v", string(gotPack), err)
	}
	gotSrc, err := os.ReadFile(filepath.Join(cfg.ProjectDir(), "app", "extra.kt"))
	if err != nil || string(gotSrc) != "class Extra" {
		t.Fatalf("copied app source = %q err %v", string(gotSrc), err)
	}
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
