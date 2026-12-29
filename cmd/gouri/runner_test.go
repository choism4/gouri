package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// A delegated invocation is a private copy of the current executable.
// In tests that is the test binary. Use the same entry point as the CLI.
func TestMain(m *testing.M) {
	if handled, err := runnerEntry(); handled {
		if err != nil {
			os.Stderr.WriteString(err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestTauriRunnerArguments(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src-tauri")
	backend := filepath.Join(root, "backend")
	if err := os.Mkdir(src, 0755); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{
		"tauri.conf.json": `{"productName":"Notes","identifier":"org.example.notes","version":"2.8.9","build":{"runner":{"cmd":"../demo runner","args":["--message","a b","$literal"],"cwd":"../sub dir"},"features":["foo","bar"]}}`,
		"Cargo.toml": `[package]
name="notes"
version="2.8.9"
[features]
default=["baz","protocol","tauri/custom-protocol"]
protocol=["tauri/custom-protocol"]
`,
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	translated, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{SrcTauriDir: src, OutputDir: backend, ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(translated.ConfigJSON)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := resolveBuildRunner(backend, cfg.Build)
	if err != nil {
		t.Fatal(err)
	}
	if runner == nil || runner.dir != filepath.Join(root, "sub dir") || runner.name != "../demo runner" {
		t.Fatalf("runner %#v", runner)
	}
	// Captured on tauri-cli 2.12.6 with a wrapper recording argv and cwd.
	for _, want := range [][]string{
		{"build", "--message", "a b", "$literal", "--bins", "--features", "foo,bar,foo,bar,tauri/custom-protocol", "--release"},
		{"run", "--message", "a b", "$literal", "--no-default-features", "--features", "foo,bar,baz", "--color", "always", "--"},
	} {
		if got := runner.arguments(want[0] == "run", nil); !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	overrideRunner(&cfg.Build, "replacement")
	r, err := resolveBuildRunner(backend, cfg.Build)
	if err != nil || r == nil || r.name != "replacement" || r.dir != src || len(r.args) != 0 {
		t.Fatalf("override: %#v, %v", r, err)
	}
	overrideRunner(&cfg.Build, "cargo")
	if r, err := resolveBuildRunner(backend, cfg.Build); r != nil || err != nil {
		t.Fatalf("default: %#v, %v", r, err)
	}
}

// Exercise a real wrapper with no installed Cargo dependency. The build
// delegates via CARGO, dev via PATH, and the product sees neither override.
func TestTauriRunnerDelegatesToGo(t *testing.T) {
	root := t.TempDir()
	wrapper := filepath.Join(root, "demo runner"+hostExeSuffix())
	bin := filepath.Join(root, "notes"+hostExeSuffix())
	for name, body := range map[string]string{
		"go.mod": "module example.org/notes\ngo 1.25.0\n",
		"wrapper.go": `package main
import("os";"os/exec")
func main(){
 if os.Args[2]!="a b"{os.Exit(42)}
 if os.Getenv("SKIP_DELEGATION")!=""{return}
 tool:="cargo"
 if os.Args[1]=="build"{tool=os.Getenv("CARGO")}
 args:=append([]string{os.Args[1]},os.Args[3:]...)
 c:=exec.Command(tool,args...)
 c.Env=append(os.Environ(),"NOTES_WRAPPER=active")
 c.Stdout=os.Stdout;c.Stderr=os.Stderr
 if err:=c.Run();err!=nil{panic(err)}
}`,
		"app.go": `package main
import("fmt";"os";"strings")
func main(){
 if os.Getenv("GOURI_RUNNER_TASK")!=""||os.Getenv("CARGO")!="original"||strings.Contains(os.Getenv("PATH"),"gouri-runner-"){os.Exit(52)}
 fmt.Printf("%s %s",os.Getenv("NOTES_WRAPPER"),os.Args[1])
}`,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CARGO", "original")
	t.Setenv("GOWORK", "off")
	t.Setenv("SKIP_DELEGATION", "")
	cmd := exec.Command("go", "build", "-o", wrapper, "wrapper.go")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("runner: %s %v", out, err)
	}
	raw, _ := json.Marshal(map[string]any{"cmd": wrapper, "args": []string{"a b"}})
	r, err := resolveBuildRunner(root, core.BuildConfig{Runner: raw})
	if err != nil {
		t.Fatal(err)
	}
	build := runnerTask{ProjectDir: root, BuildArgs: []string{"build", "-o", bin, "app.go"}}
	invoke := func(task runnerTask, args ...string) *runnerInvocation {
		t.Helper()
		c, err := r.command(task, goEnv(), args)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.close)
		return c
	}
	var log bytes.Buffer
	if err := invoke(build).build(&log); err != nil {
		t.Fatalf("%v: %s", err, log.String())
	}
	dev := invoke(runnerTask{DevBinary: bin}, "with spaces")
	out, err := dev.CombinedOutput()
	if err != nil || string(out) != "active with spaces" {
		t.Fatalf("dev %q: %v", out, err)
	}
	t.Setenv("SKIP_DELEGATION", "1")
	if err := invoke(build).build(io.Discard); err == nil || !strings.Contains(err.Error(), "without delegating") {
		t.Fatalf("accepted stale executable: %v", err)
	}
}
