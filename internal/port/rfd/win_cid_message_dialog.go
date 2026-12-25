// SPDX-License-Identifier: MIT
//
// Translated from rfd 0.17.2, src/backend/win_cid/message_dialog.rs and str_to_vec_u16 of utils.rs. The calls
// of the system are behind winDialogSys, so that the rest runs in tests everywhere.

package rfd

import (
	"encoding/binary"
	"unicode/utf16"
)

const (
	idOk     = 1
	idCancel = 2
	idYes    = 6
	idNo     = 7

	idCustomOk     = 1000
	idCustomCancel = 1001
	idCustomYes    = 1004
	idCustomNo     = 1008

	tdcbfOkButton     = 0x0001
	tdcbfYesButton    = 0x0002
	tdcbfNoButton     = 0x0004
	tdcbfCancelButton = 0x0008

	tdfAllowDialogCancellation = 0x0008
	tdfSizeToContent           = 0x01000000

	// MAKEINTRESOURCE(-1), (-2) and (-3)
	tdWarningIcon     = 0xffff
	tdErrorIcon       = 0xfffe
	tdInformationIcon = 0xfffd

	mbOk              = 0x00
	mbOkCancel        = 0x01
	mbYesNoCancel     = 0x03
	mbYesNo           = 0x04
	mbIconError       = 0x10
	mbIconWarning     = 0x30
	mbIconInformation = 0x40
)

// winDialogSys are the two system calls of WinMessageDialog::run.
type winDialogSys interface {
	// TaskDialogIndirect says the button and the HRESULT. found is false if the process has no version 6 of
	// comctl32.dll, which a program asks for in its manifest.
	TaskDialogIndirect(d *winMessageDialog) (button, hresult int32, found bool)
	MessageBoxW(parent uintptr, text, caption []uint16, style uint32) int32
}

type taskDialogButton struct {
	id   int32
	text []uint16
}

// winMessageDialog is WinMessageDialog, with what both halves of the feature common-controls-v6 make of the
// options.
type winMessageDialog struct {
	parent        uintptr
	text, caption []uint16
	icon          uintptr // of a task dialog
	systemButtons uint32
	customButtons []taskDialogButton
	style         uint32 // of a message box
	buttons       MessageButtons
}

// strToVecU16 is str_to_vec_u16.
func strToVecU16(s string) []uint16 { return append(utf16.Encode([]rune(s)), 0) }

func newWinMessageDialog(opt AsyncMessageDialog) *winMessageDialog {
	d := &winMessageDialog{text: strToVecU16(opt.description), caption: strToVecU16(opt.title), buttons: opt.buttons}
	if opt.parent != nil {
		d.parent = opt.parent.HWND
	}
	switch opt.level {
	case Warning:
		d.icon, d.style = tdWarningIcon, mbIconWarning
	case Error:
		d.icon, d.style = tdErrorIcon, mbIconError
	default:
		d.icon, d.style = tdInformationIcon, mbIconInformation
	}
	labels := func(ids ...int32) {
		for i, id := range ids {
			d.customButtons = append(d.customButtons, taskDialogButton{id, strToVecU16(opt.buttons.Labels[i])})
		}
	}
	switch opt.buttons.Kind {
	case Ok:
		d.systemButtons = tdcbfOkButton
	case OkCancel:
		d.systemButtons = tdcbfOkButton | tdcbfCancelButton
	case YesNo:
		d.systemButtons = tdcbfYesButton | tdcbfNoButton
	case YesNoCancel:
		d.systemButtons = tdcbfYesButton | tdcbfNoButton | tdcbfCancelButton
	case OkCustom:
		labels(idCustomOk)
	case OkCancelCustom:
		labels(idCustomOk, idCustomCancel)
	case YesNoCancelCustom:
		labels(idCustomYes, idCustomNo, idCustomCancel)
	}
	switch opt.buttons.Kind {
	case OkCancel, OkCancelCustom:
		d.style |= mbOkCancel
	case YesNo:
		d.style |= mbYesNo
	case YesNoCancel, YesNoCancelCustom:
		d.style |= mbYesNoCancel
	default:
		d.style |= mbOk
	}
	return d
}

// taskDialogConfig is the TASKDIALOGCONFIG of run. Neither it nor TASKDIALOG_BUTTON has padding, so Go cannot
// declare them. ptrSize is that of the system, at is the address of a string and buttons that of the array.
func (d *winMessageDialog) taskDialogConfig(ptrSize int, at func([]uint16) uintptr, buttons uintptr) []byte {
	var out []byte
	u32 := func(v uint32) { out = binary.LittleEndian.AppendUint32(out, v) }
	ptr := func(v uintptr) { out = appendPointer(out, ptrSize, v) }
	u32(0)        // cbSize, set below
	ptr(d.parent) // hwndParent
	ptr(0)        // hInstance
	u32(tdfAllowDialogCancellation | tdfSizeToContent)
	u32(d.systemButtons)
	ptr(at(d.caption))                // pszWindowTitle
	ptr(d.icon)                       // pszMainIcon
	ptr(0)                            // pszMainInstruction
	ptr(at(d.text))                   // pszContent
	u32(uint32(len(d.customButtons))) // cButtons
	ptr(buttons)                      // pButtons
	u32(0)                            // nDefaultButton
	u32(0)                            // cRadioButtons
	ptr(0)                            // pRadioButtons
	u32(0)                            // nDefaultRadioButton
	ptr(0)                            // pszVerificationText
	ptr(0)                            // pszExpandedInformation
	ptr(0)                            // pszExpandedControlText
	ptr(0)                            // pszCollapsedControlText
	ptr(0)                            // pszFooterIcon
	ptr(0)                            // pszFooter
	ptr(0)                            // pfCallback
	ptr(0)                            // lpCallbackData
	u32(0)                            // cxWidth
	binary.LittleEndian.PutUint32(out, uint32(len(out)))
	return out
}

// taskDialogButtons is the array of TASKDIALOG_BUTTON.
func (d *winMessageDialog) taskDialogButtons(ptrSize int, at func([]uint16) uintptr) []byte {
	var out []byte
	for _, b := range d.customButtons {
		out = binary.LittleEndian.AppendUint32(out, uint32(b.id))
		out = appendPointer(out, ptrSize, at(b.text))
	}
	return out
}

func appendPointer(out []byte, size int, v uintptr) []byte {
	if size == 8 {
		return binary.LittleEndian.AppendUint64(out, uint64(v))
	}
	return binary.LittleEndian.AppendUint32(out, uint32(v))
}

// run is WinMessageDialog::run. Which of the two versions a Rust program has is a feature that needs the entry
// in its manifest: without the entry it would not start. A Go program can lack it, as one that `go run` starts
// does, and then this takes the version upstream has without the feature.
func (d *winMessageDialog) run(sys winDialogSys) MessageDialogResult {
	button, hresult, found := sys.TaskDialogIndirect(d)
	if !found {
		button = sys.MessageBoxW(d.parent, d.text, d.caption, d.style)
	} else if hresult != 0 {
		return MessageDialogResult{Kind: ResultCancel}
	}
	switch button {
	case idOk:
		return MessageDialogResult{Kind: ResultOk}
	case idYes:
		return MessageDialogResult{Kind: ResultYes}
	case idCancel:
		return MessageDialogResult{Kind: ResultCancel}
	case idNo:
		return MessageDialogResult{Kind: ResultNo}
	}
	for i, b := range d.customButtons {
		if b.id == button {
			return customResult(d.buttons.Labels[i])
		}
	}
	return MessageDialogResult{Kind: ResultCancel}
}
