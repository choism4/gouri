//go:build darwin && !ios

package darwin

import "github.com/choism4/gouri/internal/port/wry/wkwebview"

// IsolatedWebviews groups external, HTTP(S)-only child views without the
// application's IPC bridge. Calls must run on the AppKit main thread.
type IsolatedWebviews = wkwebview.IsolatedWebviews

// IsolatedWebviewID identifies one tab in an ephemeral profile.
type IsolatedWebviewID = wkwebview.IsolatedWebviewID

// WebviewPlacement is a child rectangle measured from the parent's top left.
type WebviewPlacement = wkwebview.WebviewPlacement

// AllowedWebAddress reports whether an isolated view accepts the URL.
func AllowedWebAddress(raw string) bool { return wkwebview.AllowedWebAddress(raw) }
