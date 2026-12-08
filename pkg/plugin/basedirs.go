package plugin

import (
	"bufio"
	"os"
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
}

func hostBaseDirEnv() baseDirEnv {
	home, _ := os.UserHomeDir()
	return baseDirEnv{
		goos:       runtime.GOOS,
		home:       home,
		getenv:     os.Getenv,
		tempDir:    os.TempDir,
		executable: os.Executable,
	}
}

// NewTauriBaseDirResolver returns a BaseDirResolver that follows Tauri v2's
// PathResolver (which uses the `dirs` crate) on macOS, Linux and Windows. App
// directories are <base>/<identifier> (app log: ~/Library/Logs/<identifier>
// on macOS, <localData>/<identifier>/logs elsewhere). Without an identifier
// the app directories are unknown instead of falling back to the shared base
// directory, so app data can never land in (or be scoped to) another app's
// directory. resourceDir overrides BaseDirResource when non-empty.
func NewTauriBaseDirResolver(identifier, resourceDir string) BaseDirResolver {
	env := hostBaseDirEnv()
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
		return filepath.Join(b, identifier), nil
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
			return filepath.Join(env.home, "Library", "Logs", identifier), nil
		}
		local, err := resolveTauriBaseDir(env, identifier, resourceDir, BaseDirLocalData)
		if err != nil {
			return "", err
		}
		return filepath.Join(local, identifier, "logs"), nil
	}

	switch env.goos {
	case "darwin":
		switch dir {
		case BaseDirAudio:
			return filepath.Join(env.home, "Music"), nil
		case BaseDirCache:
			return filepath.Join(env.home, "Library", "Caches"), nil
		case BaseDirConfig, BaseDirData, BaseDirLocalData:
			return filepath.Join(env.home, "Library", "Application Support"), nil
		case BaseDirDesktop:
			return filepath.Join(env.home, "Desktop"), nil
		case BaseDirDocument:
			return filepath.Join(env.home, "Documents"), nil
		case BaseDirDownload:
			return filepath.Join(env.home, "Downloads"), nil
		case BaseDirFont:
			return filepath.Join(env.home, "Library", "Fonts"), nil
		case BaseDirPicture:
			return filepath.Join(env.home, "Pictures"), nil
		case BaseDirPublic:
			return filepath.Join(env.home, "Public"), nil
		case BaseDirVideo:
			return filepath.Join(env.home, "Movies"), nil
		}
		return unknown()
	case "windows":
		roaming := env.getenv("APPDATA")
		if roaming == "" {
			roaming = filepath.Join(env.home, "AppData", "Roaming")
		}
		local := env.getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(env.home, "AppData", "Local")
		}
		switch dir {
		case BaseDirAudio:
			return filepath.Join(env.home, "Music"), nil
		case BaseDirCache, BaseDirLocalData:
			return local, nil
		case BaseDirConfig, BaseDirData:
			return roaming, nil
		case BaseDirDesktop:
			return filepath.Join(env.home, "Desktop"), nil
		case BaseDirDocument:
			return filepath.Join(env.home, "Documents"), nil
		case BaseDirDownload:
			return filepath.Join(env.home, "Downloads"), nil
		case BaseDirPicture:
			return filepath.Join(env.home, "Pictures"), nil
		case BaseDirPublic:
			public := env.getenv("PUBLIC")
			if public == "" {
				return unknown()
			}
			return public, nil
		case BaseDirTemplate:
			return filepath.Join(roaming, "Microsoft", "Windows", "Templates"), nil
		case BaseDirVideo:
			return filepath.Join(env.home, "Videos"), nil
		}
		return unknown()
	default: // Linux and other XDG systems
		xdg := func(key, fallback string) string {
			if v := env.getenv(key); filepath.IsAbs(v) {
				return v
			}
			return filepath.Join(env.home, fallback)
		}
		data := xdg("XDG_DATA_HOME", filepath.Join(".local", "share"))
		switch dir {
		case BaseDirCache:
			return xdg("XDG_CACHE_HOME", ".cache"), nil
		case BaseDirConfig:
			return xdg("XDG_CONFIG_HOME", ".config"), nil
		case BaseDirData, BaseDirLocalData:
			return data, nil
		case BaseDirExecutable:
			if v := env.getenv("XDG_BIN_HOME"); filepath.IsAbs(v) {
				return v, nil
			}
			return filepath.Join(env.home, ".local", "bin"), nil
		case BaseDirFont:
			return filepath.Join(data, "fonts"), nil
		case BaseDirRuntime:
			if v := env.getenv("XDG_RUNTIME_DIR"); filepath.IsAbs(v) {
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
	if !filepath.IsAbs(cfg) {
		cfg = filepath.Join(env.home, ".config")
	}
	f, err := os.Open(filepath.Join(cfg, "user-dirs.dirs"))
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
			v = filepath.Join(env.home, strings.TrimPrefix(v, "$HOME/"))
		case v == "$HOME":
			return "", false
		case !filepath.IsAbs(v):
			return "", false
		}
		if filepath.Clean(v) == filepath.Clean(env.home) {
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
	if env.goos == "darwin" && filepath.Base(binDir) == "MacOS" {
		return filepath.Join(filepath.Dir(binDir), "Resources"), nil
	}
	return binDir, nil
}
