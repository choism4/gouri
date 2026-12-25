//go:build windows

package windialog

import (
	"fmt"
	"github.com/choism4/gouri/internal/desktopowner"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
	"unsafe"
)

const dialogFileBufferLen = 32768 // 64 KiB UTF-16 buffer for single/multi-select paths

// onDialogThread runs show on a thread that ends with it. A dialog ties the input of its thread to that of the
// owner window, and leaves a message queue and the windows of the input method behind. On a thread that went back
// to Go nobody empties that queue, and a window that sends to it waits: the next dialog then hangs the owner.
//
// The thread of the application's windows shows its dialogs itself: the owner window needs its loop meanwhile.
func onDialogThread(show func()) {
	if svc := desktopowner.DialogService(); svc != nil && svc.OnOwnerThread() {
		show()
		return
	}
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread() // and never unlocked, so the thread ends with the goroutine
		show()
		close(done)
	}()
	<-done
}

// messageBox is MessageBoxW on a thread of its own.
func messageBox(ownerHWND uintptr, message, title string, flags uint32) (button uintptr, err error) {
	onDialogThread(func() {
		var callErr error
		button, _, callErr = syswin32.ProcMessageBoxW.Call(
			ownerHWND,
			uintptr(unsafe.Pointer(syswin32.UTF16Ptr(message))),
			uintptr(unsafe.Pointer(syswin32.UTF16Ptr(title))),
			uintptr(flags),
		)
		if button == 0 {
			err = fmt.Errorf("MessageBoxW: %w", callErr)
		}
	})
	return button, err
}

// OpenFileDialog presents a native Win32 Open File dialog via comdlg32.dll (GetOpenFileNameW).
// Directory selection is delegated to the Common Item Dialog (OpenFolderDialog); a
// failed dialog (CommDlgExtendedError != 0) is returned as an error, not a cancel.
func OpenFileDialog(ownerHWND uintptr, opts OpenDialogOptions) ([]string, bool, error) {
	if opts.Directory {
		return OpenFolderDialog(ownerHWND, opts)
	}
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
	flags := uint32(syswin32.OFN_EXPLORER | syswin32.OFN_NOCHANGEDIR | syswin32.OFN_PATHMUSTEXIST | syswin32.OFN_FILEMUSTEXIST)
	if opts.Multiple {
		flags |= syswin32.OFN_ALLOWMULTISELECT
	}

	var ofn syswin32.OPENFILENAMEW
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.HwndOwner = ownerHWND
	ofn.LpstrFilter = &filterBuf[0]
	ofn.NFilterIndex = 1
	ofn.LpstrFile = &fileBuf[0]
	ofn.NMaxFile = uint32(len(fileBuf))
	ofn.LpstrInitialDir = syswin32.UTF16PtrOrNil(initialDir)
	ofn.LpstrTitle = syswin32.UTF16PtrOrNil(opts.Title)
	ofn.Flags = flags

	var ok bool
	err := withDialogApartment(func() error {
		r1, _, _ := syswin32.ProcGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
		if r1 != 0 {
			ok = true
			return nil
		}
		return commonDialogError("GetOpenFileNameW")
	})
	runtime.KeepAlive(filterBuf)
	runtime.KeepAlive(fileBuf)
	if err != nil || !ok {
		return nil, false, err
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
	flags := uint32(syswin32.OFN_EXPLORER | syswin32.OFN_NOCHANGEDIR | syswin32.OFN_OVERWRITEPROMPT | syswin32.OFN_PATHMUSTEXIST)

	var ofn syswin32.OPENFILENAMEW
	ofn.LStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.HwndOwner = ownerHWND
	ofn.LpstrFilter = &filterBuf[0]
	ofn.NFilterIndex = 1
	ofn.LpstrFile = &fileBuf[0]
	ofn.NMaxFile = uint32(len(fileBuf))
	ofn.LpstrInitialDir = syswin32.UTF16PtrOrNil(initialDir)
	ofn.LpstrTitle = syswin32.UTF16PtrOrNil(opts.Title)
	ofn.LpstrDefExt = syswin32.UTF16PtrOrNil(defExt)
	ofn.Flags = flags

	var ok bool
	err := withDialogApartment(func() error {
		r1, _, _ := syswin32.ProcGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
		if r1 != 0 {
			ok = true
			return nil
		}
		return commonDialogError("GetSaveFileNameW")
	})
	runtime.KeepAlive(filterBuf)
	runtime.KeepAlive(fileBuf)
	if err != nil || !ok {
		return "", false, err
	}
	selected := syswin32.UTF16SliceToString(fileBuf)
	return selected, selected != "", nil
}

// AskDialog presents a native Win32 OK/Cancel confirmation dialog via user32.dll (MessageBoxW).
func AskDialog(ownerHWND uintptr, opts AskDialogOptions) (bool, error) {
	flags := uint32(syswin32.MB_OKCANCEL) | MessageBoxFlagsForKind(opts.Kind)
	title := opts.Title
	if title == "" {
		title = "Confirm"
	}
	button, err := messageBox(ownerHWND, opts.Message, title, flags)
	return button == syswin32.IDOK, err
}

// MessageDialog presents a native Win32 modal alert dialog via user32.dll (MessageBoxW).
func MessageDialog(ownerHWND uintptr, opts MessageDialogOptions) error {
	_, err := MessageDialogWithButtons(ownerHWND, opts, nil)
	return err
}

// MessageDialogWithButtons is MessageDialog with one to three buttons. It returns the label of the one that was
// pressed. MessageBoxW has no labels of its own, so the buttons show OK, Yes, No or Cancel instead.
func MessageDialogWithButtons(ownerHWND uintptr, opts MessageDialogOptions, labels []string) (string, error) {
	title := opts.Title
	if title == "" {
		title = "Notice"
	}
	style, label := messageBoxButtons(labels)
	button, err := messageBox(ownerHWND, opts.Message, title, style|MessageBoxFlagsForKind(opts.Kind))
	return label(button), err
}
