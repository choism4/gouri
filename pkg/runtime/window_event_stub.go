//go:build (!darwin || ios) && !windows && (!linux || android)

package runtime

// PermissionRequestHandler is available on the desktop.
type PermissionRequestHandler struct{}

// ChannelInterceptor is available on the desktop.
type ChannelInterceptor struct{}

// DesktopStartup applies only to desktop webviews.
type DesktopStartup struct{}

// AssetOptions applies only to desktop webviews.
type AssetOptions struct{}

// AppMetadata is available on the desktop.
type AppMetadata struct{}

// Webview and WebviewEvent keep callback signatures portable. Desktop
// applications receive native handles from the desktop runtime.
type Webview interface{ desktopWebview() }
type WebviewEvent interface{ webviewEvent() }

// StateRegistration keeps AppOptions portable outside desktop builds.
type StateRegistration struct{}

// AsyncURIHandler is available on the desktop.
type AsyncURIHandler struct{}

// RunEventHandler is available on the desktop.
type RunEventHandler struct{}

// WindowEvent lets AppOptions remain portable. Only desktop systems have
// concrete window events and a dispatcher that creates them.
type WindowEvent interface{ windowEvent() }

// TrayIconEvent keeps AppOptions portable across desktop and mobile builds.
type TrayIconEvent interface{ trayIconEvent() }
