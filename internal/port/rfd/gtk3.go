// SPDX-License-Identifier: MIT
//
// Translated from rfd 0.17.2, src/backend/gtk3/message_dialog.rs.

package rfd

const (
	gtkResponseAccept      = -3
	gtkResponseDeleteEvent = -4
	gtkResponseOK          = -5
	gtkResponseCancel      = -6
	gtkResponseYes         = -8
	gtkResponseNo          = -9

	gtkButtonsNone     = 0
	gtkButtonsOK       = 1
	gtkButtonsYesNo    = 4
	gtkButtonsOKCancel = 5
)

type gtkButton struct {
	label    string
	response int32
}

// gtkButtons are the GtkButtonsType and the custom buttons of GtkMessageDialog::new.
func gtkButtons(b MessageButtons) (system int32, custom []gtkButton) {
	switch b.Kind {
	case OkCancel:
		return gtkButtonsOKCancel, nil
	case YesNo:
		return gtkButtonsYesNo, nil
	case YesNoCancel:
		return gtkButtonsNone, []gtkButton{{"Yes", gtkResponseYes}, {"No", gtkResponseNo}, {"Cancel", gtkResponseCancel}}
	case OkCustom:
		return gtkButtonsNone, []gtkButton{{b.Labels[0], gtkResponseOK}}
	case OkCancelCustom:
		return gtkButtonsNone, []gtkButton{{b.Labels[0], gtkResponseOK}, {b.Labels[1], gtkResponseCancel}}
	case YesNoCancelCustom:
		return gtkButtonsNone, []gtkButton{{b.Labels[0], gtkResponseYes}, {b.Labels[1], gtkResponseNo}, {b.Labels[2], gtkResponseCancel}}
	default:
		return gtkButtonsOK, nil
	}
}

// gtkResult is the answer in show_async. It has no labels there either: a custom button answers like the button
// it stands for.
func gtkResult(response int32) MessageDialogResult {
	switch response {
	case gtkResponseOK:
		return MessageDialogResult{Kind: ResultOk}
	case gtkResponseYes:
		return MessageDialogResult{Kind: ResultYes}
	case gtkResponseNo:
		return MessageDialogResult{Kind: ResultNo}
	default: // GTK_RESPONSE_CANCEL and GTK_RESPONSE_DELETE_EVENT
		return MessageDialogResult{Kind: ResultCancel}
	}
}
