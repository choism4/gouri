package windows

import "github.com/choism4/gouri/internal/windialog"

// OpenFileDialog, SaveFileDialog, AskDialog and the others show dialogs of Win32 on a thread of their own. They need
// no application.
func OpenFileDialog(ownerHWND uintptr, opts OpenDialogOptions) ([]string, bool, error) {
	return windialog.OpenFileDialog(ownerHWND, opts)
}

// OpenFolderDialog asks for directories.
func OpenFolderDialog(ownerHWND uintptr, opts OpenDialogOptions) ([]string, bool, error) {
	return windialog.OpenFolderDialog(ownerHWND, opts)
}

// SaveFileDialog asks where to save a file.
func SaveFileDialog(ownerHWND uintptr, opts SaveDialogOptions) (string, bool, error) {
	return windialog.SaveFileDialog(ownerHWND, opts)
}

// AskDialog has the buttons OK and Cancel.
func AskDialog(ownerHWND uintptr, opts AskDialogOptions) (bool, error) {
	return windialog.AskDialog(ownerHWND, opts)
}

// MessageDialog has the button OK.
func MessageDialog(ownerHWND uintptr, opts MessageDialogOptions) error {
	return windialog.MessageDialog(ownerHWND, opts)
}

// MessageDialogWithButtons has the buttons of the system that fit the number of labels, and returns the label.
func MessageDialogWithButtons(ownerHWND uintptr, opts MessageDialogOptions, labels []string) (string, error) {
	return windialog.MessageDialogWithButtons(ownerHWND, opts, labels)
}

// DialogOwnerWindow is the window of this process in the foreground, or 0.
func DialogOwnerWindow() uintptr { return windialog.DialogOwnerWindow() }
