package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

const devPollInterval = 400 * time.Millisecond

// RunDev executes the `gouri dev` subcommand.
func RunDev(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dev", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dir := fs.String("dir", ".", "Path to the Gouri application directory")
	smokeTest := fs.Bool("smoke-test", false, "Build and run the app in --smoke-test mode, exiting 0 on pass")
	timeout := fs.Duration("timeout", 5*time.Second, "Timeout for --smoke-test execution")
	devURL := fs.String("dev-url", "", "Optional frontend dev server URL passed to the running app")

	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri dev [--dir <path>] [--smoke-test] [--timeout 5s] [--dev-url <url>]")
		fs.PrintDefaults()
	}

	reordered := reorderFlagsFirst(args, map[string]bool{
		"dir":     true,
		"timeout": true,
		"dev-url": true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if len(fs.Args()) > 0 {
		return fmt.Errorf("unexpected extra arguments: %s", strings.Join(fs.Args(), " "))
	}

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		return fmt.Errorf("resolve project dir: %w", err)
	}

	if *smokeTest {
		return runDevSmokeTest(absDir, *timeout, *devURL, stdout, stderr)
	}
	return runDevWatch(absDir, *devURL, stdout, stderr)
}

func runDevSmokeTest(absDir string, timeout time.Duration, devURL string, stdout, stderr io.Writer) error {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	tmpDir, err := os.MkdirTemp("", "gouri-dev-smoke-*")
	if err != nil {
		return fmt.Errorf("create temp build dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	binPath := filepath.Join(tmpDir, "gouri-smoke"+hostExeSuffix())
	if err := syncProjectFrontendDist(absDir); err != nil {
		return fmt.Errorf("sync frontendDist: %w", err)
	}
	if err := runGoBuild(absDir, binPath, false); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, binPath, "--smoke-test")
	cmd.Dir = absDir
	cmd.Env = devChildEnv(true, timeout, devURL)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("smoke test timed out after %s: %w", timeout, err)
		}
		return fmt.Errorf("smoke test failed: %w", err)
	}
	return nil
}

func runDevWatch(absDir, devURL string, stdout, stderr io.Writer) error {
	tmpDir, err := os.MkdirTemp("", "gouri-dev-watch-*")
	if err != nil {
		return fmt.Errorf("create temp build dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	binPath := filepath.Join(tmpDir, "gouri-dev-app"+hostExeSuffix())
	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	var child *exec.Cmd
	var childDone chan error

	startApp := func() error {
		if err := syncProjectFrontendDist(absDir); err != nil {
			return fmt.Errorf("sync frontendDist: %w", err)
		}
		if err := runGoBuild(absDir, binPath, false); err != nil {
			return err
		}
		cmd := exec.Command(binPath)
		cmd.Dir = absDir
		cmd.Env = devChildEnv(false, 0, devURL)
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("start app: %w", err)
		}
		child = cmd
		childDone = make(chan error, 1)
		go func() {
			childDone <- cmd.Wait()
		}()
		return nil
	}

	stopApp := func() {
		if child == nil || child.Process == nil {
			return
		}
		terminateChildProcess(child.Process)
		select {
		case <-childDone:
		case <-time.After(2 * time.Second):
			_ = child.Process.Kill()
			<-childDone
		}
		child = nil
		childDone = nil
	}
	defer stopApp()

	fmt.Fprintf(stdout, "gouri dev: watching %s\n", absDir)
	if err := startApp(); err != nil {
		return err
	}

	prevSnap, err := snapshotWatchFiles(absDir)
	if err != nil {
		return fmt.Errorf("scan watch files: %w", err)
	}

	ticker := time.NewTicker(devPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-sigCtx.Done():
			return nil
		case waitErr := <-childDone:
			child = nil
			childDone = nil
			if waitErr != nil && sigCtx.Err() == nil {
				fmt.Fprintf(stderr, "gouri dev: app exited with error: %v\n", waitErr)
			} else if sigCtx.Err() == nil {
				fmt.Fprintln(stdout, "gouri dev: app exited cleanly; waiting for file changes...")
			}
		case <-ticker.C:
			curSnap, snapErr := snapshotWatchFiles(absDir)
			if snapErr != nil {
				continue
			}
			if snapshotsEqual(prevSnap, curSnap) {
				continue
			}
			prevSnap = curSnap
			fmt.Fprintln(stdout, "gouri dev: change detected, rebuilding...")
			stopApp()
			if err := startApp(); err != nil {
				fmt.Fprintf(stderr, "gouri dev: rebuild failed: %v\n", err)
			}
		}
	}
}

func devChildEnv(smoke bool, timeout time.Duration, devURL string) []string {
	env := goEnv()
	trimmedDevURL := strings.TrimSpace(devURL)
	if smoke {
		env = upsertEnv(env, "GOURI_SMOKE_TEST", "1")
		if timeout > 0 {
			env = upsertEnv(env, "GOURI_SMOKE_TIMEOUT", timeout.String())
		}
		if trimmedDevURL != "" {
			env = upsertEnv(env, "GOURI_DEV", "1")
			env = upsertEnv(env, "GOURI_DEV_URL", trimmedDevURL)
		} else {
			env = removeEnv(env, "GOURI_DEV")
		}
		return env
	}
	env = upsertEnv(env, "GOURI_DEV", "1")
	if trimmedDevURL != "" {
		env = upsertEnv(env, "GOURI_DEV_URL", trimmedDevURL)
	}
	return env
}

func removeEnv(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

type fileStamp struct {
	modUnixNano int64
	size        int64
}

func snapshotWatchFiles(root string) (map[string]fileStamp, error) {
	stamps := make(map[string]fileStamp)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "build" || strings.HasSuffix(name, ".app") {
				return filepath.SkipDir
			}
			return nil
		}
		if !isWatchedFile(path) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		stamps[path] = fileStamp{
			modUnixNano: info.ModTime().UnixNano(),
			size:        info.Size(),
		}
		return nil
	})
	return stamps, err
}

func isWatchedFile(path string) bool {
	base := filepath.Base(path)
	if base == "gouri.conf.json" {
		return true
	}
	switch strings.ToLower(filepath.Ext(base)) {
	case ".go", ".html", ".js", ".css":
		return true
	default:
		return false
	}
}

func snapshotsEqual(a, b map[string]fileStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		if vb, ok := b[k]; !ok || va != vb {
			return false
		}
	}
	return true
}

func syncProjectFrontendDist(absDir string) error {
	cfgPath := filepath.Join(absDir, "gouri.conf.json")
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	_, _, err = syncFrontendDist(absDir, cfg.Build.FrontendDist)
	return err
}
