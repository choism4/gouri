package plugin

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strings"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// OSPluginName is the identifier of the built-in OS metadata plugin.
	OSPluginName = "os"
	// CmdOSPlatform returns the Tauri-compatible platform identifier (e.g. "macos", "linux", "windows").
	CmdOSPlatform = "plugin:os|platform"
	// CmdOSType returns the Tauri-compatible OS type ("macos", "linux", "windows", "ios", "android").
	CmdOSType = "plugin:os|os_type"
	// CmdOSFamily returns the OS family ("unix" or "windows").
	CmdOSFamily = "plugin:os|family"
	// CmdOSArch returns the Rust/Tauri-compatible CPU architecture (e.g. "aarch64", "x86_64").
	CmdOSArch = "plugin:os|arch"
	// CmdOSVersion returns the operating system version string.
	CmdOSVersion = "plugin:os|version"
	// CmdOSEOL returns the platform end-of-line sequence ("\n" or "\r\n").
	CmdOSEOL = "plugin:os|eol"
	// CmdOSExeExtension returns the executable suffix ("" on Unix, "exe" on Windows).
	CmdOSExeExtension = "plugin:os|exe_extension"
	// CmdOSLocale returns the BCP-47 system locale tag, or null if unavailable.
	CmdOSLocale = "plugin:os|locale"
	// CmdOSHostname returns the operating system hostname, or null if unavailable.
	CmdOSHostname = "plugin:os|hostname"
)

// OSInternals matches Tauri v2's window.__TAURI_OS_PLUGIN_INTERNALS__ schema.
type OSInternals struct {
	EOL          string `json:"eol"`
	OSType       string `json:"os_type"`
	Platform     string `json:"platform"`
	Family       string `json:"family"`
	Version      string `json:"version"`
	Arch         string `json:"arch"`
	ExeExtension string `json:"exe_extension"`
}

// OSInfo returns Tauri v2-compatible operating system metadata for the current host.
func OSInfo() OSInternals {
	plat := tauriPlatform(runtime.GOOS)
	osType := tauriOSType(runtime.GOOS)
	family := "unix"
	eol := "\n"
	exeExt := ""
	if runtime.GOOS == "windows" {
		family = "windows"
		eol = "\r\n"
		exeExt = "exe"
	}
	return OSInternals{
		EOL:          eol,
		OSType:       osType,
		Platform:     plat,
		Family:       family,
		Version:      detectOSVersion(),
		Arch:         tauriArch(runtime.GOARCH),
		ExeExtension: exeExt,
	}
}

// OSInitScript returns a JavaScript snippet that populates window.__TAURI_OS_PLUGIN_INTERNALS__
// for synchronous @tauri-apps/plugin-os getters (platform(), arch(), version(), eol(), etc.).
func OSInitScript() string {
	b, err := json.Marshal(OSInfo())
	if err != nil {
		return ""
	}
	return "window.__TAURI_OS_PLUGIN_INTERNALS__ = " + string(b) + ";"
}

func tauriPlatform(goos string) string {
	switch goos {
	case "darwin":
		return "macos"
	default:
		return goos
	}
}

func tauriOSType(goos string) string {
	switch goos {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	case "ios":
		return "ios"
	case "android":
		return "android"
	default:
		return "linux"
	}
}

func tauriArch(goarch string) string {
	switch goarch {
	case "arm64":
		return "aarch64"
	case "amd64":
		return "x86_64"
	case "386":
		return "x86"
	default:
		return goarch
	}
}

func detectLocale() any {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		raw := strings.TrimSpace(os.Getenv(key))
		if raw == "" || raw == "C" || raw == "POSIX" {
			continue
		}
		if idx := strings.IndexAny(raw, ".@"); idx > 0 {
			raw = raw[:idx]
		}
		raw = strings.ReplaceAll(raw, "_", "-")
		if raw != "" {
			return raw
		}
	}
	return nil
}

// OSPlugin exposes @tauri-apps/plugin-os commands over Gouri IPC.
type OSPlugin struct {
	info OSInternals
}

// NewOSPlugin creates an OSPlugin initialized with host OS metadata.
func NewOSPlugin() *OSPlugin {
	return &OSPlugin{info: OSInfo()}
}

// Name returns the plugin identifier ("os").
func (p *OSPlugin) Name() string {
	return OSPluginName
}

// Register binds all plugin:os|* commands onto app.
func (p *OSPlugin) Register(app core.App) error {
	if app == nil {
		return codedErr(ErrCodeInvalidArgs, "app must not be nil")
	}
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:os|* commands onto r.
func (p *OSPlugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return codedErr(ErrCodeInvalidArgs, "router must not be nil")
	}
	return p.registerOn(r)
}

func (p *OSPlugin) registerOn(b CommandBinder) error {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdOSPlatform, func(context.Context, json.RawMessage) (any, error) {
		return p.info.Platform, nil
	})
	b.Bind(CmdOSType, func(context.Context, json.RawMessage) (any, error) {
		return p.info.OSType, nil
	})
	b.Bind(CmdOSFamily, func(context.Context, json.RawMessage) (any, error) {
		return p.info.Family, nil
	})
	b.Bind(CmdOSArch, func(context.Context, json.RawMessage) (any, error) {
		return p.info.Arch, nil
	})
	b.Bind(CmdOSVersion, func(context.Context, json.RawMessage) (any, error) {
		return p.info.Version, nil
	})
	b.Bind(CmdOSEOL, func(context.Context, json.RawMessage) (any, error) {
		return p.info.EOL, nil
	})
	b.Bind(CmdOSExeExtension, func(context.Context, json.RawMessage) (any, error) {
		return p.info.ExeExtension, nil
	})
	b.Bind(CmdOSLocale, func(context.Context, json.RawMessage) (any, error) {
		return detectLocale(), nil
	})
	b.Bind(CmdOSHostname, func(context.Context, json.RawMessage) (any, error) {
		h, err := os.Hostname()
		if err != nil || strings.TrimSpace(h) == "" {
			return nil, nil
		}
		return h, nil
	})
	return nil
}
