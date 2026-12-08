//go:build !darwin && !windows

package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type linuxBackend struct{}

func defaultBackend() Backend {
	return &linuxBackend{}
}

func desktopEntryPath(cfg Config) (string, error) {
	dir := cfg.Dir
	if dir == "" {
		if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
			dir = filepath.Join(xdg, "autostart")
		} else {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", fmt.Errorf("resolve home directory: %w", err)
			}
			dir = filepath.Join(home, ".config", "autostart")
		}
	}
	return filepath.Join(dir, cfg.Identifier+".desktop"), nil
}

func (b *linuxBackend) Enable(cfg Config) error {
	path, err := desktopEntryPath(cfg)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create autostart dir: %w", err)
	}
	content := RenderXDGDesktopEntry(cfg)
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write autostart desktop temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("install autostart desktop file: %w", err)
	}
	return nil
}

func (b *linuxBackend) Disable(cfg Config) error {
	path, err := desktopEntryPath(cfg)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove autostart desktop file: %w", err)
	}
	return nil
}

func (b *linuxBackend) IsEnabled(cfg Config) (bool, error) {
	path, err := desktopEntryPath(cfg)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("stat autostart desktop file: %w", err)
	}
	return !info.IsDir(), nil
}
