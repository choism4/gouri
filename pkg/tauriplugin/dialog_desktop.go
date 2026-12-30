//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"github.com/choism4/gouri/internal/port/rfd"
	dialog "github.com/choism4/gouri/internal/port/tauriplugindialog"
)

// DialogFor is DialogExt::dialog. Register Dialog() on the application.
// Message and File return builders. Use callbacks from the main thread
// and call the Blocking methods only from workers such as async commands.
// Backend file pickers return the chosen paths without granting webview
// access. A canceled file picker returns nil.
func DialogFor(app Manager) (*DialogService, error) {
	d, _, err := find[*dialog.Dialog](app, "dialog")
	return d, err
}

type (
	DialogService        = dialog.Dialog
	PickerMode           = dialog.PickerMode
	FileAccessMode       = dialog.FileAccessMode
	DialogParent         = dialog.DialogParent
	MessageDialogBuilder = dialog.MessageDialogBuilder
	FileDialogBuilder    = dialog.FileDialogBuilder
	MessageDialogKind    = dialog.MessageDialogKind
	MessageDialogButtons = dialog.MessageDialogButtons
	MessageDialogResult  = dialog.MessageDialogResult
	DialogButtonsKind    = rfd.ButtonsKind
	DialogResultKind     = rfd.ResultKind
)

const (
	DialogInfo    MessageDialogKind = MessageDialogKind(rfd.Info)
	DialogWarning MessageDialogKind = MessageDialogKind(rfd.Warning)
	DialogError   MessageDialogKind = MessageDialogKind(rfd.Error)

	DialogOK                = rfd.Ok
	DialogOKCancel          = rfd.OkCancel
	DialogYesNo             = rfd.YesNo
	DialogYesNoCancel       = rfd.YesNoCancel
	DialogOKCustom          = rfd.OkCustom
	DialogOKCancelCustom    = rfd.OkCancelCustom
	DialogYesNoCancelCustom = rfd.YesNoCancelCustom

	DialogResultOK     = rfd.ResultOk
	DialogResultYes    = rfd.ResultYes
	DialogResultNo     = rfd.ResultNo
	DialogResultCancel = rfd.ResultCancel
	DialogResultCustom = rfd.ResultCustom
)

func ButtonOKCustom(ok string) MessageDialogButtons {
	return MessageDialogButtons(rfd.ButtonOkCustom(ok))
}
func ButtonOKCancelCustom(ok, cancel string) MessageDialogButtons {
	return MessageDialogButtons(rfd.ButtonOkCancelCustom(ok, cancel))
}
func ButtonYesNoCancelCustom(yes, no, cancel string) MessageDialogButtons {
	return MessageDialogButtons(rfd.ButtonYesNoCancelCustom(yes, no, cancel))
}
