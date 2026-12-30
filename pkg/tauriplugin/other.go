//go:build !((darwin && !ios) || windows || (linux && !android))

package tauriplugin

import (
	"context"
	"errors"
)

var errSystem = errors.New("tauriplugin: this system does not have the plugin")

// Autostart does nothing on this system.
func Autostart(...AutostartOption) Plugin { return Plugin{Name: "autostart"} }

// Biometric does nothing on this system.
func Biometric() Plugin { return Plugin{Name: "biometric"} }

// CLI does nothing on this system.
func CLI() Plugin { return Plugin{Name: "cli"} }

// ClipboardManager does nothing on this system.
func ClipboardManager() Plugin { return Plugin{Name: "clipboard-manager"} }

// DeepLink does nothing on this system.
func DeepLink() Plugin { return Plugin{Name: "deep-link"} }

// Dialog does nothing on this system.
func Dialog() Plugin { return Plugin{Name: "dialog"} }

// FS does nothing on this system.
func FS() Plugin                     { return Plugin{Name: "fs"} }
func FSWithOptions(FSOptions) Plugin { return FS() }

// Geolocation does nothing on this system.
func Geolocation() Plugin { return Plugin{Name: "geolocation"} }

// Haptics does nothing on this system.
func Haptics() Plugin { return Plugin{Name: "haptics"} }

// GlobalShortcut does nothing on this system.
func GlobalShortcut(...GlobalShortcutOption) Plugin { return Plugin{Name: "global-shortcut"} }

// HTTP does nothing on this system.
func HTTP(...HTTPOption) Plugin { return Plugin{Name: "http"} }

// Localhost does nothing on this system.
func Localhost(uint16, ...LocalhostOption) Plugin { return Plugin{Name: "localhost"} }

// Log does nothing on this system.
func Log(...LogOption) Plugin { return Plugin{Name: "log"} }

// Notification does nothing on this system.
func Notification() Plugin { return Plugin{Name: "notification"} }

// Opener does nothing on this system.
func Opener(...OpenerOption) Plugin { return Plugin{Name: "opener"} }

// OS does nothing on this system.
func OS() Plugin { return Plugin{Name: "os"} }

func OSPlatform() string      { return "" }
func OSType() OperatingSystem { return "" }
func OSFamily() string        { return "" }
func OSArch() string          { return "" }
func OSVersion() string       { return "" }
func OSExeExtension() string  { return "" }
func OSLocale() *string       { return nil }
func OSHostname() string      { return "" }

// PersistedScope does nothing on this system.
func PersistedScope(...PersistedScopeOption) Plugin { return Plugin{Name: "persisted-scope"} }

// Positioner does nothing on this system.
func Positioner() Plugin { return Plugin{Name: "positioner"} }

// PositionerWithoutTray does nothing on this system.
func PositionerWithoutTray() Plugin { return Positioner() }

// Process does nothing on this system.
func Process() Plugin { return Plugin{Name: "process"} }

// Shell does nothing on this system.
func Shell() Plugin { return Plugin{Name: "shell"} }

// SingleInstance does nothing on this system.
func SingleInstance(func(args []string, cwd string), ...SingleInstanceOption) Plugin {
	return Plugin{Name: "single-instance"}
}

// SingleInstanceWithApp does nothing on this system.
func SingleInstanceWithApp(func(Manager, []string, string), ...SingleInstanceOption) Plugin {
	return Plugin{Name: "single-instance"}
}

// SQLDriver is a placeholder on this system.
type SQLDriver struct{}

// SQLite selects the embedded driver on desktop systems.
func SQLite() SQLDriver { return SQLDriver{} }

// SQL does nothing on this system.
func SQL(...SQLOption) Plugin { return Plugin{Name: "sql"} }

// StoreWithCodecs does nothing on this system.
func StoreWithCodecs(StoreCodecs) Plugin { return Store() }

// Store does nothing on this system.
func Store() Plugin { return Plugin{Name: "store"} }

// Updater does nothing on this system.
func Updater(...UpdaterOption) Plugin { return Plugin{Name: "updater"} }

// Upload does nothing on this system.
func Upload() Plugin { return Plugin{Name: "upload"} }

// WebSocket does nothing on this system.
func WebSocket(...WebSocketOption) Plugin { return Plugin{Name: "websocket"} }

// WindowState does nothing on this system.
func WindowState(...WindowStateOption) Plugin { return Plugin{Name: "window-state"} }

// FSScope is an error on this system.
func FSScope(Manager) (FileScope, error) { return nil, errSystem }

// AssetProtocolScope is an error on this system.
func AssetProtocolScope(Manager) (FileScope, error) { return nil, errSystem }

// CommandLine is an error on this system.
func CommandLine(Manager) (Arguments, error) { return Arguments{}, errSystem }

// ParseCommandLine is an error on this system.
func ParseCommandLine(Manager, []string) (Arguments, error) { return Arguments{}, errSystem }

// SetAutostart is an error on this system.
func SetAutostart(Manager, bool) error { return errSystem }

// AutostartEnabled is an error on this system.
func AutostartEnabled(Manager) (bool, error) { return false, errSystem }

// ListenOpenURLs is an error on this system.
func ListenOpenURLs(Manager, func(OpenURLEvent)) (uint32, error) { return 0, errSystem }

// OpenedURLs is an error on this system.
func OpenedURLs(Manager) ([]string, error) { return nil, errSystem }

// OnOpenURLs is an error on this system.
func OnOpenURLs(Manager, func([]string)) error { return errSystem }

// RegisterScheme is an error on this system.
func RegisterScheme(Manager, string) error { return errSystem }

// RegisterSchemes is an error on this system.
func RegisterSchemes(Manager) error { return errSystem }

// UnregisterScheme is an error on this system.
func UnregisterScheme(Manager, string) error { return errSystem }

// SchemeRegistered is an error on this system.
func SchemeRegistered(Manager, string) (bool, error) { return false, errSystem }

// OpenSQL is an error on this system.
func OpenSQL(Manager, string) (SQLDatabase, error) { return nil, errSystem }

// SQLErrorCode is 0 on this system.
func SQLErrorCode(error) int { return 0 }

// SaveWindowState is an error on this system.
func SaveWindowState(Manager, StateFlags) error { return errSystem }

// RestoreWindowState is an error on this system.
func RestoreWindowState(Manager, string, StateFlags) error { return errSystem }

// WindowStateFilename is an error on this system.
func WindowStateFilename(Manager) (string, error) { return "", errSystem }

// GetStore is an error on this system.
func GetStore(Manager, string) (StoreFile, error) { return nil, errSystem }

// OpenStore is an error on this system.
func OpenStore(Manager, string, ...StoreOption) (StoreFile, error) { return nil, errSystem }

// RegisterShortcut is an error on this system.
func RegisterShortcut(Manager, string, func(pressed bool)) error { return errSystem }

// RegisterShortcutEvents is an error on this system.
func RegisterShortcutEvents(Manager, []string, ShortcutHandler) error { return errSystem }

// RegisterShortcuts is an error on this system.
func RegisterShortcuts(Manager, []string, func(string, bool)) error { return errSystem }

// UnregisterShortcuts is an error on this system.
func UnregisterShortcuts(Manager, []string) error { return errSystem }

// UnregisterAllShortcuts is an error on this system.
func UnregisterAllShortcuts(Manager) error { return errSystem }

// IsShortcutRegistered is an error on this system.
func IsShortcutRegistered(Manager, string) (bool, error) { return false, errSystem }

// UnregisterShortcut is an error on this system.
func UnregisterShortcut(Manager, string) error { return errSystem }

// TrayIconEvent has no native events on this platform.
type TrayIconEvent = any

// OnTrayEvent requires the desktop positioner plugin.
func OnTrayEvent(Manager, TrayIconEvent) error { return errSystem }

// TrayIconAt is an error on this system.
func TrayIconAt(_ Manager, _, _, _, _ float64) error { return errSystem }

// MoveWindow is an error on this system.
func MoveWindow(Manager, string, Position) error { return errSystem }

// MoveWindowConstrained is an error on this system.
func MoveWindowConstrained(Manager, string, Position) error { return errSystem }

// CheckUpdate is an error on this system.
func CheckUpdate(context.Context, Manager, ...UpdaterOption) (*Update, error) { return nil, errSystem }

// RestoreUpdate is an error on this system.
func RestoreUpdate(Manager, []byte, ...UpdaterOption) (*Update, error) { return nil, errSystem }

// UpdatePlatform is empty on this system.
func UpdatePlatform() string { return "" }
