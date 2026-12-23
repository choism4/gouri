// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/dialog/windows.rs.
//
// Ownership contract:
//   - Temporary UTF-16 buffers are Go-managed and copied only for the duration
//     of the synchronous dialog call. No native handles are owned or leaked.

package tauriruntimewry

// DialogLevel mirrors dialog::windows::Level.
type DialogLevel uint8

const (
	DialogLevelError DialogLevel = iota
	DialogLevelWarning
	DialogLevelInfo
)

const (
	MBIconWarning     uint32 = 0x00000030
	MBIconError       uint32 = 0x00000010
	MBIconInformation uint32 = 0x00000040

	TDFEnableHyperlinks        uint32 = 0x0001
	TDFAllowDialogCancellation uint32 = 0x0008
	TDCBFOKButton              uint32 = 0x0001
	TDNHyperlinkClicked        uint32 = 3

	TDWarningIcon     uintptr = 0xFFFF // MAKEINTRESOURCEW(-1)
	TDErrorIcon       uintptr = 0xFFFE // MAKEINTRESOURCEW(-2)
	TDInformationIcon uintptr = 0xFFFD // MAKEINTRESOURCEW(-3)

	SWShowNormal int32 = 1
)

// TaskDialogConfig mirrors the fields of Win32 TASKDIALOGCONFIG populated by dialog_inner.
type TaskDialogConfig struct {
	Flags         uint32
	Title         string
	Content       string
	MainIcon      uintptr
	CommonButtons uint32
	OnHyperlink   func(url string)
}

// DialogWinSys abstracts MessageBoxW, TaskDialogIndirect, and ShellExecuteW.
type DialogWinSys interface {
	MessageBoxW(hwnd uintptr, text, caption string, flags uint32) int32
	TaskDialogIndirect(cfg TaskDialogConfig) int32
	ShellExecuteW(url string, showCmd int32)
}

// DialogErrorWindows mirrors dialog::windows::error.
func DialogErrorWindows(sys DialogWinSys, commonControlsV6 bool, errMsg string) {
	DialogInner(sys, commonControlsV6, errMsg, DialogLevelError)
}

// DialogInner mirrors dialog::windows::dialog_inner (src/dialog/windows.rs:19-92).
func DialogInner(sys DialogWinSys, commonControlsV6 bool, errMsg string, level DialogLevel) {
	title := "Error"
	switch level {
	case DialogLevelWarning:
		title = "Warning"
	case DialogLevelInfo:
		title = "Info"
	}

	if !commonControlsV6 {
		flags := MBIconError
		switch level {
		case DialogLevelWarning:
			flags = MBIconWarning
		case DialogLevelInfo:
			flags = MBIconInformation
		}
		sys.MessageBoxW(0, RemoveHyperlink(errMsg), title, flags)
		return
	}

	icon := TDErrorIcon
	switch level {
	case DialogLevelWarning:
		icon = TDWarningIcon
	case DialogLevelInfo:
		icon = TDInformationIcon
	}
	cfg := TaskDialogConfig{
		Flags:         TDFAllowDialogCancellation | TDFEnableHyperlinks,
		Title:         title,
		Content:       errMsg,
		MainIcon:      icon,
		CommonButtons: TDCBFOKButton,
		OnHyperlink: func(link string) {
			TaskDialogCallback(sys, TDNHyperlinkClicked, link)
		},
	}
	_ = sys.TaskDialogIndirect(cfg)
}

// TaskDialogCallback mirrors dialog_inner::task_dialog_callback (src/dialog/windows.rs:55-68).
func TaskDialogCallback(sys DialogWinSys, notification uint32, link string) int32 {
	if notification == TDNHyperlinkClicked {
		sys.ShellExecuteW(link, SWShowNormal)
	}
	return 0 // S_OK
}

// RemoveHyperlink mirrors dialog::windows::remove_hyperlink (src/dialog/windows.rs:95-110).
// Preserves the exact state-machine quirk: everything from '<' through '>' inclusive is dropped.
func RemoveHyperlink(s string) string {
	result := make([]rune, 0, len(s))
	inHyperlink := false
	for _, c := range s {
		if c == '<' {
			inHyperlink = true
		} else if c == '>' {
			inHyperlink = false
		} else if !inHyperlink {
			result = append(result, c)
		}
	}
	return string(result)
}
