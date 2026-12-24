package windialog

import (
	"path/filepath"
	"strings"
	"unicode/utf16"

	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

// DialogFilter describes a file extension filter group for Win32 file dialogs.
type DialogFilter struct {
	Name       string
	Extensions []string
}

// OpenDialogOptions configures native Win32 GetOpenFileNameW dialogs.
type OpenDialogOptions struct {
	Title       string
	DefaultPath string
	Directory   bool
	Multiple    bool
	Filters     []DialogFilter
}

// SaveDialogOptions configures native Win32 GetSaveFileNameW dialogs.
type SaveDialogOptions struct {
	Title       string
	DefaultPath string
	Filters     []DialogFilter
}

// AskDialogOptions configures native Win32 OK/Cancel confirmation dialogs.
type AskDialogOptions struct {
	Title   string
	Message string
	Kind    string
}

// MessageDialogOptions configures native Win32 informational/warning/error dialogs.
type MessageDialogOptions struct {
	Title   string
	Message string
	Kind    string
}

// BuildDialogFilterUTF16 builds the double-NUL-terminated UTF-16 filter string
// required by OPENFILENAMEW.LpstrFilter (e.g. "Images (*.png;*.jpg)\0*.png;*.jpg\0All Files (*.*)\0*.*\0\0").
func BuildDialogFilterUTF16(filters []DialogFilter) []uint16 {
	var parts []string
	for _, f := range filters {
		patterns := make([]string, 0, len(f.Extensions))
		for _, raw := range f.Extensions {
			ext := strings.TrimSpace(strings.TrimPrefix(raw, "*."))
			ext = strings.TrimPrefix(ext, ".")
			if ext == "" {
				continue
			}
			if ext == "*" {
				patterns = append(patterns, "*.*")
			} else {
				patterns = append(patterns, "*."+ext)
			}
		}
		if len(patterns) == 0 {
			continue
		}
		patternStr := strings.Join(patterns, ";")
		label := strings.TrimSpace(f.Name)
		if label == "" {
			label = patternStr
		} else if !strings.Contains(label, "(") {
			label = label + " (" + patternStr + ")"
		}
		parts = append(parts, label, patternStr)
	}
	if len(parts) == 0 {
		parts = []string{"All Files (*.*)", "*.*"}
	}

	var out []uint16
	for _, p := range parts {
		out = append(out, utf16.Encode([]rune(p))...)
		out = append(out, 0)
	}
	out = append(out, 0) // double NUL terminator
	return out
}

// ParseOpenFileNameResult parses the UTF-16 lpstrFile buffer populated by GetOpenFileNameW.
// When allowMultiple is true and multiple files were selected under syswin32.OFN_EXPLORER,
// Windows writes "dir\0file1\0file2\0\0"; when a single file was selected, Windows writes "dir\file\0\0".
func ParseOpenFileNameResult(buf []uint16, allowMultiple bool) []string {
	if len(buf) == 0 || buf[0] == 0 {
		return nil
	}
	if !allowMultiple {
		return []string{syswin32.UTF16SliceToString(buf)}
	}

	var segments []string
	start := 0
	for i := 0; i < len(buf); i++ {
		if buf[i] != 0 {
			continue
		}
		if i == start {
			break // double NUL terminator
		}
		segments = append(segments, string(utf16.Decode(buf[start:i])))
		start = i + 1
	}
	if len(segments) == 0 {
		return nil
	}
	if len(segments) == 1 {
		return segments
	}

	dir := segments[0]
	out := make([]string, 0, len(segments)-1)
	for _, name := range segments[1:] {
		if name != "" {
			out = append(out, joinWindowsPath(dir, name))
		}
	}
	return out
}

func joinWindowsPath(dir, name string) string {
	if dir == "" {
		return name
	}
	if strings.HasSuffix(dir, `\`) || strings.HasSuffix(dir, "/") {
		return dir + name
	}
	if strings.Contains(dir, `\`) {
		return dir + `\` + name
	}
	return filepath.Join(dir, name)
}

// MessageBoxFlagsForKind maps Gouri/Tauri alert kinds ("info", "warning", "error")
// to Win32 MessageBoxW icon flags.
func MessageBoxFlagsForKind(kind string) uint32 {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "warning":
		return syswin32.MB_ICONWARNING
	case "error", "critical":
		return syswin32.MB_ICONERROR
	default:
		return syswin32.MB_ICONINFO
	}
}

// messageBoxButtons picks the buttons of MessageBoxW for labels, and tells the label of the button it returns.
func messageBoxButtons(labels []string) (style uint32, label func(button uintptr) string) {
	const (
		mbYesNoCancel, mbYesNo = 0x3, 0x4
		idCancel, idYes, idNo  = 2, 6, 7
	)
	answers := map[uintptr]string{}
	switch {
	case len(labels) == 0:
		style, answers[syswin32.IDOK] = syswin32.MB_OK, "Ok"
	case len(labels) == 1:
		style, answers[syswin32.IDOK] = syswin32.MB_OK, labels[0]
	case len(labels) > 2:
		style, answers[idYes], answers[idNo], answers[idCancel] = mbYesNoCancel, labels[0], labels[1], labels[2]
	case labels[0] == "Yes" && labels[1] == "No":
		style, answers[idYes], answers[idNo] = mbYesNo, labels[0], labels[1]
	default:
		style, answers[syswin32.IDOK], answers[idCancel] = syswin32.MB_OKCANCEL, labels[0], labels[1]
	}
	return style, func(button uintptr) string { return answers[button] }
}

// CommonDialogErrorName names a CommDlgExtendedError code (cderr.h) so failures of
// GetOpenFileNameW/GetSaveFileNameW are reported instead of being mistaken for a cancel.
func CommonDialogErrorName(code uint32) string {
	switch code {
	case 0xFFFF:
		return "CDERR_DIALOGFAILURE"
	case 0x0001:
		return "CDERR_STRUCTSIZE"
	case 0x0002:
		return "CDERR_INITIALIZATION"
	case 0x0003:
		return "CDERR_NOTEMPLATE"
	case 0x0004:
		return "CDERR_NOHINSTANCE"
	case 0x0005:
		return "CDERR_LOADSTRFAILURE"
	case 0x0006:
		return "CDERR_FINDRESFAILURE"
	case 0x0007:
		return "CDERR_LOADRESFAILURE"
	case 0x0008:
		return "CDERR_LOCKRESFAILURE"
	case 0x0009:
		return "CDERR_MEMALLOCFAILURE"
	case 0x000A:
		return "CDERR_MEMLOCKFAILURE"
	case 0x000B:
		return "CDERR_NOHOOK"
	case 0x000C:
		return "CDERR_REGISTERMSGFAIL"
	case 0x3001:
		return "FNERR_SUBCLASSFAILURE"
	case 0x3002:
		return "FNERR_INVALIDFILENAME"
	case 0x3003:
		return "FNERR_BUFFERTOOSMALL"
	default:
		return "unknown"
	}
}
