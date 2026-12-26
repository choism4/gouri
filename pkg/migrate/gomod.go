package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	gouriModulePath  = "github.com/choism4/gouri"
	defaultGoVersion = "1.25.0"
)

// DefaultGouriModuleVersion is the Gouri version new projects require. The main.go
// they get needs it, so raise it with every release, before the tag.
const DefaultGouriModuleVersion = "v0.6.0"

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
	goModPath = filepath.Join(outDir, "go.mod")
	resolvedReplace = ResolveGouriRepoReplace(gouriRepoReplace)

	if _, statErr := os.Stat(goModPath); statErr == nil {
		return goModPath, nil, resolvedReplace, nil
	} else if !os.IsNotExist(statErr) {
		return "", nil, resolvedReplace, fmt.Errorf("stat %s: %w", goModPath, statErr)
	}

	modName := sanitizeGoModuleName(moduleSeed)
	content := renderMigratedGoMod(modName, resolvedReplace)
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

func renderMigratedGoMod(moduleName, resolvedReplace string) string {
	goVer, indirects := readGouriRepoGoModMeta(resolvedReplace)
	if goVer == "" {
		goVer = defaultGoVersion
	}

	var b strings.Builder
	fmt.Fprintf(&b, "module %s\n\n", moduleName)
	fmt.Fprintf(&b, "go %s\n\n", goVer)

	if len(indirects) == 0 && resolvedReplace == "" {
		fmt.Fprintf(&b, "require %s %s\n", gouriModulePath, DefaultGouriModuleVersion)
		return b.String()
	}

	b.WriteString("require (\n")
	fmt.Fprintf(&b, "\t%s %s\n", gouriModulePath, DefaultGouriModuleVersion)
	for _, dep := range indirects {
		fmt.Fprintf(&b, "\t%s // indirect\n", dep)
	}
	b.WriteString(")\n")

	if resolvedReplace != "" {
		fmt.Fprintf(&b, "\nreplace %s => %s\n", gouriModulePath, resolvedReplace)
	}
	return b.String()
}

func readGouriRepoGoModMeta(repoPath string) (goVersion string, indirectRequires []string) {
	if repoPath == "" {
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(repoPath, "go.mod"))
	if err != nil {
		return "", nil
	}

	inBlock := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "go ") {
			goVersion = strings.TrimSpace(strings.TrimPrefix(line, "go "))
			continue
		}
		if line == "require (" {
			inBlock = true
			continue
		}
		if inBlock {
			if line == ")" {
				inBlock = false
				continue
			}
			indirectRequires = append(indirectRequires, line)
			continue
		}
		if strings.HasPrefix(line, "require ") && !strings.Contains(line, "(") {
			indirectRequires = append(indirectRequires, strings.TrimSpace(strings.TrimPrefix(line, "require ")))
		}
	}
	return goVersion, indirectRequires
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
