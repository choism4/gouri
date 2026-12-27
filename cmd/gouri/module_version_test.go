package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/migrate"
)

const (
	oldPseudo = "v0.1.2-0.20261207100312-78976f0166ed"
	newPseudo = "v0.8.1-0.20270102030405-0123456789ab"
)

// fakeGouriProxy serves small stand-ins for Gouri modules from a folder, so the
// go command resolves versions without a network.
func fakeGouriProxy(t *testing.T) {
	t.Helper()
	proxy := t.TempDir()
	add := func(path, version, goMod, src string) {
		dir := filepath.Join(proxy, filepath.FromSlash(path), "@v")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		var archive bytes.Buffer
		zw := zip.NewWriter(&archive)
		for name, body := range map[string]string{"go.mod": goMod, "lib.go": src} {
			w, err := zw.Create(path + "@" + version + "/" + name)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(body))
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		info := fmt.Sprintf(`{"Version":%q,"Time":"2026-12-07T10:03:12Z"}`, version)
		for ext, body := range map[string][]byte{".info": []byte(info), ".mod": []byte(goMod), ".zip": archive.Bytes()} {
			if err := os.WriteFile(filepath.Join(dir, version+ext), body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	gouriMod := "module " + gouriModulePath + "\n\ngo 1.25.0\n"
	for _, v := range []string{"v0.4.1", oldPseudo, "v0.5.0", "v0.7.0", "v0.8.0", newPseudo} {
		add(gouriModulePath, v, gouriMod, "package gouri\n")
	}
	add("example.com/fork", "v0.1.0", gouriMod, "package gouri\n")
	add("example.com/addon", "v1.0.0", "module example.com/addon\n\ngo 1.25.0\n\nrequire "+gouriModulePath+" v0.8.0\n",
		"package addon\n\nimport _ \""+gouriModulePath+"\"\n")

	t.Setenv("GOPROXY", "file:///"+strings.TrimPrefix(filepath.ToSlash(proxy), "/"))
	t.Setenv("GONOSUMDB", "*")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOMODCACHE", t.TempDir())
	t.Setenv("GOFLAGS", "-modcacherw")
	t.Setenv("GOWORK", "")
	t.Setenv("GOOS", "")
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const tinyMain = "package main\n\nimport _ \"" + gouriModulePath + "\"\n\nfunc main() {}\n"

func tinyGoMod(lines ...string) string {
	return "module tiny\n\ngo 1.25.0\n\n" + strings.Join(lines, "\n") + "\n"
}

func TestGoBuildWarnsAboutAnOldGouri(t *testing.T) {
	fakeGouriProxy(t)
	require := "require " + gouriModulePath + " "
	replace := "replace " + gouriModulePath + " => "
	localGouri := map[string]string{
		"gouri/go.mod": "module " + gouriModulePath + "\n\ngo 1.25.0\n",
		"gouri/lib.go": "package gouri\n",
	}
	goGet := "go get " + gouriModulePath + "@v0.8.0"

	tests := []struct {
		name   string
		goMod  string
		main   string
		files  map[string]string
		vendor bool
		want   []string // empty: no warning
	}{
		{name: "old release", goMod: tinyGoMod(require + "v0.4.1"), want: []string{"v0.4.1", goGet}},
		{name: "version written by old gouri init", goMod: tinyGoMod(require + oldPseudo), want: []string{oldPseudo, goGet}},
		{name: "vendored old release", goMod: tinyGoMod(require + "v0.4.1"), vendor: true, want: []string{"v0.4.1", goGet}},
		{name: "previous baseline", goMod: tinyGoMod(require + "v0.5.0"), want: []string{"v0.5.0", goGet}},
		{name: "previous release", goMod: tinyGoMod(require + "v0.7.0"), want: []string{"v0.7.0", goGet}},
		{name: "first good release", goMod: tinyGoMod(require + "v0.8.0")},
		{name: "commit after the release", goMod: tinyGoMod(require + newPseudo)},
		{name: "replaced by a local folder", goMod: tinyGoMod(require+"v0.4.1", replace+"./gouri"), files: localGouri},
		{name: "replaced by a fork", goMod: tinyGoMod(require+"v0.4.1", replace+"example.com/fork v0.1.0")},
		{name: "replaced by a good release", goMod: tinyGoMod(require+"v0.4.1", replace+gouriModulePath+" v0.8.0")},
		{name: "held back by a replace line", goMod: tinyGoMod(require+"v0.8.0", replace+gouriModulePath+" v0.4.1"),
			want: []string{"v0.4.1", "replace line"}},
		{name: "workspace with a local Gouri", goMod: tinyGoMod(require + "v0.4.1"),
			files: map[string]string{
				"go.work": "go 1.25.0\n\nuse (\n\t.\n\t./gouri\n)\n", "gouri/go.mod": localGouri["gouri/go.mod"], "gouri/lib.go": localGouri["gouri/lib.go"]}},
		{name: "workspace that replaces Gouri", goMod: tinyGoMod(require + "v0.4.1"),
			files: map[string]string{"go.work": "go 1.25.0\n\nuse .\n\n" + replace + gouriModulePath + " v0.8.0\n"}},
		{name: "raised by another module", goMod: tinyGoMod(require+"v0.4.1", "require example.com/addon v1.0.0"),
			main: strings.Replace(tinyMain, "import _", "import _ \"example.com/addon\"\nimport _", 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, tt.files)
			src := tt.main
			if src == "" {
				src = tinyMain
			}
			writeFiles(t, dir, map[string]string{"go.mod": tt.goMod, "main.go": src})
			steps := [][]string{{"mod", "tidy", "-e"}}
			if tt.vendor {
				steps = append(steps, []string{"mod", "vendor"})
			}
			for _, args := range steps {
				cmd := exec.Command("go", args...)
				cmd.Dir = dir
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("go %v: %v\n%s", args, err, out)
				}
			}
			for _, release := range []bool{true, false} {
				var stderr bytes.Buffer
				if err := runGoBuild(dir, filepath.Join(t.TempDir(), "tiny"+hostExeSuffix()), release, &stderr); err != nil {
					t.Fatal(err)
				}
				got := stderr.String()
				if len(tt.want) == 0 && got != "" {
					t.Fatalf("release=%v: false warning:\n%s", release, got)
				}
				for _, want := range tt.want {
					if !strings.Contains(got, want) {
						t.Fatalf("release=%v: warning lacks %q:\n%s", release, want, got)
					}
				}
			}
		})
	}
}

func TestVersionBefore(t *testing.T) {
	for v, want := range map[string]bool{
		"v0.1.0": true, "v0.4.1": true, "v0.4.10": true, oldPseudo: true,
		"v0.4.2-0.20261222000000-0123456789ab": true, "v0.5.0-rc.1": true,
		"v0.5.0": false, "v0.5.0+local": false, newPseudo: false, "v0.10.0": false, "v1.0.0": false,
		"": false, "(devel)": false, "v0.5": false, "vX.1.0": false,
	} {
		if got := versionBefore(v, "v0.5.0"); got != want {
			t.Errorf("versionBefore(%q) = %v, want %v", v, got, want)
		}
	}
}

func oldGouriApp(t *testing.T) string {
	t.Helper()
	fakeGouriProxy(t)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":          tinyGoMod("require " + gouriModulePath + " v0.4.1"),
		"main.go":         tinyMain,
		"dist/index.html": "<p>tiny</p>",
		"gouri.conf.json": `{"productName":"tiny","version":"1.0.0","identifier":"org.example.tiny","build":{"frontendDist":"dist"}}`,
	})
	return dir
}

func TestBuildAndDevSucceedWithAWarningForAnOldGouri(t *testing.T) {
	dir := oldGouriApp(t)
	for _, args := range [][]string{
		{"build", "--dir", dir, "--out", filepath.Join(t.TempDir(), "out"), "--json"},
		{"dev", "--dir", dir, "--smoke-test", "--timeout", "60s"},
	} {
		var stdout, stderr bytes.Buffer
		if err := dispatch(args, &stdout, &stderr); err != nil {
			t.Fatalf("gouri %s must only warn: %v\n%s", args[0], err, stderr.String())
		}
		if n := strings.Count(stderr.String(), "go get "+gouriModulePath); n != 1 {
			t.Errorf("gouri %s: %d warnings on stderr, want 1:\n%s", args[0], n, stderr.String())
		}
		if strings.Contains(stdout.String(), "warning") {
			t.Errorf("gouri %s: warning on stdout:\n%s", args[0], stdout.String())
		}
		if args[0] == "build" && !json.Valid(stdout.Bytes()) {
			t.Errorf("--json output is not JSON:\n%s", stdout.String())
		}
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestDevWarnsOnceWhileWatching(t *testing.T) {
	dir := oldGouriApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr lockedBuffer
	done := make(chan error, 1)
	go func() { done <- runDevWatch(ctx, devProject{dir: dir}, "", &stdout, &stderr) }()
	waitFor := func(what string, n int) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Minute); strings.Count(stdout.String(), what) < n; {
			if time.Now().After(deadline) {
				t.Fatalf("no %q:\n%s%s", what, stdout.String(), stderr.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	waitFor("app exited cleanly", 1)
	writeFiles(t, dir, map[string]string{"main.go": tinyMain + "\n// changed\n"})
	waitFor("app exited cleanly", 2)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(stderr.String(), "gouri: warning"); n != 1 {
		t.Fatalf("%d warnings, want 1:\n%s", n, stderr.String())
	}
}

func TestMigrateAgainSaysWhatItKept(t *testing.T) {
	projectDir := filepath.Join(t.TempDir(), "app")
	copyDirTree(t, filepath.Join(repoRootDir(t), "examples", "tauri-legacy-fixture"), projectDir)
	run := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if err := dispatch(append([]string{"migrate", projectDir}, args...), &stdout, &stderr); err != nil {
			t.Fatalf("migrate: %v\n%s", err, stderr.String())
		}
		return stdout.String()
	}
	if first := run(); strings.Contains(first, "kept") {
		t.Fatalf("the first migration kept nothing:\n%s", first)
	}
	outDir := filepath.Join(projectDir, "gouri-backend")
	mainGo, goMod := filepath.Join(outDir, "main.go"), filepath.Join(outDir, "go.mod")
	writeFiles(t, outDir, map[string]string{"main.go": "package main\n\nfunc main() {}\n"})

	second := run()
	for _, want := range []string{
		"main.go:     " + mainGo + " (kept, not changed)",
		"go.mod:      " + goMod + " (kept, not changed)",
		"Files kept", "go get " + gouriModulePath + "@" + migrate.DefaultGouriModuleVersion, "move it away",
	} {
		if !strings.Contains(second, want) {
			t.Errorf("output lacks %q:\n%s", want, second)
		}
	}
	var report migrate.Report
	if err := json.Unmarshal([]byte(run("--json")), &report); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(report.FilesKept, "\n"); got != goMod+"\n"+mainGo {
		t.Errorf("filesKept = %q", got)
	}
	if body, _ := os.ReadFile(mainGo); string(body) != "package main\n\nfunc main() {}\n" {
		t.Errorf("main.go was changed:\n%s", body)
	}

	if err := os.Remove(mainGo); err != nil {
		t.Fatal(err)
	}
	if third := run(); strings.Contains(third, mainGo+" (kept") || strings.Contains(third, "move it away") {
		t.Errorf("a new main.go is reported as kept:\n%s", third)
	}
}
