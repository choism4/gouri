// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/ios/xcode_script.rs.

package ios

import (
	"bytes"
	"debug/macho"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmapple "github.com/choism4/gouri/internal/port/cargomobile2/apple"
	cmapplecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	cmutil "github.com/choism4/gouri/internal/port/cargomobile2/util"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
	"github.com/choism4/gouri/internal/port/tauricli/mobile"
)

// XcodeScriptOptions mirrors struct Options in src/mobile/ios/xcode_script.rs.
type XcodeScriptOptions struct {
	Platform                   string
	SDKRoot                    string
	FrameworkSearchPaths       []string
	GCCPreprocessorDefinitions []string
	HeaderSearchPaths          []string
	Configuration              string
	ForceColor                 bool
	Arches                     []string
}

// ParseXcodeScriptArgs parses CLI arguments matching clap definitions in src/mobile/ios/xcode_script.rs.
func ParseXcodeScriptArgs(args []string) (XcodeScriptOptions, error) {
	var opts XcodeScriptOptions
	var hasPlatform, hasSDKRoot, hasConfig bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			opts.Arches = append(opts.Arches, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "--platform=") {
			opts.Platform = strings.TrimPrefix(arg, "--platform=")
			hasPlatform = true
			continue
		}
		if strings.HasPrefix(arg, "--sdk-root=") {
			opts.SDKRoot = strings.TrimPrefix(arg, "--sdk-root=")
			hasSDKRoot = true
			continue
		}
		if strings.HasPrefix(arg, "--configuration=") {
			opts.Configuration = strings.TrimPrefix(arg, "--configuration=")
			hasConfig = true
			continue
		}
		if strings.HasPrefix(arg, "--framework-search-paths=") {
			opts.FrameworkSearchPaths = append(opts.FrameworkSearchPaths, strings.TrimPrefix(arg, "--framework-search-paths="))
			continue
		}
		if strings.HasPrefix(arg, "--gcc-preprocessor-definitions=") {
			opts.GCCPreprocessorDefinitions = append(opts.GCCPreprocessorDefinitions, strings.TrimPrefix(arg, "--gcc-preprocessor-definitions="))
			continue
		}
		if strings.HasPrefix(arg, "--header-search-paths=") {
			opts.HeaderSearchPaths = append(opts.HeaderSearchPaths, strings.TrimPrefix(arg, "--header-search-paths="))
			continue
		}
		switch arg {
		case "-v":
			// Generated Xcode phases pass the global verbosity flag.
			continue
		case "--platform":
			if i+1 >= len(args) {
				return opts, errors.New("a value is required for '--platform <PLATFORM>' but none was supplied")
			}
			i++
			opts.Platform = args[i]
			hasPlatform = true
		case "--sdk-root":
			if i+1 >= len(args) {
				return opts, errors.New("a value is required for '--sdk-root <SDK_ROOT>' but none was supplied")
			}
			i++
			opts.SDKRoot = args[i]
			hasSDKRoot = true
		case "--configuration":
			if i+1 >= len(args) {
				return opts, errors.New("a value is required for '--configuration <CONFIGURATION>' but none was supplied")
			}
			i++
			opts.Configuration = args[i]
			hasConfig = true
		case "--framework-search-paths":
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				opts.FrameworkSearchPaths = append(opts.FrameworkSearchPaths, args[i])
			}
		case "--gcc-preprocessor-definitions":
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				opts.GCCPreprocessorDefinitions = append(opts.GCCPreprocessorDefinitions, args[i])
			}
		case "--header-search-paths":
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				opts.HeaderSearchPaths = append(opts.HeaderSearchPaths, args[i])
			}
		case "--force-color":
			opts.ForceColor = true
		default:
			if strings.HasPrefix(arg, "-") {
				return opts, fmt.Errorf("unexpected argument %q", arg)
			}
			opts.Arches = append(opts.Arches, arg)
		}
	}
	if !hasPlatform {
		return opts, errors.New("the following required argument was not provided: --platform <PLATFORM>")
	}
	if !hasSDKRoot {
		return opts, errors.New("the following required argument was not provided: --sdk-root <SDK_ROOT>")
	}
	if !hasConfig {
		return opts, errors.New("the following required argument was not provided: --configuration <CONFIGURATION>")
	}
	if len(opts.Arches) == 0 {
		return opts, errors.New("the following required argument was not provided: <ARCHES>...")
	}
	return opts, nil
}

// XcodeScriptBuildRequest describes one per-architecture Go static library build
// replacing `target.compile_lib(...)` in src/mobile/ios/xcode_script.rs.
type XcodeScriptBuildRequest struct {
	// The adapter maps supported features and extra arguments into Go build
	// settings. Never append arbitrary Cargo switches to go build.
	Metadata   cmapplecfg.Metadata
	Options    mobile.CliOptions
	Arch       string
	Simulator  bool
	MacOS      bool
	EnvTriple  string
	RustTriple string
	Target     cmapple.Target
	Profile    cm.Profile
	NoiseLevel cm.NoiseLevel
	Env        *cm.Env
	TargetEnv  map[string]string
	LibPath    string
	GoCommand  cmutil.Command
}

// XcodeScriptDeps injects dependencies for RunXcodeScript so tests never invoke
// real Xcode, compilers, or mutate global cwd/env.
type XcodeScriptDeps struct {
	GetConfig       func(mobile.CliOptions) (*cmapplecfg.Config, cmapplecfg.Metadata, error)
	EnsureInit      func(*cmapplecfg.Config) error
	Cwd             func() (string, error)
	Chdir           func(string) error
	ResolveTauriDir func() (string, bool)
	TauriDir        string
	CI              bool
	HostGOARCH      string
	ReadOptions     func(tauriDir string) (mobile.CliOptions, map[string]string, error)
	ReloadConfig    func(overlays []string) error
	MergeConfig     func(overlays []string) error
	App             *app.App
	Config          *cmapplecfg.Config
	Metadata        cmapplecfg.Metadata
	Env             *cm.Env
	IsDir           func(string) bool
	OutDir          func(profile cm.Profile, rustTriple string) string
	BuildGoLib      func(req XcodeScriptBuildRequest) error
	ValidateLib     func(path string) error
	ReadFile        func(string) ([]byte, error)
	CopyFile        func(src, dst string) error
	MkdirAll        func(string, os.FileMode) error
	Info            func(string)
}

// GoStaticLibCommand builds the `go build -buildmode=c-archive` command that replaces
// Rust's `target.compile_lib` inside xcode-script.
func GoStaticLibCommand(arch string, simulator bool, macos bool, outPath string, targetEnv map[string]string) cmutil.Command {
	goos := "ios"
	if macos {
		goos = "darwin"
	}
	goarch := "arm64"
	if arch == "x86_64" {
		goarch = "amd64"
	}
	env := make(map[string]string, len(targetEnv)+3)
	for k, v := range targetEnv {
		env[k] = v
	}
	env["GOOS"] = goos
	env["GOARCH"] = goarch
	env["CGO_ENABLED"] = "1"
	if simulator {
		env["GOURI_IOS_SIMULATOR"] = "1"
	}
	return cmutil.Command{
		Program:      "go",
		Args:         []string{"build", "-buildmode=c-archive", "-o", outPath, "."},
		Env:          env,
		InheritStdio: true,
	}
}

// RunXcodeScript mirrors command in src/mobile/ios/xcode_script.rs.
func RunXcodeScript(opts XcodeScriptOptions, deps XcodeScriptDeps) (result error) {
	policy := newSigningPolicy(BuildDeps{Env: deps.Env})
	defer func() { result = policy.clean(result) }()
	if err := policy.checkJSON("Xcode script arguments", opts); err != nil {
		return err
	}
	cwdFn := deps.Cwd
	if cwdFn == nil {
		cwdFn = os.Getwd
	}
	chdirFn := deps.Chdir
	if chdirFn == nil {
		chdirFn = os.Chdir
	}
	isDir := deps.IsDir
	if isDir == nil {
		isDir = func(p string) bool {
			info, err := os.Stat(p)
			return err == nil && info.IsDir()
		}
	}
	readFile := deps.ReadFile
	if readFile == nil {
		readFile = os.ReadFile
	}
	copyFile := deps.CopyFile
	if copyFile == nil {
		copyFile = helpers.CopyFile
	}
	mkdirAll := deps.MkdirAll
	if mkdirAll == nil {
		mkdirAll = os.MkdirAll
	}
	infoFn := deps.Info
	if infoFn == nil {
		infoFn = func(msg string) { slog.Info(msg) }
	}
	hostGOARCH := deps.HostGOARCH
	if hostGOARCH == "" {
		hostGOARCH = runtime.GOARCH
	}

	// Xcode runs `xcode-script` from `gen/apple`; step up to src-tauri when needed.
	cwd, err := cwdFn()
	if err != nil {
		return fmt.Errorf("failed to resolve current directory: %w", err)
	}
	normCwd := filepath.ToSlash(filepath.Clean(cwd))
	tauriDir := deps.TauriDir
	if strings.HasSuffix(normCwd, "gen/apple") && (deps.ResolveTauriDir == nil || func() bool { _, ok := deps.ResolveTauriDir(); return !ok }()) {
		next := filepath.Dir(filepath.Dir(cwd))
		if err := chdirFn(next); err != nil {
			return fmt.Errorf("failed to change current directory to %s: %w", next, err)
		}
		if tauriDir == "" {
			tauriDir = next
		}
	}

	profile := cmapple.ProfileFromConfiguration(opts.Configuration)
	macos := cmapple.MacOSFromPlatform(opts.Platform)

	var cliOpts mobile.CliOptions
	var cliVars map[string]string
	if deps.ReadOptions != nil {
		o, v, err := deps.ReadOptions(tauriDir)
		if err != nil {
			return err
		}
		cliOpts, cliVars = o, v
	} else {
		o, v, err := mobile.ReadOptions(mobile.TargetIos, tauriDir)
		if err != nil {
			return err
		}
		cliOpts, cliVars = o, v
	}

	for k, v := range cliVars {
		policy.observe(k, v)
	}
	if err := policy.checkJSON("cli-options-server.json response", cliOpts); err != nil {
		return err
	}
	cliVars = policy.environment(cliVars, true)
	overlays := make([]string, len(cliOpts.Config))
	for i, c := range cliOpts.Config {
		overlays[i] = string(c)
	}
	if len(overlays) > 0 {
		if deps.ReloadConfig == nil || deps.GetConfig == nil || deps.EnsureInit == nil || deps.MergeConfig == nil {
			return errors.New("Xcode overlays require reload, config, initialization and merge adapters")
		}
		if err := deps.ReloadConfig(overlays); err != nil {
			return err
		}
	}
	if deps.GetConfig != nil {
		cfg, meta, err := deps.GetConfig(cliOpts)
		if err != nil {
			return err
		}
		deps.Config, deps.Metadata = cfg, meta
	} else if len(cliOpts.Features) > 0 || len(cliOpts.Args) > 0 {
		return errors.New("Xcode features and arguments require a config adapter")
	}
	if deps.EnsureInit != nil {
		if deps.Config == nil {
			return errors.New("missing Apple config")
		}
		if err := deps.EnsureInit(deps.Config); err != nil {
			return err
		}
	}
	if len(overlays) > 0 {
		if err := deps.MergeConfig(overlays); err != nil {
			return err
		}
	}
	env := deps.Env
	if env != nil {
		env = (&cm.Env{}).ExplicitEnvVars(policy.environment(env.ExplicitEnv(), true))
	}
	if env != nil && len(cliVars) > 0 {
		env = env.ExplicitEnvVars(cliVars)
	}

	if !isDir(opts.SDKRoot) {
		return fmt.Errorf("SDK root provided by Xcode was invalid. %s doesn't exist or isn't a directory", opts.SDKRoot)
	}
	includeDir := filepath.Join(opts.SDKRoot, "usr", "include")
	if !isDir(includeDir) {
		return fmt.Errorf("Include dir was invalid. %s doesn't exist or isn't a directory", includeDir)
	}
	macosSDKRoot := filepath.Clean(filepath.Join(opts.SDKRoot, "..", "..", "..", "..", "MacOSX.platform", "Developer", "SDKs", "MacOSX.sdk"))
	if !isDir(macosSDKRoot) {
		return fmt.Errorf("Invalid SDK root %s", macosSDKRoot)
	}
	macosISysroot := "-isysroot " + macosSDKRoot

	hostEnv := map[string]string{
		"RUST_BACKTRACE":                        "1",
		"CFLAGS_x86_64_apple_darwin":            macosISysroot,
		"CXXFLAGS_x86_64_apple_darwin":          macosISysroot,
		"OBJC_INCLUDE_PATH_x86_64_apple_darwin": includeDir,
		"FRAMEWORK_SEARCH_PATHS":                strings.Join(opts.FrameworkSearchPaths, " "),
		"GCC_PREPROCESSOR_DEFINITIONS":          strings.Join(opts.GCCPreprocessorDefinitions, " "),
		"HEADER_SEARCH_PATHS":                   strings.Join(opts.HeaderSearchPaths, " "),
	}

	isysroot := "-isysroot " + opts.SDKRoot
	simulator := opts.Platform == "iOS Simulator" || slices.Contains(opts.Arches, "Simulator")
	sdk := "iphoneos"
	if simulator {
		sdk = "iphonesimulator"
	}
	// Init declares the Go source list as an input for the active SDK.
	// Legacy Tauri projects have only the architecture-specific directories.
	generated := false
	if !macos && deps.Config != nil {
		manifest := filepath.Join(deps.Config.ProjectDir(), "Externals", sdk, "go-sources.xcfilelist")
		if _, err := os.Stat(manifest); err == nil {
			generated = true
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	arches := opts.Arches
	if generated {
		if !filepath.IsLocal(opts.Configuration) || filepath.Base(opts.Configuration) != opts.Configuration || opts.Configuration == "." {
			return errors.New("invalid Xcode configuration")
		}
		profile = cmapple.ProfileFromConfiguration(strings.ToLower(opts.Configuration))
		// Respect the full ARCHS selected by Xcode, including both orderings
		// of a universal simulator. Simulator itself is a platform marker.
		arches = nil
		for _, arch := range opts.Arches {
			if arch == "Simulator" {
				continue
			}
			if arch != "arm64" && !(simulator && arch == "x86_64") {
				return fmt.Errorf("invalid architecture %q for %s", arch, sdk)
			}
			if !slices.Contains(arches, arch) {
				arches = append(arches, arch)
			}
		}
		if len(arches) == 0 {
			return errors.New("missing Go build architecture")
		}
	} else if simulator {
		if hostGOARCH == "arm64" {
			arches = []string{"arm64"}
		} else {
			arches = []string{"x86_64"}
		}
	}

	validateFn := deps.ValidateLib
	if validateFn == nil {
		validateFn = ValidateStaticLib
	}

	for _, arch := range arches {
		var envTriple, rustTriple string
		switch {
		case arch == "arm64" && !simulator:
			envTriple, rustTriple = "aarch64_apple_ios", "aarch64-apple-ios"
		case arch == "arm64" && simulator:
			envTriple, rustTriple = "aarch64_apple_ios_sim", "aarch64-apple-ios-sim"
		case arch == "x86_64":
			envTriple, rustTriple = "x86_64_apple_ios", "x86_64-apple-ios"
		default:
			return fmt.Errorf("Arch specified by Xcode was invalid. %s isn't a known arch", arch)
		}

		targetEnv := make(map[string]string, len(hostEnv)+3)
		for k, v := range hostEnv {
			targetEnv[k] = v
		}
		targetEnv["CFLAGS_"+envTriple] = isysroot
		targetEnv["CXXFLAGS_"+envTriple] = isysroot
		targetEnv["OBJC_INCLUDE_PATH_"+envTriple] = includeDir

		var target cmapple.Target
		if macos {
			target = cmapple.MacOS()
		} else {
			lookupArch := arch
			if arch == "arm64" && simulator {
				lookupArch = "arm64-sim"
			}
			t, ok := cmapple.ForArch(lookupArch)
			if !ok {
				return fmt.Errorf("Arch specified by Xcode was invalid. %s isn't a known arch", arch)
			}
			target = t
		}

		if deps.BuildGoLib == nil {
			return errors.New("missing Go static library builder")
		}
		if deps.Config == nil || deps.Config.App() == nil {
			return errors.New("missing Apple config")
		}
		var outDir string
		if deps.OutDir != nil {
			outDir = deps.OutDir(profile, rustTriple)
		} else {
			outDir = filepath.Join(tauriDir, "target", rustTriple, profile.String())
		}
		libName := deps.Config.App().LibName()
		libPath := filepath.Join(outDir, "lib"+libName+".a")
		if generated {
			// A previous archive or header must not satisfy a new build.
			if err := mkdirAll(outDir, 0755); err != nil {
				return err
			}
			staging, err := os.MkdirTemp(outDir, "go-archive-*")
			if err != nil {
				return err
			}
			defer os.RemoveAll(staging)
			libPath = filepath.Join(staging, LibOutputFileName)
		}

		goCmd := GoStaticLibCommand(arch, simulator, macos, libPath, targetEnv)
		goCmd.Env["SDKROOT"] = opts.SDKRoot
		goCmd.Env["CC"] = "clang"
		targetOS := "ios"
		if macos {
			targetOS = "macos"
		} else if simulator {
			targetOS = "ios-simulator"
		}
		flags := "-target " + arch + "-apple-" + targetOS + " -isysroot " + strconv.Quote(opts.SDKRoot)
		for _, k := range []string{"CGO_CFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS"} {
			goCmd.Env[k] = flags
		}

		infoFn(fmt.Sprintf("Building %s (%s)", rustTriple, profile.String()))
		childEnv := policy.environment(cliVars, false)
		if env != nil {
			for k, v := range env.ExplicitEnv() {
				childEnv[k] = v
			}
		}
		for k, v := range goCmd.Env {
			childEnv[k] = v
		}
		goCmd.Env = policy.environment(childEnv, true)
		goCmd.ReplaceEnv = true
		goCmd.InheritStdio = false
		goCmd.Stdout, goCmd.Stderr = cmutil.Capture, cmutil.Capture
		if err := policy.check("Go build command", goCmd.Argv()...); err != nil {
			return err
		}
		req := XcodeScriptBuildRequest{
			Metadata: deps.Metadata, Options: cliOpts,
			Arch:       arch,
			Simulator:  simulator,
			MacOS:      macos,
			EnvTriple:  envTriple,
			RustTriple: rustTriple,
			Target:     target,
			Profile:    profile,
			NoiseLevel: cliOpts.NoiseLevel,
			Env:        env,
			TargetEnv:  targetEnv,
			LibPath:    libPath,
			GoCommand:  goCmd,
		}
		if err := deps.BuildGoLib(req); err != nil {
			return fmt.Errorf("failed to compile iOS app: %w", err)
		}

		if !fileExists(libPath) {
			return fmt.Errorf(
				"Library not found at %s. Make sure your Cargo.toml file has a [lib] block with `crate-type = [\"staticlib\", \"cdylib\", \"lib\"]`",
				libPath,
			)
		}

		if err := validateFn(libPath); err != nil {
			return err
		}

		projectDir := deps.Config.ProjectDir()
		if generated {
			dir := filepath.Join(projectDir, "Externals", sdk, arch, opts.Configuration)
			if err := mkdirAll(dir, 0755); err != nil {
				return err
			}
			for _, file := range []string{"libapp.h", LibOutputFileName} {
				if err := copyFile(filepath.Join(filepath.Dir(libPath), file), filepath.Join(dir, file)); err != nil {
					return fmt.Errorf("installing %s for %s/%s: %w", file, sdk, arch, err)
				}
			}
			continue
		}
		externalsDir := filepath.Join(projectDir, "Externals", arch, profile.String())
		if err := mkdirAll(externalsDir, 0o755); err != nil {
			return fmt.Errorf("failed to create externals lib directory %s: %w", externalsDir, err)
		}
		pbxprojPath := filepath.Join(projectDir, deps.Config.App().Name()+".xcodeproj", "project.pbxproj")
		pbxprojBytes, err := readFile(pbxprojPath)
		if err != nil {
			return fmt.Errorf("failed to read project.pbxproj file %s: %w", pbxprojPath, err)
		}
		outFileName := "lib" + deps.Config.App().LibName() + ".a"
		if strings.Contains(string(pbxprojBytes), LibOutputFileName) {
			outFileName = LibOutputFileName
		}
		if err := copyFile(libPath, filepath.Join(externalsDir, outFileName)); err != nil {
			return fmt.Errorf("failed to copy mobile lib file to Externals directory %s: %w", libPath, err)
		}
	}
	return nil
}

// ValidateStaticLib mirrors validate_lib in src/mobile/ios/xcode_script.rs.
// Parses Unix ar archives (including BSD #1/<len> extended names) and Mach-O
// object files via stdlib debug/macho to check for a symbol containing "start_app".
func ValidateStaticLib(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to open mobile lib file %s: %w", path, err)
	}
	const arMagic = "!<arch>\n"
	if !bytes.HasPrefix(data, []byte(arMagic)) {
		return fmt.Errorf(
			"Library from %s does not include required runtime symbols. This means you are likely missing the tauri::mobile_entry_point macro usage, see the documentation for more information: https://v2.tauri.app/start/migrate/from-tauri-1",
			path,
		)
	}
	pos := len(arMagic)
	for pos+60 <= len(data) {
		hdr := data[pos : pos+60]
		pos += 60
		if hdr[58] != '`' || hdr[59] != '\n' {
			break
		}
		nameField := strings.TrimRight(string(hdr[0:16]), " ")
		sizeField := strings.TrimSpace(string(hdr[48:58]))
		entrySize, err := strconv.Atoi(sizeField)
		if err != nil || entrySize < 0 || pos+entrySize > len(data) {
			break
		}
		entry := data[pos : pos+entrySize]
		pos += entrySize
		if pos%2 == 1 {
			pos++
		}
		// Skip BSD extended filename prefix `#1/<len>` when present.
		if strings.HasPrefix(nameField, "#1/") {
			extLen, err := strconv.Atoi(strings.TrimPrefix(nameField, "#1/"))
			if err != nil || extLen < 0 || extLen > len(entry) {
				continue
			}
			entryName := string(bytes.TrimRight(entry[:extLen], "\x00"))
			if strings.HasPrefix(entryName, "__.SYMDEF") {
				continue
			}
			entry = entry[extLen:]
		} else if nameField == "/" || nameField == "//" || strings.HasPrefix(nameField, "__.SYMDEF") {
			continue
		}

		mf, err := macho.NewFile(bytes.NewReader(entry))
		if err != nil {
			if errors.Is(err, io.EOF) {
				continue
			}
			return fmt.Errorf("failed to parse mobile lib entry %s: %w", path, err)
		}
		if mf.Symtab != nil {
			for _, sym := range mf.Symtab.Syms {
				if strings.Contains(sym.Name, "start_app") {
					_ = mf.Close()
					return nil
				}
			}
		}
		_ = mf.Close()
	}

	return fmt.Errorf(
		"Library from %s does not include required runtime symbols. This means you are likely missing the tauri::mobile_entry_point macro usage, see the documentation for more information: https://v2.tauri.app/start/migrate/from-tauri-1",
		path,
	)
}
