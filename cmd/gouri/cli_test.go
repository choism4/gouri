package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/migrate"
)

func repoRootDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd() error: %v", err)
	}
	root := filepath.Clean(filepath.Join(wd, "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("expected go.mod at repo root %q: %v", root, err)
	}
	return root
}

func TestCLIDispatchHelpAndMigrateRegistered(t *testing.T) {
	if _, ok := subcommands["migrate"]; !ok {
		t.Fatal("expected migrate subcommand to remain registered")
	}

	var out, errOut bytes.Buffer
	if err := dispatch([]string{"--help"}, &out, &errOut); err != nil {
		t.Fatalf("dispatch(--help) error: %v", err)
	}
	for _, want := range []string{"migrate", "init", "dev", "build", "skill", "version"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help output missing %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	errOut.Reset()
	if err := dispatch([]string{"unknown-cmd"}, &out, &errOut); err == nil {
		t.Fatal("expected error for unknown subcommand")
	} else {
		var ec interface{ ExitCode() int }
		if !errors.As(err, &ec) || ec.ExitCode() != 2 {
			t.Fatalf("unknown subcommand err = %v, want ExitCode() = 2", err)
		}
	}
}

func TestInitBuildAndRunAppBundleSmokeTest(t *testing.T) {
	repoRoot := repoRootDir(t)
	tmpRoot := t.TempDir()
	projectDir := filepath.Join(tmpRoot, "demo-app")
	outDir := filepath.Join(tmpRoot, "out")

	// 1. gouri init demo-app --dir <tmp>/demo-app --gouri-replace <repo-root> --json
	initStart := time.Now()
	var initOut, initErr bytes.Buffer
	err := dispatch([]string{
		"init", "demo-app",
		"--dir", projectDir,
		"--gouri-replace", repoRoot,
		"--json",
	}, &initOut, &initErr)
	if err != nil {
		t.Fatalf("gouri init failed: %v\nstderr:\n%s", err, initErr.String())
	}
	initDur := time.Since(initStart)

	var initReport InitReport
	if err := json.Unmarshal(initOut.Bytes(), &initReport); err != nil {
		t.Fatalf("unmarshal init JSON report: %v\nraw:\n%s", err, initOut.String())
	}
	if initReport.AppName != "demo-app" || initReport.Dir != projectDir {
		t.Fatalf("unexpected init report: %+v", initReport)
	}
	for _, rel := range []string{"go.mod", "gouri.conf.json", "main.go", filepath.Join("dist", "index.html"), filepath.Join("dist", "app.js")} {
		if _, err := os.Stat(filepath.Join(projectDir, rel)); err != nil {
			t.Fatalf("expected scaffolded file %s: %v", rel, err)
		}
	}

	// 2. gouri build --dir <tmp>/demo-app --out <tmp>/out --json
	buildStart := time.Now()
	var buildOut, buildErr bytes.Buffer
	err = dispatch([]string{
		"build",
		"--dir", projectDir,
		"--out", outDir,
		"--json",
	}, &buildOut, &buildErr)
	if err != nil {
		t.Fatalf("gouri build failed: %v\nstderr:\n%s", err, buildErr.String())
	}
	buildTotalDur := time.Since(buildStart)

	var buildReport BuildReport
	if err := json.Unmarshal(buildOut.Bytes(), &buildReport); err != nil {
		t.Fatalf("unmarshal build JSON report: %v\nraw:\n%s", err, buildOut.String())
	}
	wantBundle := filepath.Join(outDir, "demo-app.app")
	switch runtime.GOOS {
	case "linux":
		wantBundle = filepath.Join(outDir, "demo-app")
	case "windows":
		wantBundle = outDir
	}
	if buildReport.BundlePath != wantBundle {
		t.Fatalf("bundlePath = %q, want %q", buildReport.BundlePath, wantBundle)
	}
	if buildReport.BinaryBytes <= 0 {
		t.Fatalf("expected positive binaryBytes, got %d", buildReport.BinaryBytes)
	}

	binInfo, err := os.Stat(buildReport.BinaryPath)
	if err != nil {
		t.Fatalf("stat built binary %q: %v", buildReport.BinaryPath, err)
	}
	if runtime.GOOS != "windows" && binInfo.Mode().Perm()&0o111 == 0 {
		t.Fatalf("built binary %q is not executable: mode %v", buildReport.BinaryPath, binInfo.Mode())
	}

	switch runtime.GOOS {
	case "darwin":
		plistBytes, err := os.ReadFile(buildReport.PlistPath)
		if err != nil {
			t.Fatalf("read Info.plist %q: %v", buildReport.PlistPath, err)
		}
		var parsedPlist any
		if err := xml.Unmarshal(plistBytes, &parsedPlist); err != nil {
			t.Fatalf("invalid Info.plist XML: %v\n%s", err, string(plistBytes))
		}
		plistStr := string(plistBytes)
		for _, required := range []string{
			"CFBundleName",
			"CFBundleIdentifier",
			"CFBundleExecutable",
			"demo-app",
			"io.github.choism4.gouri.demo-app",
			"APPL",
			"12.0",
		} {
			if !strings.Contains(plistStr, required) {
				t.Fatalf("Info.plist missing %q:\n%s", required, plistStr)
			}
		}
	case "linux":
		if buildReport.PlistPath != filepath.Join(wantBundle, "demo-app.desktop") {
			t.Fatalf("desktop entry path = %q", buildReport.PlistPath)
		}
		entry, err := os.ReadFile(buildReport.PlistPath)
		if err != nil {
			t.Fatalf("read desktop entry: %v", err)
		}
		if !strings.Contains(string(entry), "Exec="+buildReport.BinaryPath+"\n") {
			t.Fatalf("desktop entry missing binary path:\n%s", entry)
		}
	}

	// 3. Execute the packaged binary in smoke-test mode.
	if !guitest.Enabled() {
		t.Log("skipping the bundled app --smoke-test run (init and build verified): " + guitest.SkipReason("it"))
	} else if isWindowsSession0() {
		t.Log("skipping interactive WebView2 --smoke-test on Windows Session 0 (init and build verified)")
	} else {
		guitest.LockDesktop(t)
		smokeStart := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		cmd := smokeCommand(ctx, buildReport.BinaryPath)
		outBytes, err := cmd.CombinedOutput()
		smokeDur := time.Since(smokeStart)
		if err != nil {
			t.Fatalf("bundled app --smoke-test failed: %v\noutput:\n%s", err, string(outBytes))
		}
		if !strings.Contains(string(outBytes), `"smoke.pass"`) || !strings.Contains(string(outBytes), `"pong: hello"`) {
			t.Fatalf("expected smoke.pass and pong: hello in bundled app output, got:\n%s", string(outBytes))
		}

		t.Logf("init=%s build=%s (reported %dms, %d bytes) bundle-smoke=%s",
			initDur.Round(time.Millisecond),
			buildTotalDur.Round(time.Millisecond),
			buildReport.BuildDurationMs,
			buildReport.BinaryBytes,
			smokeDur.Round(time.Millisecond),
		)
	}
}

// smokeCommand runs a built application's smoke test with 30 seconds instead of the 5 an application has by default.
// The other packages of the module are tested at the same time, and a runner of CI once needed longer than 5 for the
// first start of an application.
func smokeCommand(ctx context.Context, app string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, app, "--smoke-test")
	cmd.Env = append(os.Environ(), "GOURI_SMOKE_TIMEOUT=30s")
	return cmd
}

func TestDevSmokeTestExampleSmokeApp(t *testing.T) {
	guitest.Require(t)
	if isWindowsSession0() {
		t.Skip("skipping interactive WebView2 --smoke-test on Windows Session 0")
	}
	repoRoot := repoRootDir(t)
	smokeAppDir := filepath.Join(repoRoot, "examples", "smoke-app")

	start := time.Now()
	var stdoutBuf, stderrBuf bytes.Buffer
	err := dispatch([]string{
		"dev",
		"--dir", smokeAppDir,
		"--smoke-test",
		"--timeout", "30s",
	}, &stdoutBuf, &stderrBuf)
	dur := time.Since(start)
	if err != nil {
		t.Fatalf("gouri dev --smoke-test failed: %v\nstdout:\n%s\nstderr:\n%s",
			err, stdoutBuf.String(), stderrBuf.String())
	}
	if !strings.Contains(stderrBuf.String(), `"smoke.pass"`) || !strings.Contains(stderrBuf.String(), "1048576") {
		t.Fatalf("expected smoke.pass and 1048576 in stderr, got:\n%s", stderrBuf.String())
	}
	t.Logf("gouri dev --dir examples/smoke-app --smoke-test completed in %s", dur.Round(time.Millisecond))
}

func TestBuildAndDevWithNonGoVendorDirectory(t *testing.T) {
	repoRoot := repoRootDir(t)
	tmpRoot := t.TempDir()
	projectDir := filepath.Join(tmpRoot, "vendor-app")
	outDir := filepath.Join(tmpRoot, "out")

	var initOut, initErr bytes.Buffer
	if err := dispatch([]string{
		"init", "vendor-app",
		"--dir", projectDir,
		"--gouri-replace", repoRoot,
		"--json",
	}, &initOut, &initErr); err != nil {
		t.Fatalf("gouri init failed: %v\nstderr:\n%s", err, initErr.String())
	}

	// Create a non-Go C/Rust vendor/ subdirectory without vendor/modules.txt.
	vendorDir := filepath.Join(projectDir, "vendor")
	if err := os.MkdirAll(vendorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vendorDir, "foo.txt"), []byte("non-go vendored asset\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if !needsModModFallback(projectDir) {
		t.Fatalf("expected needsModModFallback(%q) == true when vendor/ exists without modules.txt", projectDir)
	}

	// Verify gouri build succeeds cleanly with -mod=mod fallback.
	var buildOut, buildErr bytes.Buffer
	if err := dispatch([]string{
		"build",
		"--dir", projectDir,
		"--out", outDir,
		"--json",
	}, &buildOut, &buildErr); err != nil {
		t.Fatalf("gouri build with non-Go vendor/ failed: %v\nstderr:\n%s", err, buildErr.String())
	}

	var buildReport BuildReport
	if err := json.Unmarshal(buildOut.Bytes(), &buildReport); err != nil {
		t.Fatalf("unmarshal build report: %v", err)
	}
	if buildReport.BinaryBytes <= 0 {
		t.Fatalf("expected positive binaryBytes, got %d", buildReport.BinaryBytes)
	}

	// Verify gouri dev --smoke-test also succeeds cleanly with non-Go vendor/.
	if !guitest.Enabled() {
		t.Log("skipping gouri dev --smoke-test (build verified): " + guitest.SkipReason("it"))
	} else if isWindowsSession0() {
		t.Log("skipping interactive WebView2 --smoke-test on Windows Session 0 (build verified)")
	} else {
		guitest.LockDesktop(t)
		var devOut, devErr bytes.Buffer
		if err := dispatch([]string{
			"dev",
			"--dir", projectDir,
			"--smoke-test",
			"--timeout", "30s",
		}, &devOut, &devErr); err != nil {
			t.Fatalf("gouri dev --smoke-test with non-Go vendor/ failed: %v\nstdout:\n%s\nstderr:\n%s", err, devOut.String(), devErr.String())
		}
		if !strings.Contains(devErr.String(), `"smoke.pass"`) && !strings.Contains(devOut.String(), `"smoke.pass"`) {
			t.Fatalf("expected smoke.pass from gouri dev --smoke-test, stdout=%q stderr=%q", devOut.String(), devErr.String())
		}
	}

	// When vendor/modules.txt exists, Go vendoring is genuine and -mod=mod fallback must stay off.
	if err := os.WriteFile(filepath.Join(vendorDir, "modules.txt"), []byte("# explicit vendor\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if needsModModFallback(projectDir) {
		t.Fatalf("expected needsModModFallback(%q) == false when vendor/modules.txt exists", projectDir)
	}
}

func TestProjectRuntimeVersion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOURI_REPO_PATH", dir)
	var out, errOut bytes.Buffer
	if err := dispatch([]string{"version"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "project runtime: "+dir+"\n") {
		t.Fatalf("runtime selection: %s", out.String())
	}
}

func TestVersionSubcommand(t *testing.T) {
	prevRepo := defaultGouriRepo
	defer func() { defaultGouriRepo = prevRepo }()

	defaultGouriRepo = ""
	var out, errOut bytes.Buffer
	if err := dispatch([]string{"version"}, &out, &errOut); err != nil {
		t.Fatalf("gouri version failed: %v", err)
	}
	if !strings.Contains(out.String(), cliVersion) {
		t.Fatalf("expected version %q in output %q", cliVersion, out.String())
	}
	if strings.Contains(out.String(), "defaultGouriRepo:") {
		t.Fatalf("did not expect defaultGouriRepo when unset, got %q", out.String())
	}

	out.Reset()
	defaultGouriRepo = "/example/gouri-repo"
	if err := dispatch([]string{"version"}, &out, &errOut); err != nil {
		t.Fatalf("gouri version with defaultGouriRepo failed: %v", err)
	}
	if !strings.Contains(out.String(), "defaultGouriRepo: /example/gouri-repo") {
		t.Fatalf("expected defaultGouriRepo in output, got %q", out.String())
	}
}

func copyDirTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copyDirTree(%q -> %q): %v", src, dst, err)
	}
}

func TestMigrateAutoGoModAndCompatShim(t *testing.T) {
	repoRoot := repoRootDir(t)
	fixtureSrc := filepath.Join(repoRoot, "examples", "tauri-legacy-fixture")

	// Stage a copy of the fixture inside an isolated temp directory (simulating /tmp workspace).
	projectDir := filepath.Join(t.TempDir(), "my-tauri-app")
	copyDirTree(t, fixtureSrc, projectDir)
	outDir := filepath.Join(projectDir, "gouri-backend")

	prevDefault := defaultGouriRepo
	defaultGouriRepo = repoRoot
	defer func() { defaultGouriRepo = prevDefault }()

	var stdout, stderr bytes.Buffer
	err := dispatch([]string{
		"migrate",
		filepath.Join(projectDir, "src-tauri"),
		"--out", outDir,
		"--pkg", "main",
		"--json",
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("gouri migrate failed: %v\nstderr:\n%s", err, stderr.String())
	}

	var report migrate.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal migrate report: %v\nraw:\n%s", err, stdout.String())
	}

	wantCompatDir := filepath.Join(projectDir, ".gouri", "tauri-compat")
	if report.CompatDir != wantCompatDir {
		t.Fatalf("report.CompatDir = %q, want %q", report.CompatDir, wantCompatDir)
	}
	wantGoModPath := filepath.Join(outDir, "go.mod")
	if report.GoModPath != wantGoModPath {
		t.Fatalf("report.GoModPath = %q, want %q", report.GoModPath, wantGoModPath)
	}
	if report.GouriRepoReplace != repoRoot {
		t.Fatalf("report.GouriRepoReplace = %q, want %q", report.GouriRepoReplace, repoRoot)
	}

	for _, rel := range []string{"package.json", "index.js", "core.js", "core.d.ts", "plugin-dialog.js"} {
		if _, err := os.Stat(filepath.Join(wantCompatDir, rel)); err != nil {
			t.Fatalf("expected extracted compat file %s: %v", rel, err)
		}
	}

	goModBytes, err := os.ReadFile(wantGoModPath)
	if err != nil {
		t.Fatalf("read generated go.mod: %v", err)
	}
	goModStr := string(goModBytes)
	wantRequire := "github.com/choism4/gouri " + migrate.DefaultGouriModuleVersion
	if !strings.Contains(goModStr, "require (") || !strings.Contains(goModStr, wantRequire) {
		t.Fatalf("generated go.mod missing require %s:\n%s", wantRequire, goModStr)
	}
	if !strings.Contains(goModStr, "replace github.com/choism4/gouri => "+repoRoot) {
		t.Fatalf("generated go.mod missing replace directive:\n%s", goModStr)
	}

	// Add a real entry file importing github.com/choism4/gouri/pkg/ipc + pkg/core
	// and verify CGO_ENABLED=0 go test + go build both succeed from outDir without go mod tidy.
	entryTest := `package main

import (
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestGouriModuleImportsAndBindingsCompile(t *testing.T) {
	var _ core.Config
	r := ipc.NewRouter()
	if err := RegisterMigratedCommands(r, &MigratedBackend{}); err != nil {
		t.Fatalf("RegisterMigratedCommands failed: %v", err)
	}
	if !r.Has("summarize_project") {
		t.Fatalf("expected summarize_project alias to be registered")
	}
}
`
	if err := os.WriteFile(filepath.Join(outDir, "binding_smoke_test.go"), []byte(entryTest), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("go", "test", "-v", "./...")
	cmd.Dir = outDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("CGO_ENABLED=0 go test ./... in %s failed: %v\n%s", outDir, err, string(out))
	}
}

func TestMigrateFlagsNoCompatNoInitModAndExistingGoMod(t *testing.T) {
	repoRoot := repoRootDir(t)
	fixtureSrc := filepath.Join(repoRoot, "examples", "tauri-legacy-fixture")
	projectDir := filepath.Join(t.TempDir(), "custom-app")
	copyDirTree(t, fixtureSrc, projectDir)

	// 1. Test --no-compat, --no-init-mod
	out1 := filepath.Join(projectDir, "out-disabled")
	var outBuf, errBuf bytes.Buffer
	if err := dispatch([]string{
		"migrate", projectDir,
		"--out", out1,
		"--no-compat",
		"--no-init-mod",
		"--json",
	}, &outBuf, &errBuf); err != nil {
		t.Fatalf("migrate --no-compat --no-init-mod failed: %v\n%s", err, errBuf.String())
	}
	var rep1 migrate.Report
	if err := json.Unmarshal(outBuf.Bytes(), &rep1); err != nil {
		t.Fatal(err)
	}
	if rep1.CompatDir != "" || rep1.GoModPath != "" {
		t.Fatalf("expected empty compatDir and goModPath when disabled, got %+v", rep1)
	}
	if rep1.PackageName != "main" {
		t.Fatalf("expected default PackageName == main, got %q", rep1.PackageName)
	}
	if rep1.MainGoPath != filepath.Join(out1, "main.go") {
		t.Fatalf("expected MainGoPath == %q, got %q", filepath.Join(out1, "main.go"), rep1.MainGoPath)
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".gouri")); !os.IsNotExist(err) {
		t.Fatalf("did not expect .gouri directory when --no-compat set")
	}
	if _, err := os.Stat(filepath.Join(out1, "go.mod")); !os.IsNotExist(err) {
		t.Fatalf("did not expect go.mod when --no-init-mod set")
	}

	// 2. Test existing go.mod is preserved and custom --compat-dir + GOURI_REPO_PATH work.
	out2 := filepath.Join(projectDir, "out-existing")
	if err := os.MkdirAll(out2, 0o755); err != nil {
		t.Fatal(err)
	}
	customGoMod := "module custom/existing\n\ngo 1.25.0\n"
	if err := os.WriteFile(filepath.Join(out2, "go.mod"), []byte(customGoMod), 0o644); err != nil {
		t.Fatal(err)
	}
	customCompat := filepath.Join(projectDir, "vendor-compat")

	t.Setenv("GOURI_REPO_PATH", repoRoot)
	outBuf.Reset()
	errBuf.Reset()
	if err := dispatch([]string{
		"migrate", projectDir,
		"--out", out2,
		"--compat-dir", customCompat,
		"--json",
	}, &outBuf, &errBuf); err != nil {
		t.Fatalf("migrate with existing go.mod failed: %v\n%s", err, errBuf.String())
	}
	var rep2 migrate.Report
	if err := json.Unmarshal(outBuf.Bytes(), &rep2); err != nil {
		t.Fatal(err)
	}
	if rep2.CompatDir != customCompat {
		t.Fatalf("CompatDir = %q, want %q", rep2.CompatDir, customCompat)
	}
	if rep2.GouriRepoReplace != repoRoot {
		t.Fatalf("GouriRepoReplace = %q, want %q", rep2.GouriRepoReplace, repoRoot)
	}
	gotGoMod, err := os.ReadFile(filepath.Join(out2, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotGoMod) != customGoMod {
		t.Fatalf("existing go.mod was overwritten:\ngot:\n%s\nwant:\n%s", string(gotGoMod), customGoMod)
	}
}

func TestBuildAutoSyncsFrontendDistFromParentDir(t *testing.T) {
	repoRoot := repoRootDir(t)
	fixtureSrc := filepath.Join(repoRoot, "examples", "tauri-legacy-fixture")

	tmpRoot := t.TempDir()
	projectDir := filepath.Join(tmpRoot, "my-tauri-app")
	copyDirTree(t, fixtureSrc, projectDir)

	// Populate <projectDir>/dist (referenced as "../dist" in gouri.conf.json).
	parentDist := filepath.Join(projectDir, "dist")
	if err := os.MkdirAll(filepath.Join(parentDist, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	const marker = "GOURI_SYNCED_DIST_MARKER_98765"
	if err := os.WriteFile(filepath.Join(parentDist, "index.html"), []byte("<!doctype html><html><head><meta charset=\"utf-8\"><title>Synced</title></head><body><h1>"+marker+"</h1></body></html>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parentDist, "assets", "bundle.js"), []byte("console.log('synced');\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	prevDefault := defaultGouriRepo
	defaultGouriRepo = repoRoot
	defer func() { defaultGouriRepo = prevDefault }()

	backendDir := filepath.Join(projectDir, "gouri-backend")
	var migOut, migErr bytes.Buffer
	if err := dispatch([]string{
		"migrate", projectDir,
		"--out", backendDir,
		"--emit-main",
		"--json",
	}, &migOut, &migErr); err != nil {
		t.Fatalf("gouri migrate --emit-main failed: %v\n%s", err, migErr.String())
	}

	var migReport migrate.Report
	if err := json.Unmarshal(migOut.Bytes(), &migReport); err != nil {
		t.Fatalf("unmarshal migrate report: %v", err)
	}
	if migReport.MainGoPath == "" {
		t.Fatalf("expected MainGoPath to be populated when --emit-main is passed")
	}

	// Place a stale file inside <backendDir>/dist to confirm mirroring removes stale files.
	stalePath := filepath.Join(backendDir, "dist", "stale.txt")
	if err := os.WriteFile(stalePath, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	bundleOutDir := filepath.Join(tmpRoot, "out")
	var buildOut, buildErr bytes.Buffer
	if err := dispatch([]string{
		"build",
		"--dir", backendDir,
		"--out", bundleOutDir,
		// The test pre-builds the frontend, so skip the migrated `npm run build` hook.
		"--config", `{"build":{"beforeBuildCommand":null}}`,
		"--json",
	}, &buildOut, &buildErr); err != nil {
		t.Fatalf("gouri build failed: %v\nstderr:\n%s", err, buildErr.String())
	}

	var buildReport BuildReport
	if err := json.Unmarshal(buildOut.Bytes(), &buildReport); err != nil {
		t.Fatalf("unmarshal build report: %v\nraw:\n%s", err, buildOut.String())
	}
	if !buildReport.FrontendDistSynced {
		t.Fatalf("expected buildReport.FrontendDistSynced == true, got false")
	}

	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Fatalf("expected stale.txt to be removed during frontendDist sync")
	}
	syncedIndex, err := os.ReadFile(filepath.Join(backendDir, "dist", "index.html"))
	if err != nil {
		t.Fatalf("read synced dist/index.html: %v", err)
	}
	if !strings.Contains(string(syncedIndex), marker) {
		t.Fatalf("synced dist/index.html missing marker %q", marker)
	}
	if _, err := os.Stat(filepath.Join(backendDir, "dist", "assets", "bundle.js")); err != nil {
		t.Fatalf("expected synced dist/assets/bundle.js: %v", err)
	}

	binBytes, err := os.ReadFile(buildReport.BinaryPath)
	if err != nil {
		t.Fatalf("read built binary: %v", err)
	}
	if !bytes.Contains(binBytes, []byte(marker)) {
		t.Fatalf("built .app binary does not embed synced ../dist marker %q", marker)
	}

	// Verify the built .app bundle boots and passes --smoke-test ignoring cfg.Build.DevURL.
	if !guitest.Enabled() {
		t.Log("skipping the built app --smoke-test run (asset sync and embed verified): " + guitest.SkipReason("it"))
		return
	}
	if isWindowsSession0() {
		t.Log("skipping interactive WebView2 --smoke-test on Windows Session 0 (asset sync and embed verified)")
		return
	}
	guitest.LockDesktop(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	smokeCmd := smokeCommand(ctx, buildReport.BinaryPath)
	smokeOut, err := smokeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("built .app --smoke-test failed: %v\n%s", err, string(smokeOut))
	}
	if !strings.Contains(string(smokeOut), `"smoke.pass"`) || !strings.Contains(string(smokeOut), `"Synced"`) {
		t.Fatalf("expected smoke.pass and Synced title in built .app output, got:\n%s", string(smokeOut))
	}
}

func TestDevChildEnvSetsGouriDevOnlyOutsideSmokeTest(t *testing.T) {
	t.Setenv("GOURI_DEV", "1")

	hasEnv := func(env []string, key, want string) bool {
		prefix := key + "="
		for _, e := range env {
			if strings.HasPrefix(e, prefix) {
				return strings.TrimPrefix(e, prefix) == want
			}
		}
		return false
	}
	hasKey := func(env []string, key string) bool {
		prefix := key + "="
		for _, e := range env {
			if strings.HasPrefix(e, prefix) {
				return true
			}
		}
		return false
	}

	interactive := devChildEnv(false, 0, "")
	if !hasEnv(interactive, "GOURI_DEV", "1") {
		t.Fatalf("interactive devChildEnv must set GOURI_DEV=1")
	}

	smokeDefault := devChildEnv(true, defaultSmokeTimeout, "")
	if !hasEnv(smokeDefault, "GOURI_SMOKE_TEST", "1") {
		t.Fatalf("smoke devChildEnv must set GOURI_SMOKE_TEST=1")
	}
	if !hasEnv(smokeDefault, "GOURI_SMOKE_TIMEOUT", "30s") {
		t.Fatalf("smoke devChildEnv must set GOURI_SMOKE_TIMEOUT=30s")
	}
	if hasKey(smokeDefault, "GOURI_DEV") {
		t.Fatalf("smoke devChildEnv without --dev-url must not set GOURI_DEV")
	}

	smokeWithDevURL := devChildEnv(true, defaultSmokeTimeout, "http://localhost:5173")
	if !hasEnv(smokeWithDevURL, "GOURI_DEV", "1") || !hasEnv(smokeWithDevURL, "GOURI_DEV_URL", "http://localhost:5173") {
		t.Fatalf("smoke devChildEnv with --dev-url must set GOURI_DEV=1 and GOURI_DEV_URL")
	}
}

func TestBuildBundlesAppIconICNSAndPNG(t *testing.T) {
	t.Setenv("GOOS", "darwin")
	repoRoot := repoRootDir(t)

	t.Run("explicit bundle.icon .icns copies AppIcon.icns and writes CFBundleIconFile", func(t *testing.T) {
		tmpRoot := t.TempDir()
		projectDir := filepath.Join(tmpRoot, "icon-app")
		outDir := filepath.Join(tmpRoot, "out")

		var initOut, initErr bytes.Buffer
		if err := dispatch([]string{
			"init", "icon-app",
			"--dir", projectDir,
			"--gouri-replace", repoRoot,
			"--json",
		}, &initOut, &initErr); err != nil {
			t.Fatalf("gouri init failed: %v\n%s", err, initErr.String())
		}

		// Write a recognizable synthetic .icns payload and reference it via bundle.icon.
		iconsDir := filepath.Join(projectDir, "icons")
		if err := os.MkdirAll(iconsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		icnsPayload := []byte("icns\x00\x00\x00\x08")
		if err := os.WriteFile(filepath.Join(iconsDir, "icon.icns"), icnsPayload, 0o644); err != nil {
			t.Fatal(err)
		}

		cfgPath := filepath.Join(projectDir, "gouri.conf.json")
		rawCfg, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		var cfgMap map[string]any
		if err := json.Unmarshal(rawCfg, &cfgMap); err != nil {
			t.Fatal(err)
		}
		cfgMap["bundle"] = map[string]any{
			"icon": []string{"icons/32x32.png", "icons/icon.icns"},
		}
		updatedCfg, err := json.MarshalIndent(cfgMap, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfgPath, updatedCfg, 0o644); err != nil {
			t.Fatal(err)
		}

		var buildOut, buildErr bytes.Buffer
		if err := dispatch([]string{
			"build",
			"--dir", projectDir,
			"--out", outDir,
			"--json",
		}, &buildOut, &buildErr); err != nil {
			t.Fatalf("gouri build failed: %v\nstderr:\n%s", err, buildErr.String())
		}

		var report BuildReport
		if err := json.Unmarshal(buildOut.Bytes(), &report); err != nil {
			t.Fatalf("unmarshal build report: %v\n%s", err, buildOut.String())
		}
		if !report.IconBundled {
			t.Fatalf("expected IconBundled == true, got false")
		}

		bundledIconPath := filepath.Join(report.BundlePath, "Contents", "Resources", "AppIcon.icns")
		gotIcon, err := os.ReadFile(bundledIconPath)
		if err != nil {
			t.Fatalf("read bundled AppIcon.icns: %v", err)
		}
		if !bytes.Equal(gotIcon, icnsPayload) {
			t.Fatalf("AppIcon.icns content = %q, want %q", gotIcon, icnsPayload)
		}

		plistBytes, err := os.ReadFile(report.PlistPath)
		if err != nil {
			t.Fatalf("read Info.plist: %v", err)
		}
		plistStr := string(plistBytes)
		if !strings.Contains(plistStr, "<key>CFBundleIconFile</key>") || !strings.Contains(plistStr, "<string>AppIcon</string>") {
			t.Fatalf("Info.plist missing CFBundleIconFile AppIcon:\n%s", plistStr)
		}
	})

	t.Run("src-tauri PNG fallback generates AppIcon.icns via sips and iconutil", func(t *testing.T) {
		if _, err := exec.LookPath("sips"); err != nil {
			t.Skip("sips not available")
		}
		if _, err := exec.LookPath("iconutil"); err != nil {
			t.Skip("iconutil not available")
		}

		tmpRoot := t.TempDir()
		srcTauriIcons := filepath.Join(tmpRoot, "src-tauri", "icons")
		if err := os.MkdirAll(srcTauriIcons, 0o755); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 128, 128))
		for y := 0; y < 128; y++ {
			for x := 0; x < 128; x++ {
				img.Set(x, y, color.RGBA{R: 30, G: 120, B: 220, A: 255})
			}
		}
		pngFile, err := os.Create(filepath.Join(srcTauriIcons, "icon.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(pngFile, img); err != nil {
			pngFile.Close()
			t.Fatal(err)
		}
		pngFile.Close()

		projectDir := filepath.Join(tmpRoot, "gouri-app")
		outDir := filepath.Join(tmpRoot, "out")
		var initOut, initErr bytes.Buffer
		if err := dispatch([]string{
			"init", "png-app",
			"--dir", projectDir,
			"--gouri-replace", repoRoot,
			"--json",
		}, &initOut, &initErr); err != nil {
			t.Fatalf("gouri init failed: %v\n%s", err, initErr.String())
		}

		var buildOut, buildErr bytes.Buffer
		if err := dispatch([]string{
			"build",
			"--dir", projectDir,
			"--out", outDir,
			"--json",
		}, &buildOut, &buildErr); err != nil {
			t.Fatalf("gouri build failed: %v\nstderr:\n%s", err, buildErr.String())
		}

		var report BuildReport
		if err := json.Unmarshal(buildOut.Bytes(), &report); err != nil {
			t.Fatalf("unmarshal build report: %v", err)
		}
		if !report.IconBundled {
			t.Fatalf("expected IconBundled == true from PNG fallback")
		}
		bundledIconPath := filepath.Join(report.BundlePath, "Contents", "Resources", "AppIcon.icns")
		gotIcon, err := os.ReadFile(bundledIconPath)
		if err != nil {
			t.Fatalf("read generated AppIcon.icns: %v", err)
		}
		if len(gotIcon) < 8 || string(gotIcon[:4]) != "icns" {
			t.Fatalf("generated AppIcon.icns does not have icns header (len=%d)", len(gotIcon))
		}
	})
}

func TestBuildSyncsNestedFrontendDistSubdirectories(t *testing.T) {
	repoRoot := repoRootDir(t)
	fixtureSrc := filepath.Join(repoRoot, "examples", "tauri-legacy-fixture")

	tmpRoot := t.TempDir()
	projectDir := filepath.Join(tmpRoot, "nested-dist-app")
	copyDirTree(t, fixtureSrc, projectDir)

	parentDist := filepath.Join(projectDir, "dist")
	files := map[string][]byte{
		"index.html":                  []byte("<!doctype html><html><head><meta charset=\"utf-8\"><title>NestedDist</title></head><body><img src=\"icons/claude.svg\"><img src=\"images/nested/gemini.png\"><img src=\"logos/openai.webp\"></body></html>\n"),
		"assets/app.js":               []byte("console.log('NESTED_DIST_APP_JS');\n"),
		"assets/nested/deep/chunk.js": []byte("export const marker = 'NESTED_DIST_DEEP_CHUNK';\n"),
		"icons/claude.svg":            []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><title>CLAUDE_SVG_MARKER</title></svg>`),
		"images/nested/gemini.png":    append([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}, []byte("GEMINI_PNG_MARKER")...),
		"logos/openai.webp":           []byte("RIFF\x18\x00\x00\x00WEBPVP8 OPENAI_WEBP_MARKER"),
		"fonts/inter.woff2":           []byte("wOF2INTER_WOFF2_MARKER"),
		".well-known/assetlinks.json": []byte(`{"marker":"HIDDEN_DIR_MARKER"}`),
	}

	for rel, content := range files {
		full := filepath.Join(parentDist, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	prevDefault := defaultGouriRepo
	defaultGouriRepo = repoRoot
	defer func() { defaultGouriRepo = prevDefault }()

	backendDir := filepath.Join(projectDir, "gouri-backend")
	var migOut, migErr bytes.Buffer
	if err := dispatch([]string{
		"migrate", projectDir,
		"--out", backendDir,
		"--emit-main",
		"--json",
	}, &migOut, &migErr); err != nil {
		t.Fatalf("gouri migrate --emit-main failed: %v\n%s", err, migErr.String())
	}

	// Add stale files in both root and nested directory inside <backendDir>/dist.
	staleFile := filepath.Join(backendDir, "dist", "stale.txt")
	staleNested := filepath.Join(backendDir, "dist", "old-icons", "stale.svg")
	if err := os.MkdirAll(filepath.Dir(staleNested), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleFile, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleNested, []byte("<svg>stale</svg>"), 0o644); err != nil {
		t.Fatal(err)
	}

	bundleOutDir := filepath.Join(tmpRoot, "out")
	var buildOut, buildErr bytes.Buffer
	if err := dispatch([]string{
		"build",
		"--dir", backendDir,
		"--out", bundleOutDir,
		// The test pre-builds the frontend, so skip the migrated `npm run build` hook.
		"--config", `{"build":{"beforeBuildCommand":null}}`,
		"--json",
	}, &buildOut, &buildErr); err != nil {
		t.Fatalf("gouri build failed: %v\nstderr:\n%s", err, buildErr.String())
	}

	var buildReport BuildReport
	if err := json.Unmarshal(buildOut.Bytes(), &buildReport); err != nil {
		t.Fatalf("unmarshal build report: %v\nraw:\n%s", err, buildOut.String())
	}
	if !buildReport.FrontendDistSynced {
		t.Fatalf("expected buildReport.FrontendDistSynced == true")
	}

	// Verify stale files and directories were removed cleanly.
	for _, gone := range []string{staleFile, staleNested, filepath.Join(backendDir, "dist", "old-icons")} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected stale path %q to be removed", gone)
		}
	}

	// Verify every nested file exists byte-identically inside <backendDir>/dist/.
	for rel, want := range files {
		gotPath := filepath.Join(backendDir, "dist", filepath.FromSlash(rel))
		got, err := os.ReadFile(gotPath)
		if err != nil {
			t.Fatalf("expected synced file %q: %v", rel, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("synced file %q content mismatch: got %d bytes, want %d bytes", rel, len(got), len(want))
		}
	}

	// Verify the built .app binary embeds all nested assets and passes --smoke-test.
	binBytes, err := os.ReadFile(buildReport.BinaryPath)
	if err != nil {
		t.Fatalf("read built binary: %v", err)
	}
	for _, marker := range []string{
		"NESTED_DIST_APP_JS",
		"NESTED_DIST_DEEP_CHUNK",
		"CLAUDE_SVG_MARKER",
		"GEMINI_PNG_MARKER",
		"OPENAI_WEBP_MARKER",
		"INTER_WOFF2_MARKER",
		"HIDDEN_DIR_MARKER",
	} {
		if !bytes.Contains(binBytes, []byte(marker)) {
			t.Fatalf("built .app binary missing embedded asset marker %q", marker)
		}
	}

	if !guitest.Enabled() {
		t.Log("skipping the built app --smoke-test run (nested embed verified): " + guitest.SkipReason("it"))
		return
	}
	if isWindowsSession0() {
		t.Log("skipping interactive WebView2 --smoke-test on Windows Session 0 (nested embed verified)")
		return
	}
	guitest.LockDesktop(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	smokeOut, err := smokeCommand(ctx, buildReport.BinaryPath).CombinedOutput()
	if err != nil {
		t.Fatalf("built .app --smoke-test failed: %v\n%s", err, string(smokeOut))
	}
	if !strings.Contains(string(smokeOut), `"smoke.pass"`) || !strings.Contains(string(smokeOut), `"NestedDist"`) {
		t.Fatalf("expected smoke.pass and NestedDist in output, got:\n%s", string(smokeOut))
	}
}

func TestBuildBundlesDylibFrameworks(t *testing.T) {
	t.Setenv("GOOS", "darwin")
	repoRoot := repoRootDir(t)
	tmpRoot := t.TempDir()
	projectDir := filepath.Join(tmpRoot, "fw-app")
	outDir := filepath.Join(tmpRoot, "out")

	var initOut, initErr bytes.Buffer
	if err := dispatch([]string{
		"init", "FrameworkTestApp",
		"--dir", projectDir,
		"--gouri-replace", repoRoot,
		"--json",
	}, &initOut, &initErr); err != nil {
		t.Fatalf("gouri init failed: %v\n%s", err, initErr.String())
	}

	// Auto-discovered root dylib, frameworks/ dylib, build/ dylib, lib/ dylib, and explicit bundle.frameworks dylib.
	rootDylibPayload := []byte("DUMMY_MACHO_DYLIB_ROOT")
	nestedDylibPayload := []byte("DUMMY_MACHO_DYLIB_NESTED")
	buildDylibPayload := []byte("DUMMY_MACHO_DYLIB_BUILD")
	libDylibPayload := []byte("DUMMY_MACHO_DYLIB_LIB")
	explicitDylibPayload := []byte("DUMMY_MACHO_DYLIB_EXPLICIT")

	if err := os.WriteFile(filepath.Join(projectDir, "libsample_bridge.dylib"), rootDylibPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, "frameworks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "frameworks", "libmedia_helper.dylib"), nestedDylibPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "build", "liblocal_build.dylib"), buildDylibPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "lib", "liblocal_lib.dylib"), libDylibPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, "native", "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "native", "lib", "libcustom_core.dylib"), explicitDylibPayload, 0o644); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(projectDir, "gouri.conf.json")
	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfgMap map[string]any
	if err := json.Unmarshal(rawCfg, &cfgMap); err != nil {
		t.Fatal(err)
	}
	cfgMap["bundle"] = map[string]any{
		"frameworks": []string{"native/lib/libcustom_core.dylib"},
	}
	updatedCfg, err := json.MarshalIndent(cfgMap, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, updatedCfg, 0o644); err != nil {
		t.Fatal(err)
	}

	var buildOut, buildErr bytes.Buffer
	if err := dispatch([]string{
		"build",
		"--dir", projectDir,
		"--out", outDir,
		"--json",
	}, &buildOut, &buildErr); err != nil {
		t.Fatalf("gouri build failed: %v\nstderr:\n%s", err, buildErr.String())
	}

	var report BuildReport
	if err := json.Unmarshal(buildOut.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal build report: %v\nraw:\n%s", err, buildOut.String())
	}

	wantFiles := map[string][]byte{
		"libsample_bridge.dylib": rootDylibPayload,
		"libmedia_helper.dylib":  nestedDylibPayload,
		"liblocal_build.dylib":   buildDylibPayload,
		"liblocal_lib.dylib":     libDylibPayload,
		"libcustom_core.dylib":   explicitDylibPayload,
	}
	if len(report.FrameworksBundled) != len(wantFiles) {
		t.Fatalf("len(report.FrameworksBundled) = %d, want %d (%v)", len(report.FrameworksBundled), len(wantFiles), report.FrameworksBundled)
	}

	reportedByBase := make(map[string]string, len(report.FrameworksBundled))
	for _, p := range report.FrameworksBundled {
		reportedByBase[filepath.Base(p)] = p
	}

	for name, wantBytes := range wantFiles {
		dstPath := filepath.Join(outDir, "FrameworkTestApp.app", "Contents", "Frameworks", name)
		gotBytes, err := os.ReadFile(dstPath)
		if err != nil {
			t.Fatalf("expected bundled framework %s: %v", dstPath, err)
		}
		if !bytes.Equal(gotBytes, wantBytes) {
			t.Fatalf("bundled framework %s content mismatch", name)
		}
		info, err := os.Stat(dstPath)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
			t.Fatalf("bundled framework %s perm = %o, want 0755", name, info.Mode().Perm())
		}
		if reportedByBase[name] != dstPath {
			t.Fatalf("JSON frameworksBundled[%s] = %q, want %q", name, reportedByBase[name], dstPath)
		}
	}
}

func TestBuildPreservesDylibSymlinksInFrameworks(t *testing.T) {
	t.Setenv("GOOS", "darwin")
	repoRoot := repoRootDir(t)
	tmpRoot := t.TempDir()
	projectDir := filepath.Join(tmpRoot, "fw-symlink-app")
	outDir := filepath.Join(tmpRoot, "out")

	var initOut, initErr bytes.Buffer
	if err := dispatch([]string{
		"init", "SymlinkFrameworkApp",
		"--dir", projectDir,
		"--gouri-replace", repoRoot,
		"--json",
	}, &initOut, &initErr); err != nil {
		t.Fatalf("gouri init failed: %v\n%s", err, initErr.String())
	}

	fwDir := filepath.Join(projectDir, "frameworks")
	if err := os.MkdirAll(fwDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realPayload := []byte("DUMMY_MACHO_VERSIONED_DYLIB_1_2")
	if err := os.WriteFile(filepath.Join(fwDir, "libfoo.1.2.dylib"), realPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("libfoo.1.2.dylib", filepath.Join(fwDir, "libfoo.1.dylib")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("skipping symlink test on Windows without symlink privilege: %v", err)
		}
		t.Fatal(err)
	}
	if err := os.Symlink("libfoo.1.dylib", filepath.Join(fwDir, "libfoo.dylib")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("skipping symlink test on Windows without symlink privilege: %v", err)
		}
		t.Fatal(err)
	}

	for pass := 0; pass < 2; pass++ {
		var buildOut, buildErr bytes.Buffer
		if err := dispatch([]string{
			"build",
			"--dir", projectDir,
			"--out", outDir,
			"--json",
		}, &buildOut, &buildErr); err != nil {
			t.Fatalf("pass %d gouri build failed: %v\nstderr:\n%s", pass, err, buildErr.String())
		}

		dstFwDir := filepath.Join(outDir, "SymlinkFrameworkApp.app", "Contents", "Frameworks")

		realInfo, err := os.Lstat(filepath.Join(dstFwDir, "libfoo.1.2.dylib"))
		if err != nil {
			t.Fatalf("pass %d lstat real dylib: %v", pass, err)
		}
		if realInfo.Mode()&os.ModeSymlink != 0 || !realInfo.Mode().IsRegular() {
			t.Fatalf("pass %d expected libfoo.1.2.dylib to be regular file, mode=%v", pass, realInfo.Mode())
		}

		for linkName, wantTarget := range map[string]string{
			"libfoo.1.dylib": "libfoo.1.2.dylib",
			"libfoo.dylib":   "libfoo.1.dylib",
		} {
			linkPath := filepath.Join(dstFwDir, linkName)
			linfo, err := os.Lstat(linkPath)
			if err != nil {
				t.Fatalf("pass %d lstat %s: %v", pass, linkName, err)
			}
			if linfo.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("pass %d expected %s to remain a symlink in Contents/Frameworks/, mode=%v", pass, linkName, linfo.Mode())
			}
			gotTarget, err := os.Readlink(linkPath)
			if err != nil {
				t.Fatalf("pass %d readlink %s: %v", pass, linkName, err)
			}
			if gotTarget != wantTarget {
				t.Fatalf("pass %d %s symlink target = %q, want %q", pass, linkName, gotTarget, wantTarget)
			}
			gotBytes, err := os.ReadFile(linkPath)
			if err != nil {
				t.Fatalf("pass %d read through symlink %s: %v", pass, linkName, err)
			}
			if !bytes.Equal(gotBytes, realPayload) {
				t.Fatalf("pass %d %s resolved bytes mismatch", pass, linkName)
			}
		}
	}
}

func TestMigrateBareDefaultsEmitsBootableBackend(t *testing.T) {
	repoRoot := repoRootDir(t)
	fixtureSrc := filepath.Join(repoRoot, "examples", "tauri-legacy-fixture")

	projectDir := filepath.Join(t.TempDir(), "my-tauri-app")
	copyDirTree(t, fixtureSrc, projectDir)

	prevDefault := defaultGouriRepo
	defaultGouriRepo = repoRoot
	defer func() { defaultGouriRepo = prevDefault }()

	// 1. Bare `gouri migrate <projectDir>` with ZERO extra flags.
	var stdout, stderr bytes.Buffer
	if err := RunMigrate([]string{projectDir}, &stdout, &stderr); err != nil {
		t.Fatalf("bare RunMigrate failed: %v\nstderr:\n%s", err, stderr.String())
	}

	summary := stdout.String()
	for _, want := range []string{
		"Package:     main",
		"gouri dev --dir ./gouri-backend",
		"gouri build --dir ./gouri-backend",
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("migrate summary missing %q:\n%s", want, summary)
		}
	}

	backendDir := filepath.Join(projectDir, "gouri-backend")
	for _, rel := range []string{
		"main.go",
		"go.mod",
		"gouri.conf.json",
		"backend_migrated.go",
		"backend_migrated_test.go",
		filepath.Join("dist", "index.html"),
	} {
		if _, err := os.Stat(filepath.Join(backendDir, rel)); err != nil {
			t.Fatalf("expected %s in %s: %v", rel, backendDir, err)
		}
	}

	compatDir := filepath.Join(projectDir, ".gouri", "tauri-compat")
	for _, rel := range []string{"package.json", "index.js", "core.js", "core.d.ts", "plugin-dialog.js"} {
		if _, err := os.Stat(filepath.Join(compatDir, rel)); err != nil {
			t.Fatalf("expected compat file %s in %s: %v", rel, compatDir, err)
		}
	}

	for _, args := range [][]string{{"vet", "./..."}, {"test", "-v", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = backendDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("CGO_ENABLED=0 go %s in %s failed: %v\n%s", strings.Join(args, " "), backendDir, err, string(out))
		}
	}

	// 2. Explicit `--pkg foo` without `--emit-main` keeps EmitMain=false for library packages.
	libDir := filepath.Join(projectDir, "lib-pkg")
	stdout.Reset()
	stderr.Reset()
	if err := RunMigrate([]string{projectDir, "--out", libDir, "--pkg", "foo", "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunMigrate --pkg foo failed: %v\n%s", err, stderr.String())
	}
	var libReport migrate.Report
	if err := json.Unmarshal(stdout.Bytes(), &libReport); err != nil {
		t.Fatalf("unmarshal libReport: %v", err)
	}
	if libReport.PackageName != "foo" {
		t.Fatalf("libReport.PackageName = %q, want foo", libReport.PackageName)
	}
	if libReport.MainGoPath != "" {
		t.Fatalf("expected empty MainGoPath for --pkg foo, got %q", libReport.MainGoPath)
	}
	if _, err := os.Stat(filepath.Join(libDir, "main.go")); !os.IsNotExist(err) {
		t.Fatalf("did not expect main.go for --pkg foo without --emit-main")
	}

	// 3. Explicit `--no-main` suppresses main.go generation even for default package main.
	noMainDir := filepath.Join(projectDir, "no-main-pkg")
	stdout.Reset()
	stderr.Reset()
	if err := RunMigrate([]string{projectDir, "--out", noMainDir, "--no-main", "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunMigrate --no-main failed: %v\n%s", err, stderr.String())
	}
	var noMainReport migrate.Report
	if err := json.Unmarshal(stdout.Bytes(), &noMainReport); err != nil {
		t.Fatalf("unmarshal noMainReport: %v", err)
	}
	if noMainReport.PackageName != "main" {
		t.Fatalf("noMainReport.PackageName = %q, want main", noMainReport.PackageName)
	}
	if noMainReport.MainGoPath != "" {
		t.Fatalf("expected empty MainGoPath with --no-main, got %q", noMainReport.MainGoPath)
	}
	if _, err := os.Stat(filepath.Join(noMainDir, "main.go")); !os.IsNotExist(err) {
		t.Fatalf("did not expect main.go when --no-main is passed")
	}

	// 4. `--pkg foo --emit-main` continues to fail cleanly.
	errDir := filepath.Join(projectDir, "err-pkg")
	stdout.Reset()
	stderr.Reset()
	if err := RunMigrate([]string{projectDir, "--out", errDir, "--pkg", "foo", "--emit-main"}, &stdout, &stderr); err == nil {
		t.Fatalf("expected error for --pkg foo --emit-main")
	}

	// 5. Usage/help output documents new defaults and next steps.
	stdout.Reset()
	stderr.Reset()
	if err := RunMigrate([]string{"--help"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunMigrate --help failed: %v", err)
	}
	helpText := stderr.String()
	for _, want := range []string{
		"gouri-backend",
		`default "main"`,
		"gouri dev --dir ./gouri-backend",
		"gouri build --dir ./gouri-backend",
	} {
		if !strings.Contains(helpText, want) {
			t.Errorf("migrate --help output missing %q:\n%s", want, helpText)
		}
	}
}

func TestSkillInstallAndPrintCommands(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	// 1. `gouri skill --help` prints usage cleanly.
	var helpOut, helpErr bytes.Buffer
	if err := dispatch([]string{"skill", "--help"}, &helpOut, &helpErr); err != nil {
		t.Fatalf("gouri skill --help failed: %v", err)
	}
	if !strings.Contains(helpOut.String(), "gouri skill install") || !strings.Contains(helpOut.String(), "gouri skill print") {
		t.Fatalf("unexpected gouri skill --help output:\n%s", helpOut.String())
	}

	// 2. Default global `gouri skill install` writes both ~/.claude/skills and ~/.agents/skills.
	var out, errOut bytes.Buffer
	if err := dispatch([]string{"skill", "install"}, &out, &errOut); err != nil {
		t.Fatalf("gouri skill install failed: %v\nstderr:\n%s", err, errOut.String())
	}
	claudePath := filepath.Join(tmpHome, ".claude", "skills", "tauri-to-gouri", "SKILL.md")
	agentsPath := filepath.Join(tmpHome, ".agents", "skills", "tauri-to-gouri", "SKILL.md")
	for _, want := range []string{claudePath, agentsPath, "/tauri-to-gouri ./your-tauri-app"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("skill install output missing %q:\n%s", want, out.String())
		}
	}
	for _, p := range []string{claudePath, agentsPath} {
		gotBytes, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		if !bytes.Equal(gotBytes, migrate.SkillContent()) {
			t.Fatalf("installed %s differs from embedded SKILL.md", p)
		}
	}

	// 3. `gouri skill install --target claude --json` in a clean HOME.
	claudeOnlyHome := t.TempDir()
	t.Setenv("HOME", claudeOnlyHome)
	out.Reset()
	errOut.Reset()
	if err := dispatch([]string{"skill", "install", "--target", "claude", "--json"}, &out, &errOut); err != nil {
		t.Fatalf("gouri skill install --target claude --json failed: %v\n%s", err, errOut.String())
	}
	var rep migrate.SkillInstallReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal skill install JSON: %v\nraw:\n%s", err, out.String())
	}
	wantClaudeOnly := filepath.Join(claudeOnlyHome, ".claude", "skills", "tauri-to-gouri", "SKILL.md")
	if len(rep.InstalledPaths) != 1 || rep.InstalledPaths[0] != wantClaudeOnly {
		t.Fatalf("unexpected InstalledPaths: %+v", rep.InstalledPaths)
	}
	if _, err := os.Stat(filepath.Join(claudeOnlyHome, ".agents")); !os.IsNotExist(err) {
		t.Fatalf("did not expect .agents dir for --target claude")
	}

	// 4. `gouri skill install --local` installs into current working directory.
	localWorkDir := t.TempDir()
	t.Chdir(localWorkDir)
	out.Reset()
	errOut.Reset()
	if err := dispatch([]string{"skill", "install", "--local", "--json"}, &out, &errOut); err != nil {
		t.Fatalf("gouri skill install --local --json failed: %v\n%s", err, errOut.String())
	}
	var localRep migrate.SkillInstallReport
	if err := json.Unmarshal(out.Bytes(), &localRep); err != nil {
		t.Fatalf("unmarshal local skill install JSON: %v", err)
	}
	if localRep.Scope != "local" || len(localRep.InstalledPaths) != 2 {
		t.Fatalf("unexpected local report: %+v", localRep)
	}
	for _, rel := range []string{
		filepath.Join(".claude", "skills", "tauri-to-gouri", "SKILL.md"),
		filepath.Join(".agents", "skills", "tauri-to-gouri", "SKILL.md"),
	} {
		gotBytes, err := os.ReadFile(filepath.Join(localWorkDir, rel))
		if err != nil {
			t.Fatalf("read local installed %s: %v", rel, err)
		}
		if !bytes.Equal(gotBytes, migrate.SkillContent()) {
			t.Fatalf("local installed %s differs from embedded SKILL.md", rel)
		}
	}

	// 5. `gouri skill install --dir <custom-dir>`.
	customDir := filepath.Join(t.TempDir(), "my-skills")
	out.Reset()
	errOut.Reset()
	if err := dispatch([]string{"skill", "install", "--dir", customDir}, &out, &errOut); err != nil {
		t.Fatalf("gouri skill install --dir failed: %v\n%s", err, errOut.String())
	}
	customFile := filepath.Join(customDir, "tauri-to-gouri", "SKILL.md")
	gotCustom, err := os.ReadFile(customFile)
	if err != nil {
		t.Fatalf("read custom installed %s: %v", customFile, err)
	}
	if !bytes.Equal(gotCustom, migrate.SkillContent()) {
		t.Fatalf("custom installed %s differs from embedded SKILL.md", customFile)
	}

	// 6. `gouri skill print` emits byte-identical SKILL.md to stdout.
	out.Reset()
	errOut.Reset()
	if err := dispatch([]string{"skill", "print"}, &out, &errOut); err != nil {
		t.Fatalf("gouri skill print failed: %v\n%s", err, errOut.String())
	}
	if !bytes.Equal(out.Bytes(), migrate.SkillContent()) {
		t.Fatalf("gouri skill print output differs from embedded SKILL.md")
	}
}

func TestMigrateRetainsTauriFrontendAndConfiguration(t *testing.T) {
	root := repoRootDir(t)
	for _, mode := range []string{"default", "no-compat"} {
		t.Run(mode, func(t *testing.T) {
			project := filepath.Join(t.TempDir(), "app")
			copyDirTree(t, filepath.Join(root, "examples", "tauri-legacy-fixture"), project)
			// Use the original Tauri packages, with no bundler aliases.
			for rel, data := range map[string]string{
				"package.json": `{"name":"app","private":true,"dependencies":{"@tauri-apps/api":"^2.0.0","@tauri-apps/plugin-dialog":"^2.0.0"}}`,
				"src/main.ts": `import { invoke } from '@tauri-apps/api/core'
import { open } from '@tauri-apps/plugin-dialog'
void invoke('open_file', { path: await open() })
`,
				"vite.config.ts":       "export default { clearScreen: false }\n",
				"tsconfig.json":        `{"compilerOptions":{"target":"ES2022"}}`,
				"src-tauri/Cargo.toml": "[package]\nname = \"app\"\nversion = \"0.1.0\"\n[dependencies]\ntauri = \"2\"\ntauri-plugin-dialog = \"2\"\n",
			} {
				if err := os.WriteFile(filepath.Join(project, rel), []byte(data), 0644); err != nil {
					t.Fatal(err)
				}
			}
			original := map[string][]byte{}
			err := filepath.WalkDir(project, func(file string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				original[file], err = os.ReadFile(file)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			args := []string{project, "--gouri-replace", root}
			if mode == "no-compat" {
				args = append(args, "--no-compat")
			}
			var out, stderr bytes.Buffer
			if err := RunMigrate(args, &out, &stderr); err != nil {
				t.Fatalf("%v\n%s", err, stderr.String())
			}
			for path, was := range original {
				got, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(got, was) {
					t.Errorf("migration changed %s: %v", path, err)
				}
			}
			for _, msg := range []string{"Keep the original @tauri-apps/api", "@tauri-apps/plugin-dialog"} {
				if !strings.Contains(out.String(), msg) {
					t.Errorf("missing %q in %s", msg, out.String())
				}
			}
			if strings.Contains(out.String(), "wiring frontend aliases") || (mode == "no-compat" && strings.Contains(out.String(), ".gouri/tauri-compat")) {
				t.Errorf("unexpected frontend guidance: %s", out.String())
			}
		})
	}
}

func TestMigrateSkillGuidanceAndInstallFlag(t *testing.T) {
	repoRoot := repoRootDir(t)
	fixtureSrc := filepath.Join(repoRoot, "examples", "tauri-legacy-fixture")

	prevDefault := defaultGouriRepo
	defaultGouriRepo = repoRoot
	defer func() { defaultGouriRepo = prevDefault }()

	// 1. Fresh HOME with no skill installed: human summary prints install instructions; JSON has skillInstalled=false.
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	projectDir := filepath.Join(t.TempDir(), "sample-tauri-app")
	copyDirTree(t, fixtureSrc, projectDir)

	var stdout, stderr bytes.Buffer
	if err := RunMigrate([]string{projectDir}, &stdout, &stderr); err != nil {
		t.Fatalf("RunMigrate (no skill) failed: %v\n%s", err, stderr.String())
	}
	notInstalledSummary := stdout.String()
	for _, want := range []string{
		"deterministic scaffold",
		"tauri-to-gouri",
		"1. Install the skill:   gouri skill install",
		"2. Run in your agent:   /tauri-to-gouri " + projectDir,
	} {
		if !strings.Contains(notInstalledSummary, want) {
			t.Errorf("not-installed migrate summary missing %q:\n%s", want, notInstalledSummary)
		}
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunMigrate([]string{projectDir, "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunMigrate --json (no skill) failed: %v\n%s", err, stderr.String())
	}
	var jsonMap map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &jsonMap); err != nil {
		t.Fatalf("unmarshal migrate JSON: %v", err)
	}
	if got, ok := jsonMap["skillInstalled"].(bool); !ok || got {
		t.Fatalf("expected skillInstalled=false, got %#v", jsonMap["skillInstalled"])
	}
	if got, _ := jsonMap["skillInstallCommand"].(string); got != "gouri skill install" {
		t.Fatalf("expected skillInstallCommand=%q, got %#v", "gouri skill install", jsonMap["skillInstallCommand"])
	}

	// 2. Run with --install-skill: installs skill and reports Skill installed in human summary + JSON.
	stdout.Reset()
	stderr.Reset()
	if err := RunMigrate([]string{projectDir, "--install-skill"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunMigrate --install-skill failed: %v\n%s", err, stderr.String())
	}
	installedSummary := stdout.String()
	claudeSkillPath := filepath.Join(tmpHome, ".claude", "skills", "tauri-to-gouri", "SKILL.md")
	agentsSkillPath := filepath.Join(tmpHome, ".agents", "skills", "tauri-to-gouri", "SKILL.md")
	for _, want := range []string{
		"Skill installed:",
		claudeSkillPath,
		agentsSkillPath,
		"Run in your agent: /tauri-to-gouri " + projectDir,
	} {
		if !strings.Contains(installedSummary, want) {
			t.Errorf("installed migrate summary missing %q:\n%s", want, installedSummary)
		}
	}
	if strings.Contains(installedSummary, "1. Install the skill:") {
		t.Errorf("installed migrate summary should not ask user to install skill again:\n%s", installedSummary)
	}

	// 3. Subsequent `gouri migrate --json` detects installed skill.
	stdout.Reset()
	stderr.Reset()
	if err := RunMigrate([]string{projectDir, "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunMigrate --json (installed) failed: %v\n%s", err, stderr.String())
	}
	var rep migrate.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal installed migrate report: %v", err)
	}
	if !rep.SkillInstalled {
		t.Fatalf("expected SkillInstalled=true after --install-skill")
	}
	if rep.SkillInstallCommand != "gouri skill install" {
		t.Fatalf("SkillInstallCommand = %q, want %q", rep.SkillInstallCommand, "gouri skill install")
	}
	if len(rep.SkillInstalledPaths) != 2 {
		t.Fatalf("expected 2 SkillInstalledPaths, got %v", rep.SkillInstalledPaths)
	}
}

func TestInitDefaultsGouriRepoReplaceAndBuildsExternally(t *testing.T) {
	repoRoot := repoRootDir(t)

	prevDefault := defaultGouriRepo
	defaultGouriRepo = repoRoot
	defer func() { defaultGouriRepo = prevDefault }()

	// 1. Default repo fallback without --gouri-replace flag
	tmpRoot := t.TempDir()
	appDir := filepath.Join(tmpRoot, "default-repo-app")
	var initOut, initErr bytes.Buffer
	if err := dispatch([]string{"init", "default-repo-app", "--dir", appDir, "--json"}, &initOut, &initErr); err != nil {
		t.Fatalf("init without --gouri-replace failed: %v\n%s", err, initErr.String())
	}
	var report InitReport
	if err := json.Unmarshal(initOut.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal init report: %v", err)
	}
	if report.GouriReplace != repoRoot {
		t.Fatalf("GouriReplace = %q, want %q", report.GouriReplace, repoRoot)
	}
	if _, err := os.Stat(filepath.Join(appDir, "go.sum")); err != nil {
		t.Fatalf("expected go.sum copied when defaultGouriRepo resolved: %v", err)
	}

	// Verify `gouri dev --smoke-test` works cleanly on the generated app.
	if !guitest.Enabled() {
		t.Log("skipping gouri dev --smoke-test (init verified): " + guitest.SkipReason("it"))
	} else if isWindowsSession0() {
		t.Log("skipping interactive WebView2 --smoke-test on Windows Session 0 (init verified)")
	} else {
		guitest.LockDesktop(t)
		var devOut, devErr bytes.Buffer
		if err := dispatch([]string{"dev", "--dir", appDir, "--smoke-test", "--timeout", "30s"}, &devOut, &devErr); err != nil {
			t.Fatalf("dev --smoke-test failed: %v\nstdout:\n%s\nstderr:\n%s", err, devOut.String(), devErr.String())
		}
		if !strings.Contains(devErr.String(), `"smoke.pass"`) {
			t.Fatalf("expected smoke.pass in stderr:\n%s", devErr.String())
		}
	}

	// 2. GOURI_REPO_PATH overrides empty defaultGouriRepo
	defaultGouriRepo = ""
	t.Setenv("GOURI_REPO_PATH", repoRoot)
	envAppDir := filepath.Join(tmpRoot, "env-repo-app")
	initOut.Reset()
	initErr.Reset()
	if err := dispatch([]string{"init", "env-repo-app", "--dir", envAppDir, "--json"}, &initOut, &initErr); err != nil {
		t.Fatalf("init with GOURI_REPO_PATH failed: %v\n%s", err, initErr.String())
	}
	var envReport InitReport
	if err := json.Unmarshal(initOut.Bytes(), &envReport); err != nil {
		t.Fatalf("unmarshal env init report: %v", err)
	}
	if envReport.GouriReplace != repoRoot {
		t.Fatalf("env GouriReplace = %q, want %q", envReport.GouriReplace, repoRoot)
	}
}

func TestStarHintGating(t *testing.T) {
	alwaysTTY := func(io.Writer) bool { return true }
	neverTTY := func(io.Writer) bool { return false }
	envMap := func(vals map[string]string) func(string) string {
		return func(k string) string { return vals[k] }
	}

	var buf bytes.Buffer
	if !shouldPrintStarHint(&buf, false, envMap(nil), alwaysTTY) {
		t.Fatal("expected star hint on interactive TTY with no opt-out env")
	}
	if shouldPrintStarHint(&buf, true, envMap(nil), alwaysTTY) {
		t.Fatal("must not print star hint when --json is enabled")
	}
	if shouldPrintStarHint(&buf, false, envMap(nil), neverTTY) {
		t.Fatal("must not print star hint on non-TTY writer")
	}
	if shouldPrintStarHint(nil, false, envMap(nil), alwaysTTY) {
		t.Fatal("must not print star hint on nil writer")
	}
	if shouldPrintStarHint(&buf, false, envMap(map[string]string{"GOURI_NO_HINT": "1"}), alwaysTTY) {
		t.Fatal("must not print star hint when GOURI_NO_HINT=1")
	}
	if shouldPrintStarHint(&buf, false, envMap(map[string]string{"CI": "true"}), alwaysTTY) {
		t.Fatal("must not print star hint when CI=true")
	}

	// Verify real ModeCharDevice gating rejects bytes.Buffer and os.Pipe().
	if isInteractiveTTY(&buf) {
		t.Fatal("bytes.Buffer must not be treated as a TTY")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() failed: %v", err)
	}
	defer r.Close()
	defer w.Close()
	if isInteractiveTTY(w) {
		t.Fatal("os.Pipe writer must not be treated as a TTY")
	}

	// Verify RunInit and RunMigrate never append the star hint to non-TTY buffers.
	tmpRoot := t.TempDir()
	initDir := filepath.Join(tmpRoot, "hint-init-app")
	var initOut, initErr bytes.Buffer
	if err := dispatch([]string{"init", "hint-init-app", "--dir", initDir, "--gouri-replace", repoRootDir(t)}, &initOut, &initErr); err != nil {
		t.Fatalf("dispatch init failed: %v\n%s", err, initErr.String())
	}
	if strings.Contains(initOut.String(), starHintLine) {
		t.Fatalf("init printed star hint to non-TTY buffer:\n%s", initOut.String())
	}
}
