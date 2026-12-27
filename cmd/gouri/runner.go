package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func runnerFlag(fs *flag.FlagSet) *string {
	name := fs.String("runner", "", "Executable for the project's Tauri build runner")
	fs.StringVar(name, "r", "", "Alias of --runner")
	return name
}

// The CLI override replaces the whole runner (including cwd and args) but
// does not modify the application's embedded configuration.
func overrideRunner(b *core.BuildConfig, name string) {
	if name != "" {
		b.Runner, _ = json.Marshal(name)
	}
}

type buildRunner struct {
	name, dir                   string
	args, features, devDefaults []string
}

func resolveBuildRunner(dir string, b core.BuildConfig) (*buildRunner, error) {
	r, err := tauriutils.UnmarshalRunnerConfigJSON(b.Runner)
	if err != nil {
		return nil, fmt.Errorf("build.runner: %w", err)
	}
	if r == nil || (r.GetCmd() == "cargo" && r.GetCwd() == nil && r.GetArgs() == nil) {
		return nil, nil
	}
	if r.GetCmd() == "" {
		return nil, errors.New("build.runner: empty executable name")
	}
	root := func(base, child string) string {
		p := filepath.FromSlash(child)
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(base, p)
	}
	dir = root(dir, b.RunnerBaseDir)
	if cwd := r.GetCwd(); cwd != nil {
		dir = root(dir, *cwd)
	}
	runner := &buildRunner{name: r.GetCmd(), dir: dir, features: b.Features, devDefaults: b.RunnerDevFeatures}
	if args := r.GetArgs(); args != nil {
		runner.args = *args
	}
	return runner, nil
}

// Match tauri-cli 2.12.6 interface/rust/desktop.rs::cargo_command. Runner
// options precede the driver's arguments and are never parsed as shell text.
func (r *buildRunner) arguments(dev bool, appArgs []string) []string {
	verb := "build"
	if dev {
		verb = "run"
	}
	args := append([]string{verb}, r.args...)
	features := slices.Clone(r.features)
	if dev {
		args = append(args, "--no-default-features")
		features = append(features, r.devDefaults...)
	} else {
		// build.rs includes configured features in the build options; the
		// interface prepends them again when creating the desktop command.
		args = append(args, "--bins")
		features = append(features, r.features...)
		features = append(features, "tauri/custom-protocol")
	}
	if len(features) > 0 {
		args = append(args, "--features", strings.Join(features, ","))
	}
	if dev {
		return append(append(args, "--color", "always", "--"), appArgs...)
	}
	return append(args, "--release")
}

// A Tauri runner commonly sets environment variables and delegates to cargo
// with the arguments it received. Scope the Go delegate to this invocation.
// Neither the project nor the machine's installed tools are modified.
type runnerTask struct {
	ProjectDir    string
	BuildArgs     []string
	DevBinary     string
	OriginalCargo *string
}

const runnerTaskEnv = "GOURI_RUNNER_TASK"

func runnerEntry() (bool, error) {
	dir := os.Getenv(runnerTaskEnv)
	if dir == "" {
		return false, nil
	}
	exe, err := os.Executable()
	if err != nil || filepath.Base(exe) != "cargo"+hostExeSuffix() {
		return false, nil
	}
	// A symlinked temp directory (e.g. /var on macOS) can have a different
	// spelling in os.Executable.
	src, err := os.Stat(filepath.Join(dir, filepath.Base(exe)))
	if err != nil {
		return false, nil
	}
	self, err := os.Stat(exe)
	if err != nil || !os.SameFile(self, src) {
		return false, nil
	}
	return true, runRunnerTask(dir, os.Args[1:])
}

type runnerInvocation struct {
	*exec.Cmd
	dir string
}

func (p *runnerInvocation) close() { _ = os.RemoveAll(p.dir) }

func (r *buildRunner) command(task runnerTask, env, appArgs []string) (*runnerInvocation, error) {
	bin, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "gouri-runner-")
	if err != nil {
		return nil, err
	}
	p := &runnerInvocation{dir: dir}
	tool := filepath.Join(dir, "cargo"+hostExeSuffix())
	// A private copy also works on Windows and across filesystems.
	if err = copyRegularFile(bin, tool); err != nil {
		p.close()
		return nil, fmt.Errorf("prepare build.runner: %w", err)
	}
	if cargo, ok := os.LookupEnv("CARGO"); ok {
		task.OriginalCargo = &cargo
	}
	data, err := json.Marshal(task)
	if err != nil {
		p.close()
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(dir, "task.json"), data, 0600); err != nil {
		p.close()
		return nil, err
	}
	name := r.name
	if name == "cargo" {
		name = tool
	}
	cmd := exec.Command(name, r.arguments(task.DevBinary != "", appArgs)...)
	cmd.Dir = r.dir
	cmd.Env = upsertEnv(env, runnerTaskEnv, dir)
	cmd.Env = upsertEnv(cmd.Env, "CARGO", tool)
	cmd.Env = upsertEnv(cmd.Env, "PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	p.Cmd = cmd
	return p, nil
}

// An old executable in the output folder is not evidence that this
// invocation produced a new build.
func (p *runnerInvocation) build(stderr io.Writer) error {
	p.Stdout = stderr
	p.Stderr = stderr
	if err := p.Run(); err != nil {
		return &exitCodeError{code: 1, err: fmt.Errorf("build.runner failed: %w", err)}
	}
	if _, err := os.Stat(filepath.Join(p.dir, "built")); err != nil {
		return errors.New("build.runner returned without delegating cargo build to Gouri")
	}
	return nil
}

// Called only as the runner's private cargo entry point. Restore tool lookup
// before compiling or launching the application. Runner changes to the rest
// of the environment are inherited.
func runRunnerTask(dir string, args []string) error {
	data, err := os.ReadFile(filepath.Join(dir, "task.json"))
	if err != nil {
		return err
	}
	var task runnerTask
	if err = json.Unmarshal(data, &task); err != nil {
		return err
	}
	var cmd *exec.Cmd
	if len(args) > 0 && args[0] == "build" && len(task.BuildArgs) > 0 {
		cmd = exec.Command("go", task.BuildArgs...)
		cmd.Dir = task.ProjectDir
	} else if len(args) > 0 && args[0] == "run" && task.DevBinary != "" {
		var pass []string
		if i := slices.Index(args, "--"); i >= 0 {
			pass = args[i+1:]
		}
		cmd = exec.Command(task.DevBinary, pass...)
	} else {
		return errors.New("this build.runner can only delegate cargo build or cargo run for the current Go project")
	}
	env := removeEnv(removeEnv(os.Environ(), runnerTaskEnv), "CARGO")
	if task.OriginalCargo != nil {
		env = upsertEnv(env, "CARGO", *task.OriginalCargo)
	}
	paths := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(p string) bool { return filepath.Clean(p) == dir })
	cmd.Env = upsertEnv(env, "PATH", strings.Join(paths, string(os.PathListSeparator)))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	if task.DevBinary == "" {
		return os.WriteFile(filepath.Join(dir, "built"), nil, 0600)
	}
	return nil
}
