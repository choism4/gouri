package migrate

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Keep the baseline with the editable files. Standalone packages, including
// --no-main output, have no project link. A banner alone cannot tell us if
// the developer has filled in a method or rewritten a test.
const scaffoldPrefix = "// gouri:migrate "

func unchangedScaffold(existing, next []byte) bool {
	// An older CLI wrote the same source without a baseline.
	if fingerprint(existing) == fingerprint(next) {
		return true
	}
	line, body, ok := bytes.Cut(existing, []byte("\n"))
	return ok && string(bytes.TrimSuffix(line, []byte("\r"))) == scaffoldPrefix+fingerprint(body)
}

// The generated tests depend on the exact types and methods in the backend.
// Inspect both files before touching either one. If someone changed either
// member of the pair, a fresh set can be generated separately with --out.
func writeScaffold(dir string, backend, tests []byte) (written, kept []string, err error) {
	files := []struct {
		name string
		body []byte
	}{
		{filepath.Join(dir, "backend_migrated.go"), backend},
		{filepath.Join(dir, "backend_migrated_test.go"), tests},
	}
	edited := false
	for _, file := range files {
		info, err := os.Lstat(file.name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, nil, fmt.Errorf("expected a regular file at %s", file.name)
		}
		existing, err := os.ReadFile(file.name)
		if err != nil {
			return nil, nil, err
		}
		kept = append(kept, file.name)
		if !unchangedScaffold(existing, file.body) {
			edited = true
		}
	}
	if edited {
		return nil, kept, nil
	}
	for _, file := range files {
		header := []byte(scaffoldPrefix + fingerprint(file.body) + "\n")
		if err := os.WriteFile(file.name, append(header, file.body...), 0644); err != nil {
			return nil, nil, err
		}
		written = append(written, file.name)
	}
	return written, nil, nil
}
