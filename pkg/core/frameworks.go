package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/executable"
)

// ErrFrameworkNotFound is returned when a native dynamic library cannot be
// located in packaged bundle frameworks or development search paths.
var ErrFrameworkNotFound = errors.New("core: dynamic library not found")

// ResolveFramework locates a native dynamic library across packaged app bundles
// (for example <App>.app/Contents/Frameworks/<name>) and local development
// working/build directories so purego.Dlopen bridges resolve identically in dev
// and packaged builds.
func ResolveFramework(nameOrPath string) (string, error) {
	exePath, _ := executable.Path()
	workDir, _ := os.Getwd()
	return ResolveFrameworkFrom(nameOrPath, exePath, workDir)
}

// ResolveFrameworkFrom resolves nameOrPath using explicit executablePath and
// workingDir roots. Packaged bundle locations (<exeDir>/../Frameworks) take
// precedence over development working-directory paths.
func ResolveFrameworkFrom(nameOrPath, executablePath, workingDir string) (string, error) {
	trimmed := strings.TrimSpace(nameOrPath)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty library name", ErrFrameworkNotFound)
	}

	candidates := FrameworkSearchPaths(trimmed, executablePath, workingDir)
	for _, cand := range candidates {
		info, err := os.Stat(cand)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if abs, absErr := filepath.Abs(cand); absErr == nil {
			return filepath.Clean(abs), nil
		}
		return filepath.Clean(cand), nil
	}

	return "", fmt.Errorf("%w: %q (searched: %s)", ErrFrameworkNotFound, trimmed, strings.Join(candidates, ", "))
}

// FrameworkSearchPaths returns the ordered candidate filesystem paths checked
// when resolving a native dynamic library from executablePath and workingDir.
func FrameworkSearchPaths(nameOrPath, executablePath, workingDir string) []string {
	trimmed := strings.TrimSpace(nameOrPath)
	if trimmed == "" {
		return nil
	}

	cleaned := filepath.Clean(filepath.FromSlash(trimmed))
	nameVariants := expandLibraryVariants(filepath.Base(cleaned))

	var candidates []string
	seen := make(map[string]struct{})
	addCandidate := func(p string) {
		if p == "" {
			return
		}
		c := filepath.Clean(p)
		if _, dup := seen[c]; dup {
			return
		}
		seen[c] = struct{}{}
		candidates = append(candidates, c)
	}

	if filepath.IsAbs(cleaned) {
		addCandidate(cleaned)
		if dir := filepath.Dir(cleaned); dir != "" {
			for _, v := range nameVariants {
				addCandidate(filepath.Join(dir, v))
			}
		}
		return candidates
	}

	var exeDir string
	if strings.TrimSpace(executablePath) != "" {
		exeDir = filepath.Dir(filepath.Clean(executablePath))
	}
	var cwd string
	if strings.TrimSpace(workingDir) != "" {
		cwd = filepath.Clean(workingDir)
	}

	// 1. Packaged app bundle directories relative to the executable.
	if exeDir != "" {
		frameworksDir := filepath.Join(exeDir, "..", "Frameworks")
		addCandidate(filepath.Join(frameworksDir, cleaned))
		for _, v := range nameVariants {
			addCandidate(filepath.Join(frameworksDir, v))
		}
		addCandidate(filepath.Join(exeDir, cleaned))
		for _, v := range nameVariants {
			addCandidate(filepath.Join(exeDir, v))
		}
		for _, sub := range []string{"frameworks", "lib", "build"} {
			for _, v := range nameVariants {
				addCandidate(filepath.Join(exeDir, sub, v))
			}
		}
		// Installed Linux packages (.deb, AppImage): gouri build puts bundled libraries in
		// <prefix>/lib/<executable name>/ next to <prefix>/bin/<executable name>.
		exeName := filepath.Base(filepath.Clean(executablePath))
		for _, v := range nameVariants {
			addCandidate(filepath.Join(exeDir, "..", "lib", exeName, v))
		}
	}

	// 2. Local development paths relative to workingDir.
	if cwd != "" {
		addCandidate(filepath.Join(cwd, cleaned))
		for _, v := range nameVariants {
			addCandidate(filepath.Join(cwd, v))
		}
		for _, sub := range []string{"frameworks", "lib", "build"} {
			for _, v := range nameVariants {
				addCandidate(filepath.Join(cwd, sub, v))
			}
		}
	}

	return candidates
}

func expandLibraryVariants(base string) []string {
	if base == "" || base == "." || base == string(filepath.Separator) {
		return nil
	}
	variants := []string{base}
	if filepath.Ext(base) != "" {
		return variants
	}

	var ext string
	switch runtime.GOOS {
	case "darwin":
		ext = ".dylib"
	case "windows":
		ext = ".dll"
	default:
		ext = ".so"
	}
	variants = append(variants, base+ext)
	if runtime.GOOS != "windows" && !strings.HasPrefix(base, "lib") {
		variants = append(variants, "lib"+base+ext)
	}
	return variants
}
