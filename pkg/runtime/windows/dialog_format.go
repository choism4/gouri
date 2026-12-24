package windows

import "github.com/choism4/gouri/internal/windialog"

// The options of the Win32 dialogs.
type (
	DialogFilter         = windialog.DialogFilter
	OpenDialogOptions    = windialog.OpenDialogOptions
	SaveDialogOptions    = windialog.SaveDialogOptions
	AskDialogOptions     = windialog.AskDialogOptions
	MessageDialogOptions = windialog.MessageDialogOptions
)

// BuildDialogFilterUTF16 builds the filter string of OPENFILENAMEW.
func BuildDialogFilterUTF16(filters []DialogFilter) []uint16 {
	return windialog.BuildDialogFilterUTF16(filters)
}

// ParseOpenFileNameResult reads the paths out of the buffer of OPENFILENAMEW.
func ParseOpenFileNameResult(buf []uint16, allowMultiple bool) []string {
	return windialog.ParseOpenFileNameResult(buf, allowMultiple)
}

// MessageBoxFlagsForKind are the flags of MessageBoxW for "info", "warning" and "error".
func MessageBoxFlagsForKind(kind string) uint32 { return windialog.MessageBoxFlagsForKind(kind) }

// CommonDialogErrorName is the name of a code of CommDlgExtendedError.
func CommonDialogErrorName(code uint32) string { return windialog.CommonDialogErrorName(code) }
