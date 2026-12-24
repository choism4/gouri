// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package android

import (
	"debug/elf"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// Carried over from src/mobile/android/android_studio_script.rs::tests.
func TestReverseListMatchesExactPort(t *testing.T) {
	output := "emulator-5554 tcp:8080 tcp:8080\nemulator-5554 tcp:1420 tcp:1420\n"
	if !ReverseListHasForward(output, "tcp:8080") {
		t.Fatal("expected tcp:8080 match")
	}
	if !ReverseListHasForward(output, "tcp:1420") {
		t.Fatal("expected tcp:1420 match")
	}
	if ReverseListHasForward(output, "tcp:80") {
		t.Fatal("tcp:80 must not match tcp:8080")
	}
	if ReverseListHasForward(output, "tcp:142") {
		t.Fatal("tcp:142 must not match tcp:1420")
	}
	if ReverseListHasForward("", "tcp:1420") {
		t.Fatal("empty output must not match")
	}
}

func TestReverseListIgnoresLocalColumn(t *testing.T) {
	output := "UsbFfs tcp:5173 tcp:1420\n"
	if !ReverseListHasForward(output, "tcp:5173") {
		t.Fatal("expected remote column tcp:5173 match")
	}
	if ReverseListHasForward(output, "tcp:1420") {
		t.Fatal("must ignore local column tcp:1420")
	}
}

func TestParseAndroidStudioScriptArgs(t *testing.T) {
	opts, err := ParseAndroidStudioScriptArgs(nil)
	if err != nil || !opts.Release == false || len(opts.Targets) != 1 || opts.Targets[0] != cmandroid.DefaultTargetKey {
		t.Fatalf("default opts = (%+v, %v)", opts, err)
	}
	opts, err = ParseAndroidStudioScriptArgs([]string{"-r", "-t", "aarch64", "x86_64"})
	if err != nil || !opts.Release || len(opts.Targets) != 2 {
		t.Fatalf("parsed opts = (%+v, %v)", opts, err)
	}
	opts, err = ParseAndroidStudioScriptArgs([]string{"--target=x86_64", "--release"})
	if err != nil || !opts.Release || len(opts.Targets) != 1 || opts.Targets[0] != "x86_64" {
		t.Fatalf("eq opts = (%+v, %v)", opts, err)
	}
	if _, err := ParseAndroidStudioScriptArgs([]string{"-t", "bogus"}); err == nil {
		t.Fatal("expected error for invalid target")
	}
	if _, err := ParseAndroidStudioScriptArgs([]string{"--unknown"}); err == nil {
		t.Fatal("expected error for unknown flag")
	}
}

type scriptFakeRunner struct {
	calls []util.Command
	fn    func(util.Command) (util.CommandOutput, error)
}

func (f *scriptFakeRunner) Run(cmd util.Command) (util.CommandOutput, error) {
	f.calls = append(f.calls, cmd)
	if f.fn != nil {
		return f.fn(cmd)
	}
	return util.CommandOutput{}, nil
}

func testScriptEnv(t *testing.T) *cmandroid.Env {
	t.Helper()
	base, err := cm.NewEnvForOS(func(k string) (string, bool) {
		switch k {
		case "HOME":
			return "/home/test", true
		case "PATH":
			return "/usr/bin", true
		default:
			return "", false
		}
	}, "linux")
	if err != nil {
		t.Fatal(err)
	}
	e, err := cmandroid.FromEnvWith(base, func(k string) (string, bool) {
		switch k {
		case "ANDROID_HOME":
			return "/sdk", true
		case "NDK_HOME":
			return "/ndk", true
		default:
			return "", false
		}
	}, func(string) bool { return true }, func(string) bool { return true }, func(string) (cmandroid.Revision, error) {
		return cmandroid.Revision{Triple: util.VersionTriple{Major: 27, Minor: 0}}, nil
	}, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func testConnectedDevice(t *testing.T, serial, model, abi string) cmandroid.Device {
	t.Helper()
	env := testScriptEnv(t)
	r := &scriptFakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		j := strings.Join(c.Args, " ")
		switch j {
		case "devices":
			return util.CommandOutput{Stdout: []byte("List of devices attached\n" + serial + "\tdevice\n")}, nil
		case "-s " + serial + " shell getprop ro.product.model":
			return util.CommandOutput{Stdout: []byte(model + "\n")}, nil
		case "-s " + serial + " shell getprop ro.product.cpu.abi":
			return util.CommandOutput{Stdout: []byte(abi + "\n")}, nil
		default:
			return util.CommandOutput{ExitCode: 1}, nil
		}
	}}
	devs, err := cmandroid.DeviceList(r, env, nil)
	if err != nil || len(devs) != 1 {
		t.Fatalf("failed to construct test device %s: devs=%v err=%v", serial, devs, err)
	}
	return devs[0]
}

func TestADBForwardPortAllCases(t *testing.T) {
	env := testScriptEnv(t)
	dev1 := testConnectedDevice(t, "SER00001", "PhoneA", "arm64-v8a")
	dev2 := testConnectedDevice(t, "SER00002", "PhoneB", "x86_64")

	// 1. Empty list waits 5 times and skips without error.
	var sleeps int
	var warns []string
	err := ADBForwardPort(1420, env, nil, ADBForwardDeps{
		Runner:     &scriptFakeRunner{},
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return nil, nil },
		Sleep:      func(time.Duration) { sleeps++ },
		Warn:       func(s string) { warns = append(warns, s) },
	})
	if err != nil || sleeps != 5 {
		t.Fatalf("empty devices: err=%v sleeps=%d, want nil/5", err, sleeps)
	}

	// 2. Multiple devices without target_device errors with exact upstream text.
	err = ADBForwardPort(1420, env, nil, ADBForwardDeps{
		Runner:     &scriptFakeRunner{},
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{dev1, dev2}, nil },
		Sleep:      func(time.Duration) {},
	})
	if err == nil || !strings.Contains(err.Error(), "Multiple Android devices are connected (PhoneA, PhoneB)") {
		t.Fatalf("multi-device err = %v", err)
	}

	// 3. Multiple devices WITH target_device clears forward on non-target and forwards target.
	r := &scriptFakeRunner{}
	listedTarget := false
	r.fn = func(c util.Command) (util.CommandOutput, error) {
		j := strings.Join(c.Args, " ")
		switch j {
		case "-s SER00001 reverse --list":
			return util.CommandOutput{Stdout: []byte("SER00001 tcp:1420 tcp:1420\n")}, nil
		case "-s SER00002 reverse --list":
			if listedTarget {
				return util.CommandOutput{Stdout: []byte("SER00002 tcp:1420 tcp:1420\n")}, nil
			}
			return util.CommandOutput{Stdout: []byte("")}, nil
		case "-s SER00002 reverse tcp:1420 tcp:1420":
			listedTarget = true
			return util.CommandOutput{}, nil
		case "-s SER00001 reverse --remove tcp:1420":
			return util.CommandOutput{}, nil
		default:
			return util.CommandOutput{}, nil
		}
	}
	err = ADBForwardPort(1420, env, &taurimobile.CliOptions{
		TargetDevice: &taurimobile.TargetDevice{ID: "SER00002", Name: "PhoneB"},
	}, ADBForwardDeps{
		Runner:     r,
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{dev1, dev2}, nil },
		Sleep:      func(time.Duration) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	sawRemove, sawAdd := false, false
	for _, c := range r.calls {
		j := strings.Join(c.Args, " ")
		if j == "-s SER00001 reverse --remove tcp:1420" {
			sawRemove = true
		}
		if j == "-s SER00002 reverse tcp:1420 tcp:1420" {
			sawAdd = true
		}
	}
	if !sawRemove || !sawAdd {
		t.Fatalf("expected remove on SER00001 and reverse on SER00002, calls=%+v", r.calls)
	}

	// 4. Already forwarded on target skips adding.
	rSkip := &scriptFakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		if strings.Join(c.Args, " ") == "-s SER00001 reverse --list" {
			return util.CommandOutput{Stdout: []byte("SER00001 tcp:1420 tcp:1420\n")}, nil
		}
		return util.CommandOutput{}, nil
	}}
	if err := ADBForwardPort(1420, env, nil, ADBForwardDeps{
		Runner:     rSkip,
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{dev1}, nil },
		Sleep:      func(time.Duration) {},
	}); err != nil {
		t.Fatal(err)
	}
	if len(rSkip.calls) != 1 {
		t.Fatalf("already-forwarded should only list, got %d calls", len(rSkip.calls))
	}

	// 5. Never verified retries 5 times and warns.
	rRetry := &scriptFakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
		return util.CommandOutput{Stdout: []byte("")}, nil
	}}
	warns = nil
	if err := ADBForwardPort(1420, env, nil, ADBForwardDeps{
		Runner:     rRetry,
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{dev1}, nil },
		Sleep:      func(time.Duration) {},
		Warn:       func(s string) { warns = append(warns, s) },
	}); err != nil {
		t.Fatal(err)
	}
	foundMaxWarn := false
	for _, w := range warns {
		if strings.Contains(w, "after 5 attempts") {
			foundMaxWarn = true
		}
	}
	if !foundMaxWarn {
		t.Fatalf("expected max-attempts warning, got %v", warns)
	}
}

func TestRunAndroidStudioScriptForwardHostRules(t *testing.T) {
	env := testScriptEnv(t)
	dev1 := testConnectedDevice(t, "SER00001", "PhoneA", "arm64-v8a")

	cases := []struct {
		rawURL      string
		wantForward bool
	}{
		{"http://localhost:1420", true},
		{"http://127.0.0.1:5173", true},
		{"http://127.1:5173", true},
		{"http://0.0.0.0:1420", false},
		{"http://[::1]:1420", false},
		{"http://192.168.1.5:1420", false},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.rawURL)
		if err != nil {
			t.Fatal(err)
		}
		r := &scriptFakeRunner{fn: func(c util.Command) (util.CommandOutput, error) {
			return util.CommandOutput{Stdout: []byte("SER00001 tcp:" + u.Port() + " tcp:" + u.Port() + "\n")}, nil
		}}
		err = RunAndroidStudioScript(AndroidStudioScriptOptions{Targets: []string{"aarch64"}}, AndroidStudioScriptDeps{
			DevURL:     u,
			Env:        env,
			CLIOptions: &taurimobile.CliOptions{Dev: true},
			EnsureInit: func(string, *app.App, string) error { return nil },
			ValidateLib: func(string) error {
				return nil
			},
			BuildTarget: func(cmandroid.Target, cm.Profile, taurimobile.CliOptions) error { return nil },
			ForwardDeps: ADBForwardDeps{
				Runner:     r,
				DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{dev1}, nil },
				Sleep:      func(time.Duration) {},
			},
		})
		if err != nil {
			t.Fatalf("%s unexpected err: %v", tc.rawURL, err)
		}
		forwarded := len(r.calls) > 0
		if forwarded != tc.wantForward {
			t.Errorf("%s forwarded=%v, want %v", tc.rawURL, forwarded, tc.wantForward)
		}
	}
}

// buildMinimalELFDynsym writes a tiny valid 64-bit little-endian ELF shared object
// containing the requested dynamic symbol name (pure Go, no external tools).
func buildMinimalELFDynsym(t *testing.T, symName string) string {
	t.Helper()
	var dynstr []byte
	dynstr = append(dynstr, 0)
	nameOff := uint32(len(dynstr))
	if symName != "" {
		dynstr = append(dynstr, []byte(symName)...)
		dynstr = append(dynstr, 0)
	}
	shstrtab := []byte("\x00.shstrtab\x00.dynstr\x00.dynsym\x00")
	// ELF64 header = 64 bytes
	// Sections: 0=NULL, 1=.shstrtab, 2=.dynstr, 3=.dynsym
	offShstr := uint64(64)
	offDynstr := offShstr + uint64(len(shstrtab))
	for offDynstr%8 != 0 {
		offDynstr++
	}
	offDynsym := offDynstr + uint64(len(dynstr))
	for offDynsym%8 != 0 {
		offDynsym++
	}
	// 2 Elf64_Sym entries (24 bytes each): NULL + sym
	symSize := uint64(2 * 24)
	offShdrs := offDynsym + symSize
	for offShdrs%8 != 0 {
		offShdrs++
	}
	total := int(offShdrs) + 4*64
	buf := make([]byte, total)
	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[4] = byte(elf.ELFCLASS64)
	buf[5] = byte(elf.ELFDATA2LSB)
	buf[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(buf[16:18], uint16(elf.ET_DYN))
	binary.LittleEndian.PutUint16(buf[18:20], uint16(elf.EM_AARCH64))
	binary.LittleEndian.PutUint32(buf[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint64(buf[40:48], offShdrs)
	binary.LittleEndian.PutUint16(buf[52:54], 64)
	binary.LittleEndian.PutUint16(buf[58:60], 64)
	binary.LittleEndian.PutUint16(buf[60:62], 4)
	binary.LittleEndian.PutUint16(buf[62:64], 1)

	copy(buf[offShstr:], shstrtab)
	copy(buf[offDynstr:], dynstr)
	if symName != "" {
		s1 := buf[offDynsym+24:]
		binary.LittleEndian.PutUint32(s1[0:4], nameOff)
		s1[4] = byte(elf.ST_INFO(elf.STB_GLOBAL, elf.STT_FUNC))
	}

	writeShdr := func(idx int, name uint32, typ elf.SectionType, off, size uint64, link, info uint32, entsize uint64) {
		p := buf[int(offShdrs)+idx*64:]
		binary.LittleEndian.PutUint32(p[0:4], name)
		binary.LittleEndian.PutUint32(p[4:8], uint32(typ))
		binary.LittleEndian.PutUint64(p[24:32], off)
		binary.LittleEndian.PutUint64(p[32:40], size)
		binary.LittleEndian.PutUint32(p[40:44], link)
		binary.LittleEndian.PutUint32(p[44:48], info)
		binary.LittleEndian.PutUint64(p[48:56], 8)
		binary.LittleEndian.PutUint64(p[56:64], entsize)
	}
	writeShdr(1, 1, elf.SHT_STRTAB, offShstr, uint64(len(shstrtab)), 0, 0, 0)
	writeShdr(2, 11, elf.SHT_STRTAB, offDynstr, uint64(len(dynstr)), 0, 0, 0)
	writeShdr(3, 19, elf.SHT_DYNSYM, offDynsym, symSize, 2, 1, 24)

	p := filepath.Join(t.TempDir(), "libtest.so")
	if err := os.WriteFile(p, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestValidateLib(t *testing.T) {
	if err := ValidateLib(filepath.Join(t.TempDir(), "missing.so")); err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing library error, got %v", err)
	}
	notELF := filepath.Join(t.TempDir(), "bad.so")
	if err := os.WriteFile(notELF, []byte("not an elf"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLib(notELF); err == nil || !strings.Contains(err.Error(), "failed to parse ELF") {
		t.Fatalf("expected ELF parse error, got %v", err)
	}
	missingSym := buildMinimalELFDynsym(t, "other_symbol")
	if err := ValidateLib(missingSym); err == nil || !strings.Contains(err.Error(), "does not include required runtime symbols") {
		t.Fatalf("expected missing symbol error, got %v", err)
	}
	validSym := buildMinimalELFDynsym(t, RequiredMobileRuntimeSymbol)
	if err := ValidateLib(validSym); err != nil {
		t.Fatalf("valid ELF rejected: %v", err)
	}
}

func TestStudioUsesReceivedContext(t *testing.T) {
	root := t.TempDir()
	h, err := taurimobile.WriteOptions(taurimobile.TargetAndroid, root, taurimobile.CliOptions{
		Dev: true, NoiseLevel: cm.NoiseLevelLoudAndProud, Args: []string{"--example"}, Features: []string{"feature"}, Config: []json.RawMessage{json.RawMessage(`{"build":{"devUrl":"http://192.0.2.3:1444"}}`)},
	}, []string{"TAURI_DEV_HOST=192.0.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	old, _ := url.Parse("http://localhost:1444")
	built, validated := 0, 0
	err = RunAndroidStudioScript(AndroidStudioScriptOptions{Targets: []string{"aarch64"}}, AndroidStudioScriptDeps{
		TauriDir: root, DevURL: old,
		BuildTarget: func(_ cmandroid.Target, p cm.Profile, o taurimobile.CliOptions) error {
			built++
			if p != cm.ProfileDebug || o.NoiseLevel != cm.NoiseLevelLoudAndProud || o.Vars["TAURI_DEV_HOST"] != "192.0.2.3" || len(o.Features) != 1 || len(o.Args) != 1 {
				t.Error("missing build context")
			}
			return nil
		},
		TargetLibPath: func(cmandroid.Target, cm.Profile) string { return "test.so" },
		ValidateLib:   func(string) error { validated++; return nil },
		ForwardDeps:   ADBForwardDeps{DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { t.Fatal("forwarded stale address"); return nil, nil }},
	})
	if err != nil || built != 1 || validated != 1 {
		t.Fatalf("build=%d validate=%d err=%v", built, validated, err)
	}
}

func TestReverseStreams(t *testing.T) {
	runner := &scriptFakeRunner{}
	env := testScriptEnv(t)
	if _, err := RunADBReverse(runner, env, "SER00001", "tcp:80", "tcp:80"); err != nil {
		t.Fatal(err)
	}
	if _, err := ADBReverseList(runner, env, "SER00001"); err != nil {
		t.Fatal(err)
	}
	if _, err := ADBReverseRemove(runner, env, "SER00001", "tcp:80"); err != nil {
		t.Fatal(err)
	}
	for i, c := range runner.calls {
		out, stderr := util.Capture, util.Capture
		if i == 0 {
			out, stderr = util.Duplicate, util.ParentStdout
		}
		if c.Stdin != util.Duplicate || c.Stdout != out || c.Stderr != stderr {
			t.Errorf("call %d streams %v/%v/%v", i, c.Stdin, c.Stdout, c.Stderr)
		}
	}
}

func TestParseAndroidStudioScriptArgsWithEnv(t *testing.T) {
	envOf := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	// Env vars supply target (key or triple), ABI fallback, and release when flags are omitted.
	opts, err := ParseAndroidStudioScriptArgsWithEnv(nil, envOf(map[string]string{
		"GOURI_ANDROID_TARGET":  "x86_64-linux-android",
		"GOURI_ANDROID_RELEASE": "true",
	}))
	if err != nil || len(opts.Targets) != 1 || opts.Targets[0] != "x86_64" || !opts.Release {
		t.Fatalf("env target+release: opts=%+v err=%v", opts, err)
	}
	opts, err = ParseAndroidStudioScriptArgsWithEnv(nil, envOf(map[string]string{
		"GOURI_ANDROID_ABI":     "x86_64",
		"GOURI_ANDROID_RELEASE": "false",
	}))
	if err != nil || len(opts.Targets) != 1 || opts.Targets[0] != "x86_64" || opts.Release {
		t.Fatalf("env abi+release: opts=%+v err=%v", opts, err)
	}
	// Explicit CLI flags override env vars, and -v/-vv after subcommand are accepted.
	opts, err = ParseAndroidStudioScriptArgsWithEnv([]string{"-vv", "--target", "aarch64"}, envOf(map[string]string{
		"GOURI_ANDROID_TARGET":  "x86_64",
		"GOURI_ANDROID_RELEASE": "false",
	}))
	if err != nil || len(opts.Targets) != 1 || opts.Targets[0] != "aarch64" || opts.Release {
		t.Fatalf("flags override env: opts=%+v err=%v", opts, err)
	}
	// Invalid GOURI_ANDROID_RELEASE fails clearly.
	if _, err := ParseAndroidStudioScriptArgsWithEnv(nil, envOf(map[string]string{"GOURI_ANDROID_RELEASE": "maybe"})); err == nil {
		t.Fatal("expected error for invalid GOURI_ANDROID_RELEASE")
	}
}
