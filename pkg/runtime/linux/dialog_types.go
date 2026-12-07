package linux

import (
	"os"
	"path/filepath"
	"strings"
)

// FileFilter describes an allowed file extension group in a native GTK3 file chooser dialog.
type FileFilter struct {
	Name       string   `json:"name"`
	Extensions []string `json:"extensions"`
}

// OpenDialogOptions configures native GTK3 file/directory open dialogs.
type OpenDialogOptions struct {
	Title                string       `json:"title,omitempty"`
	DefaultPath          string       `json:"defaultPath,omitempty"`
	Directory            bool         `json:"directory,omitempty"`
	Multiple             bool         `json:"multiple,omitempty"`
	Recursive            bool         `json:"recursive,omitempty"`
	CanCreateDirectories *bool        `json:"canCreateDirectories,omitempty"`
	Filters              []FileFilter `json:"filters,omitempty"`
}

// SaveDialogOptions configures native GTK3 save-file dialogs.
type SaveDialogOptions struct {
	Title                string       `json:"title,omitempty"`
	DefaultPath          string       `json:"defaultPath,omitempty"`
	CanCreateDirectories *bool        `json:"canCreateDirectories,omitempty"`
	Filters              []FileFilter `json:"filters,omitempty"`
}

// AskDialogOptions configures native GTK3 confirmation dialogs.
type AskDialogOptions struct {
	Message     string `json:"message"`
	Title       string `json:"title,omitempty"`
	Kind        string `json:"kind,omitempty"`
	OKLabel     string `json:"okLabel,omitempty"`
	CancelLabel string `json:"cancelLabel,omitempty"`
}

// MessageDialogOptions configures native GTK3 informational/alert dialogs.
type MessageDialogOptions struct {
	Message string `json:"message"`
	Title   string `json:"title,omitempty"`
	Kind    string `json:"kind,omitempty"`
	OKLabel string `json:"okLabel,omitempty"`
}

// normalizeFilterPatterns converts a FileFilter's extension list into GTK
// glob patterns (e.g., "png" -> "*.png", ".txt" -> "*.txt", "*" -> "*").
func normalizeFilterPatterns(exts []string) []string {
	if len(exts) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(exts))
	out := make([]string, 0, len(exts))
	for _, raw := range exts {
		ext := strings.TrimSpace(raw)
		if ext == "" {
			continue
		}
		var pattern string
		if ext == "*" || ext == "*.*" {
			pattern = "*"
		} else if strings.HasPrefix(ext, "*.") {
			pattern = ext
		} else {
			pattern = "*." + strings.TrimPrefix(ext, ".")
		}
		if _, dup := seen[pattern]; dup {
			continue
		}
		seen[pattern] = struct{}{}
		out = append(out, pattern)
	}
	return out
}

// splitDialogDefaultPath splits defaultPath into (dir, fileName) for GTK file
// chooser configuration. Existing directories return (defaultPath, "").
func splitDialogDefaultPath(defaultPath string, isSave bool) (dir string, fileName string) {
	trimmed := strings.TrimSpace(defaultPath)
	if trimmed == "" {
		return "", ""
	}
	if info, err := os.Stat(trimmed); err == nil && info.IsDir() {
		return trimmed, ""
	}
	d := filepath.Dir(trimmed)
	b := filepath.Base(trimmed)
	if d == "." {
		d = ""
	}
	if !isSave || b == "." || b == string(filepath.Separator) {
		return d, ""
	}
	return d, b
}
