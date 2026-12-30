//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"runtime"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

// PackageInfo contains the display name, version and Cargo package
// metadata used by the running app.
type PackageInfo = tauriutils.PackageInfo

// BaseDirectory uses the same discriminants as @tauri-apps/api/path.
type BaseDirectory = path.BaseDirectory

const (
	BaseDirectoryAudio        = path.BaseDirectoryAudio
	BaseDirectoryCache        = path.BaseDirectoryCache
	BaseDirectoryConfig       = path.BaseDirectoryConfig
	BaseDirectoryData         = path.BaseDirectoryData
	BaseDirectoryLocalData    = path.BaseDirectoryLocalData
	BaseDirectoryDocument     = path.BaseDirectoryDocument
	BaseDirectoryDownload     = path.BaseDirectoryDownload
	BaseDirectoryPicture      = path.BaseDirectoryPicture
	BaseDirectoryPublic       = path.BaseDirectoryPublic
	BaseDirectoryVideo        = path.BaseDirectoryVideo
	BaseDirectoryResource     = path.BaseDirectoryResource
	BaseDirectoryTemp         = path.BaseDirectoryTemp
	BaseDirectoryAppConfig    = path.BaseDirectoryAppConfig
	BaseDirectoryAppData      = path.BaseDirectoryAppData
	BaseDirectoryAppLocalData = path.BaseDirectoryAppLocalData
	BaseDirectoryAppCache     = path.BaseDirectoryAppCache
	BaseDirectoryAppLog       = path.BaseDirectoryAppLog
	BaseDirectoryDesktop      = path.BaseDirectoryDesktop
	BaseDirectoryExecutable   = path.BaseDirectoryExecutable
	BaseDirectoryFont         = path.BaseDirectoryFont
	BaseDirectoryHome         = path.BaseDirectoryHome
	BaseDirectoryRuntime      = path.BaseDirectoryRuntime
	BaseDirectoryTemplate     = path.BaseDirectoryTemplate
)

// JoinPath joins paths like Rust PathBuf::push. An absolute component
// can replace the base. This does not clean the result or check access.
func JoinPath(base string, parts ...string) string {
	system := rustpath.Unix
	if runtime.GOOS == "windows" {
		system = rustpath.Windows
	}
	for _, part := range parts {
		system.Push(&base, part)
	}
	return base
}

// PathResolver provides the path methods of tauri::Manager::path.
// Use the application's resolver for app-specific overrides and bundled
// resources. A platform can return an error for an unavailable directory.
type PathResolver interface {
	Resolve(p string, base BaseDirectory) (string, error)
	Parse(p string) (string, error)
	FileName(p string) (string, bool)
	ResolveExternalBin(name string) (string, error)
	AudioDir() (string, error)
	CacheDir() (string, error)
	ConfigDir() (string, error)
	DataDir() (string, error)
	LocalDataDir() (string, error)
	DocumentDir() (string, error)
	DownloadDir() (string, error)
	PictureDir() (string, error)
	PublicDir() (string, error)
	VideoDir() (string, error)
	ResourceDir() (string, error)
	TempDir() (string, error)
	AppConfigDir() (string, error)
	AppDataDir() (string, error)
	AppLocalDataDir() (string, error)
	AppCacheDir() (string, error)
	AppLogDir() (string, error)
	DesktopDir() (string, error)
	ExecutableDir() (string, error)
	FontDir() (string, error)
	HomeDir() (string, error)
	RuntimeDir() (string, error)
	TemplateDir() (string, error)
}

// PathFor resolves paths from the same configuration and environment as
// the native path plugin. A window, webview or app may be used as source.
func PathFor(source any) (PathResolver, error) {
	m := desktopManager(source)
	if m == nil || m.AppHandle() == nil {
		return nil, errors.New("path: missing desktop application")
	}
	return m.AppHandle().Path(), nil
}

func (a appHandle) Path() PathResolver { return a.AppHandle.Path() }

func (a appHandle) PackageInfo() PackageInfo { return *a.AppHandle.PackageInfo() }

func (a appHandle) Config() (tauricmd.Config, error) { return tauricmd.ConfigFromHandle(a) }
