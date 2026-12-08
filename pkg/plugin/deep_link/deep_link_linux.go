//go:build !darwin && !windows

package deep_link

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type linuxBackend struct{}

func defaultBackend() Backend {
	return &linuxBackend{}
}

func desktopHandlerFile(scheme string, cfg RegistrationConfig) (dir string, fileName string, err error) {
	dir = cfg.ApplicationsDir
	if dir == "" {
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			dir = filepath.Join(xdg, "applications")
		} else {
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				return "", "", fmt.Errorf("resolve home directory: %w", homeErr)
			}
			dir = filepath.Join(home, ".local", "share", "applications")
		}
	}
	id := strings.TrimSpace(cfg.Identifier)
	if id == "" {
		id = "gouri-app"
	}
	return dir, fmt.Sprintf("%s-%s-handler.desktop", id, scheme), nil
}

func (b *linuxBackend) Register(scheme string, cfg RegistrationConfig) error {
	dir, fileName, err := desktopHandlerFile(scheme, cfg)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create applications dir: %w", err)
	}
	fullPath := filepath.Join(dir, fileName)
	content := RenderLinuxDesktopHandler(scheme, cfg)
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write desktop handler %s: %w", fullPath, err)
	}
	if cfg.ApplicationsDir == "" {
		if xdgMime, lookErr := exec.LookPath("xdg-mime"); lookErr == nil {
			_ = exec.Command(xdgMime, "default", fileName, "x-scheme-handler/"+scheme).Run()
		}
	}
	return nil
}

func (b *linuxBackend) IsRegistered(scheme string, cfg RegistrationConfig) (bool, error) {
	dir, fileName, err := desktopHandlerFile(scheme, cfg)
	if err != nil {
		return false, err
	}
	if cfg.ApplicationsDir == "" {
		if xdgMime, lookErr := exec.LookPath("xdg-mime"); lookErr == nil {
			if out, runErr := exec.Command(xdgMime, "query", "default", "x-scheme-handler/"+scheme).Output(); runErr == nil {
				if strings.TrimSpace(string(out)) == fileName {
					return true, nil
				}
			}
		}
	}
	info, statErr := os.Stat(filepath.Join(dir, fileName))
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return false, nil
		}
		return false, statErr
	}
	return !info.IsDir(), nil
}
