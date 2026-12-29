package desktopadapter

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"runtime"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Restart starts the program again with the arguments in env, as tauri::process::restart does, for
// Options.Restart. It does not end this process: Run returns after it, and main ends the process.
// Tauri writes a failure to the log and exits all the same; here it is an error.
func Restart(env tauriutils.Env, version string) error {
	return restart(hostProcess{}, processEnv(env, version))
}

func processEnv(env tauriutils.Env, version string) tauri.Env {
	out := tauri.Env{ArgsOS: env.ArgsOS, TauriCrateVersion: version}
	if env.AppImageSet || env.AppImage != "" {
		out.AppImage = &env.AppImage
	}
	return out
}

func restart(host tauri.ProcessSys, env tauri.Env) error {
	s := &starting{ProcessSys: host, err: errors.New("nothing was started")}
	tauri.Restart(s, env)
	return s.err
}

// starting stays in this process and keeps the result of the last try.
type starting struct {
	tauri.ProcessSys
	err error
}

func (s *starting) StartupBinary() (string, error) {
	path, err := s.ProcessSys.StartupBinary()
	if err != nil {
		s.err = err
	}
	return path, err
}

func (s *starting) RunOutput(spec tauri.SpawnSpec) ([]byte, int, error) {
	stderr, code, err := s.ProcessSys.RunOutput(spec)
	s.err = err // Spawn follows if the program ran and failed
	return stderr, code, err
}

func (s *starting) Spawn(spec tauri.SpawnSpec) error {
	s.err = s.ProcessSys.Spawn(spec)
	return s.err
}

func (s *starting) Exit(int) {}

type hostProcess struct{}

func (hostProcess) OS() string                           { return runtime.GOOS }
func (hostProcess) StartupBinary() (string, error)       { return tauriutils.CurrentExe() }
func (hostProcess) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
func (hostProcess) Exit(int)                             {}

func command(spec tauri.SpawnSpec) *exec.Cmd {
	// Not exec.Command, which would look for a path without a directory in PATH.
	c := &exec.Cmd{Path: spec.Path, Args: append([]string{spec.Path}, spec.Args...)}
	if !spec.NullStdin {
		c.Stdin = os.Stdin
	}
	if !spec.NullStdout {
		c.Stdout = os.Stdout
	}
	if !spec.NullStderr {
		c.Stderr = os.Stderr
	}
	if spec.NewProcessGroup {
		ownGroup(c)
	}
	return c
}

func (hostProcess) RunOutput(spec tauri.SpawnSpec) ([]byte, int, error) {
	c := command(spec)
	var stderr bytes.Buffer
	c.Stdout, c.Stderr = nil, &stderr
	err := c.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return stderr.Bytes(), exit.ExitCode(), nil
	}
	return stderr.Bytes(), 0, err
}

func (hostProcess) Spawn(spec tauri.SpawnSpec) error {
	c := command(spec)
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}
