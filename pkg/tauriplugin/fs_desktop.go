//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import fs "github.com/choism4/gouri/internal/port/tauripluginfs"

// FileSystem and FSOpenOptions are the desktop Fs and OpenOptions APIs.
type FileSystem = fs.FileSystem
type FSOpenOptions = fs.OpenOptions

// FSFor corresponds to FsExt::fs. Like the original backend, these
// methods have native file access. Validate paths supplied by the webview.
// The plugin's frontend commands still check capabilities and file scopes.
func FSFor(app Manager) (*FileSystem, error) {
	files, _, err := find[*fs.FileSystem](app, "fs")
	return files, err
}

// NewFSOpenOptions starts with all flags disabled.
func NewFSOpenOptions() *FSOpenOptions { return fs.NewOpenOptions() }
