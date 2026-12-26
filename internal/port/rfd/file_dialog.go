// SPDX-License-Identifier: MIT
//
// Translated from rfd 0.17.2, src/file_dialog.rs. Files are paths: FileHandle adds nothing on a desktop.

package rfd

// Filter is file_dialog::Filter.
type Filter struct {
	Name       string
	Extensions []string
}

// AsyncFileDialog is file_dialog::AsyncFileDialog with the FileDialog inside it.
type AsyncFileDialog struct {
	filters              []Filter
	gtkAllFiles          bool
	startingDirectory    *string
	fileName             *string
	title                *string
	parent               *RawWindowHandle
	canCreateDirectories *bool
	blocking             bool
}

// Gouri's public dialogs take "*" to mean every file on GTK, including
// files without an extension. The Tauri plugin uses rfd's "*.*".
func NewAsyncFileDialog(gtkAllFiles bool) AsyncFileDialog {
	return AsyncFileDialog{gtkAllFiles: gtkAllFiles}
}

// AddFilter adds a group of extensions, without their dots.
func (d AsyncFileDialog) AddFilter(name string, extensions []string) AsyncFileDialog {
	d.filters = append(d.filters[:len(d.filters):len(d.filters)], Filter{name, append([]string(nil), extensions...)})
	return d
}

// SetDirectory sets where the dialog starts. An empty path removes it.
func (d AsyncFileDialog) SetDirectory(path string) AsyncFileDialog {
	d.startingDirectory = nil
	if path != "" {
		d.startingDirectory = &path
	}
	return d
}

func (d AsyncFileDialog) SetFileName(name string) AsyncFileDialog {
	d.fileName = &name
	return d
}

func (d AsyncFileDialog) SetTitle(title string) AsyncFileDialog {
	d.title = &title
	return d
}

func (d AsyncFileDialog) SetParent(parent RawWindowHandle) AsyncFileDialog {
	d.parent = &parent
	return d
}

// SetCanCreateDirectories only matters on macOS.
func (d AsyncFileDialog) SetCanCreateDirectories(can bool) AsyncFileDialog {
	d.canCreateDirectories = &can
	return d
}

// Blocking is that of AsyncMessageDialog.
func (d AsyncFileDialog) Blocking(blocking bool) AsyncFileDialog {
	d.blocking = blocking
	return d
}

// PickFile and the four below show the dialog and answer with nothing if it was cancelled. On macOS and Linux
// call them on the main thread.
func (d AsyncFileDialog) PickFile() DialogFutureType[*string] { return pickFileAsync(d) }

func (d AsyncFileDialog) PickFiles() DialogFutureType[[]string] { return pickFilesAsync(d) }

func (d AsyncFileDialog) PickFolder() DialogFutureType[*string] { return pickFolderAsync(d) }

func (d AsyncFileDialog) PickFolders() DialogFutureType[[]string] { return pickFoldersAsync(d) }

func (d AsyncFileDialog) SaveFile() DialogFutureType[*string] { return saveFileAsync(d) }
