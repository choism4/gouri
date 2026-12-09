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
	"runtime"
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
	devURL := fs.String("dev-url", "", "Optional frontend dev server URL passed to the running app (overrides build.devUrl)")
	noDevServerWait := fs.Bool("no-dev-server-wait", false, "Do not wait for the dev server (build.devUrl) to accept connections before launching the app")
	var configOverrides configFlag
	fs.Var(&configOverrides, "config", "JSON merge patch (inline JSON object or .json file) applied on top of gouri.conf.json; repeatable (GOURI_CONFIG env is applied first)")

	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri dev [--dir <path>] [--smoke-test] [--timeout 5s] [--dev-url <url>] [--no-dev-server-wait] [--config <json|file>]")
		fs.PrintDefaults()
	}

	reordered := reorderFlagsFirst(args, map[string]bool{
		"dir":     true,
		"timeout": true,
		"dev-url": true,
		"config":  true,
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

	overrides, err := resolveConfigOverrides(configOverrides)
	if err != nil {
		return err
	}
	proj := devProject{dir: absDir, overrides: overrides}

	// Handle Ctrl-C / SIGTERM for the whole session, including the beforeDevCommand run and
	// the dev-server wait: the background hook runs in its own process group, so without
	// this an interrupt would kill only gouri and orphan the dev server.
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	session, err := startDevFrontend(ctx, proj, *devURL, *smokeTest, !*noDevServerWait, stdout, stderr)
	if err != nil {
		if ctx.Err() != nil {
			fmt.Fprintf(stderr, "gouri dev: %v\n", err)
			return nil
		}
		return err
	}
	defer session.stop()

	proj.requireDist = session.devURL == ""
	if *smokeTest {
		return runDevSmokeTest(ctx, proj, *timeout, *devURL, stdout, stderr)
	}
	return runDevWatch(ctx, proj, *devURL, stdout, stderr)
}

// devProject is the app being run by `gouri dev`.
type devProject struct {
	dir       string
	overrides [][]byte
	// requireDist is false while a dev server serves the frontend (frontendDist need not
	// be built yet, as in tauri dev).
	requireDist bool
}

// build stages frontend assets and compiles the app with the current config layers. It
// returns the directories it wrote inside the project (the staged copy of frontendDist),
// which the watcher must not treat as source changes.
func (p devProject) build(binPath string) (staged []string, err error) {
	cfg, cliPatch, err := loadProjectConfig(p.dir, runtime.GOOS, p.overrides)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, runGoBuild(p.dir, binPath, false)
		}
		return nil, err
	}
	if staged, err = p.stageFrontend(cfg); err != nil {
		return nil, err
	}
	if err := withCLIOverrideFile(p.dir, cliPatch, func() error {
		return runGoBuild(p.dir, binPath, false)
	}); err != nil {
		return staged, err
	}
	// Like tauri dev (which copies them into target/debug), resources and sidecars sit next
	// to the dev executable, where resolveResource and sidecar lookups find them.
	binDir := filepath.Dir(binPath)
	claims := outputClaims{}
	if err := claims.claim(binPath, "the app executable"); err != nil {
		return staged, err
	}
	if _, err := bundleResourcesTo(p.dir, cfg, binDir, claims); err != nil {
		return staged, fmt.Errorf("copy bundle.resources for dev: %w", err)
	}
	if _, err := bundleExternalBins(p.dir, cfg, binDir, filepath.Base(binPath), runtime.GOOS, runtime.GOARCH, claims); err != nil {
		return staged, fmt.Errorf("copy externalBin for dev: %w", err)
	}
	return staged, nil
}

// stageFrontend copies frontendDist into <app>/dist for //go:embed, returning that
// directory when it was written.
func (p devProject) stageFrontend(cfg core.Config) ([]string, error) {
	synced, _, err := syncFrontendAssets(p.dir, cfg.Build, p.requireDist)
	if err != nil {
		return nil, fmt.Errorf("sync frontendDist: %w", err)
	}
	if !synced {
		return nil, nil
	}
	return []string{filepath.Join(p.dir, "dist")}, nil
}

// devFrontendSession tracks the frontend side of `gouri dev`: the beforeDevCommand process
// and the dev server URL the app loads.
type devFrontendSession struct {
	hook   *backgroundHook
	devURL string
}

func (s *devFrontendSession) stop() {
	if s != nil {
		s.hook.stop()
	}
}

// startDevFrontend runs build.beforeDevCommand (blocking when "wait" is set, otherwise in the
// background for the whole session) and then waits for the dev server to accept TCP
// connections, like tauri-cli. In --smoke-test mode the app loads embedded assets, so the
// frontend hook only runs when --dev-url asks for a dev-server smoke test.
func startDevFrontend(ctx context.Context, proj devProject, flagDevURL string, smoke, waitForServer bool, stdout, stderr io.Writer) (*devFrontendSession, error) {
	session := &devFrontendSession{}
	absDir := proj.dir
	cfg, _, err := loadProjectConfig(absDir, runtime.GOOS, proj.overrides)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return session, nil
		}
		return nil, err
	}
	session.devURL = strings.TrimSpace(flagDevURL)
	if session.devURL == "" && !smoke {
		session.devURL = strings.TrimSpace(cfg.Build.DevURL)
	}
	if smoke && strings.TrimSpace(flagDevURL) == "" {
		return session, nil
	}
	if hook := cfg.Build.BeforeDevCommand; !hook.IsEmpty() {
		if hook.Wait {
			if err := runBlockingHook(ctx, "beforeDevCommand", absDir, hook, true, stdout, stderr); err != nil {
				return nil, err
			}
		} else {
			session.hook, err = startBackgroundHook(absDir, hook, stdout, stderr)
			if err != nil {
				return nil, err
			}
		}
	}
	if session.devURL != "" && waitForServer {
		if err := waitForDevServer(ctx, session.devURL, session.hook, stdout); err != nil {
			session.stop()
			return nil, err
		}
	}
	return session, nil
}

func runDevSmokeTest(parent context.Context, proj devProject, timeout time.Duration, devURL string, stdout, stderr io.Writer) error {
	absDir := proj.dir
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	tmpDir, err := os.MkdirTemp("", "gouri-dev-smoke-*")
	if err != nil {
		return fmt.Errorf("create temp build dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	binPath := filepath.Join(tmpDir, "gouri-smoke"+hostExeSuffix())
	if _, err := proj.build(binPath); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(parent, timeout)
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

func runDevWatch(sigCtx context.Context, proj devProject, devURL string, stdout, stderr io.Writer) error {
	absDir := proj.dir
	tmpDir, err := os.MkdirTemp("", "gouri-dev-watch-*")
	if err != nil {
		return fmt.Errorf("create temp build dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	binPath := filepath.Join(tmpDir, "gouri-dev-app"+hostExeSuffix())
	var child *exec.Cmd
	var childDone chan error

	watch, err := newDevWatcher(absDir, stderr)
	if err != nil {
		return fmt.Errorf("scan watch files: %w", err)
	}
	startApp := func() error {
		staged, err := proj.build(binPath)
		// What the build wrote is output, not a source change; a source edit made after
		// the poll that started it (including one during the build) still rebuilds.
		if ignoreErr := watch.ignoreOutputs(staged); ignoreErr != nil && err == nil {
			err = fmt.Errorf("scan watch files: %w", ignoreErr)
		}
		if err != nil {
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
			changed, pollErr := watch.poll()
			if pollErr != nil {
				continue // the watcher logged it, once while it lasts
			}
			if !changed {
				continue
			}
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

// devWatcher polls the project for source changes. Directories the latest build staged
// (the copy of frontendDist in <app>/dist) are excluded, like tauri dev, which never
// rebuilds for its own output: otherwise every rebuild re-stages them and triggers the
// next one.
type devWatcher struct {
	root   string
	warn   io.Writer
	ignore map[string]bool
	prev   map[string]fileStamp
	// reported holds the scan problems already logged, so each is logged once while it lasts.
	reported map[string]bool
}

// newDevWatcher takes the baseline before the first build, so an edit made while that
// build runs still triggers a rebuild.
func newDevWatcher(root string, warn io.Writer) (*devWatcher, error) {
	w := &devWatcher{root: root, warn: warn, ignore: map[string]bool{}, reported: map[string]bool{}}
	snap, err := w.snapshot(root)
	if err != nil {
		return nil, err
	}
	w.prev = snap
	return w, nil
}

// ignoreOutputs makes the directories a build just staged the ignore set, replacing the
// previous build's, so switching frontendDist mid-session does not keep hiding a directory
// that is now a source. Changing the set is not itself a change.
func (w *devWatcher) ignoreOutputs(staged []string) error {
	next := make(map[string]bool, len(staged))
	for _, dir := range staged {
		next[filepath.Clean(dir)] = true
	}
	for dir := range next {
		if w.ignore[dir] {
			continue
		}
		for p := range w.prev {
			if isWithinDir(dir, p) {
				delete(w.prev, p)
			}
		}
	}
	old := w.ignore
	w.ignore = next
	for dir := range old {
		if next[dir] {
			continue
		}
		// Watched again from now on: its current files are the baseline.
		snap, err := w.snapshot(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for p, st := range snap {
			w.prev[p] = st
		}
	}
	return nil
}

// poll reports whether a watched source file changed since the last poll that saw one. A
// failure to scan the project is logged once while it lasts and returned.
func (w *devWatcher) poll() (bool, error) {
	cur, err := w.snapshot(w.root)
	if err != nil {
		if !w.reported[w.root] {
			fmt.Fprintf(w.warn, "gouri dev: scan watch files: %v\n", err)
			w.reported[w.root] = true
		}
		return false, err
	}
	delete(w.reported, w.root)
	if snapshotsEqual(w.prev, cur) {
		return false, nil
	}
	w.prev = cur
	return true, nil
}

// snapshot scans dir, skipping the ignore set. A subdirectory it cannot read is skipped and
// reported once until it becomes readable again; an error on dir itself is returned.
func (w *devWatcher) snapshot(dir string) (map[string]fileStamp, error) {
	unreadable := map[string]error{}
	stamps, err := snapshotWatchFiles(dir, w.ignore, unreadable)
	for p, uerr := range unreadable {
		if !w.reported[p] {
			fmt.Fprintf(w.warn, "gouri dev: not watching %s: %v\n", p, uerr)
		}
	}
	for p := range w.reported {
		// The root's own scan error is tracked by poll.
		if _, still := unreadable[p]; !still && p != w.root && isWithinDir(dir, p) {
			delete(w.reported, p)
		}
	}
	for p := range unreadable {
		w.reported[p] = true
	}
	return stamps, err
}

func isWithinDir(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// snapshotWatchFiles stamps the watched files under root. Subdirectories that cannot be
// read are recorded in unreadable and skipped.
func snapshotWatchFiles(root string, ignore map[string]bool, unreadable map[string]error) (map[string]fileStamp, error) {
	stamps := make(map[string]fileStamp)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if path == root {
				return walkErr
			}
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil // removed while walking
			}
			unreadable[path] = walkErr
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "build" || strings.HasSuffix(name, ".app") ||
				strings.HasPrefix(name, ".gouri-dist-sync-") || ignore[filepath.Clean(path)] {
				return filepath.SkipDir
			}
			return nil
		}
		if !isWatchedFile(path) {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // removed while walking
		}
		if err != nil {
			unreadable[path] = err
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
	// The --config override file is written and removed by gouri itself during each build.
	if base == core.CLIOverrideConfigFileName {
		return false
	}
	if base == core.ConfigFileName || (strings.HasPrefix(base, "gouri.") && strings.HasSuffix(base, ".conf.json")) {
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
