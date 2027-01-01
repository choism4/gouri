package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/choism4/gouri/internal/port/tauricli"
	"github.com/choism4/gouri/internal/proctree"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/migrate"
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
	waitEnv := os.Getenv("TAURI_CLI_NO_DEV_SERVER_WAIT")
	noDevServerWait := fs.Bool("no-dev-server-wait", waitEnv != "" && waitEnv != "false" && waitEnv != "0", "Do not wait for the dev server (build.devUrl) to accept connections before launching the app")
	noDevServer := fs.Bool("no-dev-server", false, "Disable the built-in server for a migrated static frontend")
	var port *uint16
	setPort := func(s string) error {
		v, err := strconv.ParseUint(s, 10, 16)
		if err != nil {
			return err
		}
		p := uint16(v)
		port = &p
		return nil
	}
	fs.Func("port", "Port for the built-in server (defaults to the first free port starting at 1430)", setPort)
	noWatch := fs.Bool("no-watch", false, "Run once without rebuilding the backend on file changes")
	var folders []string
	fs.Func("additional-watch-folders", "Additional directory to watch, relative to --dir or absolute (repeatable, replaces build.additionalWatchFolders)", func(path string) error {
		folders = append(folders, path)
		return nil
	})
	runner := runnerFlag(fs)
	var configOverrides configFlag
	fs.Var(&configOverrides, "config", configHelp)
	fs.Var(&configOverrides, "c", "Alias for --config")

	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri dev [--dir <path>] [--runner <command>] [--smoke-test] [--timeout 5s] [--dev-url <url>] [--no-dev-server-wait] [--no-dev-server] [--port <port>] [--no-watch] [--additional-watch-folders <path>] [--config <json|file>]")
		fs.PrintDefaults()
	}

	reordered := reorderFlagsFirst(args, map[string]bool{
		"runner": true, "r": true,
		"dir":                      true,
		"timeout":                  true,
		"dev-url":                  true,
		"port":                     true,
		"additional-watch-folders": true,
		"c":                        true,
		"config":                   true,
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

	if env := os.Getenv("TAURI_CLI_PORT"); port == nil && env != "" {
		if err := setPort(env); err != nil {
			return fmt.Errorf("invalid TAURI_CLI_PORT %q: %w", env, err)
		}
	}
	absDir, err := filepath.Abs(*dir)
	if err != nil {
		return fmt.Errorf("resolve project dir: %w", err)
	}

	overrides, err := resolveConfigOverrides(configOverrides)
	if err != nil {
		return err
	}
	proj := devProject{dir: absDir, noDevServer: *noDevServer, devPort: port, runnerOverride: *runner, overrides: overrides, tidying: new(sync.WaitGroup)}
	defer proj.tidying.Wait()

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
	proj.noWatch = *noWatch
	proj.watchFolders = folders
	if len(folders) == 0 {
		proj.watchFolders = session.watchFolders
	}
	// A migrated isolation directory may still be under src-tauri, outside
	// the Go project. Its scripts are inputs to every rebuild.
	if session.isolationDir != "" {
		proj.watchFolders = append(proj.watchFolders, session.isolationDir)
	}
	launchURL := *devURL
	if session.builtin != nil {
		launchURL = session.devURL
		proj.servedDist = session.servedDist
	}
	return runDevWatch(ctx, proj, launchURL, stdout, stderr)
}

// devProject is the app being run by `gouri dev`.
type devProject struct {
	runnerOverride string
	resolvedRunner *buildRunner
	inputs         buildInputs
	mediaDir       string
	dir            string
	overrides      [][]byte
	// requireDist is false while a dev server serves the frontend (frontendDist need not
	// be built yet, as in tauri dev).
	requireDist  bool
	noDevServer  bool
	devPort      *uint16
	servedDist   string
	noWatch      bool
	watchFolders []string
	// tidying is the removal of replaced copies that runs beside the application.
	// Without it, build does that before it returns.
	tidying *sync.WaitGroup
}

// build stages frontend assets and compiles the app with the current config layers. It
// returns the directories it wrote inside the project (the staged copy of frontendDist),
// which the watcher must not treat as source changes.
func (p devProject) build(binPath string, stderr io.Writer) ([]string, error) {
	return p.buildForRun(binPath, stderr)
}

func (p *devProject) buildForRun(binPath string, stderr io.Writer) (staged []string, err error) {
	p.resolvedRunner = nil
	p.inputs = buildInputs{}
	p.mediaDir = ""
	if p.tidying != nil {
		p.tidying.Wait()
	}
	targetOS := resolveTargetOS()
	targetArch := resolveTargetArch()
	project, err := loadBuildProject(p.dir, targetOS, p.overrides)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, runConfiguredGoBuild(p.dir, binPath, false, stderr, core.Config{}, buildInputs{}, p.tidying)
		}
		return nil, err
	}
	defer project.close()
	cfg, cliPatch := project.cfg, project.patch
	p.inputs.tauriConfig = project.tauriConfig
	overrideRunner(&cfg.Build, p.runnerOverride)
	p.resolvedRunner, err = resolveBuildRunner(p.dir, cfg.Build)
	if err != nil {
		return nil, err
	}
	if staged, err = p.stageFrontend(cfg); err != nil {
		return nil, err
	}
	cliPatch, err = embedIsolation(p.dir, cfg.App.Security, cliPatch)
	if err != nil {
		return nil, err
	}
	// Platform metadata and --config are files that exist only during the build.
	if targetOS == "darwin" {
		cliPatch, err = embedDevDockIcon(p.dir, cfg, cliPatch)
		if err != nil {
			return nil, err
		}
	}
	passing := targetOS == "windows" || targetOS == "darwin" && cfg.App.TauriWindowDefaults || cliPatch != nil
	compile := func() error {
		tidy := p.tidying
		if passing {
			tidy = nil
		}
		return runConfiguredGoBuild(p.dir, binPath, false, stderr, cfg, project.buildInputs, tidy)
	}
	build := compile
	if targetOS == "windows" {
		build = func() error {
			return withWindowsResources(p.dir, cfg, targetArch, func(string) error { return compile() })
		}
	}
	if targetOS == "darwin" {
		build = func() error {
			return withMacOSSDK(p.dir, targetArch, cfg.App.TauriWindowDefaults, activeMacOSSDK, compile)
		}
	}
	if err := project.override(p.dir, cliPatch, build); err != nil {
		return staged, err
	}
	// Like tauri dev (which copies them into target/debug), resources and sidecars sit next
	// to the dev executable, where resolveResource and sidecar lookups find them.
	binDir := filepath.Dir(binPath)
	claims := outputClaims{}
	if err := claims.claim(binPath, "the app executable"); err != nil {
		return staged, err
	}
	if asset := cfg.App.Security.AssetProtocol; targetOS == "linux" && asset != nil && asset.Enable {
		data, err := linuxAssetPlugin(p.dir, binDir, cfg, targetArch)
		if err != nil {
			return staged, err
		}
		if len(data) > 0 {
			p.mediaDir = filepath.Join(binDir, ".gouri-gstreamer")
			file := filepath.Join(p.mediaDir, gstAssetName)
			if err := claims.claim(file, "the asset GStreamer plugin"); err != nil {
				return staged, err
			}
			if err := saveInstallerTool(file, data); err != nil {
				return staged, err
			}
		}
	}
	if _, err := bundleBinaryResources(p.dir, cfg, binDir, targetOS, claims); err != nil {
		return staged, fmt.Errorf("copy bundle.resources for dev: %w", err)
	}
	if _, err := bundleExternalBins(p.dir, cfg, binDir, filepath.Base(binPath), targetOS, targetArch, claims); err != nil {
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
	isolationDir string
	watchFolders []string
	hook         *backgroundHook
	builtin      *tauricli.BuiltinDevServer
	servedDist   string
	devURL       string
}

func (s *devFrontendSession) stop() {
	if s != nil {
		if s.builtin != nil {
			_ = s.builtin.Close()
		}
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
	project, err := loadBuildProject(absDir, runtime.GOOS, proj.overrides)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return session, nil
		}
		return nil, err
	}
	defer project.close()
	cfg := project.cfg
	session.watchFolders = cfg.Build.AdditionalWatchFolders
	session.isolationDir, err = isolationDir(absDir, cfg.App.Security)
	if err != nil {
		return nil, err
	}
	session.devURL = strings.TrimSpace(flagDevURL)
	if session.devURL == "" && !smoke {
		session.devURL = strings.TrimSpace(cfg.Build.DevURL)
	}
	if smoke && strings.TrimSpace(flagDevURL) == "" {
		if cfg.Build.FrontendURL() == "" && len(cfg.Build.FrontendDistFiles) == 0 && strings.TrimSpace(cfg.Build.FrontendDist) != "" {
			distDir := strings.TrimSpace(cfg.Build.FrontendDist)
			if !filepath.IsAbs(distDir) {
				distDir = filepath.Join(absDir, distDir)
			}
			if _, statErr := os.Stat(distDir); errors.Is(statErr, os.ErrNotExist) && !cfg.Build.BeforeBuildCommand.IsEmpty() {
				fmt.Fprintf(stderr, "gouri: frontendDist %q not found; running beforeBuildCommand\n", cfg.Build.FrontendDist)
				if err := project.runBlockingHook(ctx, "beforeBuildCommand", absDir, cfg.Build.BeforeBuildCommand, false, stderr, stderr); err != nil {
					return nil, err
				}
			}
		}
		return session, nil
	}
	if hook := cfg.Build.BeforeDevCommand; !hook.IsEmpty() {
		if hook.Wait {
			if err := project.runBlockingHook(ctx, "beforeDevCommand", absDir, hook, true, stdout, stderr); err != nil {
				return nil, err
			}
		} else {
			session.hook, err = project.startBackgroundHook(absDir, hook, stdout, stderr)
			if err != nil {
				return nil, err
			}
		}
	}
	// tauri dev serves a directory only when there is no other dev server.
	static := cfg.Build.FrontendDist != "" && len(cfg.Build.FrontendDistFiles) == 0 && cfg.Build.FrontendURL() == ""
	external := session.devURL != "" || strings.TrimSpace(os.Getenv("GOURI_DEV_URL")) != ""
	if cfg.App.TauriWindowDefaults && !proj.noDevServer && static && !external {
		if err := session.serveDir(absDir, cfg.Build.FrontendDist, proj.devPort); err != nil {
			session.stop()
			return nil, err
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

func (s *devFrontendSession) serveDir(appDir, dist string, port *uint16) error {
	if !filepath.IsAbs(dist) {
		dist = filepath.Join(appDir, dist)
	}
	info, err := os.Stat(dist)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return nil
	}
	if err := checkFrontendDistIsolated(dist); err != nil {
		return err
	}
	// Do not open a listener on the Go source tree before staging rejects it.
	dir, err := filepath.EvalSymlinks(dist)
	if err != nil {
		return err
	}
	app, err := filepath.EvalSymlinks(appDir)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(dir, app); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("frontendDist %q contains application directory %q", dist, appDir)
	}
	srv, err := tauricli.StartBuiltinDevServer(dir, nil, port)
	if err != nil {
		return fmt.Errorf("failed to start builtin dev server: %w", err)
	}
	s.builtin, s.devURL, s.servedDist = srv, srv.URL(), filepath.Clean(dist)
	return nil
}

func (p devProject) launchCommand(bin string, env []string, args ...string) (*exec.Cmd, func(), error) {
	env = p.inputs.childEnv(env)
	if p.mediaDir != "" {
		env = mediaPluginEnv(env, p.mediaDir)
	}
	if p.resolvedRunner != nil {
		invocation, err := p.resolvedRunner.command(runnerTask{DevBinary: bin}, env, args)
		if err != nil {
			return nil, nil, err
		}
		return invocation.Cmd, invocation.close, nil
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = p.dir
	cmd.Env = env
	return cmd, func() {}, nil
}

func runDevSmokeTest(parent context.Context, proj devProject, timeout time.Duration, devURL string, stdout, stderr io.Writer) error {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	tmpDir, err := os.MkdirTemp("", "gouri-dev-smoke-*")
	if err != nil {
		return fmt.Errorf("create temp build dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	binPath := filepath.Join(tmpDir, "gouri-smoke"+hostExeSuffix())
	if _, err := proj.buildForRun(binPath, stderr); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd, clean, err := proj.launchCommand(binPath, devChildEnv(true, timeout, devURL), "--smoke-test")
	if err != nil {
		return err
	}
	defer clean()
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := proctree.Run(ctx, cmd); err != nil {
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
	var child *proctree.Process
	var childDone chan error

	// Taken before the first build, so that a change made while it runs is not missed.
	var watch *devWatcher
	if !proj.noWatch {
		watch, err = newSourceWatcher(absDir, proj.servedDist, resolveWatchFolders(absDir, proj.watchFolders, stderr)...)
		if err != nil {
			return fmt.Errorf("scan watch files: %w", err)
		}
	}
	buildStderr := stderr
	startApp := func() error {
		staged, err := proj.buildForRun(binPath, buildStderr)
		// What the build wrote is output, not a source change.
		if watch != nil {
			watch.ignoreOutputs(staged)
		}
		if err != nil {
			return err
		}
		buildStderr = io.Discard // warn once, not after every change
		cmd, clean, err := proj.launchCommand(binPath, devChildEnv(false, 0, devURL))
		if err != nil {
			return err
		}
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		child, err = proctree.Start(sigCtx, cmd)
		if err != nil {
			clean()
			return fmt.Errorf("start app: %w", err)
		}
		childDone = make(chan error, 1)
		go func(p *proctree.Process, done chan<- error) {
			err := p.Wait()
			p.Release()
			clean()
			done <- err
		}(child, childDone)
		return nil
	}
	stopApp := func() {
		if child == nil {
			return
		}
		child.Stop()
		<-childDone
		child = nil
		childDone = nil
	}
	defer stopApp()

	if watch != nil {
		fmt.Fprintf(stdout, "gouri dev: watching %s\n", absDir)
		for _, dir := range watch.additional {
			fmt.Fprintf(stdout, "gouri dev: watching %s\n", dir)
		}
	}
	if err := startApp(); err != nil {
		return err
	}

	if watch == nil {
		select {
		case <-sigCtx.Done():
			return nil
		case err := <-childDone:
			child = nil
			return err
		}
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
				fmt.Fprintf(stderr, "gouri dev: scan watch files: %v\n", pollErr)
				continue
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
		if shouldDisableATBridge(runtime.GOOS, os.LookupEnv, hasLinuxAccessibilityBus) {
			env = upsertEnv(env, "NO_AT_BRIDGE", "1")
		}
		return env
	}
	env = upsertEnv(env, "GOURI_DEV", "1")
	if trimmedDevURL != "" {
		env = upsertEnv(env, "GOURI_DEV_URL", trimmedDevURL)
	}
	return env
}

func shouldDisableATBridge(goos string, lookupEnv func(string) (string, bool), hasBus func() bool) bool {
	if goos != "linux" {
		return false
	}
	if _, set := lookupEnv("NO_AT_BRIDGE"); set {
		return false
	}
	if addr, ok := lookupEnv("AT_SPI_BUS_ADDRESS"); ok && strings.TrimSpace(addr) != "" {
		return false
	}
	return !hasBus()
}

func hasLinuxAccessibilityBus() bool {
	if strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) == "" {
		return false
	}
	if dbusSend, err := exec.LookPath("dbus-send"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		if out, err := exec.CommandContext(ctx, dbusSend, "--session", "--print-reply",
			"--dest=org.freedesktop.DBus", "/org/freedesktop/DBus",
			"org.freedesktop.DBus.NameHasOwner", "string:org.a11y.Bus").Output(); err == nil &&
			strings.Contains(string(out), "boolean true") {
			return true
		}
		if out, err := exec.CommandContext(ctx, dbusSend, "--session", "--print-reply",
			"--dest=org.freedesktop.DBus", "/org/freedesktop/DBus",
			"org.freedesktop.DBus.ListActivatableNames").Output(); err == nil &&
			strings.Contains(string(out), `"org.a11y.Bus"`) {
			return true
		}
		return false
	}
	// Fallback when dbus-send is absent: check standard D-Bus service directories.
	var dirs []string
	if home := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); home != "" {
		dirs = append(dirs, filepath.Join(home, "dbus-1", "services"))
	} else if userHome, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(userHome, ".local", "share", "dbus-1", "services"))
	}
	dataDirs := strings.TrimSpace(os.Getenv("XDG_DATA_DIRS"))
	if dataDirs == "" {
		dataDirs = "/usr/local/share:/usr/share"
	}
	for _, d := range strings.Split(dataDirs, string(os.PathListSeparator)) {
		if d != "" {
			dirs = append(dirs, filepath.Join(d, "dbus-1", "services"))
		}
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.Contains(e.Name(), "org.a11y.Bus") {
				return true
			}
		}
	}
	return false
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

// devWatcher polls the project for source changes. Directories a build stages (the copy
// of frontendDist in <app>/dist) are excluded, like tauri dev, which never rebuilds for
// its own output: otherwise every rebuild re-stages them and triggers the next one.
type devWatcher struct {
	root       string
	servedDist string
	additional []string
	ignore     map[string]bool
	prev       map[string]fileStamp
}

func newDevWatcher(root string, additional ...string) (*devWatcher, error) {
	return newSourceWatcher(root, "", additional...)
}

// A frontend save reloads the webview without restarting Go. An explicit
// additional watch folder still takes precedence for the backend.
func newSourceWatcher(root, servedDist string, additional ...string) (*devWatcher, error) {
	w := &devWatcher{root: root, servedDist: servedDist, additional: additional, ignore: map[string]bool{}}
	var err error
	w.prev, err = w.snapshot()
	return w, err
}

// ignoreOutputs records the directories a build just staged.
func (w *devWatcher) ignoreOutputs(staged []string) {
	for _, dir := range staged {
		dir = filepath.Clean(dir)
		if w.ignore[dir] {
			continue
		}
		w.ignore[dir] = true
		// Forget what was seen there, so that ignoring it is not a change.
		for p := range w.prev {
			if rel, err := filepath.Rel(dir, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				delete(w.prev, p)
			}
		}
	}
}

// poll reports whether a watched source file changed since the last poll that saw one.
func (w *devWatcher) poll() (bool, error) {
	cur, err := w.snapshot()
	if err != nil {
		return false, err
	}
	if snapshotsEqual(w.prev, cur) {
		return false, nil
	}
	w.prev = cur
	return true, nil
}

func isWatchedFile(path string) bool {
	base := filepath.Base(path)
	// The --config override file is written and removed by gouri itself during each build.
	if base == core.CLIOverrideConfigFileName {
		return false
	}
	if base == migrate.ProjectLinkName || base == core.ConfigFileName || (strings.HasPrefix(base, "gouri.") && strings.HasSuffix(base, ".conf.json")) {
		return true
	}
	if slash := "/" + filepath.ToSlash(filepath.Dir(path)) + "/"; strings.Contains(slash, "/capabilities/") && ipc.IsCapabilityFile(base) {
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
