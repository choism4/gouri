// Package projectdeps keeps generated applications' go.mod requirements in
// sync with the Gouri checkout chosen by the project.
package projectdeps

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Read returns the Go version and required modules. Only include optional
// dependencies for drivers and encodings that the generated entry point imports.
func Read(repoPath string, drivers ...string) (goVersion string, indirectRequires []string) {
	if repoPath == "" {
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(repoPath, "go.mod"))
	if err != nil {
		return "", nil
	}

	inBlock := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		if _, names, ok := strings.Cut(rawLine, "gouri:optional="); ok && !slices.ContainsFunc(strings.Split(strings.TrimSpace(names), ","), func(name string) bool { return slices.Contains(drivers, name) }) {
			continue
		}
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
