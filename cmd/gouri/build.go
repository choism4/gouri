package main

import (
	"context"
	"encoding/json"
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
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/pkg/core"
)

// BuildReport describes the result of `gouri build`.
type BuildReport struct {
	ProductName        string         `json:"productName"`
	Identifier         string         `json:"identifier"`
	Version            string         `json:"version"`
	BundlePath         string         `json:"bundlePath"`
	BinaryPath         string         `json:"binaryPath"`
	PlistPath          string         `json:"plistPath"`
	BinaryBytes        int64          `json:"binaryBytes"`
	BuildDurationMs    int64          `json:"buildDurationMs"`
	FrontendDistSynced bool           `json:"frontendDistSynced"`
	IconBundled        bool           `json:"iconBundled"`
	FrameworksBundled  []string       `json:"frameworksBundled,omitempty"`
	ResourcesBundled   []string       `json:"resourcesBundled,omitempty"`
	SidecarsBundled    []string       `json:"sidecarsBundled,omitempty"`
	WindowsResources   string         `json:"windowsResources,omitempty"`
	SigningIdentity    string         `json:"signingIdentity,omitempty"`
	Signed             bool           `json:"signed,omitempty"`
	DMGPath            string         `json:"dmgPath,omitempty"`
	Notarized          bool           `json:"notarized,omitempty"`
	Installers         []string       `json:"installers,omitempty"`
	Updater            *updaterReport `json:"updater,omitempty"`
}

// RunBuild executes the `gouri build` subcommand.
func RunBuild(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dir := fs.String("dir", ".", "Path to the Gouri application directory")
	outDir := fs.String("out", "", "Output directory for the .app bundle (defaults to <dir>/build)")
	jsonOut := fs.Bool("json", false, "Emit structured JSON build report to stdout")
	signIdentity := fs.String("sign-identity", "", "macOS codesign identity (overrides bundle.macOS.signingIdentity and GOURI_CODESIGN_IDENTITY)")
	entitlements := fs.String("entitlements", "", "Path to macOS entitlements plist for codesign")
	hardenedRuntime := fs.Bool("hardened-runtime", false, "Enable macOS Hardened Runtime (--options runtime --timestamp) when signing with a non-ad-hoc identity")
	dmgOut := fs.Bool("dmg", false, "Package the signed .app bundle into a compressed UDZO .dmg image")
	notarize := fs.Bool("notarize", false, "Submit the signed macOS build to Apple notarytool, staple the ticket, and verify with spctl")
	notaryProfile := fs.String("notary-profile", "", "Keychain profile name for xcrun notarytool (defaults to GOURI_NOTARY_PROFILE)")
	var upd updaterFlags
	fs.StringVar(&upd.baseURL, "updater-base-url", "", "URL the updater artifacts will be served from; writes latest.json with their download URLs and signatures (needs bundle.createUpdaterArtifacts)")
	fs.StringVar(&upd.manifestPath, "updater-manifest", "", "Path of the update manifest to write or merge into (defaults to <out>/latest.json)")
	fs.StringVar(&upd.notes, "updater-notes", "", "Release notes for the update manifest")
	bundles := fs.String("bundles", "", "Comma-separated installers to build, overriding bundle.targets: all, app, dmg (macOS), deb, rpm, appimage, pacman (Linux), nsis, msi (Windows)")
	noSign := fs.Bool("no-sign", false, "Produce local artifacts without code, RPM or updater signing")
	noBundle := fs.Bool("no-bundle", false, "Build only the app bundle or folder, skipping installers and updater artifacts")
	runner := runnerFlag(fs)
	var configOverrides configFlag
	fs.Var(&configOverrides, "config", configHelp)
	fs.Var(&configOverrides, "c", "Alias for --config")

	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri build [--dir <path>] [--runner <command>] [--out <dir>] [--config <json|file>] [--sign-identity <id>] [--entitlements <plist>] [--hardened-runtime] [--bundles <list>] [--no-bundle] [--no-sign] [--dmg] [--notarize] [--notary-profile <name>] [--updater-base-url <url>] [--updater-manifest <path>] [--updater-notes <text>] [--json]")
		fs.PrintDefaults()
	}

	reordered := reorderFlagsFirst(args, map[string]bool{
		"runner": true, "r": true,
		"dir":              true,
		"out":              true,
		"sign-identity":    true,
		"entitlements":     true,
		"notary-profile":   true,
		"c":                true,
		"config":           true,
		"updater-base-url": true,
		"updater-manifest": true,
		"updater-notes":    true,
		"bundles":          true,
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
	project, err := loadBuildProject(absDir, resolveTargetOS(), overrides)
	if err != nil {
		return err
	}
	defer project.close()
	cfg, cliPatch := project.cfg, project.patch
	overrideRunner(&cfg.Build, *runner)
	if _, err := categoryFor(cfg); err != nil {
		return err
	}
	if cfg.Identifier == "com.tauri.dev" {
		return fmt.Errorf("you must change the bundle identifier in %s: the default value %q is not allowed as it must be unique across applications", core.ConfigFileName, cfg.Identifier)
	}
	if strings.HasSuffix(cfg.Identifier, ".app") {
		fmt.Fprintf(stderr, "gouri build: warning: identifier %q ends with \".app\", which conflicts with the macOS application bundle extension\n", cfg.Identifier)
	}
	if *noBundle && *dmgOut {
		return errors.New("--dmg and --no-bundle cannot be used together")
	}
	if *noBundle && *bundles != "" {
		return errors.New("--bundles and --no-bundle cannot be used together")
	}
	if *noSign {
		if *signIdentity != "" || *entitlements != "" || *hardenedRuntime || *notarize || *notaryProfile != "" || upd != (updaterFlags{}) {
			return errors.New("signing, notarization and updater manifest options cannot be used with --no-sign")
		}
		fmt.Fprintln(stderr, "gouri build: warning: --no-sign requested, skipping signing for this build")
	}
	if *noBundle || (*bundles == "" && !*dmgOut && bundleDisabled(cfg.Bundle)) {
		if upd != (updaterFlags{}) {
			if *noBundle {
				return errors.New("updater options cannot be used with --no-bundle")
			}
			return errors.New("updater options require packaging; enable bundle.active or pass --bundles")
		}
		// Tauri skips the updater together with packaging. Only change the
		// build's local copy, leaving the app's runtime updater settings intact.
		cfg.Bundle.CreateUpdaterArtifacts = core.UpdaterArtifactsOff
	}
	if !*noSign {
		if err := checkUpdaterConfig(cfg, upd); err != nil {
			return err
		}
	}
	if upd.manifestPath != "" {
		if upd.manifestPath, err = filepath.Abs(upd.manifestPath); err != nil {
			return fmt.Errorf("resolve --updater-manifest: %w", err)
		}
	}
	// beforeBuildCommand output goes to stderr so --json keeps stdout machine-readable.
	hookCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = project.runBlockingHook(hookCtx, "beforeBuildCommand", absDir, cfg.Build.BeforeBuildCommand, false, stderr, stderr)
	stopSignals()
	if err != nil {
		return err
	}

	resolvedOut := strings.TrimSpace(*outDir)
	if resolvedOut == "" {
		resolvedOut = filepath.Join(absDir, "build")
	} else {
		resolvedOut, err = filepath.Abs(resolvedOut)
		if err != nil {
			return fmt.Errorf("resolve output dir: %w", err)
		}
	}

	cliPatch, err = embedIsolation(absDir, cfg.App.Security, cliPatch)
	if err != nil {
		return err
	}
	return project.override(absDir, cliPatch, func() error {
		goos := resolveTargetOS()
		installers, err := resolveInstallerTargets(cfg, *bundles, *noBundle, goos)
		if err != nil {
			return err
		}
		popts := platformBuildOpts{inputs: project.buildInputs, jsonOut: *jsonOut, noSign: *noSign, installers: installers, updater: upd}
		switch goos {
		case "windows", "linux":
			if !*noSign && cfg.Bundle.CreateUpdaterArtifacts != core.UpdaterArtifactsOff && len(installers) == 0 {
				return fmt.Errorf("bundle.createUpdaterArtifacts on %s signs the installers the updater runs; add %s to bundle.targets (or pass --bundles)", goos, strings.Join(core.BundleTargetsForOS(goos), " or "))
			}
		}
		switch goos {
		case "windows":
			return runWindowsBuild(absDir, resolvedOut, cfg, popts, stdout, stderr)
		case "linux":
			return runLinuxBuild(absDir, resolvedOut, cfg, popts, stdout, stderr)
		}
		if hasTarget(installers, core.BundleTargetDMG) {
			*dmgOut = true
		}
		return runMacOSBuild(absDir, resolvedOut, cfg, macOSBuildFlags{
			inputs:          project.buildInputs,
			packaging:       len(installers) > 0 || *dmgOut,
			jsonOut:         *jsonOut,
			noSign:          *noSign,
			signIdentity:    *signIdentity,
			entitlements:    *entitlements,
			hardenedRuntime: *hardenedRuntime,
			dmg:             *dmgOut,
			notarize:        *notarize,
			notaryProfile:   *notaryProfile,
			updater:         upd,
		}, stdout, stderr)
	})
}

// Run once for the build, after the release executable exists and before
// copying resources or signing any of the requested packages.
func (in buildInputs) runBeforeBundle(appDir string, cfg core.Config, packaging bool, stderr io.Writer) error {
	if !packaging || cfg.Build.BeforeBundleCommand.IsEmpty() {
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return in.runBlockingHook(ctx, "beforeBundleCommand", appDir, cfg.Build.BeforeBundleCommand, false, stderr, stderr)
}

type macOSBuildFlags struct {
	inputs          buildInputs
	packaging       bool
	noSign          bool
	jsonOut         bool
	signIdentity    string
	entitlements    string
	hardenedRuntime bool
	dmg             bool
	notarize        bool
	notaryProfile   string
	updater         updaterFlags
}

// tauri-bundler keeps the linker's signature when no identity was selected.
// An extra ad hoc signing pass would bind the icon, plist and other resources
// to a different code identity. Keep the legacy default for native projects.
func (f macOSBuildFlags) shouldSignApp(cfg core.Config, sign macOSSignConfig) bool {
	return !f.noSign && (!cfg.App.TauriWindowDefaults || sign.Explicit || f.entitlements != "" || f.hardenedRuntime)
}

func runMacOSBuild(absDir, resolvedOut string, cfg core.Config, flags macOSBuildFlags, stdout, stderr io.Writer) error {

	bundleName := sanitizeBundleName(cfg.ProductName)
	binaryName := resolveMainBinaryName(cfg)
	bundlePath := filepath.Join(resolvedOut, bundleName+".app")
	contentsPath := filepath.Join(bundlePath, "Contents")
	macOSPath := filepath.Join(contentsPath, "MacOS")
	binaryPath := filepath.Join(macOSPath, binaryName)
	plistPath := filepath.Join(contentsPath, "Info.plist")

	if err := os.MkdirAll(macOSPath, 0o755); err != nil {
		return fmt.Errorf("create bundle directories: %w", err)
	}

	start := time.Now()
	synced, syncedFrom, err := syncFrontendAssets(absDir, cfg.Build, true)
	if err != nil {
		return fmt.Errorf("sync frontendDist: %w", err)
	}
	if err := withMacOSSDK(absDir, resolveTargetArch(), cfg.App.TauriWindowDefaults, activeMacOSSDK, func() error {
		return runConfiguredGoBuild(absDir, binaryPath, true, stderr, cfg, flags.inputs, nil)
	}); err != nil {
		return err
	}
	if err := os.Chmod(binaryPath, 0o755); err != nil {
		return fmt.Errorf("chmod binary: %w", err)
	}

	if err := flags.inputs.runBeforeBundle(absDir, cfg, flags.packaging, stderr); err != nil {
		return err
	}
	iconBundled, iconFile, err := bundleAppIcon(absDir, cfg, contentsPath)
	if err != nil {
		return fmt.Errorf("bundle app icon: %w", err)
	}

	frameworksBundled, err := bundleFrameworks(absDir, cfg, contentsPath)
	if err != nil {
		return fmt.Errorf("bundle frameworks: %w", err)
	}

	claims := outputClaims{}
	if err := claims.claim(binaryPath, "the app executable"); err != nil {
		return err
	}
	if iconBundled {
		if err := claims.claim(iconFile, "the app icon"); err != nil {
			return err
		}
	}
	resourcesBundled, err := bundleResources(absDir, cfg, contentsPath, claims)
	if err != nil {
		return fmt.Errorf("bundle resources: %w", err)
	}

	sidecarsBundled, err := bundleExternalBins(absDir, cfg, macOSPath, binaryName, "darwin", resolveTargetArch(), claims)
	if err != nil {
		return fmt.Errorf("bundle externalBin: %w", err)
	}

	plistContent, err := renderInfoPlistWithDir(absDir, cfg, binaryName, iconBundled)
	if err != nil {
		return fmt.Errorf("render Info.plist: %w", err)
	}
	if err := os.WriteFile(plistPath, []byte(plistContent), 0o644); err != nil {
		return fmt.Errorf("write Info.plist: %w", err)
	}

	if cfg.Bundle.MacOS != nil && len(cfg.Bundle.MacOS.Files) > 0 {
		if err := claims.claim(plistPath, "Info.plist"); err != nil {
			return err
		}
		for _, path := range frameworksBundled {
			if err := claims.claimCopy(path, path, "the bundled frameworks"); err != nil {
				return err
			}
		}
		custom, err := bundleMacOSFiles(absDir, contentsPath, cfg, claims)
		if err != nil {
			return fmt.Errorf("bundle macOS files: %w", err)
		}
		resourcesBundled = append(resourcesBundled, custom...)
	}

	var signCfg macOSSignConfig
	if !flags.noSign {
		signCfg, err = resolveMacOSSignConfig(absDir, cfg, flags.signIdentity, flags.entitlements, flags.hardenedRuntime)
		if err != nil {
			return err
		}
		if flags.notarize && !signCfg.isAdHoc() {
			signCfg.HardenedRuntime = true
		}
	}

	signed := false
	var dmgPath string
	notarized := false

	if runtime.GOOS == "darwin" {
		if len(frameworksBundled) > 0 {
			if _, lookErr := exec.LookPath("install_name_tool"); lookErr == nil {
				if err := ensureFrameworksRpath(binaryPath, defaultReleaseCommandRunner); err != nil {
					return err
				}
			}
		}
		if _, lookErr := exec.LookPath("codesign"); flags.shouldSignApp(cfg, signCfg) && lookErr == nil {
			if err := signMacOSBundle(bundlePath, signCfg, defaultReleaseCommandRunner); err != nil {
				return err
			}
			signed = true
		} else if signCfg.Explicit {
			return errors.New("codesign not found in PATH")
		}
		if flags.dmg {
			dmgPath = filepath.Join(resolvedOut, bundleName+".dmg")
			if cfg.App.TauriWindowDefaults || cfg.Bundle.MacOS != nil && len(cfg.Bundle.MacOS.DMG) != 0 {
				name, err := tauriDMGName(cfg.ProductName, cfg.Version, resolveTargetArch())
				if err != nil {
					return err
				}
				dmgPath = filepath.Join(resolvedOut, name)
				dmgCtx, stopDMG := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
				err = createTauriDMG(dmgCtx, absDir, bundlePath, dmgPath, iconFile, cfg, defaultReleaseCommandRunner)
				stopDMG()
				if err != nil {
					return err
				}
			} else if err := createDMG(bundlePath, dmgPath, cfg.ProductName, defaultReleaseCommandRunner); err != nil {
				return err
			}
		}
		if flags.notarize {
			nCfg := resolveNotarizeConfig(flags.notaryProfile)
			if err := notarizeMacOSArtifact(bundlePath, dmgPath, signCfg, nCfg, defaultReleaseCommandRunner); err != nil {
				return err
			}
			notarized = true
		}
	} else {
		if signCfg.Explicit || flags.dmg || flags.notarize {
			return fmt.Errorf("macOS code signing, DMG creation, and notarization require running on macOS (current OS: %s)", runtime.GOOS)
		}
	}

	now := time.Now()
	_ = os.Chtimes(bundlePath, now, now)

	// The macOS updater artifact is the finished (signed, notarized) .app as <App>.app.tar.gz.
	var updRep *updaterReport
	if cfg.Bundle.CreateUpdaterArtifacts != core.UpdaterArtifactsOff {
		archive := bundlePath + ".tar.gz"
		if err := createTarGz(bundlePath, archive); err != nil {
			return err
		}
		if !flags.noSign {
			if updRep, err = produceUpdaterArtifacts(absDir, resolvedOut, cfg, flags.updater, "darwin", resolveTargetArch(),
				[]updaterArtifact{{Path: archive, Installer: "app"}}, stderr); err != nil {
				return err
			}
		}
	}

	info, err := os.Stat(binaryPath)
	if err != nil {
		return fmt.Errorf("stat built binary: %w", err)
	}

	report := BuildReport{
		ProductName:        cfg.ProductName,
		Identifier:         cfg.Identifier,
		Version:            cfg.Version,
		BundlePath:         bundlePath,
		BinaryPath:         binaryPath,
		PlistPath:          plistPath,
		BinaryBytes:        info.Size(),
		BuildDurationMs:    time.Since(start).Milliseconds(),
		FrontendDistSynced: synced,
		IconBundled:        iconBundled,
		FrameworksBundled:  frameworksBundled,
		ResourcesBundled:   resourcesBundled,
		SidecarsBundled:    sidecarsBundled,
		Signed:             signed,
		DMGPath:            dmgPath,
		Notarized:          notarized,
		Updater:            updRep,
	}
	if signed {
		report.SigningIdentity = signCfg.Identity
	}

	if flags.jsonOut {
		return encodeJSON(stdout, report)
	}

	fmt.Fprintf(stdout, "Gouri build complete (%d ms)\n", report.BuildDurationMs)
	fmt.Fprintf(stdout, "  Product: %s (%s)\n", report.ProductName, report.Version)
	if synced {
		fmt.Fprintf(stdout, "  Synced:  %s -> %s\n", syncedFrom, filepath.Join(absDir, "dist"))
	}
	if iconBundled {
		fmt.Fprintf(stdout, "  Icon:    %s\n", iconFile)
	}
	if len(frameworksBundled) > 0 {
		fmt.Fprintf(stdout, "  Frameworks: %s\n", strings.Join(frameworksBundled, ", "))
	}
	if len(resourcesBundled) > 0 {
		fmt.Fprintf(stdout, "  Resources:  %s\n", strings.Join(resourcesBundled, ", "))
	}
	if len(sidecarsBundled) > 0 {
		fmt.Fprintf(stdout, "  Sidecars:   %s\n", strings.Join(sidecarsBundled, ", "))
	}
	if signed {
		fmt.Fprintf(stdout, "  Signed:  %s\n", report.SigningIdentity)
	}
	if dmgPath != "" {
		fmt.Fprintf(stdout, "  DMG:     %s\n", dmgPath)
	}
	if notarized {
		fmt.Fprintf(stdout, "  Notarized: verified (stapled + spctl)\n")
	}
	printUpdaterReport(stdout, updRep)
	fmt.Fprintf(stdout, "  Bundle:  %s\n", report.BundlePath)
	fmt.Fprintf(stdout, "  Binary:  %s (%d bytes)\n", report.BinaryPath, report.BinaryBytes)
	fmt.Fprintf(stdout, "  Plist:   %s\n", report.PlistPath)
	return nil
}

// goBuildFlags returns the flags that decide what a compiled package contains.
func goBuildFlags(projectDir string, release bool) []string {
	var flags []string
	if needsModModFallback(projectDir) {
		flags = append(flags, "-mod=mod")
	}
	// Without the paths of this computer in it, a compiled package serves every
	// copy of the project, and gouri build after gouri dev. GOFLAGS=-trimpath=false
	// gives gouri dev the full paths back, for a debugger that needs them.
	if release || !strings.Contains(os.Getenv("GOFLAGS"), "-trimpath") {
		flags = append(flags, "-trimpath")
	}
	return flags
}

func goBuildArgs(projectDir, outputBin string, release bool) []string {
	args := append([]string{"build"}, goBuildFlags(projectDir, release)...)
	if release {
		// The mark makes the program ignore GOURI_DEV, GOURI_DEV_URL and devUrl.
		ldflags := "-s -w " + buildmode.LinkerFlag
		if resolveTargetOS() == "windows" {
			// GUI subsystem, like Tauri's release `windows_subsystem = "windows"`: without it
			// every launch of the packaged app also opens a console window.
			ldflags += " -H=windowsgui"
		}
		args = append(args, "-ldflags="+ldflags)
	}
	args = append(args, "-o", outputBin, ".")
	return args
}

// runGoBuild compiles the application and warns on stderr when it contains an
// old Gouri library.
func runGoBuild(projectDir, outputBin string, release bool, stderr io.Writer) error {
	return runConfiguredGoBuild(projectDir, outputBin, release, stderr, core.Config{}, buildInputs{}, nil)
}

// projectBuildTags adds the Wry feature selected by Tauri for this binary.
// Keep the user's feature names intact for build runners and dev hooks.
func projectBuildTags(build core.BuildConfig, goos, goarch string) []string {
	tags := build.Features
	if goos == "darwin" {
		if features, _ := build.TauriForArch(goarch); features != nil && features.MacOSProxy && !slices.Contains(tags, "macos_proxy") {
			tags = append(slices.Clone(tags), "macos_proxy")
		}
	}
	return tags
}

func runConfiguredGoBuild(projectDir, outputBin string, release bool, stderr io.Writer, cfg core.Config, in buildInputs, tidying *sync.WaitGroup) error {
	env := goEnv()
	ensureGoSumIfMissing(projectDir, env)

	var inputs []string
	if tags := projectBuildTags(cfg.Build, resolveTargetOS(), resolveTargetArch()); len(tags) > 0 {
		inputs = append(inputs, "-tags="+strings.Join(tags, ","))
	}
	overlay, clean, err := projectBuildOverlay(projectDir, cfg, in.snapshot)
	if err != nil {
		return err
	}
	if clean != nil {
		defer clean()
	}
	if overlay != "" {
		inputs = append(inputs, "-overlay="+overlay)
	}
	args := goBuildArgs(projectDir, outputBin, release)
	args = append(append([]string{"build"}, inputs...), args[1:]...)
	var runner *buildRunner
	if release {
		runner, err = resolveBuildRunner(projectDir, cfg.Build)
		if err != nil {
			return err
		}
	}
	if runner != nil {
		invocation, err := runner.command(runnerTask{ProjectDir: projectDir, BuildArgs: args}, in.childEnv(env), nil)
		if err != nil {
			return err
		}
		defer invocation.close()
		if err = invocation.build(stderr); err != nil {
			return err
		}
	} else {
		cmd := exec.Command("go", args...)
		cmd.Dir = projectDir
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			if msg := strings.TrimSpace(string(out)); msg != "" {
				return fmt.Errorf("go build failed: %w\n%s", err, msg)
			}
			return fmt.Errorf("go build failed: %w", err)
		}
	}
	warnOldGouri(outputBin, stderr)
	// go list needs the same feature tags and source overlay as go build.
	// Only queue this work if all its inputs outlive this call.
	tidy := func() { dropReplacedCopies(projectDir, release, inputs...) }
	if tidying != nil && clean == nil {
		tidying.Go(tidy)
	} else {
		tidy()
	}
	return nil
}

// ensureGoSumIfMissing runs `go mod tidy` best-effort when go.mod exists without a
// go.sum or local replace directive (e.g., fresh `gouri init` / `gouri migrate` on
// a published module).
func ensureGoSumIfMissing(projectDir string, env []string) {
	modRoot := findGoModRoot(projectDir)
	if modRoot == "" {
		return
	}
	if _, err := os.Stat(filepath.Join(modRoot, "go.sum")); err == nil {
		return
	}
	goModBytes, err := os.ReadFile(filepath.Join(modRoot, "go.mod"))
	if err != nil || strings.Contains(string(goModBytes), "\nreplace ") || strings.HasPrefix(string(goModBytes), "replace ") {
		return
	}
	tidyCmd := exec.Command("go", "mod", "tidy")
	tidyCmd.Dir = modRoot
	tidyCmd.Env = env
	_ = tidyCmd.Run()
}

// needsModModFallback reports whether projectDir (or its enclosing Go module root)
// contains a non-Go vendor/ directory (a vendor directory without vendor/modules.txt),
// in which case Go requires -mod=mod to avoid failing on inconsistent vendoring.
func needsModModFallback(projectDir string) bool {
	if hasNonGoVendorDir(projectDir) {
		return true
	}
	if modRoot := findGoModRoot(projectDir); modRoot != "" && modRoot != projectDir {
		return hasNonGoVendorDir(modRoot)
	}
	return false
}

func hasNonGoVendorDir(dir string) bool {
	vendorDir := filepath.Join(dir, "vendor")
	info, err := os.Stat(vendorDir)
	if err != nil || !info.IsDir() {
		return false
	}
	_, modErr := os.Stat(filepath.Join(vendorDir, "modules.txt"))
	return errors.Is(modErr, os.ErrNotExist)
}

func findGoModRoot(startDir string) string {
	cur := filepath.Clean(startDir)
	for {
		if _, err := os.Stat(filepath.Join(cur, "go.mod")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// goEnv returns process environment variables configured for Zero-Cgo builds and
// includes a writable GOMODCACHE fallback if the default cache is a dangling symlink.
func goEnv() []string {
	env := upsertEnv(os.Environ(), "CGO_ENABLED", "0")
	if modCache := resolveSafeGoModCache(); modCache != "" {
		env = upsertEnv(env, "GOMODCACHE", modCache)
	}
	return env
}

func resolveSafeGoModCache() string {
	cmd := exec.Command("go", "env", "GOMODCACHE")
	out, err := cmd.Output()
	if err == nil {
		cur := strings.TrimSpace(string(out))
		if cur != "" && !isDanglingSymlink(cur) {
			return ""
		}
	}

	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		defaultHomeCache := filepath.Join(home, "go", "pkg", "mod")
		if err != nil || isDanglingSymlink(defaultHomeCache) || strings.TrimSpace(string(out)) != "" {
			if xdg := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); xdg != "" {
				return filepath.Join(xdg, "go-mod")
			}
			return filepath.Join(home, "Library", "Caches", "go-mod")
		}
	}
	return ""
}

func isDanglingSymlink(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return false
	}
	_, statErr := os.Stat(path)
	return statErr != nil
}

func upsertEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			if !replaced {
				out = append(out, prefix+value)
				replaced = true
			}
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

func bundleResources(appDir string, cfg core.Config, contentsDir string, claims outputClaims) ([]string, error) {
	return bundleResourcesTo(appDir, cfg, filepath.Join(contentsDir, "Resources"), claims)
}

// bundleResourcesTo copies bundle.resources into resourcesRoot: Contents/Resources on macOS,
// and the executable's directory on Windows and Linux (Tauri's resource_dir there).
func bundleResourcesTo(appDir string, cfg core.Config, resourcesRoot string, claims outputClaims) ([]string, error) {
	if len(cfg.Bundle.Resources) == 0 {
		return nil, nil
	}
	resourcesRoot = filepath.Clean(resourcesRoot)
	if err := os.MkdirAll(resourcesRoot, 0o755); err != nil {
		return nil, fmt.Errorf("create Resources dir: %w", err)
	}

	if cfg.App.TauriWindowDefaults {
		return bundleTauriResources(appDir, cfg.Bundle, resourcesRoot, claims)
	}
	var bundled []string
	for _, entry := range cfg.Bundle.Resources {
		rawSrc := strings.TrimSpace(entry.Source)
		if rawSrc == "" {
			continue
		}
		nativeSrc := filepath.FromSlash(rawSrc)
		resolvedSrc := nativeSrc
		if !filepath.IsAbs(resolvedSrc) {
			resolvedSrc = filepath.Join(appDir, resolvedSrc)
		}
		resolvedSrc = filepath.Clean(resolvedSrc)

		var matches []string
		isGlob := strings.ContainsAny(rawSrc, "*?[")
		if isGlob {
			found, err := filepath.Glob(resolvedSrc)
			if err != nil {
				return nil, fmt.Errorf("invalid resource glob %q: %w", rawSrc, err)
			}
			if len(found) == 0 && !filepath.IsAbs(nativeSrc) {
				fallbackGlob := filepath.Clean(filepath.Join(appDir, "..", "src-tauri", nativeSrc))
				if fbFound, fbErr := filepath.Glob(fallbackGlob); fbErr == nil && len(fbFound) > 0 {
					found = fbFound
				}
			}
			if len(found) == 0 {
				return nil, fmt.Errorf("resource glob %q matched no files", rawSrc)
			}
			sort.Strings(found)
			matches = found
		} else {
			if _, err := os.Lstat(resolvedSrc); err != nil {
				if !filepath.IsAbs(nativeSrc) {
					fallbackPath := filepath.Clean(filepath.Join(appDir, "..", "src-tauri", nativeSrc))
					if _, fbErr := os.Lstat(fallbackPath); fbErr == nil {
						resolvedSrc = fallbackPath
					} else {
						return nil, fmt.Errorf("stat resource %q: %w", resolvedSrc, err)
					}
				} else {
					return nil, fmt.Errorf("stat resource %q: %w", resolvedSrc, err)
				}
			}
			matches = []string{resolvedSrc}
		}

		for _, srcPath := range matches {
			dstPath, err := resolveResourceDestination(appDir, resourcesRoot, srcPath, entry.Dest, isGlob)
			if err != nil {
				return nil, err
			}
			if err := claims.claimCopy(srcPath, dstPath, fmt.Sprintf("bundle.resources %q", rawSrc)); err != nil {
				return nil, err
			}
			if err := copyPathPreservingSymlinks(srcPath, dstPath); err != nil {
				return nil, fmt.Errorf("copy resource %q -> %q: %w", srcPath, dstPath, err)
			}
			bundled = append(bundled, dstPath)
		}
	}
	return bundled, nil
}

func resolveResourceDestination(appDir, resourcesRoot, srcPath, configuredDest string, isGlob bool) (string, error) {
	dest := strings.TrimSpace(configuredDest)
	var relDest string
	if dest != "" {
		trailingSlash := strings.HasSuffix(dest, "/") || strings.HasSuffix(dest, "\\")
		cleaned := filepath.Clean(filepath.FromSlash(dest))
		if filepath.IsAbs(cleaned) {
			return "", fmt.Errorf("resource destination %q must be relative to Contents/Resources", configuredDest)
		}
		if cleaned == "." {
			relDest = filepath.Base(srcPath)
		} else if trailingSlash || isGlob {
			relDest = filepath.Join(cleaned, filepath.Base(srcPath))
		} else {
			relDest = cleaned
		}
	} else {
		if rel, err := filepath.Rel(appDir, srcPath); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			relDest = rel
		} else {
			relDest = filepath.Base(srcPath)
		}
	}

	target := filepath.Clean(filepath.Join(resourcesRoot, relDest))
	relCheck, err := filepath.Rel(resourcesRoot, target)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("resource destination %q escapes Contents/Resources", configuredDest)
	}
	return target, nil
}

func copyPathPreservingSymlinks(srcPath, dstPath string) error {
	linfo, err := os.Lstat(srcPath)
	if err != nil {
		return err
	}

	if linfo.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(srcPath)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		_ = os.RemoveAll(dstPath)
		return os.Symlink(target, dstPath)
	}

	if linfo.IsDir() {
		perm := linfo.Mode().Perm()
		if perm == 0 {
			perm = 0o755
		}
		if err := os.MkdirAll(dstPath, perm); err != nil {
			return err
		}
		entries, err := os.ReadDir(srcPath)
		if err != nil {
			return err
		}
		for _, child := range entries {
			if err := copyPathPreservingSymlinks(
				filepath.Join(srcPath, child.Name()),
				filepath.Join(dstPath, child.Name()),
			); err != nil {
				return err
			}
		}
		return nil
	}

	if !linfo.Mode().IsRegular() {
		return nil
	}
	_ = os.RemoveAll(dstPath)
	if err := copyRegularFile(srcPath, dstPath); err != nil {
		return err
	}
	if perm := linfo.Mode().Perm(); perm != 0 {
		return os.Chmod(dstPath, perm)
	}
	return nil
}

func bundleAppIcon(appDir string, cfg core.Config, contentsDir string) (iconBundled bool, iconFile string, err error) {
	srcPath := findIconSource(appDir, cfg.Bundle.Icon)
	if srcPath == "" {
		return false, "", nil
	}

	dstIcns := filepath.Join(contentsDir, "Resources", bundleIconName(cfg, srcPath))
	if strings.EqualFold(filepath.Ext(srcPath), ".icns") {
		if err := copyRegularFile(srcPath, dstIcns); err != nil {
			return false, "", fmt.Errorf("copy icns %q: %w", srcPath, err)
		}
		return true, dstIcns, nil
	}

	if err := generateICNSFromPNG(srcPath, dstIcns); err != nil {
		return false, "", err
	}
	return true, dstIcns, nil
}

func bundleIconName(cfg core.Config, src string) string {
	if !cfg.App.TauriWindowDefaults {
		return "AppIcon.icns"
	}
	if strings.EqualFold(filepath.Ext(src), ".icns") {
		return filepath.Base(src)
	}
	// tauri-bundler uses product_name with its extension replaced.
	name := sanitizeBundleName(cfg.ProductName)
	if ext := filepath.Ext(name); ext != name {
		name = strings.TrimSuffix(name, ext)
	}
	return name + ".icns"
}

func findIconSource(appDir string, configured []string) string {
	var icnsEntries []string
	var pngEntries []string

	if len(configured) > 0 {
		for _, raw := range configured {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			ext := strings.ToLower(filepath.Ext(trimmed))
			switch ext {
			case ".icns":
				icnsEntries = append(icnsEntries, trimmed)
			case ".png":
				pngEntries = append(pngEntries, trimmed)
			}
		}
		sort.SliceStable(pngEntries, func(i, j int) bool {
			return pngPriority(pngEntries[i]) < pngPriority(pngEntries[j])
		})
	} else {
		icnsEntries = []string{
			filepath.Join("icons", "icon.icns"),
			filepath.Join("..", "src-tauri", "icons", "icon.icns"),
		}
		pngEntries = []string{
			filepath.Join("icons", "icon.png"),
			filepath.Join("..", "src-tauri", "icons", "icon.png"),
		}
	}

	for _, entry := range append(icnsEntries, pngEntries...) {
		for _, cand := range resolveIconCandidates(appDir, entry, len(configured) > 0) {
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return cand
			}
		}
	}
	return ""
}

func resolveIconCandidates(appDir, entry string, includeSrcTauriFallback bool) []string {
	if filepath.IsAbs(entry) {
		return []string{filepath.Clean(entry)}
	}
	native := filepath.FromSlash(entry)
	candidates := []string{filepath.Clean(filepath.Join(appDir, native))}
	if includeSrcTauriFallback {
		candidates = append(candidates, filepath.Clean(filepath.Join(appDir, "..", "src-tauri", native)))
	}
	return candidates
}

func pngPriority(p string) int {
	lower := strings.ToLower(filepath.Base(p))
	switch {
	case strings.Contains(lower, "1024") || strings.Contains(lower, "512x512@2x"):
		return 0
	case strings.Contains(lower, "512") || strings.Contains(lower, "256x256@2x"):
		return 1
	case lower == "icon.png":
		return 2
	case strings.Contains(lower, "256") || strings.Contains(lower, "128x128@2x"):
		return 3
	case strings.Contains(lower, "128"):
		return 4
	default:
		return 5
	}
}

func generateICNSFromPNG(srcPNG, dstICNS string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("generating .icns from %q requires macOS sips and iconutil", srcPNG)
	}
	tmpRoot, err := os.MkdirTemp("", "gouri-iconset-*")
	if err != nil {
		return fmt.Errorf("create temp iconset dir: %w", err)
	}
	defer os.RemoveAll(tmpRoot)

	iconsetDir := filepath.Join(tmpRoot, "AppIcon.iconset")
	if err := os.MkdirAll(iconsetDir, 0o755); err != nil {
		return fmt.Errorf("mkdir iconset: %w", err)
	}

	specs := []struct {
		size int
		name string
	}{
		{16, "icon_16x16.png"},
		{32, "icon_16x16@2x.png"},
		{32, "icon_32x32.png"},
		{64, "icon_32x32@2x.png"},
		{128, "icon_128x128.png"},
		{256, "icon_128x128@2x.png"},
		{256, "icon_256x256.png"},
		{512, "icon_256x256@2x.png"},
		{512, "icon_512x512.png"},
		{1024, "icon_512x512@2x.png"},
	}

	for _, spec := range specs {
		px := strconv.Itoa(spec.size)
		outPNG := filepath.Join(iconsetDir, spec.name)
		cmd := exec.Command("sips", "-z", px, px, "-s", "format", "png", srcPNG, "--out", outPNG)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("sips %s (%dx%d): %w\n%s", spec.name, spec.size, spec.size, err, strings.TrimSpace(string(out)))
		}
	}

	if err := os.MkdirAll(filepath.Dir(dstICNS), 0o755); err != nil {
		return fmt.Errorf("mkdir Resources: %w", err)
	}
	cmd := exec.Command("iconutil", "-c", "icns", iconsetDir, "-o", dstICNS)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("iconutil failed: %w\n%s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func bundleFrameworks(appDir string, cfg core.Config, contentsDir string) ([]string, error) {
	type frameworkSource struct {
		src   string
		isDir bool
	}

	var sources []frameworkSource
	seenNames := make(map[string]struct{})

	var addSource func(src string, explicit bool) error
	addSource = func(src string, explicit bool) error {
		linfo, err := os.Lstat(src)
		if err != nil {
			if explicit {
				return fmt.Errorf("stat framework %q: %w", src, err)
			}
			return nil
		}
		isSymlink := linfo.Mode()&os.ModeSymlink != 0
		if !isSymlink && linfo.IsDir() {
			// .framework bundle directories (or explicit non-dylib bundles) are copied recursively.
			base := filepath.Base(src)
			if _, dup := seenNames[base]; dup {
				return nil
			}
			seenNames[base] = struct{}{}
			sources = append(sources, frameworkSource{src: src, isDir: true})
			return nil
		}

		// For symlinks, also check that the target resolves (unless explicit symlink to sibling).
		if isSymlink {
			if linkTarget, linkErr := os.Readlink(src); linkErr == nil && !filepath.IsAbs(linkTarget) {
				sibling := filepath.Clean(filepath.Join(filepath.Dir(src), linkTarget))
				if filepath.Dir(sibling) == filepath.Dir(src) {
					if _, sErr := os.Lstat(sibling); sErr == nil {
						_ = addSource(sibling, false)
					}
				}
			}
		} else if !linfo.Mode().IsRegular() {
			if explicit {
				return fmt.Errorf("framework %q is not a regular file, symlink, or bundle directory", src)
			}
			return nil
		}

		base := filepath.Base(src)
		if _, dup := seenNames[base]; dup {
			return nil
		}
		seenNames[base] = struct{}{}
		sources = append(sources, frameworkSource{src: src, isDir: false})
		return nil
	}

	configured := make([]string, 0, len(cfg.Bundle.Frameworks))
	configured = append(configured, cfg.Bundle.Frameworks...)
	if cfg.Bundle.MacOS != nil && len(cfg.Bundle.MacOS.Frameworks) > 0 {
		configured = append(configured, cfg.Bundle.MacOS.Frameworks...)
	}

	for _, raw := range configured {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		native := filepath.FromSlash(trimmed)
		isGlob := strings.ContainsAny(trimmed, "*?[")
		if isGlob {
			pattern := native
			if !filepath.IsAbs(pattern) {
				pattern = filepath.Join(appDir, pattern)
			}
			found, err := filepath.Glob(filepath.Clean(pattern))
			if err != nil {
				return nil, fmt.Errorf("invalid framework glob %q: %w", trimmed, err)
			}
			if len(found) == 0 && !filepath.IsAbs(native) {
				fbPattern := filepath.Clean(filepath.Join(appDir, "..", "src-tauri", native))
				if fbFound, fbErr := filepath.Glob(fbPattern); fbErr == nil {
					found = fbFound
				}
			}
			if len(found) == 0 {
				return nil, fmt.Errorf("framework glob %q matched no files", trimmed)
			}
			sort.Strings(found)
			for _, m := range found {
				if err := addSource(m, true); err != nil {
					return nil, err
				}
			}
			continue
		}

		src := filepath.Clean(native)
		if !filepath.IsAbs(src) {
			primary := filepath.Clean(filepath.Join(appDir, src))
			if _, err := os.Lstat(primary); err == nil {
				src = primary
			} else {
				fallback := filepath.Clean(filepath.Join(appDir, "..", "src-tauri", src))
				if _, fbErr := os.Lstat(fallback); fbErr == nil {
					src = fallback
				} else {
					src = primary
				}
			}
		}

		linfo, lerr := os.Lstat(src)
		if lerr == nil && linfo.IsDir() && !strings.HasSuffix(strings.ToLower(src), ".framework") {
			entries, readErr := os.ReadDir(src)
			if readErr != nil {
				return nil, fmt.Errorf("read frameworks dir %q: %w", src, readErr)
			}
			for _, entry := range entries {
				name := entry.Name()
				lower := strings.ToLower(name)
				if strings.HasSuffix(lower, ".dylib") || strings.HasSuffix(lower, ".framework") || strings.HasSuffix(lower, ".so") {
					if err := addSource(filepath.Join(src, name), false); err != nil {
						return nil, err
					}
				}
			}
			continue
		}
		if err := addSource(src, true); err != nil {
			return nil, err
		}
	}

	for _, searchDir := range []string{
		appDir,
		filepath.Join(appDir, "frameworks"),
		filepath.Join(appDir, "lib"),
		filepath.Join(appDir, "build"),
	} {
		entries, err := os.ReadDir(searchDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read frameworks dir %q: %w", searchDir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.EqualFold(filepath.Ext(name), ".dylib") {
				if err := addSource(filepath.Join(searchDir, name), false); err != nil {
					return nil, err
				}
			}
		}
	}

	frameworksDir := filepath.Join(contentsDir, "Frameworks")
	if existing, err := os.ReadDir(frameworksDir); err == nil {
		for _, entry := range existing {
			name := entry.Name()
			lower := strings.ToLower(name)
			if strings.HasSuffix(lower, ".dylib") || strings.HasSuffix(lower, ".framework") {
				if _, keep := seenNames[name]; !keep {
					_ = os.RemoveAll(filepath.Join(frameworksDir, name))
				}
			}
		}
	}

	if len(sources) == 0 {
		return nil, nil
	}

	if err := os.MkdirAll(frameworksDir, 0o755); err != nil {
		return nil, fmt.Errorf("create Frameworks dir: %w", err)
	}

	bundled := make([]string, 0, len(sources))
	for _, item := range sources {
		src := item.src
		dst := filepath.Join(frameworksDir, filepath.Base(src))
		linfo, err := os.Lstat(src)
		if err != nil {
			return nil, fmt.Errorf("lstat framework %q: %w", src, err)
		}
		_ = os.RemoveAll(dst)

		if item.isDir {
			if err := copyPathPreservingSymlinks(src, dst); err != nil {
				return nil, fmt.Errorf("copy framework bundle %q: %w", src, err)
			}
			bundled = append(bundled, dst)
			continue
		}

		if linfo.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(src)
			if err != nil {
				return nil, fmt.Errorf("readlink framework %q: %w", src, err)
			}
			relTarget := filepath.Base(linkTarget)
			if _, ok := seenNames[relTarget]; ok {
				if err := os.Symlink(relTarget, dst); err != nil {
					return nil, fmt.Errorf("symlink framework %q -> %q: %w", dst, relTarget, err)
				}
				bundled = append(bundled, dst)
				continue
			}
			if !filepath.IsAbs(linkTarget) && !strings.Contains(linkTarget, string(filepath.Separator)) {
				if err := os.Symlink(linkTarget, dst); err != nil {
					return nil, fmt.Errorf("symlink framework %q -> %q: %w", dst, linkTarget, err)
				}
				bundled = append(bundled, dst)
				continue
			}
		}
		if err := copyRegularFile(src, dst); err != nil {
			return nil, fmt.Errorf("copy framework %q: %w", src, err)
		}
		if err := os.Chmod(dst, 0o755); err != nil {
			return nil, fmt.Errorf("chmod framework %q: %w", dst, err)
		}
		bundled = append(bundled, dst)
	}
	return bundled, nil
}

func sanitizeBundleName(name string) string {
	trimmed := strings.TrimSpace(name)
	trimmed = strings.ReplaceAll(trimmed, "/", "-")
	trimmed = strings.ReplaceAll(trimmed, "\\", "-")
	trimmed = strings.TrimSuffix(trimmed, ".app")
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return "GouriApp"
	}
	return trimmed
}

func resolveMainBinaryName(cfg core.Config) string {
	if custom := strings.TrimSpace(cfg.MainBinaryName); custom != "" {
		if len(custom) > 4 && strings.EqualFold(custom[len(custom)-4:], ".exe") {
			custom = custom[:len(custom)-4]
		}
		return sanitizeBinaryName(custom)
	}
	if target := strings.TrimSpace(cfg.Build.CargoBinaryName); target != "" {
		return sanitizeBinaryName(target)
	}
	return sanitizeBinaryName(cfg.ProductName)
}

func sanitizeBinaryName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	if b.Len() == 0 {
		return "gouri-app"
	}
	return b.String()
}

func encodeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// syncFrontendAssets stages a local build.frontendDist (directory or Tauri-style file list) into
// <appDir>/dist so //go:embed all:dist embeds fresh assets. With require set (gouri build,
// or gouri dev without a dev server) a missing frontendDist is an error, matching
// tauri-cli's "Unable to find your web assets" check instead of embedding stale files.
func syncFrontendAssets(appDir string, b core.BuildConfig, require bool) (synced bool, src string, err error) {
	if b.FrontendURL() != "" {
		// The webview loads this URL at runtime. Do not fetch or stage it.
		return false, "", nil
	}
	if len(b.FrontendDistFiles) > 0 {
		return syncFrontendDistFiles(appDir, b.FrontendDistFiles)
	}
	return syncFrontendDist(appDir, b.FrontendDist, require)
}

// syncFrontendDistFiles copies each listed file into <appDir>/dist by file name, matching
// Tauri's FrontendDist::Files, where every file is served from the asset root.
func syncFrontendDistFiles(appDir string, files []string) (bool, string, error) {
	dstDir := filepath.Clean(filepath.Join(appDir, "dist"))
	tmpDst, err := os.MkdirTemp(appDir, ".gouri-dist-sync-*")
	if err != nil {
		return false, "", fmt.Errorf("create staging dir: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(tmpDst)
		}
	}()
	if err := os.Chmod(tmpDst, 0o755); err != nil {
		return false, "", fmt.Errorf("chmod staging dir: %w", err)
	}
	seen := make(map[string]string, len(files))
	for _, f := range files {
		src := filepath.FromSlash(strings.TrimSpace(f))
		if !filepath.IsAbs(src) {
			src = filepath.Join(appDir, src)
		}
		src = filepath.Clean(src)
		info, err := os.Stat(src)
		if err != nil {
			return false, "", fmt.Errorf("unable to find frontendDist file %q (which is `%s`): %w", f, src, err)
		}
		if !info.Mode().IsRegular() {
			return false, "", fmt.Errorf("frontendDist file %q (which is `%s`) is not a regular file", f, src)
		}
		name := filepath.Base(src)
		if prev, dup := seen[name]; dup {
			return false, "", fmt.Errorf("frontendDist files %q and %q are both served as %q", prev, f, name)
		}
		seen[name] = f
		if err := copyRegularFile(src, filepath.Join(tmpDst, name)); err != nil {
			return false, "", fmt.Errorf("copy frontendDist file %q: %w", f, err)
		}
	}
	if err := os.RemoveAll(dstDir); err != nil {
		return false, "", fmt.Errorf("clean %q: %w", dstDir, err)
	}
	if err := os.Rename(tmpDst, dstDir); err != nil {
		return false, "", fmt.Errorf("activate synced dist %q: %w", dstDir, err)
	}
	cleanup = false
	return true, strings.Join(files, ", "), nil
}

// syncFrontendDist mirrors a configured build.frontendDist directory (such as "../dist")
// into <appDir>/dist before `go build` so //go:embed all:dist embeds fresh assets.
func syncFrontendDist(appDir, frontendDist string, require bool) (synced bool, srcDir string, err error) {
	trimmed := strings.TrimSpace(frontendDist)
	if trimmed == "" {
		return false, "", nil
	}
	if filepath.IsAbs(trimmed) {
		srcDir = filepath.Clean(trimmed)
	} else {
		srcDir = filepath.Clean(filepath.Join(appDir, trimmed))
	}
	dstDir := filepath.Clean(filepath.Join(appDir, "dist"))

	srcInfo, err := os.Stat(srcDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if require {
				return false, srcDir, fmt.Errorf("unable to find your web assets, did you forget to build your web app? Your frontendDist is set to %q (which is `%s`)", trimmed, srcDir)
			}
			return false, srcDir, nil
		}
		return false, srcDir, fmt.Errorf("stat frontendDist %q: %w", srcDir, err)
	}
	if !srcInfo.IsDir() {
		return false, srcDir, fmt.Errorf("frontendDist %q (which is `%s`) is not a directory; use a JSON array to list individual files", trimmed, srcDir)
	}
	if err := checkFrontendDistIsolated(srcDir); err != nil {
		return false, srcDir, err
	}
	if srcDir == dstDir {
		return false, srcDir, nil
	}
	if dstInfo, dstErr := os.Stat(dstDir); dstErr == nil && os.SameFile(srcInfo, dstInfo) {
		return false, srcDir, nil
	}

	if rel, relErr := filepath.Rel(srcDir, dstDir); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, srcDir, fmt.Errorf("frontendDist %q contains destination %q", srcDir, dstDir)
	}

	walkRoot := srcDir
	if resolvedSrc, evalErr := filepath.EvalSymlinks(srcDir); evalErr == nil {
		walkRoot = resolvedSrc
	}
	if rel, relErr := filepath.Rel(walkRoot, dstDir); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, srcDir, fmt.Errorf("frontendDist %q contains destination %q", srcDir, dstDir)
	}

	entries, err := os.ReadDir(walkRoot)
	if err != nil {
		return false, srcDir, fmt.Errorf("read frontendDist %q: %w", srcDir, err)
	}
	if len(entries) == 0 {
		return false, srcDir, nil
	}

	tmpDst, err := os.MkdirTemp(appDir, ".gouri-dist-sync-*")
	if err != nil {
		return false, srcDir, fmt.Errorf("create staging dir: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(tmpDst)
		}
	}()
	if err := os.Chmod(tmpDst, 0o755); err != nil {
		return false, srcDir, fmt.Errorf("chmod staging dir: %w", err)
	}

	err = filepath.WalkDir(walkRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(walkRoot, p)
		if relErr != nil {
			return relErr
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(tmpDst, rel)
		if d.Type()&os.ModeSymlink != 0 {
			info, statErr := os.Stat(p)
			if statErr != nil || !info.Mode().IsRegular() {
				return nil
			}
			return copyRegularFile(p, target)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyRegularFile(p, target)
	})
	if err != nil {
		return false, srcDir, fmt.Errorf("mirror frontendDist %q: %w", srcDir, err)
	}

	if err := os.RemoveAll(dstDir); err != nil {
		return false, srcDir, fmt.Errorf("clean %q: %w", dstDir, err)
	}
	if err := os.Rename(tmpDst, dstDir); err != nil {
		return false, srcDir, fmt.Errorf("activate synced dist %q: %w", dstDir, err)
	}
	cleanup = false
	return true, srcDir, nil
}

func copyRegularFile(srcPath, dstPath string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	mode := os.FileMode(0o644)
	if info, statErr := in.Stat(); statErr == nil {
		mode = (info.Mode().Perm() & 0o755) | 0o600
	}

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// checkFrontendDistIsolated ports tauri-cli's guard against embedding a frontendDist that is
// the src-tauri folder or that contains node_modules/src-tauri (which would embed the whole
// dependency tree or backend sources into the binary).
func checkFrontendDistIsolated(srcDir string) error {
	resolved := srcDir
	if r, err := filepath.EvalSymlinks(srcDir); err == nil {
		resolved = r
	}
	if filepath.Base(resolved) == "src-tauri" {
		return errors.New("the configured frontendDist is the `src-tauri` folder; isolate your web assets in a separate folder and update build.frontendDist")
	}
	var nested []string
	for _, folder := range []string{"node_modules", "src-tauri"} {
		if info, err := os.Stat(filepath.Join(resolved, folder)); err == nil && info.IsDir() {
			nested = append(nested, folder)
		}
	}
	if len(nested) > 0 {
		return fmt.Errorf("the configured frontendDist %q includes the %s folder(s); isolate your web assets in a separate folder and update build.frontendDist", srcDir, strings.Join(nested, ", "))
	}
	return nil
}
