//go:build !darwin && !windows

package deep_link

import (
	"bytes"
	"errors"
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
	if cfg.ApplicationsDir != "" {
		// An explicit directory is a sandbox (tests, portable installs): the
		// user's default-handler table is left alone.
		return nil
	}
	if err := updateDesktopDatabase(dir); err != nil {
		return err
	}
	xdgMime, err := exec.LookPath("xdg-mime")
	if err != nil {
		return fmt.Errorf("register x-scheme-handler/%s: xdg-mime is required: %w", scheme, err)
	}
	if out, err := exec.Command(xdgMime, "default", fileName, "x-scheme-handler/"+scheme).CombinedOutput(); err != nil {
		return fmt.Errorf("xdg-mime default %s x-scheme-handler/%s: %v (%s)", fileName, scheme, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// updateDesktopDatabase refreshes the MIME cache of dir like upstream: a
// missing tool is skipped (not every desktop ships it), a failing one is an
// error.
func updateDesktopDatabase(dir string) error {
	bin, err := exec.LookPath("update-desktop-database")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("update-desktop-database: %w", err)
	}
	if out, err := exec.Command(bin, dir).CombinedOutput(); err != nil {
		return fmt.Errorf("update-desktop-database %s: %v (%s)", dir, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (b *linuxBackend) IsRegistered(scheme string, cfg RegistrationConfig) (bool, error) {
	dir, fileName, err := desktopHandlerFile(scheme, cfg)
	if err != nil {
		return false, err
	}
	if cfg.ApplicationsDir == "" {
		return queryDefaultHandler(scheme, fileName)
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

// queryDefaultHandler reports whether fileName is the default handler for the
// scheme. xdg-mime exits 4 when no default is set.
func queryDefaultHandler(scheme, fileName string) (bool, error) {
	xdgMime, err := exec.LookPath("xdg-mime")
	if err != nil {
		return false, fmt.Errorf("query x-scheme-handler/%s: xdg-mime is required: %w", scheme, err)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(xdgMime, "query", "default", "x-scheme-handler/"+scheme)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 4 {
			return false, nil
		}
		return false, fmt.Errorf("xdg-mime query default x-scheme-handler/%s: %v (%s)", scheme, err, strings.TrimSpace(stderr.String()))
	}
	first, _, _ := strings.Cut(stdout.String(), "\n")
	return strings.TrimSpace(first) == fileName, nil
}
