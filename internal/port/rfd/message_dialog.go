// SPDX-License-Identifier: MIT
//
// Translated from rfd 0.17.2, src/message_dialog.rs.

package rfd

import "context"

// MessageLevel is message_dialog::MessageLevel.
type MessageLevel int

const (
	Info MessageLevel = iota
	Warning
	Error
)

// ButtonsKind says which variant of message_dialog::MessageButtons it is.
type ButtonsKind int

const (
	Ok ButtonsKind = iota
	OkCancel
	YesNo
	YesNoCancel
	OkCustom
	OkCancelCustom
	YesNoCancelCustom
)

// MessageButtons is message_dialog::MessageButtons. Labels are those of a custom variant, in its order.
type MessageButtons struct {
	Kind   ButtonsKind
	Labels [3]string
}

// ButtonOkCustom and the two below build the variants with labels.
func ButtonOkCustom(ok string) MessageButtons {
	return MessageButtons{Kind: OkCustom, Labels: [3]string{ok}}
}

func ButtonOkCancelCustom(ok, cancel string) MessageButtons {
	return MessageButtons{Kind: OkCancelCustom, Labels: [3]string{ok, cancel}}
}

func ButtonYesNoCancelCustom(yes, no, cancel string) MessageButtons {
	return MessageButtons{Kind: YesNoCancelCustom, Labels: [3]string{yes, no, cancel}}
}

// ResultKind says which variant of message_dialog::MessageDialogResult it is.
type ResultKind int

const (
	ResultCancel ResultKind = iota // the default
	ResultYes
	ResultNo
	ResultOk
	ResultCustom
)

// MessageDialogResult is message_dialog::MessageDialogResult. Label is that of ResultCustom.
type MessageDialogResult struct {
	Kind  ResultKind
	Label string
}

func customResult(label string) MessageDialogResult {
	return MessageDialogResult{Kind: ResultCustom, Label: label}
}

// String is Display::fmt.
func (r MessageDialogResult) String() string {
	switch r.Kind {
	case ResultYes:
		return "Yes"
	case ResultNo:
		return "No"
	case ResultOk:
		return "Ok"
	case ResultCustom:
		return "Custom(" + r.Label + ")"
	default:
		return "Cancel"
	}
}

// answers are the results of the buttons, in the order in which the system adds them. Upstream spells this out
// in every backend.
func (b MessageButtons) answers() []MessageDialogResult {
	yes, no := MessageDialogResult{Kind: ResultYes}, MessageDialogResult{Kind: ResultNo}
	ok, cancel := MessageDialogResult{Kind: ResultOk}, MessageDialogResult{Kind: ResultCancel}
	switch b.Kind {
	case OkCancel:
		return []MessageDialogResult{ok, cancel}
	case YesNo:
		return []MessageDialogResult{yes, no}
	case YesNoCancel:
		return []MessageDialogResult{yes, no, cancel}
	case OkCustom:
		return []MessageDialogResult{customResult(b.Labels[0])}
	case OkCancelCustom:
		return []MessageDialogResult{customResult(b.Labels[0]), customResult(b.Labels[1])}
	case YesNoCancelCustom:
		return []MessageDialogResult{customResult(b.Labels[0]), customResult(b.Labels[1]), customResult(b.Labels[2])}
	default:
		return []MessageDialogResult{ok}
	}
}

// AsyncMessageDialog is message_dialog::AsyncMessageDialog with the MessageDialog inside it.
type AsyncMessageDialog struct {
	title, description string
	level              MessageLevel
	buttons            MessageButtons
	parent             *RawWindowHandle
	blocking           bool
}

func NewAsyncMessageDialog() AsyncMessageDialog { return AsyncMessageDialog{} }

func (d AsyncMessageDialog) SetLevel(level MessageLevel) AsyncMessageDialog {
	d.level = level
	return d
}

func (d AsyncMessageDialog) SetTitle(text string) AsyncMessageDialog {
	d.title = text
	return d
}

func (d AsyncMessageDialog) SetDescription(text string) AsyncMessageDialog {
	d.description = text
	return d
}

func (d AsyncMessageDialog) SetButtons(buttons MessageButtons) AsyncMessageDialog {
	d.buttons = buttons
	return d
}

// SetParent makes the dialog modal to a window: a sheet on macOS, an owned window on Windows.
func (d AsyncMessageDialog) SetParent(parent RawWindowHandle) AsyncMessageDialog {
	d.parent = &parent
	return d
}

// Blocking is for a caller on the thread of the event loop, who waits there for the answer: the dialog then turns the
// loop itself. Without it that thread would wait for a dialog that only it can show.
func (d AsyncMessageDialog) Blocking(blocking bool) AsyncMessageDialog {
	d.blocking = blocking
	return d
}

// Show shows the dialog. On macOS and Linux call it on the main thread.
func (d AsyncMessageDialog) Show() DialogFutureType[MessageDialogResult] {
	return d.ShowContext(context.Background())
}

// ShowContext skips an expired request. On macOS cancelling also dismisses its window's alert sheet.
func (d AsyncMessageDialog) ShowContext(ctx context.Context) DialogFutureType[MessageDialogResult] {
	if ctx.Err() != nil {
		return func() MessageDialogResult { return MessageDialogResult{Kind: ResultCancel} }
	}
	return showAsync(ctx, d)
}
