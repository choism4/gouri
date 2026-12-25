//go:build windows

package windialog

import (
	"fmt"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

// Common Item Dialog (IFileOpenDialog) bindings, used for folder selection: the legacy
// GetOpenFileNameW dialog cannot pick a directory. rfd (tauri-plugin-dialog's
// backend) uses the same interface with FOS_PICKFOLDERS.

var (
	procCoTaskMemFreeDialog         = syswin32.Ole32DLL.NewProc("CoTaskMemFree")
	procSHCreateItemFromParsingName = syswin32.Shell32DLL.NewProc("SHCreateItemFromParsingName")
	procCommDlgExtendedError        = syswin32.Comdlg32DLL.NewProc("CommDlgExtendedError")

	clsidFileOpenDialog = syswin32.MustParseGUID("{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}")
	iidIFileOpenDialog  = syswin32.MustParseGUID("{D57C7288-D4AD-4768-BE02-9D969532D960}")
	iidIShellItem       = syswin32.MustParseGUID("{43826D1E-E718-42EE-BC55-A1E261C37BFE}")
)

const (
	clsctxInprocServer = 0x1

	fosNoChangeDir        = 0x00000008
	fosPickFolders        = 0x00000020
	fosForceFileSystem    = 0x00000040
	fosAllowMultiSelect   = 0x00000200
	fosPathMustExist      = 0x00000800
	sigdnFileSysPath      = 0x80058000
	hresultErrorCancelled = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)
)

// Vtable slots (ShObjIdl_core.h).
const (
	slotRelease = 2

	slotModalShow = 3

	slotFileDialogSetOptions = 9
	slotFileDialogGetOptions = 10
	slotFileDialogSetFolder  = 12
	slotFileDialogSetTitle   = 17
	slotFileDialogGetResult  = 20
	slotFileOpenGetResults   = 27

	slotShellItemGetDisplayName = 5

	slotShellItemArrayGetCount  = 7
	slotShellItemArrayGetItemAt = 8
)

// comCall calls the method in the slot. The memory that the arguments point to stays alive and moves to the heap: the stack can move while
// a message or a handler runs inside the call.
//
//go:uintptrescapes
//go:noinline
func comCall(obj uintptr, slot int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(syswin32.PtrFromUintptr(obj))
	fn := *(*uintptr)(syswin32.PtrFromUintptr(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	r1, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r1
}

func comReleaseRaw(obj uintptr) {
	if obj != 0 {
		comCall(obj, slotRelease)
	}
}

// withDialogApartment runs fn on a thread of its own (onDialogThread) with an STA, which
// the shell dialogs require; IPC handlers otherwise run on arbitrary pool threads.
func withDialogApartment(fn func() error) (err error) {
	onDialogThread(func() {
		var inited bool
		if inited, err = syswin32.CoInitializeSTA(); err != nil {
			return
		}
		if inited {
			defer syswin32.CoUninitialize()
		}
		err = fn()
	})
	return err
}

func shellItemPath(item uintptr) (string, error) {
	var raw *uint16
	if hr := comCall(item, slotShellItemGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&raw))); !syswin32.SucceededHRESULT(hr) {
		return "", fmt.Errorf("IShellItem::GetDisplayName: HRESULT 0x%08x", uint32(hr))
	}
	defer procCoTaskMemFreeDialog.Call(uintptr(unsafe.Pointer(raw)))
	return syswin32.UTF16PtrToString(raw), nil
}

// OpenFolderDialog shows the Common Item Dialog in folder-picking mode.
func OpenFolderDialog(ownerHWND uintptr, opts OpenDialogOptions) ([]string, bool, error) {
	var paths []string
	err := withDialogApartment(func() error {
		var dlg uintptr
		hr, _, _ := syswin32.ProcCoCreateInstance.Call(
			uintptr(unsafe.Pointer(&clsidFileOpenDialog)),
			0,
			clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidIFileOpenDialog)),
			uintptr(unsafe.Pointer(&dlg)),
		)
		if !syswin32.SucceededHRESULT(hr) || dlg == 0 {
			return fmt.Errorf("CoCreateInstance(FileOpenDialog): HRESULT 0x%08x", uint32(hr))
		}
		defer comReleaseRaw(dlg)

		var fos uint32
		if hr := comCall(dlg, slotFileDialogGetOptions, uintptr(unsafe.Pointer(&fos))); !syswin32.SucceededHRESULT(hr) {
			return fmt.Errorf("IFileDialog::GetOptions: HRESULT 0x%08x", uint32(hr))
		}
		fos |= fosPickFolders | fosForceFileSystem | fosPathMustExist | fosNoChangeDir
		if opts.Multiple {
			fos |= fosAllowMultiSelect
		}
		if hr := comCall(dlg, slotFileDialogSetOptions, uintptr(fos)); !syswin32.SucceededHRESULT(hr) {
			return fmt.Errorf("IFileDialog::SetOptions: HRESULT 0x%08x", uint32(hr))
		}
		if opts.Title != "" {
			title := syswin32.UTF16Ptr(opts.Title)
			comCall(dlg, slotFileDialogSetTitle, uintptr(unsafe.Pointer(title)))
			runtime.KeepAlive(title)
		}
		if start := folderDialogStart(opts.DefaultPath); start != "" {
			startPtr := syswin32.UTF16Ptr(start)
			var item uintptr
			hr, _, _ := procSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(startPtr)), 0, uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&item)))
			runtime.KeepAlive(startPtr)
			if syswin32.SucceededHRESULT(hr) && item != 0 {
				comCall(dlg, slotFileDialogSetFolder, item)
				comReleaseRaw(item)
			}
		}

		hr = comCall(dlg, slotModalShow, ownerHWND)
		if uint32(hr) == hresultErrorCancelled {
			return nil
		}
		if !syswin32.SucceededHRESULT(hr) {
			return fmt.Errorf("IFileDialog::Show: HRESULT 0x%08x", uint32(hr))
		}

		if !opts.Multiple {
			var item uintptr
			if hr := comCall(dlg, slotFileDialogGetResult, uintptr(unsafe.Pointer(&item))); !syswin32.SucceededHRESULT(hr) || item == 0 {
				return fmt.Errorf("IFileDialog::GetResult: HRESULT 0x%08x", uint32(hr))
			}
			defer comReleaseRaw(item)
			p, err := shellItemPath(item)
			if err != nil {
				return err
			}
			paths = []string{p}
			return nil
		}
		var arr uintptr
		if hr := comCall(dlg, slotFileOpenGetResults, uintptr(unsafe.Pointer(&arr))); !syswin32.SucceededHRESULT(hr) || arr == 0 {
			return fmt.Errorf("IFileOpenDialog::GetResults: HRESULT 0x%08x", uint32(hr))
		}
		defer comReleaseRaw(arr)
		var count uint32
		if hr := comCall(arr, slotShellItemArrayGetCount, uintptr(unsafe.Pointer(&count))); !syswin32.SucceededHRESULT(hr) {
			return fmt.Errorf("IShellItemArray::GetCount: HRESULT 0x%08x", uint32(hr))
		}
		for i := uint32(0); i < count; i++ {
			var item uintptr
			if hr := comCall(arr, slotShellItemArrayGetItemAt, uintptr(i), uintptr(unsafe.Pointer(&item))); !syswin32.SucceededHRESULT(hr) || item == 0 {
				return fmt.Errorf("IShellItemArray::GetItemAt(%d): HRESULT 0x%08x", i, uint32(hr))
			}
			p, err := shellItemPath(item)
			comReleaseRaw(item)
			if err != nil {
				return err
			}
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return paths, len(paths) > 0, nil
}

func folderDialogStart(defaultPath string) string {
	if defaultPath == "" {
		return ""
	}
	if info, err := os.Stat(defaultPath); err == nil && info.IsDir() {
		return filepath.Clean(defaultPath)
	}
	dir := filepath.Dir(defaultPath)
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return dir
	}
	return ""
}

// commonDialogError converts a zero return of GetOpenFileNameW/GetSaveFileNameW into
// an error, or nil when the user cancelled (CommDlgExtendedError() == 0).
func commonDialogError(api string) error {
	code, _, _ := procCommDlgExtendedError.Call()
	if code == 0 {
		return nil
	}
	return fmt.Errorf("%s failed: CommDlgExtendedError 0x%04x (%s)", api, uint32(code), CommonDialogErrorName(uint32(code)))
}

// DialogOwnerWindow returns the foreground window when it belongs to this process, so
// plugin dialogs are modal to the app window the user is interacting with (as
// tauri-plugin-dialog parents rfd dialogs) instead of floating ownerless behind it.
func DialogOwnerWindow() uintptr {
	fg, _, _ := syswin32.ProcGetForegroundWindow.Call()
	if fg == 0 {
		return 0
	}
	var pid uint32
	syswin32.ProcGetWindowThreadProcessId.Call(fg, uintptr(unsafe.Pointer(&pid)))
	if pid != uint32(os.Getpid()) {
		return 0
	}
	return fg
}
