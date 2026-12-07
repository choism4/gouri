//go:build windows

package windows

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unsafe"
)

const dialogFileBufferLen = 32768 // 64 KiB UTF-16 buffer for single/multi-select paths

// OpenFileDialog presents a native Win32 Open File dialog via comdlg32.dll (GetOpenFileNameW).
func OpenFileDialog(ownerHWND uintptr, opts OpenDialogOptions) ([]string, bool, error) {
	fileBuf := make([]uint16, dialogFileBufferLen)
	var initialDir string
	if opts.DefaultPath != "" {
		if info, err := os.Stat(opts.DefaultPath); err == nil && info.IsDir() {
			initialDir = opts.DefaultPath
		} else {
			initialDir = filepath.Dir(opts.DefaultPath)
			base := filepath.Base(opts.DefaultPath)
			if base != "" && base != "." && base != `\` && base != "/" {
				encoded := utf16.Encode([]rune(base))
				if len(encoded) < len(fileBuf)-1 {
					copy(fileBuf, encoded)
				}
			}
		}
	}

	filterBuf := BuildDialogFilterUTF16(opts.Filters)
	flags := uint32(OFN_EXPLORER | OFN_NOCHANGEDIR | OFN_PATHMUSTEXIST | OFN_FILEMUSTEXIST)
	if opts.Multiple {
		flags |= OFN_ALLOWMULTISELECT
	}

	var ofn OPENFILENAMEW
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.HwndOwner = ownerHWND
	ofn.LpstrFilter = &filterBuf[0]
	ofn.NFilterIndex = 1
	ofn.LpstrFile = &fileBuf[0]
	ofn.NMaxFile = uint32(len(fileBuf))
	ofn.LpstrInitialDir = utf16PtrOrNil(initialDir)
	ofn.LpstrTitle = utf16PtrOrNil(opts.Title)
	ofn.Flags = flags

	r1, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if r1 == 0 {
		return nil, false, nil
	}
	paths := ParseOpenFileNameResult(fileBuf, opts.Multiple)
	return paths, len(paths) > 0, nil
}

// SaveFileDialog presents a native Win32 Save File dialog via comdlg32.dll (GetSaveFileNameW).
func SaveFileDialog(ownerHWND uintptr, opts SaveDialogOptions) (string, bool, error) {
	fileBuf := make([]uint16, dialogFileBufferLen)
	var initialDir string
	var defExt string

	if opts.DefaultPath != "" {
		if info, err := os.Stat(opts.DefaultPath); err == nil && info.IsDir() {
			initialDir = opts.DefaultPath
		} else {
			initialDir = filepath.Dir(opts.DefaultPath)
			base := filepath.Base(opts.DefaultPath)
			if base != "" && base != "." && base != `\` && base != "/" {
				encoded := utf16.Encode([]rune(base))
				if len(encoded) < len(fileBuf)-1 {
					copy(fileBuf, encoded)
				}
				if ext := strings.TrimPrefix(filepath.Ext(base), "."); ext != "" {
					defExt = ext
				}
			}
		}
	}
	if defExt == "" {
		for _, f := range opts.Filters {
			for _, raw := range f.Extensions {
				ext := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(raw, "*."), "."))
				if ext != "" && ext != "*" {
					defExt = ext
					break
				}
			}
			if defExt != "" {
				break
			}
		}
	}

	filterBuf := BuildDialogFilterUTF16(opts.Filters)
	flags := uint32(OFN_EXPLORER | OFN_NOCHANGEDIR | OFN_OVERWRITEPROMPT | OFN_PATHMUSTEXIST)

	var ofn OPENFILENAMEW
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.HwndOwner = ownerHWND
	ofn.LpstrFilter = &filterBuf[0]
	ofn.NFilterIndex = 1
	ofn.LpstrFile = &fileBuf[0]
	ofn.NMaxFile = uint32(len(fileBuf))
	ofn.LpstrInitialDir = utf16PtrOrNil(initialDir)
	ofn.LpstrTitle = utf16PtrOrNil(opts.Title)
	ofn.LpstrDefExt = utf16PtrOrNil(defExt)
	ofn.Flags = flags

	r1, _, _ := procGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if r1 == 0 {
		return "", false, nil
	}
	selected := utf16SliceToString(fileBuf)
	return selected, selected != "", nil
}

// AskDialog presents a native Win32 OK/Cancel confirmation dialog via user32.dll (MessageBoxW).
func AskDialog(ownerHWND uintptr, opts AskDialogOptions) (bool, error) {
	flags := uint32(MB_OKCANCEL) | MessageBoxFlagsForKind(opts.Kind)
	title := opts.Title
	if title == "" {
		title = "Confirm"
	}
	r1, _, _ := procMessageBoxW.Call(
		ownerHWND,
		uintptr(unsafe.Pointer(utf16Ptr(opts.Message))),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		uintptr(flags),
	)
	return r1 == IDOK, nil
}

// MessageDialog presents a native Win32 modal alert dialog via user32.dll (MessageBoxW).
func MessageDialog(ownerHWND uintptr, opts MessageDialogOptions) error {
	flags := uint32(MB_OK) | MessageBoxFlagsForKind(opts.Kind)
	title := opts.Title
	if title == "" {
		title = "Notice"
	}
	_, _, _ = procMessageBoxW.Call(
		ownerHWND,
		uintptr(unsafe.Pointer(utf16Ptr(opts.Message))),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		uintptr(flags),
	)
	return nil
}
