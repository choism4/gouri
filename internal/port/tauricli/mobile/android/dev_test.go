// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package android

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmandroid "github.com/choism4/gouri/internal/port/cargomobile2/android"
	taurimobile "github.com/choism4/gouri/internal/port/tauricli/mobile"
)

func TestParseDevArgs(t *testing.T) {
	opts, err := ParseDevArgs([]string{
		"--host",
		"--release",
		"--force-ip-prompt",
		"--no-dev-server",
		"--exit-on-panic",
		"-f", "feat1,feat2",
		"-c", `{"a":1}`,
		"Pixel_8",
		"--",
		"--extra",
	}, func(k string) (string, bool) {
		switch k {
		case "TAURI_CLI_NO_DEV_SERVER_WAIT":
			return "1", true
		case "TAURI_CLI_PORT":
			return "1455", true
		case "TAURI_DEV_ROOT_CERTIFICATE_PATH":
			return "/cert.pem", true
		default:
			return "", false
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.Host.HasOuter || opts.Host.IP != nil {
		t.Fatalf("bare --host should mean <public network address>, got %s", opts.Host)
	}
	if !opts.ReleaseMode || !opts.ForceIPPrompt || !opts.NoDevServer || !opts.ExitOnPanic || !opts.NoDevServerWait {
		t.Fatalf("unexpected flags: %+v", opts)
	}
	if opts.Port == nil || *opts.Port != 1455 {
		t.Fatalf("port = %v", opts.Port)
	}
	if opts.RootCertificatePath == nil || *opts.RootCertificatePath != "/cert.pem" {
		t.Fatalf("cert = %v", opts.RootCertificatePath)
	}
	if opts.Device == nil || *opts.Device != "Pixel_8" || len(opts.Args) != 1 || opts.Args[0] != "--extra" {
		t.Fatalf("device/args = %v %v", opts.Device, opts.Args)
	}

	optsIP, err := ParseDevArgs([]string{"--host", "192.168.1.25"}, nil)
	if err != nil || !optsIP.Host.HasOuter || optsIP.Host.IP.String() != "192.168.1.25" {
		t.Fatalf("explicit --host = (%s, %v)", optsIP.Host, err)
	}
	optsNone, err := ParseDevArgs([]string{"--host=<none>"}, nil)
	if err != nil || optsNone.Host.HasOuter {
		t.Fatalf("<none> --host = (%s, %v)", optsNone.Host, err)
	}
	if _, err := ParseDevArgs([]string{"--host", "not-an-ip"}, nil); err == nil {
		t.Fatal("expected invalid --host error")
	}
}

func TestDevicePromptAndEmulatorLifecycle(t *testing.T) {
	env := testScriptEnv(t)
	devA := testConnectedDevice(t, "SER00001", "Pixel_8", "arm64-v8a")
	devB := testConnectedDevice(t, "SER00002", "Galaxy_S24", "x86_64")

	// 1. Single device selected directly.
	picked, err := ADBDevicePrompt(env, nil, DevicePromptDeps{
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{devA}, nil },
	})
	if err != nil || picked.SerialNo() != "SER00001" {
		t.Fatalf("single device = (%+v, %v)", picked, err)
	}

	// 2. Multiple devices prompt with exact title and labels.
	var gotTitle string
	var gotItems []string
	picked, err = ADBDevicePrompt(env, nil, DevicePromptDeps{
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{devA, devB}, nil },
		PromptList: func(title string, items []string, kind string, _ *int, label string) (int, error) {
			gotTitle = title
			gotItems = items
			if kind != "device" || label != "Device" {
				t.Fatalf("unexpected prompt metadata: kind=%q label=%q", kind, label)
			}
			return 1, nil
		},
	})
	if err != nil || picked.SerialNo() != "SER00002" || gotTitle != "Detected Android devices" || len(gotItems) != 2 {
		t.Fatalf("multi device = (%+v, %v) title=%q items=%v", picked, err, gotTitle, gotItems)
	}

	// 3. Fuzzy match and unmatched error.
	target := "gal"
	picked, err = ADBDevicePrompt(env, &target, DevicePromptDeps{
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{devA, devB}, nil },
	})
	if err != nil || picked.SerialNo() != "SER00002" {
		t.Fatalf("fuzzy match gal = (%+v, %v)", picked, err)
	}
	miss := "zzzz"
	if _, err := ADBDevicePrompt(env, &miss, DevicePromptDeps{
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{devA}, nil },
	}); err == nil || !strings.Contains(err.Error(), "Could not find an Android device matching zzzz") {
		t.Fatalf("unmatched err = %v", err)
	}

	// 4. Reverse tie-breaking picks earliest device on equal score.
	devA2 := testConnectedDevice(t, "SER00003", "Pixel_8", "arm64-v8a")
	tie := "Pixel_8"
	picked, err = ADBDevicePrompt(env, &tie, DevicePromptDeps{
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{devA, devA2}, nil },
	})
	if err != nil || picked.SerialNo() != "SER00001" {
		t.Fatalf("tie break should pick earliest SER00001, got %s err=%v", picked.SerialNo(), err)
	}

	// 5. No devices and no emulators.
	if _, err := DevicePrompt(env, nil, DevicePromptDeps{
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return nil, nil },
		AVDList:    func(*cmandroid.Env) ([]cmandroid.Emulator, error) { return nil, nil },
	}); err == nil || !strings.Contains(err.Error(), "No available Android Emulator detected") {
		t.Fatalf("no device/emulator err = %v", err)
	}

	// 6. Emulator not running: starts detached and waits until connected (after offline/gone polls).
	emu := cmandroid.NewEmulator("Pixel_8")
	var startCalled int
	var pollStep int
	var infos []string
	picked, err = DevicePrompt(env, nil, DevicePromptDeps{
		AVDList: func(*cmandroid.Env) ([]cmandroid.Emulator, error) { return []cmandroid.Emulator{emu}, nil },
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) {
			pollStep++
			if pollStep <= 6 {
				return nil, nil
			}
			return []cmandroid.Device{devA}, nil
		},
		StartDetached: func(*cmandroid.Env, cmandroid.Emulator) error { startCalled++; return nil },
		Sleep:         func(time.Duration) {},
		Info:          func(s string) { infos = append(infos, s) },
		MaxPollTries:  10,
	})
	if err != nil || startCalled != 1 || picked.SerialNo() != "SER00001" {
		t.Fatalf("emulator boot = (%+v, %v) start=%d", picked, err, startCalled)
	}
	sawHint := false
	for _, msg := range infos {
		if strings.Contains(msg, "maybe the emulator is unauthorized or offline") {
			sawHint = true
		}
	}
	if !sawHint {
		t.Fatalf("expected offline hint after 3 tries, infos=%v", infos)
	}

	// 7. RestartEmulator confirm declined returns exact message.
	err = RestartEmulator(env, "emulator-5554", emu, DevicePromptDeps{
		Confirm: func(prompt string, def bool) bool {
			if prompt != "Do you want to restart the emulator?" || !def {
				t.Fatalf("unexpected confirm: %q default=%v", prompt, def)
			}
			return false
		},
	})
	if err == nil || !strings.Contains(err.Error(), "Cannot connect to the emulator, please restart it manually") {
		t.Fatalf("declined restart err = %v", err)
	}

	// 8. RestartEmulator kills, waits for exit, retries full boot up to 3 times.
	killed := false
	fullBoots := 0
	exitChecks := 0
	err = RestartEmulator(env, "SER00001", emu, DevicePromptDeps{
		Confirm:      func(string, bool) bool { return true },
		KillEmulator: func(*cmandroid.Env, string) error { killed = true; return nil },
		DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) {
			exitChecks++
			if exitChecks == 1 {
				return []cmandroid.Device{devA}, nil
			}
			return nil, nil
		},
		StartDetachedFullBoot: func(*cmandroid.Env, cmandroid.Emulator) error {
			fullBoots++
			if fullBoots < 2 {
				return errors.New("busy")
			}
			return nil
		},
		Sleep:        func(time.Duration) {},
		MaxExitPolls: 5,
	})
	if err != nil || !killed || fullBoots != 2 {
		t.Fatalf("restart = err=%v killed=%v fullBoots=%d", err, killed, fullBoots)
	}
}

func TestDevNetworkHostAndURLReplacement(t *testing.T) {
	root := t.TempDir()
	cfg := testAndroidConfig(t, root)
	env := testScriptEnv(t)
	appDir := filepath.Join(cfg.ProjectDir(), "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "build.gradle.kts"), []byte("android {\n    buildTypes {\n        getByName(\"debug\") {\n            isDebuggable = true\n        }\n    }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(root, "root.pem")
	if err := os.WriteFile(certPath, []byte("CERT-DATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	physDev := testConnectedDevice(t, "ABC12345", "Phone", "arm64-v8a")
	devURL, _ := url.Parse("http://localhost:1420/app?x=1#y")
	ip := net.ParseIP("192.168.1.50")

	state, err := RunDevCommand(context.Background(), DevOptions{
		NoWatch:             true,
		Host:                taurimobile.DevHost{HasOuter: true, IP: ip},
		RootCertificatePath: &certPath,
	}, cm.NoiseLevelPolite, DevDeps{
		TauriDir:      root,
		Env:           env,
		Config:        cfg,
		TauriConfig:   &TauriConfig{},
		RawConfigJSON: []byte(`{}`),
		DevURL:        devURL,
		DeviceDeps: DevicePromptDeps{
			DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{physDev}, nil },
		},
		BuildTarget: func(cmandroid.Target, cm.Profile, map[string]string) error { return nil },
		StartApp: func(cmandroid.Device, *cmandroid.Config, *cmandroid.Env, cm.NoiseLevel, cm.Profile, cm.FilterLevel, bool, string, *string) (taurimobile.DevProcess, error) {
			return &fakeDevProcess{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if state.DevURL.String() != "http://192.168.1.50:1420/app?x=1#y" {
		t.Fatalf("replaced DevURL = %s", state.DevURL)
	}
	if state.ScopedEnv["TAURI_DEV_HOST"] != "192.168.1.50" || state.ScopedEnv["TRUNK_SERVE_ADDRESS"] != "192.168.1.50" {
		t.Fatalf("scoped env missing host vars: %+v", state.ScopedEnv)
	}
	if state.ScopedEnv["TAURI_DEV_ROOT_CERTIFICATE"] != "CERT-DATA" {
		t.Fatalf("missing root cert in scoped env")
	}
	if _, leaked := os.LookupEnv("TAURI_DEV_ROOT_CERTIFICATE"); leaked {
		t.Fatal("must not mutate global process env")
	}

	// Physical device without --host must still trigger network IP replacement.
	localURL, _ := url.Parse("http://localhost:1420")
	physState, err := RunDevCommand(context.Background(), DevOptions{
		NoWatch: true,
	}, cm.NoiseLevelPolite, DevDeps{
		TauriDir:      root,
		Env:           env,
		Config:        cfg,
		TauriConfig:   &TauriConfig{},
		RawConfigJSON: []byte(`{}`),
		DevURL:        localURL,
		DeviceDeps: DevicePromptDeps{
			DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{physDev}, nil },
		},
		LocalIPDeps: taurimobile.LocalIPDeps{
			DetectLocalIP: func() (net.IP, error) { return net.ParseIP("192.168.1.77"), nil },
		},
		BuildTarget: func(cmandroid.Target, cm.Profile, map[string]string) error { return nil },
		StartApp: func(cmandroid.Device, *cmandroid.Config, *cmandroid.Env, cm.NoiseLevel, cm.Profile, cm.FilterLevel, bool, string, *string) (taurimobile.DevProcess, error) {
			return &fakeDevProcess{}, nil
		},
	})
	if err != nil {
		t.Fatalf("physical device without --host: %v", err)
	}
	if physState.DevURL.String() != "http://192.168.1.77:1420" {
		t.Fatalf("physical device DevURL = %s, want http://192.168.1.77:1420", physState.DevURL)
	}
	if physState.ScopedEnv["TAURI_DEV_HOST"] != "192.168.1.77" {
		t.Fatalf("physical device TAURI_DEV_HOST = %q, want 192.168.1.77", physState.ScopedEnv["TAURI_DEV_HOST"])
	}

	// Emulator without --host keeps localhost unchanged.
	emuDev := testConnectedDevice(t, "emulator-5554", "Pixel_8", "arm64-v8a")
	emuURL, _ := url.Parse("http://localhost:1420")
	emuState, err := RunDevCommand(context.Background(), DevOptions{
		NoWatch: true,
	}, cm.NoiseLevelPolite, DevDeps{
		TauriDir:      root,
		Env:           env,
		Config:        cfg,
		TauriConfig:   &TauriConfig{},
		RawConfigJSON: []byte(`{}`),
		DevURL:        emuURL,
		DeviceDeps: DevicePromptDeps{
			DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{emuDev}, nil },
		},
		BuildTarget: func(cmandroid.Target, cm.Profile, map[string]string) error { return nil },
		StartApp: func(cmandroid.Device, *cmandroid.Config, *cmandroid.Env, cm.NoiseLevel, cm.Profile, cm.FilterLevel, bool, string, *string) (taurimobile.DevProcess, error) {
			return &fakeDevProcess{}, nil
		},
	})
	if err != nil {
		t.Fatalf("emulator without --host: %v", err)
	}
	if emuState.DevURL.String() != "http://localhost:1420" {
		t.Fatalf("emulator DevURL = %s, want http://localhost:1420", emuState.DevURL)
	}
	if _, ok := emuState.ScopedEnv["TAURI_DEV_HOST"]; ok {
		t.Fatalf("emulator without --host must not set TAURI_DEV_HOST, got %+v", emuState.ScopedEnv)
	}
}

func TestDevRebuildRulesAndRealChildInterruption(t *testing.T) {
	root := t.TempDir()
	cfg := testAndroidConfig(t, root)
	env := testScriptEnv(t)
	emuDev := testConnectedDevice(t, "emulator-5554", "Pixel_8", "arm64-v8a")

	// Prepare app/build.gradle.kts so SyncDebugApplicationIDSuffix succeeds.
	appDir := filepath.Join(cfg.ProjectDir(), "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gradle := "android {\n    buildTypes {\n        getByName(\"debug\") {\n            isDebuggable = true\n        }\n    }\n}\n"
	if err := os.WriteFile(filepath.Join(appDir, "build.gradle.kts"), []byte(gradle), 0o644); err != nil {
		t.Fatal(err)
	}

	// Verify ClassifyWatchPath rules.
	if ClassifyWatchPath("src/main.go") != WatchEventGoSource ||
		ClassifyWatchPath("go.mod") != WatchEventGoSource ||
		ClassifyWatchPath("tauri.conf.json") != WatchEventConfig ||
		ClassifyWatchPath("tauri.android.conf.json") != WatchEventConfig ||
		ClassifyWatchPath("gen/android/app/src/main/AndroidManifest.xml") != WatchEventManifest {
		t.Fatal("unexpected ClassifyWatchPath classification")
	}

	// Run with REAL small child processes and verify:
	// - Go change rebuilds and restarts (1 child at a time)
	// - Config change restarts child + options server without Go rebuild
	// - AndroidManifest.xml change triggers neither rebuild nor restart
	// - Cancellation kills active real child and removes cli-options-server.json
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var pids []int
	var running atomic.Int32
	var maxRunning atomic.Int32
	var beforeDevKilled atomic.Bool

	state, err := RunDevCommand(ctx, DevOptions{}, cm.NoiseLevelPolite, DevDeps{
		TauriDir:      root,
		Env:           env,
		Config:        cfg,
		TauriConfig:   &TauriConfig{},
		RawConfigJSON: []byte(`{"productName":"Demo"}`),
		DeviceDeps: DevicePromptDeps{
			DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{emuDev}, nil },
		},
		KillBeforeDevProcess: func() { beforeDevKilled.Store(true) },
		BuildTarget:          func(cmandroid.Target, cm.Profile, map[string]string) error { return nil },
		StartApp: func(cmandroid.Device, *cmandroid.Config, *cmandroid.Env, cm.NoiseLevel, cm.Profile, cm.FilterLevel, bool, string, *string) (taurimobile.DevProcess, error) {
			prog, execErr := os.Executable()
			if execErr != nil {
				panic(execErr)
			}
			args := []string{"-test.run=^TestDevSleepingChild$"}
			h, err := taurimobile.StartOSProcess(prog, args, root, nil, nil, nil)
			if err != nil {
				return nil, err
			}
			pids = append(pids, h.PID())
			cur := running.Add(1)
			for {
				prev := maxRunning.Load()
				if cur <= prev || maxRunning.CompareAndSwap(prev, cur) {
					break
				}
			}
			dc := taurimobile.NewDevChild(&trackingHandle{inner: h, onDone: func() { running.Add(-1) }})
			return dc, nil
		},
		Watch: func(wctx context.Context, req DevWatchRequest, send func(DevWatchBatch) error) error {
			if _, err := os.Stat(taurimobile.OptionsServerFile(taurimobile.TargetAndroid, root)); !os.IsNotExist(err) {
				t.Fatal("device launch retained its options server")
			}
			if req.Debounce != time.Second || req.Root != root {
				t.Fatal(req)
			}
			onEvent := func(path string, cfg *TauriConfig, raw []byte) error {
				return send(DevWatchBatch{Events: []DevWatchEvent{{Path: path}}, Config: cfg, Raw: raw})
			}
			// 1. Manifest change -> ignored.
			if err := onEvent("gen/android/app/src/main/AndroidManifest.xml", nil, nil); err != nil {
				return err
			}
			// 2. Config change -> restart without rebuild.
			if err := onEvent("tauri.conf.json", &TauriConfig{}, []byte(`{"productName":"Updated"}`)); err != nil {
				return err
			}
			// 3. Go file change -> rebuild + restart.
			if err := onEvent("main.go", nil, nil); err != nil {
				return err
			}
			// 4. Simulate interruption.
			cancel()
			<-wctx.Done()
			return wctx.Err()
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if state.Rebuilds != 2 || state.Restarts != 3 {
		t.Fatalf("Rebuilds=%d Restarts=%d, want 2/3 (initial+go rebuild; initial+config+go restart)", state.Rebuilds, state.Restarts)
	}
	if maxRunning.Load() != 1 || running.Load() != 0 {
		t.Fatalf("maxRunning=%d remaining=%d, want 1/0", maxRunning.Load(), running.Load())
	}
	if !beforeDevKilled.Load() {
		t.Fatal("expected KillBeforeDevProcess to be called on interruption")
	}
	// Options server file must be cleaned up.
	sf := taurimobile.OptionsServerFile(taurimobile.TargetAndroid, root)
	if _, err := os.Stat(sf); !os.IsNotExist(err) {
		t.Fatalf("expected options server file removed on exit, err=%v", err)
	}
	{
		for _, pid := range pids {
			if taurimobile.ProcessAlive(pid) {
				t.Fatalf("leaked child process pid %d still alive", pid)
			}
		}
	}
}

type trackingHandle struct {
	inner  taurimobile.ChildHandle
	onDone func()
	once   atomic.Bool
}

func (h *trackingHandle) Kill() error { return h.inner.Kill() }
func (h *trackingHandle) Wait() (int, error) {
	code, err := h.inner.Wait()
	if h.once.CompareAndSwap(false, true) && h.onDone != nil {
		h.onDone()
	}
	return code, err
}

func TestC4OracleRecordings(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "c4_oracle", "recordings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Fuzzy []struct {
			Query   string `json:"query"`
			Target  string `json:"target"`
			Matched bool   `json:"matched"`
			Score   int    `json:"score"`
		} `json:"fuzzy"`
		URLs []struct {
			URL           string  `json:"url"`
			IsLocalhost   bool    `json:"is_localhost"`
			IsForwardHost bool    `json:"is_forward_host"`
			PortOrDefault *uint16 `json:"port_or_default"`
			ReplacedV4    *string `json:"replaced_v4"`
			ReplacedV6    *string `json:"replaced_v6"`
		} `json:"urls"`
		ReverseList []struct {
			Output     string `json:"output"`
			Forward    string `json:"forward"`
			HasForward bool   `json:"has_forward"`
		} `json:"reverse_list"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	for _, tc := range rec.Fuzzy {
		score, ok := BestMatchScore(tc.Query, tc.Target)
		if ok != tc.Matched {
			t.Errorf("BestMatchScore(%q, %q) matched=%v, want %v (rust score=%d, go score=%d)", tc.Query, tc.Target, ok, tc.Matched, tc.Score, score)
		}
		if score != tc.Score {
			t.Errorf("BestMatchScore(%q, %q) score mismatch: go=%d rust=%d", tc.Query, tc.Target, score, tc.Score)
		}
	}
	for _, tc := range rec.URLs {
		u, err := url.Parse(tc.URL)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.URL, err)
		}
		if got := taurimobile.IsLocalhostURL(u); got != tc.IsLocalhost {
			t.Errorf("IsLocalhostURL(%s) = %v, want %v", tc.URL, got, tc.IsLocalhost)
		}
		if isFwd := isAndroidStudioForwardHost(u); isFwd != tc.IsForwardHost {
			t.Errorf("forwardHost(%s) = %v, want %v", tc.URL, isFwd, tc.IsForwardHost)
		}
		if tc.PortOrDefault != nil {
			p, ok := urlPortOrKnownDefault(u)
			if !ok || p != *tc.PortOrDefault {
				t.Errorf("port(%s) = (%d, %v), want %d", tc.URL, p, ok, *tc.PortOrDefault)
			}
		}
		normURL := func(s string) string {
			pu, err := url.Parse(s)
			if err != nil {
				return s
			}
			if pu.Path == "" {
				pu.Path = "/"
			}
			return pu.String()
		}
		if tc.ReplacedV4 != nil {
			c := *u
			if err := taurimobile.SetURLIPHost(&c, net.ParseIP("192.168.1.42")); err != nil || (c.String() != *tc.ReplacedV4 && normURL(c.String()) != *tc.ReplacedV4) {
				t.Errorf("SetURLIPHost v4(%s) = (%s, %v), want %s", tc.URL, c.String(), err, *tc.ReplacedV4)
			}
		}
		if tc.ReplacedV6 != nil {
			c := *u
			if err := taurimobile.SetURLIPHost(&c, net.ParseIP("fe80::2")); err != nil || (c.String() != *tc.ReplacedV6 && normURL(c.String()) != *tc.ReplacedV6) {
				t.Errorf("SetURLIPHost v6(%s) = (%s, %v), want %s", tc.URL, c.String(), err, *tc.ReplacedV6)
			}
		}
	}
	for _, tc := range rec.ReverseList {
		if got := ReverseListHasForward(tc.Output, tc.Forward); got != tc.HasForward {
			t.Errorf("ReverseListHasForward(%q, %q) = %v, want %v", tc.Output, tc.Forward, got, tc.HasForward)
		}
	}
}

func TestDevSleepingChild(t *testing.T) {
	if len(os.Args) == 2 && os.Args[1] == "-test.run=^TestDevSleepingChild$" {
		time.Sleep(30 * time.Second)
	}
}

// Exercise both configuration paths while the initial replacement is still
// waiting. Real child handles let the test count starts, waits and live PIDs.
func TestConcurrentChanges(t *testing.T) {
	for _, mode := range []string{"success", "failure", "interrupt"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			cfg := testAndroidConfig(t, root)
			dev := testConnectedDevice(t, "SER10001", "Pixel 8 Pro", "arm64-v8a")
			second := testConnectedDevice(t, "SER10002", "Pixel 8", "arm64-v8a")
			q := "8"
			child, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var waits, active, builds atomic.Int32
			var pids []int
			var mu sync.Mutex
			u, _ := url.Parse("http://localhost:1444/app?q=2")
			fail := errors.New("build stopped")
			state, err := RunDevCommand(ctx, DevOptions{Device: &q, Config: []string{`{"productName":"Test"}`}, AdditionalWatchFolders: []string{"more"}}, cm.NoiseLevelPolite, DevDeps{
				TauriDir: root, Env: testScriptEnv(t), Config: cfg, DevURL: u,
				DeviceDeps:  DevicePromptDeps{DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{dev, second}, nil }},
				LocalIPDeps: taurimobile.LocalIPDeps{DetectLocalIP: func() (net.IP, error) { return net.ParseIP("192.0.2.3"), nil }},
				ReloadConfig: func(v []string) (*TauriConfig, []byte, error) {
					if len(v) != 2 || !strings.Contains(v[1], "192.0.2.3:1444/app?q=2") {
						t.Errorf("reload %v", v)
					}
					return nil, nil, nil
				},
				BuildTarget: func(_ cmandroid.Target, p cm.Profile, _ map[string]string) error {
					if p != cm.ProfileDebug {
						t.Error("wrong profile")
					}
					if builds.Add(1) > 1 && mode == "failure" {
						return fail
					}
					return nil
				},
				StartApp: func(d cmandroid.Device, _ *cmandroid.Config, _ *cmandroid.Env, _ cm.NoiseLevel, _ cm.Profile, _ cm.FilterLevel, _ bool, _ string, _ *string) (taurimobile.DevProcess, error) {
					if d.SerialNo() != dev.SerialNo() {
						t.Error("tie chose wrong device")
					}
					opt, err := taurimobile.FetchOptions(taurimobile.TargetAndroid, root)
					if err != nil {
						return nil, err
					}
					if !opt.Dev || opt.TargetDevice == nil || opt.TargetDevice.ID != dev.SerialNo() || len(opt.Config) != 2 || !strings.Contains(string(opt.Config[1]), "192.0.2.3:1444") {
						t.Error("lost dev options")
					}
					h, err := taurimobile.StartOSProcess(child, []string{"-test.run=^TestDevSleepingChild$"}, root, nil, nil, nil)
					if err != nil {
						return nil, err
					}
					mu.Lock()
					pids = append(pids, h.PID())
					mu.Unlock()
					if active.Add(1) != 1 {
						t.Error("two children live")
					}
					return taurimobile.NewDevChild(&trackingHandle{inner: h, onDone: func() { active.Add(-1); waits.Add(1) }}), nil
				},
				Watch: func(_ context.Context, req DevWatchRequest, send func(DevWatchBatch) error) error {
					folders := req.Additional
					cb := func(path string, _ *TauriConfig, _ []byte) error {
						return send(DevWatchBatch{Events: []DevWatchEvent{{Path: path}}})
					}
					if len(folders) != 1 || folders[0] != "more" {
						t.Error("lost folders")
					}
					start := make(chan struct{})
					done := make(chan error, 24)
					for i := range 24 {
						go func() { <-start; done <- cb([]string{"tauri.conf.json", "tauri.android.conf.json"}[i%2], nil, nil) }()
					}
					close(start)
					var first error
					for range 24 {
						if e := <-done; e != nil && first == nil {
							first = e
						}
					}
					if first != nil {
						return first
					}
					if mode == "failure" {
						return cb("main.go", nil, nil)
					}
					if mode == "interrupt" {
						cancel()
						return ctx.Err()
					}
					return nil
				},
			})
			var want error
			if mode == "failure" {
				want = fail
			} else if mode == "interrupt" {
				want = context.Canceled
			}
			if !errors.Is(err, want) {
				t.Fatalf("got %v want %v", err, want)
			}
			live := 0
			for _, pid := range pids {
				if taurimobile.ProcessAlive(pid) {
					live++
				}
			}
			t.Logf("started=%d waited=%d live=%d", len(pids), waits.Load(), live)
			if state.Restarts != 25 || len(pids) != 25 || waits.Load() != 25 || active.Load() != 0 || live != 0 {
				t.Error("child accounting")
			}
			if _, err := os.Stat(taurimobile.OptionsServerFile(taurimobile.TargetAndroid, root)); !os.IsNotExist(err) {
				t.Error("options file survived")
			}
		})
	}
}

func TestDevCancellationBoundaries(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := RunDevCommand(ctx, DevOptions{}, cm.NoiseLevelPolite, DevDeps{
		DeviceDeps: DevicePromptDeps{DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) {
			t.Fatal("discovery after cancellation")
			return nil, nil
		}},
		BuildTarget: func(cmandroid.Target, cm.Profile, map[string]string) error {
			t.Fatal("build after cancellation")
			return nil
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	err = RunCommand(ctx, RunCommandOptions{}, cm.NoiseLevelPolite, RunCommandDeps{})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	err = RestartEmulator(nil, "emulator-5554", cmandroid.NewEmulator("demo"), DevicePromptDeps{
		Context: ctx, Confirm: func(string, bool) bool { return true }, KillEmulator: func(*cmandroid.Env, string) error { return nil },
		Sleep: func(d time.Duration) {
			if d != 2*time.Second {
				t.Errorf("boot delay %v", d)
			}
			cancel()
		},
		StartDetachedFullBoot: func(*cmandroid.Env, cmandroid.Emulator) error { t.Fatal("reboot after cancellation"); return nil },
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestDeviceScores(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "c4_oracle", "scores.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(rows) != 357 {
		t.Fatalf("got %d scores", len(rows))
	}
	for _, row := range rows {
		fields := strings.Split(strings.TrimSuffix(row, "\r"), "\t")
		if len(fields) != 3 {
			t.Fatalf("malformed score %q", row)
		}
		score, ok := BestMatchScore(fields[0], fields[1])
		got := "-"
		if ok {
			got = strconv.Itoa(score)
		}
		if got != fields[2] {
			t.Errorf("%q scored %s", row, got)
		}
	}
}

func TestEmulatorQuestion(t *testing.T) {
	_, err := EmulatorPrompt(nil, nil, DevicePromptDeps{
		AVDList: func(*cmandroid.Env) ([]cmandroid.Emulator, error) {
			return []cmandroid.Emulator{cmandroid.NewEmulator("a"), cmandroid.NewEmulator("b")}, nil
		},
		PromptList: func(title string, _ []string, kind string, index *int, label string) (int, error) {
			if title != "Detected Android emulators" || kind != "emulator" || index != nil || label != "Emulator" {
				t.Error("incorrect emulator question")
			}
			return 0, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDevStudioOwnsOptionsUntilCanceled(t *testing.T) {
	for _, open := range []bool{true, false} {
		root := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		opened := make(chan struct{})
		done := make(chan error, 1)
		const marker = "syntheticMarker448"
		var diagnostic string
		deps := DevDeps{
			TauriDir: root, Environ: []string{"TAURI_SIGNING_PRIVATE_KEY_PASSWORD=" + marker},
			DeviceDeps: DevicePromptDeps{
				DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return nil, nil },
				AVDList: func(*cmandroid.Env) ([]cmandroid.Emulator, error) {
					return []cmandroid.Emulator{cmandroid.NewEmulator("Example")}, nil
				},
				StartDetached: func(*cmandroid.Env, cmandroid.Emulator) error { return errors.New("launch " + marker) },
			},
			Error:             func(s string) { diagnostic = s },
			ManifestFeatures:  map[string][]string{"default": {"a", "tauri/custom-protocol", "b"}, "b": {"tauri/custom-protocol"}},
			OpenAndroidStudio: func(*cmandroid.Config, *cmandroid.Env) error { close(opened); return nil },
			Watch: func(context.Context, DevWatchRequest, func(DevWatchBatch) error) error {
				return errors.New("Studio must not start a watcher")
			},
		}
		go func() {
			_, err := RunDevCommand(ctx, DevOptions{Open: open, NoWatch: open, Args: []string{"--example", "--", "runArg"}, Features: []string{"user"}}, cm.NoiseLevelPolite, deps)
			done <- err
		}()
		select {
		case <-opened:
		case err := <-done:
			cancel()
			t.Fatalf("early return %v", err)
		case <-ctx.Done():
			cancel()
			t.Fatal("no opener")
		}
		got, err := taurimobile.FetchOptions(taurimobile.TargetAndroid, root)
		cancel()
		if e := <-done; !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
		if err != nil || strings.Join(got.Args, " ") != "--example --lib --no-default-features" || strings.Join(got.Features, " ") != "user a" {
			t.Fatalf("wire options %v %v: %v", got.Args, got.Features, err)
		}
		if !open && (!strings.Contains(diagnostic, "launch <redacted>") || strings.Contains(diagnostic, marker)) {
			t.Fatal("prompt error not redacted")
		}
		if _, err := os.Stat(taurimobile.OptionsServerFile(taurimobile.TargetAndroid, root)); !os.IsNotExist(err) {
			t.Fatal("Studio options survived cancellation")
		}
	}
	args, features := mobileDevOptions(DevOptions{Args: []string{"--lib", "--no-default-features"}}, map[string][]string{"default": {"a"}})
	if len(args) != 2 || len(features) != 0 {
		t.Fatal(args, features)
	}
}

func TestDevWatchBatch(t *testing.T) {
	root := t.TempDir()
	for file, body := range map[string]string{".taurignore": "ignored/\n", "custom.ignore": "custom.go\n"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dev := testConnectedDevice(t, "emulator-5554", "Pixel", "arm64-v8a")
	reloads := 0
	state, err := RunDevCommand(context.Background(), DevOptions{}, cm.NoiseLevelPolite, DevDeps{
		TauriDir: root, Config: testAndroidConfig(t, root), Env: testScriptEnv(t), Environ: []string{"TAURI_CLI_WATCHER_IGNORE_FILENAME=custom.ignore"},
		DeviceDeps:   DevicePromptDeps{DeviceList: func(*cmandroid.Env) ([]cmandroid.Device, error) { return []cmandroid.Device{dev}, nil }},
		ReloadConfig: func([]string) (*TauriConfig, []byte, error) { reloads++; return nil, nil, nil },
		BuildTarget:  func(cmandroid.Target, cm.Profile, map[string]string) error { return nil },
		StartApp: func(cmandroid.Device, *cmandroid.Config, *cmandroid.Env, cm.NoiseLevel, cm.Profile, cm.FilterLevel, bool, string, *string) (taurimobile.DevProcess, error) {
			return &fakeDevProcess{}, nil
		},
		Watch: func(_ context.Context, req DevWatchRequest, send func(DevWatchBatch) error) error {
			if req.Debounce != time.Second || req.IgnoreFilename != "custom.ignore" {
				t.Fatal(req)
			}
			for _, name := range []string{"tauri.conf.json5", "tauri.android.conf.json5", "Tauri.toml", "Tauri.android.toml"} {
				if ClassifyWatchPath(name) != WatchEventConfig {
					t.Fatal(name)
				}
			}
			if err := send(DevWatchBatch{Events: []DevWatchEvent{{Path: "main.go", Access: true}, {Path: "gen/android/main.go"}, {Path: "ignored/test.go"}, {Path: "custom.go"}}}); err != nil {
				return err
			}
			return send(DevWatchBatch{Events: []DevWatchEvent{{Path: "main.go"}, {Path: "main.go"}, {Path: "Tauri.android.toml"}}})
		},
	})
	if err != nil || state.Rebuilds != 2 || state.Restarts != 2 || reloads != 1 {
		t.Fatalf("%+v reload=%d: %v", state, reloads, err)
	}
}

func TestDevSigningAndSetupBoundaries(t *testing.T) {
	const marker = "artificialSigningValue004"
	env := []string{"TAURI_SIGNING_PRIVATE_KEY_PASSWORD=" + marker}
	version := "1.0.0-" + marker
	root := t.TempDir()
	cfg := testAndroidConfig(t, root)
	for _, field := range []string{"args", "features", "version", "overlay", "vars"} {
		opts := DevOptions{Open: true}
		deps := DevDeps{Environ: env, TauriDir: root, Config: cfg, SetupDev: func(*RootDevOptions, *TauriConfig, map[string]string) error {
			if field != "vars" {
				t.Fatal("unsafe setup", field)
			}
			return nil
		}, BuildTarget: func(cmandroid.Target, cm.Profile, map[string]string) error { t.Fatal("unsafe build"); return nil }}
		switch field {
		case "args":
			opts.Args = []string{marker}
		case "features":
			opts.Features = []string{marker}
		case "version":
			deps.TauriConfig = &TauriConfig{Version: &version}
		case "overlay":
			opts.Config = []string{`{"name":"\u0061rtificialSigningValue004"}`}
		case "vars":
			deps.Environ = append(env, "WRY_PUBLIC="+marker)
		}
		_, err := RunDevCommand(context.Background(), opts, cm.NoiseLevelPolite, deps)
		if err == nil || strings.Contains(err.Error(), marker) {
			t.Fatalf("unprotected %s", field)
		}
	}
	if _, err := os.Stat(filepath.Join(cfg.ProjectDir(), "app", "tauri.properties")); !os.IsNotExist(err) {
		t.Fatal("unexpected properties")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := RunDevCommand(ctx, DevOptions{Open: true}, cm.NoiseLevelPolite, DevDeps{SetupDev: func(*RootDevOptions, *TauriConfig, map[string]string) error { cancel(); return nil }, AcquireLock: func(string) (func(), error) { t.Fatal("lock after cancellation"); return nil, nil }})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	err = RunAndroidStudioScript(AndroidStudioScriptOptions{Targets: []string{"aarch64"}}, AndroidStudioScriptDeps{Environ: env, CLIOptions: &taurimobile.CliOptions{}, BuildTarget: func(cmandroid.Target, cm.Profile, taurimobile.CliOptions) error {
		return errors.Join(context.Canceled, errors.New(marker))
	}})
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), marker) {
		t.Fatal("lost cancellation or exposed diagnostic")
	}
}
