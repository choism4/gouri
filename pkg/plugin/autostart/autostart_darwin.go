//go:build darwin

package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type darwinBackend struct{}

func defaultBackend() Backend {
	return &darwinBackend{}
}

func launchAgentPath(cfg Config) (string, error) {
	dir := cfg.Dir
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		dir = filepath.Join(home, "Library", "LaunchAgents")
	}
	return filepath.Join(dir, cfg.Identifier+".plist"), nil
}

func (b *darwinBackend) Enable(cfg Config) error {
	plistPath, err := launchAgentPath(cfg)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		return fmt.Errorf("create LaunchAgents dir: %w", err)
	}
	content := RenderLaunchAgentPlist(cfg)
	tmpPath := plistPath + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write LaunchAgent plist temp file: %w", err)
	}
	if err := os.Rename(tmpPath, plistPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("install LaunchAgent plist: %w", err)
	}
	return nil
}

func (b *darwinBackend) Disable(cfg Config) error {
	plistPath, err := launchAgentPath(cfg)
	if err != nil {
		return err
	}
	if err := os.Remove(plistPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove LaunchAgent plist: %w", err)
	}
	return nil
}

func (b *darwinBackend) IsEnabled(cfg Config) (bool, error) {
	plistPath, err := launchAgentPath(cfg)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(plistPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("stat LaunchAgent plist: %w", err)
	}
	return !info.IsDir(), nil
}
