// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package mobilecli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	cmos "github.com/choism4/gouri/internal/port/cargomobile2/os"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

type openDeps struct {
	goos        string
	envLookup   func(string) (string, bool)
	lookPath    func(string) (string, bool)
	home        string
	xcodeDevDir string
}

func (d openDeps) withDefaults() openDeps {
	if d.goos == "" {
		d.goos = runtime.GOOS
	}
	if d.envLookup == nil {
		d.envLookup = os.LookupEnv
	}
	if d.lookPath == nil {
		d.lookPath = func(name string) (string, bool) {
			p, err := exec.LookPath(name)
			return p, err == nil
		}
	}
	if d.home == "" {
		d.home, _ = d.envLookup("HOME")
	}
	if d.xcodeDevDir == "" {
		d.xcodeDevDir = "/Applications/Xcode.app/Contents/Developer"
	}
	return d
}

// openIDE opens projectDir in Android Studio or Xcode via the translated
// cargo-mobile2 os::open_file_with helpers.
func openIDE(runner util.Runner, appName, projectDir string, env *cm.Env, deps openDeps) error {
	if runner == nil {
		runner = util.Host{}
	}
	deps = deps.withDefaults()
	var vars map[string]string
	if env != nil {
		vars = env.ExplicitEnv()
	}
	switch deps.goos {
	case "darwin":
		return cmos.MacOSOpenFileWith(runner, appName, projectDir, vars, deps.xcodeDevDir)
	case "linux":
		return cmos.LinuxOpenFileWith(runner, deps.envLookup, deps.home, appName, projectDir, vars)
	case "windows":
		return cmos.WindowsOpenFileWith(runner, appName, projectDir, vars, deps.lookPath, nil)
	default:
		return fmt.Errorf("unsupported host OS %q for opening %s", deps.goos, appName)
	}
}

// parseVerbosity extracts global -v / -vv / -vvv / --verbose flags before "--",
// returning the occurrence count and remaining arguments. Values belonging to
// known value-taking options (such as `-c -v`) are kept intact.
func parseVerbosity(args []string) (uint64, []string) {
	valueFlags := map[string]bool{
		"-c": true, "--config": true,
		"--port": true, "--host": true,
		"--build-number": true, "--export-method": true,
		"--root-certificate-path": true, "--additional-watch-folders": true,
		"--platform": true, "--sdk-root": true, "--configuration": true,
	}
	var count uint64
	rest := make([]string, 0, len(args))
	passthrough := false
	expectValue := false
	for _, arg := range args {
		if passthrough {
			rest = append(rest, arg)
			continue
		}
		if expectValue {
			rest = append(rest, arg)
			expectValue = false
			continue
		}
		if arg == "--" {
			passthrough = true
			rest = append(rest, arg)
			continue
		}
		if valueFlags[arg] {
			rest = append(rest, arg)
			expectValue = true
			continue
		}
		if arg == "--verbose" {
			count++
			continue
		}
		if len(arg) > 1 && arg[0] == '-' && arg[1] != '-' {
			allV := true
			for i := 1; i < len(arg); i++ {
				if arg[i] != 'v' {
					allV = false
					break
				}
			}
			if allV {
				count += uint64(len(arg) - 1)
				continue
			}
		}
		rest = append(rest, arg)
	}
	return count, rest
}

// resolveScriptRoot steps up two directories when an IDE script hook runs from
// inside gen/android or gen/apple (matching tauri-cli 2.12.6).
func resolveScriptRoot(root, genSubdir string) string {
	clean := filepath.ToSlash(filepath.Clean(root))
	suffix := "/" + strings.Trim(filepath.ToSlash(genSubdir), "/")
	if clean == strings.TrimPrefix(suffix, "/") || strings.HasSuffix(clean, suffix) {
		return filepath.Dir(filepath.Dir(root))
	}
	return root
}

func configOverlayJSON(p *project, overlays []string) ([]byte, error) {
	if len(overlays) == 0 {
		return p.raw, nil
	}
	resolved, err := load(p.root, p.target, overlays)
	if err != nil {
		return nil, err
	}
	return resolved.raw, nil
}
