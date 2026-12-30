package desktopadapter

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

const restartEnv = "GOURI_RESTART_TEST"

// The program starts itself again once, with the same arguments, and the first process goes on
// until it ends by itself.
func TestRestartStartsTheProgram(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which writes files")
	const strange = `-test.v=false`
	if dir := os.Getenv(restartEnv); dir != "" {
		first := os.Mkdir(filepath.Join(dir, "first"), 0o755) == nil
		name := "second"
		if first {
			name = "error"
			if err := Restart(tauriutils.Env{ArgsOS: os.Args}, ""); err == nil {
				name = "returned"
			}
		}
		// Written elsewhere first, so that nobody reads half of it.
		tmp := filepath.Join(dir, name+".tmp")
		_ = os.WriteFile(tmp, []byte(strings.Join(os.Args[1:], "\n")), 0o644)
		_ = os.Rename(tmp, filepath.Join(dir, name))
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// As Tauri, a restart refuses a path with a link on macOS, where temporary folders have one.
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	args := []string{"-test.run=^TestRestartStartsTheProgram$", strange, "--", `a "quoted" word`, "", `back\slash\`, "ü"}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), restartEnv+"="+dir, "APPIMAGE=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if _, err := os.Stat(filepath.Join(dir, "returned")); err != nil {
		t.Fatal("Restart failed or did not return:", err)
	}
	var got []byte
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if got, err = os.ReadFile(filepath.Join(dir, "second")); err == nil {
			break
		}
	}
	if want := strings.Join(args, "\n"); err != nil || string(got) != want {
		t.Errorf("%v\ngot  %q\nwant %q", err, got, want)
	}
}

type scriptedProcess struct {
	os       string
	exe      string
	startErr error
	openCode int
	openErr  error
	spawnErr error
	plist    string
	calls    []string
}

func (p *scriptedProcess) OS() string                     { return p.os }
func (p *scriptedProcess) StartupBinary() (string, error) { return p.exe, p.startErr }
func (p *scriptedProcess) ReadFile(string) ([]byte, error) {
	if p.plist == "" {
		return nil, os.ErrNotExist
	}
	return []byte(p.plist), nil
}
func (p *scriptedProcess) RunOutput(s tauri.SpawnSpec) ([]byte, int, error) {
	p.calls = append(p.calls, s.Path)
	return nil, p.openCode, p.openErr
}
func (p *scriptedProcess) Spawn(s tauri.SpawnSpec) error {
	p.calls = append(p.calls, s.Path)
	return p.spawnErr
}
func (p *scriptedProcess) Exit(int) { panic("the process ends") }

func TestRestartTellsTheResult(t *testing.T) {
	fault := errors.New("fault")
	const bundle = "/Applications/Demo.app/Contents/MacOS/demo"
	image := "/home/demo.AppImage"
	for name, c := range map[string]struct {
		process scriptedProcess
		image   *string
		want    error
		calls   []string
	}{
		"started":           {process: scriptedProcess{os: "linux", exe: "/demo"}, calls: []string{"/demo"}},
		"not started":       {process: scriptedProcess{os: "linux", exe: "/demo", spawnErr: fault}, want: fault, calls: []string{"/demo"}},
		"no path":           {process: scriptedProcess{os: "windows", startErr: fault}, want: fault},
		"AppImage":          {process: scriptedProcess{os: "linux", startErr: fault}, image: &image, calls: []string{image}},
		"opened":            {process: scriptedProcess{os: "darwin", exe: bundle}, calls: []string{"/usr/bin/open"}},
		"open is missing":   {process: scriptedProcess{os: "darwin", exe: bundle, openErr: fault}, calls: []string{"/usr/bin/open", bundle}},
		"open fails":        {process: scriptedProcess{os: "darwin", exe: bundle, openCode: 1}, calls: []string{"/usr/bin/open", bundle}},
		"nothing helps":     {process: scriptedProcess{os: "darwin", exe: bundle, openCode: 1, spawnErr: fault}, want: fault, calls: []string{"/usr/bin/open", bundle}},
		"outside a program": {process: scriptedProcess{os: "darwin", exe: "/demo"}, calls: []string{"/demo"}},
	} {
		err := restart(&c.process, tauri.Env{ArgsOS: []string{"demo"}, AppImage: c.image})
		if err != c.want || !reflect.DeepEqual(c.process.calls, c.calls) {
			t.Errorf("%s: %v after %q, want %v after %q", name, err, c.process.calls, c.want, c.calls)
		}
	}
}

func TestCommandOfARestart(t *testing.T) {
	// Not the ones of the process, which it can change.
	t.Setenv("APPIMAGE", "/home/other.AppImage")
	if env := processEnv(tauriutils.Env{ArgsOS: []string{"demo", "open"}, AppImage: "/home/demo.AppImage"}, "2.12.2"); env.TauriCrateVersion != "2.12.2" || env.AppImage == nil || *env.AppImage != "/home/demo.AppImage" || !reflect.DeepEqual(env.ArgsOS, []string{"demo", "open"}) {
		t.Error(env)
	}
	if env := processEnv(tauriutils.Env{}, ""); env.AppImage != nil {
		t.Error("an unset APPIMAGE counts")
	}
	if env := processEnv(tauriutils.Env{AppImageSet: true}, ""); env.AppImage == nil || *env.AppImage != "" {
		t.Error("lost explicitly empty APPIMAGE")
	}
	c := command(tauri.SpawnSpec{Path: "demo"})
	if c.Stdin != os.Stdin || c.Stdout != os.Stdout || c.Stderr != os.Stderr || c.SysProcAttr != nil {
		t.Error("the new process does not share the console:", c)
	}
	c = command(tauri.SpawnSpec{Path: "demo", NullStdin: true, NullStdout: true, NullStderr: true, NewProcessGroup: true})
	if c.Stdin != nil || c.Stdout != nil || c.Stderr != nil || (c.SysProcAttr != nil) != (runtime.GOOS != "windows") {
		t.Error("the new process is not on its own:", c)
	}
}

func TestRunOutputOfAProcess(t *testing.T) {
	guitest.Headless(t, "the test program starts itself for this test only, which writes to stderr")
	if dir := os.Getenv(restartEnv); dir != "" {
		_, _ = os.Stderr.WriteString("why")
		os.Exit(3)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(restartEnv, "x")
	stderr, code, err := hostProcess{}.RunOutput(tauri.SpawnSpec{Path: exe, Args: []string{"-test.run=^TestRunOutputOfAProcess$"}, NullStdin: true})
	if string(stderr) != "why" || code != 3 || err != nil {
		t.Error(string(stderr), code, err)
	}
	if _, _, err := (hostProcess{}).RunOutput(tauri.SpawnSpec{Path: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Error("a missing program is not an error")
	}
}
