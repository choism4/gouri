package migrate

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/tauri/image"
)

// Only embed a validated image inside the source directory. Translating
// configuration bytes alone must never read from the working directory.
func readTrayIcon(dir, name string) ([]byte, error) {
	if dir == "" || name == "" {
		return nil, fmt.Errorf("need a project directory and iconPath to embed %q", name)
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
