package migrate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri/image"
)

// Tauri codegen selects the first PNG in bundle.icon. The conventional
// fallback is optional for projects that do not build a Unix application.
func readWindowIcon(dir string, icons []string) ([]byte, error) {
	if dir == "" {
		return nil, nil
	}
	for _, name := range icons {
		if strings.HasSuffix(name, ".png") {
			return readProjectIcon(dir, name)
		}
	}
	data, err := readProjectIcon(dir, "icons/icon.png")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// Only embed a validated image inside the source directory. Translating
// configuration bytes alone must never read from the working directory.
func readProjectIcon(dir, name string) ([]byte, error) {
	if dir == "" || name == "" {
		return nil, fmt.Errorf("need a project directory and icon path to embed %q", name)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := root.ReadFile(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	if _, err := image.FromBytes(data); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return data, nil
}
