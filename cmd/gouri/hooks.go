package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

// goTargetTriple maps a GOOS/GOARCH pair to the Rust target triple Tauri exposes as
// TAURI_ENV_TARGET_TRIPLE and uses as the externalBin suffix.
func goTargetTriple(goos, goarch string) (string, error) {
	arch := map[string]string{
		"amd64":   "x86_64",
		"arm64":   "aarch64",
		"386":     "i686",
		"riscv64": "riscv64gc",
	}[goarch]
	switch goos {
	case "darwin":
		if arch == "x86_64" || arch == "aarch64" {
			return arch + "-apple-darwin", nil
		}
	case "windows":
		if arch == "x86_64" || arch == "aarch64" || arch == "i686" {
			return arch + "-pc-windows-msvc", nil
		}
	case "linux":
		if goarch == "arm" {
			return "armv7-unknown-linux-gnueabihf", nil
		}
		if arch != "" {
			return arch + "-unknown-linux-gnu", nil
		}
	}
	return "", fmt.Errorf("no Rust target triple for %s/%s", goos, goarch)
}

func resolveTargetArch() string {
	if a := strings.ToLower(strings.TrimSpace(os.Getenv("GOARCH"))); a != "" {
		return a
	}
	return runtime.GOARCH
}

// hookEnv returns the environment Tauri sets for beforeDevCommand/beforeBuildCommand
// (TAURI_ENV_PLATFORM, _ARCH, _FAMILY, _TARGET_TRIPLE, _PLATFORM_VERSION, and _DEBUG for
// dev), so frontend build configs that read them behave as under tauri-cli.
func hookEnv(debug bool) []string {
	env := os.Environ()
	goos, goarch := resolveTargetOS(), resolveTargetArch()
	if triple, err := goTargetTriple(goos, goarch); err == nil {
		parts := strings.Split(triple, "-")
		host := parts[2]
		family := "unix"
		if host == "windows" {
			family = "windows"
		}
		env = upsertEnv(env, "TAURI_ENV_TARGET_TRIPLE", triple)
		env = upsertEnv(env, "TAURI_ENV_ARCH", parts[0])
		env = upsertEnv(env, "TAURI_ENV_PLATFORM", host)
		env = upsertEnv(env, "TAURI_ENV_FAMILY", family)
	}
	if v := hostPlatformVersion(); v != "" {
		env = upsertEnv(env, "TAURI_ENV_PLATFORM_VERSION", v)
	}
	if debug {
		env = upsertEnv(env, "TAURI_ENV_DEBUG", "true")
	} else {
		env = removeEnv(env, "TAURI_ENV_DEBUG")
	}
	return env
}

func hostPlatformVersion() string {
	switch runtime.GOOS {
	case "darwin":
		out, err := exec.Command("sw_vers", "-productVersion").Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
	case "linux":
		data, err := os.ReadFile("/etc/os-release")
		if err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if v, ok := strings.CutPrefix(line, "VERSION_ID="); ok {
					return strings.Trim(strings.TrimSpace(v), `"`)
				}
			}
		}
	case "windows":
		out, err := exec.Command("cmd", "/c", "ver").Output()
		if err == nil {
			s := string(out)
			if i := strings.Index(s, "Version "); i >= 0 {
				return strings.TrimRight(strings.TrimSpace(s[i+len("Version "):]), "]")
			}
		}
	}
	return ""
}

// hookCommand builds the shell invocation Tauri uses for hooks: `sh -c <script>` on Unix
// and `cmd /S /C <script>` on Windows, run in cwd (resolved against appDir, defaulting to
// appDir).
func hookCommand(ctx context.Context, appDir string, hook *core.HookCommand, debug bool) (*exec.Cmd, error) {
	cwd := appDir
	if c := strings.TrimSpace(hook.Cwd); c != "" {
		cwd = filepath.FromSlash(c)
		if !filepath.IsAbs(cwd) {
			cwd = filepath.Join(appDir, cwd)
		}
	}
	if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("hook working directory %q does not exist", cwd)
	}
	cmd := shellCommand(ctx, hook.Script)
	cmd.Dir = cwd
	cmd.Env = hookEnv(debug)
	return cmd, nil
}

const (
	hookStopGrace = 3 * time.Second
	hookWaitDelay = 3 * time.Second
)

// runBlockingHook runs a hook to completion, failing on a non-zero exit like tauri-cli.
// Cancelling ctx (Ctrl-C, SIGTERM) stops the hook's whole process tree: its process group
// on Unix, its job object (falling back to taskkill /T) on Windows.
func runBlockingHook(ctx context.Context, name, appDir string, hook *core.HookCommand, debug bool, stdout, stderr io.Writer) error {
	if hook.IsEmpty() {
		return nil
	}
	cmd, err := hookCommand(ctx, appDir, hook, debug)
	if err != nil {
		return fmt.Errorf("%s `%s`: %w", name, hook.Script, err)
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	configureBlockingHook(cmd)
	var (
		treeMu   sync.Mutex
		tree     *hookProcessTree
		canceled bool
	)
	cmd.Cancel = func() error {
		treeMu.Lock()
		canceled = true
		pt := tree
		treeMu.Unlock()
		if pt != nil {
			pt.terminate()
			return nil
		}
		killHookProcessTree(cmd)
		return nil
	}
	cmd.WaitDelay = hookWaitDelay
	fmt.Fprintf(stdout, "gouri: running %s `%s`\n", name, hook.Script)
	pt, err := startHookProcess(cmd, func() bool {
		treeMu.Lock()
		defer treeMu.Unlock()
		return canceled
	})
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%s `%s` interrupted: %w", name, hook.Script, ctx.Err())
		}
		return fmt.Errorf("%s `%s`: %w", name, hook.Script, err)
	}
	treeMu.Lock()
	tree = pt
	alreadyCanceled := canceled
	treeMu.Unlock()
	defer pt.close()
	if alreadyCanceled {
		pt.terminate()
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%s `%s` interrupted: %w", name, hook.Script, ctx.Err())
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return fmt.Errorf("%s `%s` failed with exit code %d", name, hook.Script, exitErr.ExitCode())
		}
		return fmt.Errorf("%s `%s`: %w", name, hook.Script, err)
	}
	return nil
}

// backgroundHook is a running beforeDevCommand that lives for the whole dev session.
type backgroundHook struct {
	cmd      *exec.Cmd
	procTree *hookProcessTree
	done     chan struct{}
	stopped  chan struct{}
	stopOnce sync.Once
	err      error
	mu       sync.Mutex
	killed   bool
}

// startBackgroundHook starts a non-waiting beforeDevCommand.
func startBackgroundHook(appDir string, hook *core.HookCommand, stdout, stderr io.Writer) (*backgroundHook, error) {
	cmd, err := hookCommand(context.Background(), appDir, hook, true)
	if err != nil {
		return nil, fmt.Errorf("beforeDevCommand `%s`: %w", hook.Script, err)
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = hookWaitDelay
	configureHookProcess(cmd)
	fmt.Fprintf(stdout, "gouri dev: running beforeDevCommand `%s`\n", hook.Script)
	pt, err := startHookProcess(cmd, nil)
	if err != nil {
		return nil, fmt.Errorf("beforeDevCommand `%s`: %w", hook.Script, err)
	}
	h := &backgroundHook{
		cmd:      cmd,
		procTree: pt,
		done:     make(chan struct{}),
		stopped:  make(chan struct{}),
	}
	go func() {
		h.err = cmd.Wait()
		close(h.done)
	}()
	return h, nil
}

// exitedWithError reports whether the hook already exited on its own with a failure.
func (h *backgroundHook) exitedWithError() error {
	select {
	case <-h.done:
		h.mu.Lock()
		killed := h.killed
		h.mu.Unlock()
		if killed {
			return nil
		}
		if h.err != nil {
			return fmt.Errorf("beforeDevCommand terminated with a non-zero status: %w", h.err)
		}
		return nil
	default:
		return nil
	}
}

// stop terminates the hook and its process tree (dev servers spawn children).
// It always tears down the process tree even if the direct child already exited
// (e.g. a detached dev server started via `start /b`), and bounds waiting on
// stdout/stderr pipes so a surviving grandchild cannot hang shutdown forever.
func (h *backgroundHook) stop() {
	if h == nil {
		return
	}
	h.stopOnce.Do(func() {
		defer close(h.stopped)
		h.mu.Lock()
		h.killed = true
		pt := h.procTree
		h.mu.Unlock()
		if pt != nil {
			defer pt.close()
			pt.terminate()
		} else {
			select {
			case <-h.done:
				return
			default:
				killHookProcessTree(h.cmd)
			}
		}
		select {
		case <-h.done:
			return
		case <-time.After(hookStopGrace):
		}
		if pt != nil {
			select {
			case <-h.done:
				return
			default:
				pt.forceTerminate()
			}
		} else if h.cmd != nil && h.cmd.Process != nil {
			select {
			case <-h.done:
				return
			default:
				_ = h.cmd.Process.Kill()
			}
		}
		select {
		case <-h.done:
		case <-time.After(hookWaitDelay + 2*time.Second):
		}
	})
	<-h.stopped
}

// devServerWaitAttempts and devServerWaitInterval match tauri-cli: 90 attempts, 2 s apart.
var (
	devServerWaitAttempts = 90
	devServerWaitInterval = 2 * time.Second
)

// waitForDevServer blocks until a TCP connection to devURL's host:port succeeds, like
// tauri-cli does before launching the app. It fails early if the hook dies.
func waitForDevServer(ctx context.Context, devURL string, hook *backgroundHook, stdout io.Writer) error {
	u, err := url.Parse(strings.TrimSpace(devURL))
	if err != nil {
		return fmt.Errorf("parse devUrl %q: %w", devURL, err)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("no host name in the dev URL %q", devURL)
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		default:
			return fmt.Errorf("no port number in the dev URL %q", devURL)
		}
	}
	addr := net.JoinHostPort(host, port)
	var dialer net.Dialer
	for i := 0; ; i++ {
		dialCtx, cancel := context.WithTimeout(ctx, time.Second)
		conn, err := dialer.DialContext(dialCtx, "tcp", addr)
		cancel()
		if err == nil {
			_ = conn.Close()
			return nil
		}
		if ctx.Err() != nil {
			return fmt.Errorf("interrupted while waiting for the dev server on %s: %w", devURL, ctx.Err())
		}
		if hook != nil {
			if herr := hook.exitedWithError(); herr != nil {
				return herr
			}
		}
		if i%3 == 1 {
			fmt.Fprintf(stdout, "gouri dev: waiting for your frontend dev server to start on %s...\n", devURL)
		}
		if i+1 >= devServerWaitAttempts {
			return fmt.Errorf("could not connect to %q after %s; make sure it is the URL of your dev server", devURL, time.Duration(devServerWaitAttempts)*devServerWaitInterval)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("interrupted while waiting for the dev server on %s: %w", devURL, ctx.Err())
		case <-time.After(devServerWaitInterval):
		}
	}
}
