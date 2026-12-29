package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

// initTestApp scaffolds a buildable app with `gouri init` and applies patch to its config.
func initTestApp(t *testing.T, patch map[string]any) string {
	t.Helper()
	repoRoot := repoRootDir(t)
	projectDir := filepath.Join(t.TempDir(), "hook-app")
	var out, errb bytes.Buffer
	if err := dispatch([]string{"init", "hook-app", "--dir", projectDir, "--gouri-replace", repoRoot, "--json"}, &out, &errb); err != nil {
		t.Fatalf("gouri init failed: %v\n%s", err, errb.String())
	}
	if patch != nil {
		cfgPath := filepath.Join(projectDir, core.ConfigFileName)
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		patchBytes, _ := json.Marshal(patch)
		merged, err := core.MergeConfigJSON(raw, patchBytes)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfgPath, merged, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return projectDir
}

// envDumpScript writes the Tauri hook env vars and working directory to a file.
func envDumpScript(outFile string) string {
	if runtime.GOOS == "windows" {
		return `echo %TAURI_ENV_PLATFORM%^|%TAURI_ENV_ARCH%^|%TAURI_ENV_FAMILY%^|%TAURI_ENV_TARGET_TRIPLE%^|%TAURI_ENV_DEBUG%^|%CD%> "` + outFile + `"`
	}
	return `printf '%s|%s|%s|%s|%s|%s' "$TAURI_ENV_PLATFORM" "$TAURI_ENV_ARCH" "$TAURI_ENV_FAMILY" "$TAURI_ENV_TARGET_TRIPLE" "${TAURI_ENV_DEBUG:-}" "$(pwd -P)" > "` + outFile + `"`
}

func TestBuildRunsBeforeBuildCommandBeforeSyncingFrontendDist(t *testing.T) {
	t.Setenv("GOOS", "")
	webDir := filepath.Join(t.TempDir(), "web")
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(webDir, "hook-env.txt")
	// The hook produces the frontend: frontendDist does not exist until it runs.
	script := envDumpScript(envFile) + " && mkdir dist && echo built-by-hook > dist/index.html"
	if runtime.GOOS == "windows" {
		script = envDumpScript(envFile) + " && mkdir dist && echo built-by-hook> dist\\index.html"
	}
	projectDir := initTestApp(t, map[string]any{
		"build": map[string]any{
			"frontendDist":       filepath.ToSlash(filepath.Join(webDir, "dist")),
			"beforeBuildCommand": map[string]any{"script": script, "cwd": filepath.ToSlash(webDir)},
		},
	})
	var out, errb bytes.Buffer
	if err := dispatch([]string{"build", "--dir", projectDir, "--out", filepath.Join(t.TempDir(), "out"), "--json"}, &out, &errb); err != nil {
		t.Fatalf("gouri build failed: %v\n%s", err, errb.String())
	}
	var report BuildReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("--json stdout must stay machine-readable with a hook: %v\n%s", err, out.String())
	}
	index, err := os.ReadFile(filepath.Join(projectDir, "dist", "index.html"))
	if err != nil || !strings.Contains(string(index), "built-by-hook") {
		t.Fatalf("frontendDist produced by beforeBuildCommand was not synced: %q, %v", index, err)
	}
	envDump, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("hook did not run: %v", err)
	}
	fields := strings.Split(strings.TrimSpace(string(envDump)), "|")
	triple, _ := goTargetTriple(runtime.GOOS, runtime.GOARCH)
	if len(fields) != 6 || fields[3] != triple || fields[0] != strings.Split(triple, "-")[2] {
		t.Fatalf("hook env = %q, want TAURI_ENV_* for %s", envDump, triple)
	}
	if fields[4] != "" && !strings.Contains(fields[4], "%") {
		t.Fatalf("TAURI_ENV_DEBUG must be unset for gouri build, got %q", fields[4])
	}
	wantCwd, _ := filepath.EvalSymlinks(webDir)
	if gotCwd, _ := filepath.EvalSymlinks(strings.TrimSpace(fields[5])); !strings.EqualFold(gotCwd, wantCwd) {
		t.Fatalf("hook cwd = %q, want %q", fields[5], wantCwd)
	}
}

func TestBuildFailsWhenBeforeBuildCommandFails(t *testing.T) {
	projectDir := initTestApp(t, map[string]any{"build": map[string]any{"beforeBuildCommand": "exit 3"}})
	var out, errb bytes.Buffer
	err := dispatch([]string{"build", "--dir", projectDir, "--out", filepath.Join(t.TempDir(), "out")}, &out, &errb)
	if err == nil || !strings.Contains(err.Error(), "beforeBuildCommand `exit 3` failed with exit code 3") {
		t.Fatalf("expected beforeBuildCommand failure, got %v", err)
	}
}

func TestBuildRejectsMissingFrontendDistAndPlaceholderIdentifier(t *testing.T) {
	projectDir := initTestApp(t, map[string]any{"build": map[string]any{"frontendDist": "../not-built"}})
	var out, errb bytes.Buffer
	err := dispatch([]string{"build", "--dir", projectDir, "--out", filepath.Join(t.TempDir(), "out")}, &out, &errb)
	if err == nil || !strings.Contains(err.Error(), "unable to find your web assets") {
		t.Fatalf("expected a missing-frontendDist error, got %v", err)
	}

	projectDir = initTestApp(t, map[string]any{"identifier": "com.tauri.dev"})
	err = dispatch([]string{"build", "--dir", projectDir, "--out", filepath.Join(t.TempDir(), "out")}, &out, &errb)
	if err == nil || !strings.Contains(err.Error(), "com.tauri.dev") {
		t.Fatalf("expected the placeholder identifier to be rejected, got %v", err)
	}
}

func TestSyncFrontendAssetsProductionURL(t *testing.T) {
	app := t.TempDir()
	b := core.BuildConfig{FrontendDist: "https://example.org/app/"}
	synced, src, err := syncFrontendAssets(app, b, true)
	if err != nil || synced || src != "" {
		t.Fatalf("staged a remote URL: %t %q %v", synced, src, err)
	}
	if entries, err := os.ReadDir(app); err != nil || len(entries) != 0 {
		t.Errorf("unexpected staged files: %v, %v", entries, err)
	}
}

func TestSyncFrontendAssetsFileListAndIsolation(t *testing.T) {
	appDir := t.TempDir()
	web := filepath.Join(t.TempDir(), "web")
	for name, body := range map[string]string{"index.html": "<p>i</p>", "sub/app.js": "1"} {
		p := filepath.Join(web, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	synced, _, err := syncFrontendAssets(appDir, core.BuildConfig{FrontendDistFiles: []string{filepath.Join(web, "index.html"), filepath.Join(web, "sub", "app.js")}}, true)
	if err != nil || !synced {
		t.Fatalf("file-list sync failed: %v", err)
	}
	for _, name := range []string{"index.html", "app.js"} {
		if _, err := os.Stat(filepath.Join(appDir, "dist", name)); err != nil {
			t.Fatalf("dist/%s missing (files are served by file name): %v", name, err)
		}
	}
	if _, _, err := syncFrontendAssets(appDir, core.BuildConfig{FrontendDistFiles: []string{filepath.Join(web, "missing.html")}}, true); err == nil {
		t.Fatal("a missing frontendDist file must fail")
	}

	if err := os.MkdirAll(filepath.Join(web, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := syncFrontendAssets(appDir, core.BuildConfig{FrontendDist: web}, true); err == nil || !strings.Contains(err.Error(), "node_modules") {
		t.Fatalf("frontendDist containing node_modules must be rejected, got %v", err)
	}
	if _, _, err := syncFrontendAssets(appDir, core.BuildConfig{FrontendDist: filepath.Join(web, "nope")}, false); err != nil {
		t.Fatalf("missing frontendDist must be tolerated while a dev server serves the frontend: %v", err)
	}
}

func TestBuildConfigOverrideReachesEmbeddedConfig(t *testing.T) {
	t.Setenv("GOOS", "")
	projectDir := initTestApp(t, nil)
	var out, errb bytes.Buffer
	outDir := filepath.Join(t.TempDir(), "out")
	if err := dispatch([]string{"build", "--dir", projectDir, "--out", outDir, "--config", `{"version":"9.8.7"}`, "--json"}, &out, &errb); err != nil {
		t.Fatalf("gouri build --config failed: %v\n%s", err, errb.String())
	}
	var report BuildReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Version != "9.8.7" {
		t.Fatalf("build report version = %q, want the --config override", report.Version)
	}
	if _, err := os.Stat(filepath.Join(projectDir, core.CLIOverrideConfigFileName)); !os.IsNotExist(err) {
		t.Fatalf("%s must be removed after the build, stat err = %v", core.CLIOverrideConfigFileName, err)
	}
	bin, err := os.ReadFile(report.BinaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(bin, []byte(`{"version":"9.8.7"}`)) {
		t.Fatal("the --config override patch was not embedded into the binary")
	}

	// An app that embeds only gouri.conf.json would silently ignore overrides at runtime.
	mainPath := filepath.Join(projectDir, "main.go")
	src, _ := os.ReadFile(mainPath)
	legacy := strings.Replace(string(src), "//go:embed gouri*.conf.json", "//go:embed gouri.conf.json", 1)
	if err := os.WriteFile(mainPath, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	err = dispatch([]string{"build", "--dir", projectDir, "--out", outDir, "--config", `{"version":"9.8.7"}`}, &out, &errb)
	if err == nil || !strings.Contains(err.Error(), "would not reach the running app") {
		t.Fatalf("expected an error for overrides the runtime cannot see, got %v", err)
	}
}

func TestWaitForDevServer(t *testing.T) {
	prevAttempts, prevInterval := devServerWaitAttempts, devServerWaitInterval
	devServerWaitAttempts, devServerWaitInterval = 50, 20*time.Millisecond
	defer func() { devServerWaitAttempts, devServerWaitInterval = prevAttempts, prevInterval }()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	go func() {
		time.Sleep(150 * time.Millisecond)
		late, err := net.Listen("tcp", addr)
		if err == nil {
			defer late.Close()
			time.Sleep(2 * time.Second)
		}
	}()
	var out bytes.Buffer
	if err := waitForDevServer(context.Background(), "http://"+addr+"/", nil, &out); err != nil {
		t.Fatalf("waitForDevServer: %v", err)
	}

	devServerWaitAttempts = 3
	if err := waitForDevServer(context.Background(), "http://127.0.0.1:1/", nil, &out); err == nil || !strings.Contains(err.Error(), "could not connect") {
		t.Fatalf("expected a timeout error, got %v", err)
	}
	if err := waitForDevServer(context.Background(), "ftp://127.0.0.1/", nil, &out); err == nil {
		t.Fatal("expected a missing-port error for an unknown scheme")
	}
}

func TestStartDevFrontendRunsBackgroundHookAndStopsIt(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	marker := filepath.Join(t.TempDir(), "started.txt")
	script := envDumpScript(marker) + " && sleep 60"
	if runtime.GOOS == "windows" {
		script = envDumpScript(marker) + " && ping -n 60 127.0.0.1 >NUL"
	}
	projectDir := initTestApp(t, map[string]any{"build": map[string]any{
		"devUrl":           "http://" + ln.Addr().String(),
		"beforeDevCommand": script,
	}})
	var out, errb bytes.Buffer
	session, err := startDevFrontend(context.Background(), devProject{dir: projectDir}, "", false, true, &out, &errb)
	if err != nil {
		t.Fatalf("startDevFrontend: %v\n%s", err, errb.String())
	}
	if session.devURL != "http://"+ln.Addr().String() || session.hook == nil {
		t.Fatalf("session = %+v", session)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if data, err := os.ReadFile(marker); err == nil && strings.Contains(string(data), "true") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("beforeDevCommand did not run with TAURI_ENV_DEBUG=true")
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopped := make(chan struct{})
	go func() { session.stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("stopping the beforeDevCommand process tree hung")
	}
	if session.hook.exitedWithError() != nil {
		t.Fatal("a hook stopped by gouri dev must not be reported as a failure")
	}

	// A hook that dies before the dev server comes up fails fast instead of waiting 180 s.
	projectDir = initTestApp(t, map[string]any{"build": map[string]any{
		"devUrl":           "http://127.0.0.1:1",
		"beforeDevCommand": "exit 7",
	}})
	if _, err := startDevFrontend(context.Background(), devProject{dir: projectDir}, "", false, true, &out, &errb); err == nil || !strings.Contains(err.Error(), "non-zero") {
		t.Fatalf("expected the failed beforeDevCommand to be reported, got %v", err)
	}

	// --smoke-test without --dev-url verifies embedded assets and must not start the hook.
	session, err = startDevFrontend(context.Background(), devProject{dir: projectDir}, "", true, true, &out, &errb)
	if err != nil || session.hook != nil || session.devURL != "" {
		t.Fatalf("smoke session = %+v, %v", session, err)
	}
}

// Ctrl-C while gouri dev waits for the dev server must stop the beforeDevCommand process
// tree, which runs in its own process group and would otherwise be orphaned.
func TestStartDevFrontendInterruptStopsBackgroundHook(t *testing.T) {
	dir := t.TempDir()
	childPID := filepath.Join(dir, "child.pid")
	script := "sleep 313 & echo $! > " + shellQuoteForTest(childPID) + "; wait"
	if runtime.GOOS == "windows" {
		script = "echo started> " + childPID + " && ping -n 300 127.0.0.1 >NUL"
	}
	projectDir := initTestApp(t, map[string]any{"build": map[string]any{
		"devUrl":           "http://127.0.0.1:1",
		"beforeDevCommand": script,
	}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if data, err := os.ReadFile(childPID); err == nil && len(bytes.TrimSpace(data)) > 0 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
	}()
	var out, errb bytes.Buffer
	start := time.Now()
	_, err := startDevFrontend(ctx, devProject{dir: projectDir}, "", false, true, &out, &errb)
	if err == nil || !strings.Contains(err.Error(), "interrupted") {
		t.Fatalf("expected an interrupted error, got %v", err)
	}
	if time.Since(start) > 20*time.Second {
		t.Fatalf("interrupt took %s", time.Since(start))
	}
	if runtime.GOOS == "windows" {
		return
	}
	data, err := os.ReadFile(childPID)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for processAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("the dev server process %d survived the interrupt", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Interrupting a blocking hook stops its children too, not just the shell. On Unix the
// grandchild's pid is checked; on Windows a surviving child keeps the hook's working
// directory busy, so t.TempDir cleanup fails.
func TestRunBlockingHookInterrupt(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	script := "sleep 30 & echo $! > " + shellQuoteForTest(pidFile) + "; wait"
	if runtime.GOOS == "windows" {
		script = "ping -n 30 127.0.0.1 >NUL"
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		// Cancel once the child is running (Unix) or after a short delay (Windows).
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(pidFile); err == nil || runtime.GOOS == "windows" {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	var out bytes.Buffer
	err := (buildInputs{}).runBlockingHook(ctx, "beforeBuildCommand", dir, &core.HookCommand{Script: script}, false, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "interrupted") {
		t.Fatalf("expected an interrupted error, got %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("interrupting the hook took %s", time.Since(start))
	}
	if runtime.GOOS == "windows" {
		return
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the hook did not start its child: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && processAlive(pid); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(pid) {
		_ = syscallKill(pid)
		t.Fatalf("the hook's child %d survived the interrupt", pid)
	}
}

func shellQuoteForTest(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func TestGoTargetTriple(t *testing.T) {
	cases := map[[2]string]string{
		{"darwin", "arm64"}:  "aarch64-apple-darwin",
		{"darwin", "amd64"}:  "x86_64-apple-darwin",
		{"windows", "amd64"}: "x86_64-pc-windows-msvc",
		{"windows", "arm64"}: "aarch64-pc-windows-msvc",
		{"linux", "amd64"}:   "x86_64-unknown-linux-gnu",
		{"linux", "arm64"}:   "aarch64-unknown-linux-gnu",
		{"linux", "arm"}:     "armv7-unknown-linux-gnueabihf",
	}
	for in, want := range cases {
		if got, err := goTargetTriple(in[0], in[1]); err != nil || got != want {
			t.Errorf("goTargetTriple(%v) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := goTargetTriple("plan9", "amd64"); err == nil {
		t.Error("expected an error for an unsupported target")
	}
}

func TestDevWatchesPlatformConfigOverlays(t *testing.T) {
	for _, name := range []string{"gouri.conf.json", "gouri.macos.conf.json", "gouri.windows.conf.json"} {
		if !isWatchedFile(filepath.Join("app", name)) {
			t.Errorf("%s must trigger a dev rebuild", name)
		}
	}
	if isWatchedFile(filepath.Join("app", core.CLIOverrideConfigFileName)) {
		t.Errorf("%s is written by gouri during builds and must not trigger a rebuild", core.CLIOverrideConfigFileName)
	}
}

// A hook that gouri waits for reads the input of gouri. sort needs all of it.
func TestRunBlockingHookHasTheInputOfGouri(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	stdin := os.Stdin
	os.Stdin = read
	defer func() { os.Stdin = stdin }()
	_, _ = write.WriteString("an answer\n")
	_ = write.Close()
	var out bytes.Buffer
	if err := (buildInputs{}).runBlockingHook(context.Background(), "beforeBuildCommand", t.TempDir(), &core.HookCommand{Script: "sort"}, false, &out, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "an answer") {
		t.Errorf("output %q", out.String())
	}
}

// A watcher ends with its input, so that of a background hook stays open.
func TestBackgroundHookHasAnOpenInput(t *testing.T) {
	var out bytes.Buffer
	hook, err := (buildInputs{}).startBackgroundHook(t.TempDir(), &core.HookCommand{Script: "sort"}, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	defer hook.stop()
	select {
	case <-hook.process.Done():
		t.Error("the hook has ended")
	case <-time.After(time.Second):
	}
}

// A child that ignores SIGTERM and keeps the stdout pipe open must still be killed by
// stop() via SIGKILL to the whole process group, without hanging Wait().
func TestBackgroundHookStopKillsSIGTERMResistantChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX SIGTERM trap test")
	}
	childPID := filepath.Join(t.TempDir(), "child.pid")
	script := `trap '' TERM; sleep 60 & echo $! > ` + shellQuoteForTest(childPID) + `; wait`
	var out, errb bytes.Buffer
	hook, err := (buildInputs{}).startBackgroundHook(t.TempDir(), &core.HookCommand{Script: script}, &out, &errb)
	if err != nil {
		t.Fatalf("startBackgroundHook: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var pid int
	for {
		if data, err := os.ReadFile(childPID); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && n > 0 {
				pid = n
				break
			}
		}
		if time.Now().After(deadline) {
			hook.stop()
			t.Fatal("child process did not write its PID")
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer func() {
		if processAlive(pid) {
			_ = syscallKill(pid)
		}
	}()
	stopped := make(chan struct{})
	go func() { hook.stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(8 * time.Second):
		t.Fatal("stopping a SIGTERM-resistant background hook hung")
	}
	waitDead := time.Now().Add(2 * time.Second)
	for processAlive(pid) {
		if time.Now().After(waitDead) {
			t.Fatalf("SIGTERM-resistant child %d survived stop()", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := hook.exitedWithError(); err != nil {
		t.Fatalf("stopped hook reported an error: %v", err)
	}
}

func TestBeforeBundleCommandRunsAfterCompilationAndBeforeResourceCopy(t *testing.T) {
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	dir := pageApp(t, "page")
	if err := os.Mkdir(filepath.Join(dir, "pack"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := map[string]any{
		"productName": "Viewer", "mainBinaryName": "viewer", "version": "1.0.0", "identifier": "org.example.viewer",
		"bundle": map[string]any{"active": true, "targets": []string{"deb", "rpm"}, "resources": []string{"pack/resource.txt"}, "license": "MIT"},
	}
	script := "test -f ../out/Viewer/viewer && echo packed >> resource.txt"
	if runtime.GOOS == "windows" {
		script = `if exist ..\out\Viewer\viewer (echo packed>>resource.txt) else (exit /b 2)`
	}
	write := func(cmd string) {
		cfg["build"] = map[string]any{"frontendDist": "dist", "beforeBundleCommand": map[string]any{"cwd": "pack", "script": cmd}}
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		writeFiles(t, dir, map[string]string{core.ConfigFileName: string(data)})
	}
	write(script)
	var out, log bytes.Buffer
	args := []string{"build", "--dir", dir, "--out", filepath.Join(dir, "out"), "--no-sign", "--json"}
	if err := dispatch(args, &out, &log); err != nil {
		t.Fatalf("bundle: %v\n%s", err, log.String())
	}
	var result BuildReport
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || len(result.Installers) != 2 {
		t.Fatalf("build result: %v %s", err, out.String())
	}
	if data := strings.TrimSpace(string(mustRead(t, filepath.Join(dir, "pack", "resource.txt")))); data != "packed" {
		t.Fatalf("hook executions: %q", data)
	}
	write("exit 7")
	if err := dispatch(append(args, "--no-bundle"), &out, &log); err != nil {
		t.Fatalf("no-bundle: %v", err)
	}
	if err := dispatch(args, &out, &log); err == nil || !strings.Contains(err.Error(), "beforeBundleCommand") {
		t.Errorf("missing hook failure: %v", err)
	}
}
