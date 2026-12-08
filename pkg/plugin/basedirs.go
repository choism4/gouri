package plugin

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrCodeUnknownPath mirrors tauri::Error::UnknownPath: the base directory does
// not exist on this platform (or the app identifier is not configured).
const ErrCodeUnknownPath = "ERR_UNKNOWN_PATH"

// baseDirEnv abstracts the process environment so the per-OS resolution
// rules can be tested for every platform from any host.
type baseDirEnv struct {
	goos       string
	home       string
	getenv     func(string) string
	tempDir    func() string
	executable func() (string, error)
	stat       func(string) (os.FileInfo, error)
	// productName selects Tauri's installed Linux resource layout (see defaultResourceDir).
	productName string
}

// join, isAbs and clean apply the target OS's path rules, so the Linux and
// macOS layouts resolve to slash-separated paths even when simulated on a
// Windows host (in production goos is always the host OS).
func (e baseDirEnv) join(elem ...string) string {
	if e.goos == "windows" {
		return filepath.Join(elem...)
	}
	return path.Join(elem...)
}

func (e baseDirEnv) isAbs(p string) bool {
	if e.goos == "windows" {
		return filepath.IsAbs(p)
	}
	return strings.HasPrefix(p, "/")
}

func (e baseDirEnv) clean(p string) string {
	if e.goos == "windows" {
		return filepath.Clean(p)
	}
	return path.Clean(p)
}

func hostBaseDirEnv() baseDirEnv {
	home, _ := os.UserHomeDir()
	return baseDirEnv{
		goos:       runtime.GOOS,
		home:       home,
		getenv:     os.Getenv,
		tempDir:    os.TempDir,
		executable: os.Executable,
		stat:       os.Stat,
	}
}

// TauriBaseDirOption configures NewTauriBaseDirResolver.
type TauriBaseDirOption func(*baseDirEnv)

// WithBaseDirProductName gives the resolver the app's productName, which Tauri's
// resource_dir uses on Linux: a .deb or AppImage installs the executable in <prefix>/bin
// and the resources in <prefix>/lib/<productName>.
func WithBaseDirProductName(name string) TauriBaseDirOption {
	return func(e *baseDirEnv) { e.productName = strings.TrimSpace(name) }
}

// NewTauriBaseDirResolver returns a BaseDirResolver that follows Tauri v2's
// PathResolver (which uses the `dirs` crate) on macOS, Linux and Windows. App
// directories are <base>/<identifier> (app log: ~/Library/Logs/<identifier>
// on macOS, <localData>/<identifier>/logs elsewhere). Without an identifier
// the app directories are unknown instead of falling back to the shared base
// directory, so app data can never land in (or be scoped to) another app's
// directory. resourceDir overrides BaseDirResource when non-empty.
func NewTauriBaseDirResolver(identifier, resourceDir string, opts ...TauriBaseDirOption) BaseDirResolver {
	env := hostBaseDirEnv()
	for _, opt := range opts {
		opt(&env)
	}
	return func(dir BaseDirectory) (string, error) {
		return resolveTauriBaseDir(env, strings.TrimSpace(identifier), resourceDir, dir)
	}
}

func resolveTauriBaseDir(env baseDirEnv, identifier, resourceDir string, dir BaseDirectory) (string, error) {
	unknown := func() (string, error) {
		return "", codedErrf(ErrCodeUnknownPath, "base directory %d is not available on %s", dir, env.goos)
	}
	appDir := func(base BaseDirectory) (string, error) {
		if identifier == "" {
			return "", codedErrf(ErrCodeUnknownPath, "app directory %d requires the app identifier", dir)
		}
		b, err := resolveTauriBaseDir(env, identifier, resourceDir, base)
		if err != nil {
			return "", err
		}
		return env.join(b, identifier), nil
	}
	if env.home == "" && dir != BaseDirTemp && dir != BaseDirResource && dir != BaseDirExecutable {
		return "", codedErrf(ErrCodeUnknownPath, "home directory is unknown")
	}

	switch dir {
	case BaseDirTemp:
		return env.tempDir(), nil
	case BaseDirHome:
		return env.home, nil
	case BaseDirResource:
		if resourceDir != "" {
			return resourceDir, nil
		}
		return defaultResourceDir(env)
	case BaseDirAppConfig:
		return appDir(BaseDirConfig)
	case BaseDirAppData:
		return appDir(BaseDirData)
	case BaseDirAppLocalData:
		return appDir(BaseDirLocalData)
	case BaseDirAppCache:
		return appDir(BaseDirCache)
	case BaseDirAppLog:
		if identifier == "" {
			return "", codedErrf(ErrCodeUnknownPath, "app log directory requires the app identifier")
		}
		if env.goos == "darwin" {
			return env.join(env.home, "Library", "Logs", identifier), nil
		}
		local, err := resolveTauriBaseDir(env, identifier, resourceDir, BaseDirLocalData)
		if err != nil {
			return "", err
		}
		return env.join(local, identifier, "logs"), nil
	}

	switch env.goos {
	case "darwin":
		switch dir {
		case BaseDirAudio:
			return env.join(env.home, "Music"), nil
		case BaseDirCache:
			return env.join(env.home, "Library", "Caches"), nil
		case BaseDirConfig, BaseDirData, BaseDirLocalData:
			return env.join(env.home, "Library", "Application Support"), nil
		case BaseDirDesktop:
			return env.join(env.home, "Desktop"), nil
		case BaseDirDocument:
			return env.join(env.home, "Documents"), nil
		case BaseDirDownload:
			return env.join(env.home, "Downloads"), nil
		case BaseDirFont:
			return env.join(env.home, "Library", "Fonts"), nil
		case BaseDirPicture:
			return env.join(env.home, "Pictures"), nil
		case BaseDirPublic:
			return env.join(env.home, "Public"), nil
		case BaseDirVideo:
			return env.join(env.home, "Movies"), nil
		}
		return unknown()
	case "windows":
		roaming := env.getenv("APPDATA")
		if roaming == "" {
			roaming = env.join(env.home, "AppData", "Roaming")
		}
		local := env.getenv("LOCALAPPDATA")
		if local == "" {
			local = env.join(env.home, "AppData", "Local")
		}
		switch dir {
		case BaseDirAudio:
			return env.join(env.home, "Music"), nil
		case BaseDirCache, BaseDirLocalData:
			return local, nil
		case BaseDirConfig, BaseDirData:
			return roaming, nil
		case BaseDirDesktop:
			return env.join(env.home, "Desktop"), nil
		case BaseDirDocument:
			return env.join(env.home, "Documents"), nil
		case BaseDirDownload:
			return env.join(env.home, "Downloads"), nil
		case BaseDirPicture:
			return env.join(env.home, "Pictures"), nil
		case BaseDirPublic:
			public := env.getenv("PUBLIC")
			if public == "" {
				return unknown()
			}
			return public, nil
		case BaseDirTemplate:
			return env.join(roaming, "Microsoft", "Windows", "Templates"), nil
		case BaseDirVideo:
			return env.join(env.home, "Videos"), nil
		}
		return unknown()
	default: // Linux and other XDG systems
		xdg := func(key, fallback string) string {
			if v := env.getenv(key); env.isAbs(v) {
				return v
			}
			return env.join(env.home, fallback)
		}
		data := xdg("XDG_DATA_HOME", env.join(".local", "share"))
		switch dir {
		case BaseDirCache:
			return xdg("XDG_CACHE_HOME", ".cache"), nil
		case BaseDirConfig:
			return xdg("XDG_CONFIG_HOME", ".config"), nil
		case BaseDirData, BaseDirLocalData:
			return data, nil
		case BaseDirExecutable:
			if v := env.getenv("XDG_BIN_HOME"); env.isAbs(v) {
				return v, nil
			}
			return env.join(env.home, ".local", "bin"), nil
		case BaseDirFont:
			return env.join(data, "fonts"), nil
		case BaseDirRuntime:
			if v := env.getenv("XDG_RUNTIME_DIR"); env.isAbs(v) {
				return v, nil
			}
			return unknown()
		}
		userDirKey := map[BaseDirectory]string{
			BaseDirAudio:    "XDG_MUSIC_DIR",
			BaseDirDesktop:  "XDG_DESKTOP_DIR",
			BaseDirDocument: "XDG_DOCUMENTS_DIR",
			BaseDirDownload: "XDG_DOWNLOAD_DIR",
			BaseDirPicture:  "XDG_PICTURES_DIR",
			BaseDirPublic:   "XDG_PUBLICSHARE_DIR",
			BaseDirTemplate: "XDG_TEMPLATES_DIR",
			BaseDirVideo:    "XDG_VIDEOS_DIR",
		}[dir]
		if userDirKey == "" {
			return unknown()
		}
		if p, ok := xdgUserDir(env, userDirKey); ok {
			return p, nil
		}
		return unknown()
	}
}

// xdgUserDir reads ~/.config/user-dirs.dirs like the dirs crate. Entries that
// point at $HOME itself are treated as unset.
func xdgUserDir(env baseDirEnv, key string) (string, bool) {
	cfg := env.getenv("XDG_CONFIG_HOME")
	if !env.isAbs(cfg) {
		cfg = env.join(env.home, ".config")
	}
	f, err := os.Open(env.join(cfg, "user-dirs.dirs"))
	if err != nil {
		return "", false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch {
		case strings.HasPrefix(v, "$HOME/"):
			v = env.join(env.home, strings.TrimPrefix(v, "$HOME/"))
		case v == "$HOME":
			return "", false
		case !env.isAbs(v):
			return "", false
		}
		if env.clean(v) == env.clean(env.home) {
			return "", false
		}
		return v, true
	}
	return "", false
}

func defaultResourceDir(env baseDirEnv) (string, error) {
	exe, err := env.executable()
	if err != nil {
		return "", codedErrf(ErrCodeUnknownPath, "resolve executable: %v", err)
	}
	binDir := filepath.Dir(exe)
	if env.goos == "linux" && env.productName != "" {
		// Tauri's resource_dir on Linux: a .deb installs the executable in /usr/bin and the
		// resources in /usr/lib/<productName>, and an AppImage mirrors that under $APPDIR.
		// Without that directory (the portable folder, gouri dev) resources sit next to the
		// executable.
		stat := env.stat
		if stat == nil {
			stat = os.Stat
		}
		installed := filepath.Join(binDir, "..", "lib", env.productName)
		if info, err := stat(installed); err == nil && info.IsDir() {
			return filepath.Clean(installed), nil
		}
	}
	if env.goos == "darwin" && filepath.Base(binDir) == "MacOS" {
		return filepath.Join(filepath.Dir(binDir), "Resources"), nil
	}
	return binDir, nil
}
