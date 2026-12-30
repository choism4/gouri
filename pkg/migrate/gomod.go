package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/choism4/gouri/internal/projectdeps"
)

const (
	gouriModulePath  = "github.com/choism4/gouri"
	defaultGoVersion = "1.25.0"
)

// DefaultGouriModuleVersion is the published runtime for source builds of
// the generator. Keep this pin compatible with the generated bindings and
// raise it to the release version before tagging. The v0.8 releases predate
// pkg/ipc/tauricmd.
const DefaultGouriModuleVersion = "v0.12.1-0.20261230035921-5e6db23c95a1"

// ProjectModuleVersion follows the generator installed by the Go command,
// including go install at a specific revision. A checkout can be dirty,
// unpublished or missing VCS metadata. In that case use the tested pin.
// An explicit local replacement in go.mod still takes precedence.
func ProjectModuleVersion() string {
	info, _ := debug.ReadBuildInfo()
	return projectModuleVersion(info)
}

func projectModuleVersion(info *debug.BuildInfo) string {
	if info != nil {
		if v := publishedGouriVersion(&info.Main); v != "" {
			return v
		}
		for _, mod := range info.Deps {
			if v := publishedGouriVersion(mod); v != "" {
				return v
			}
		}
	}
	return DefaultGouriModuleVersion
}

func publishedGouriVersion(mod *debug.Module) string {
	if mod != nil && mod.Path == gouriModulePath && mod.Replace == nil && mod.Sum != "" && strings.HasPrefix(mod.Version, "v") && !strings.HasSuffix(mod.Version, "+dirty") {
		return mod.Version
	}
	return ""
}

// ResolveGouriRepoReplace returns an absolute path if candidate points to an
// existing directory on disk, or empty string otherwise.
func ResolveGouriRepoReplace(candidate string) string {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return ""
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return ""
	}
	return abs
}

// EnsureGoMod writes <outDir>/go.mod (and copies <repo>/go.sum when replacing a
// local gouri checkout) if <outDir>/go.mod does not already exist.
func EnsureGoMod(outDir, moduleSeed, gouriRepoReplace string) (goModPath string, written []string, resolvedReplace string, err error) {
	return ensureGoMod(outDir, moduleSeed, gouriRepoReplace, nil)
}

func ensureGoMod(outDir, moduleSeed, gouriRepoReplace string, drivers []string) (goModPath string, written []string, resolvedReplace string, err error) {
	goModPath = filepath.Join(outDir, "go.mod")
	resolvedReplace = ResolveGouriRepoReplace(gouriRepoReplace)

	if _, statErr := os.Stat(goModPath); statErr == nil {
		return goModPath, nil, resolvedReplace, nil
	} else if !os.IsNotExist(statErr) {
		return "", nil, resolvedReplace, fmt.Errorf("stat %s: %w", goModPath, statErr)
	}

	modName := sanitizeGoModuleName(moduleSeed)
	content := renderMigratedGoMod(modName, resolvedReplace, drivers...)
	if err := os.WriteFile(goModPath, []byte(content), 0o644); err != nil {
		return "", nil, resolvedReplace, fmt.Errorf("write %s: %w", goModPath, err)
	}
	written = append(written, goModPath)

	if resolvedReplace != "" {
		srcSum := filepath.Join(resolvedReplace, "go.sum")
		dstSum := filepath.Join(outDir, "go.sum")
		if _, err := os.Stat(dstSum); os.IsNotExist(err) {
			if sumBytes, readErr := os.ReadFile(srcSum); readErr == nil {
				if writeErr := os.WriteFile(dstSum, sumBytes, 0o644); writeErr != nil {
					return "", nil, resolvedReplace, fmt.Errorf("write %s: %w", dstSum, writeErr)
				}
				written = append(written, dstSum)
			}
		}
	}

	return goModPath, written, resolvedReplace, nil
}

func renderMigratedGoMod(moduleName, resolvedReplace string, drivers ...string) string {
	goVer, indirects := projectdeps.Read(resolvedReplace, drivers...)
	if goVer == "" {
		goVer = defaultGoVersion
	}

	var b strings.Builder
	fmt.Fprintf(&b, "module %s\n\n", moduleName)
	fmt.Fprintf(&b, "go %s\n\n", goVer)

	if len(indirects) == 0 && resolvedReplace == "" {
		fmt.Fprintf(&b, "require %s %s\n", gouriModulePath, ProjectModuleVersion())
		return b.String()
	}

	b.WriteString("require (\n")
	fmt.Fprintf(&b, "\t%s %s\n", gouriModulePath, ProjectModuleVersion())
	for _, dep := range indirects {
		fmt.Fprintf(&b, "\t%s // indirect\n", dep)
	}
	b.WriteString(")\n")

	if resolvedReplace != "" {
		fmt.Fprintf(&b, "\nreplace %s => %s\n", gouriModulePath, resolvedReplace)
	}
	return b.String()
}

func sanitizeGoModuleName(seed string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(seed)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_', r == ' ':
			b.WriteRune('-')
		}
	}
	clean := strings.Trim(b.String(), "-")
	for strings.Contains(clean, "--") {
		clean = strings.ReplaceAll(clean, "--", "-")
	}
	if clean == "" {
		return "gouri-backend"
	}
	return clean
}

func isSubpathOrSame(base, target string) bool {
	if checkRelSubpath(base, target) {
		return true
	}
	baseReal, err1 := filepath.EvalSymlinks(base)
	targetReal, err2 := evalPathOrParentSymlinks(target)
	if err1 == nil && err2 == nil {
		return checkRelSubpath(baseReal, targetReal)
	}
	return false
}

func checkRelSubpath(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func evalPathOrParentSymlinks(p string) (string, error) {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real, nil
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p, nil
	}
	parentReal, err := evalPathOrParentSymlinks(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(parentReal, filepath.Base(p)), nil
}
