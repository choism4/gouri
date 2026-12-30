// SPDX-License-Identifier: MIT
//
// Translated from rfd 0.17.2, src/backend/win_cid/message_dialog.rs, file_dialog.rs, file_dialog/com.rs,
// file_dialog/dialog_ffi.rs and utils.rs.

package rfd

import (
	"context"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

// The DLL is loaded by its name alone, which is what makes the loader look into the manifest.
var procTaskDialogIndirect = syscall.NewLazyDLL("comctl32.dll").NewProc("TaskDialogIndirect")

var procSHCreateItemFromParsingName = win32.Shell32DLL.NewProc("SHCreateItemFromParsingName")

type nativeDialogs struct{}

func (nativeDialogs) TaskDialogIndirect(d *winMessageDialog) (button, hresult int32, found bool) {
	if procTaskDialogIndirect.Find() != nil {
		return 0, 0, false
	}
	const ptrSize = int(unsafe.Sizeof(uintptr(0)))
	var pinner runtime.Pinner // the configuration has the addresses as numbers
	defer pinner.Unpin()
	at := func(s []uint16) uintptr {
		pinner.Pin(&s[0])
		return uintptr(unsafe.Pointer(&s[0]))
	}
	var array uintptr
	if buttons := d.taskDialogButtons(ptrSize, at); len(buttons) > 0 {
		pinner.Pin(&buttons[0])
		array = uintptr(unsafe.Pointer(&buttons[0]))
	}
	config := d.taskDialogConfig(ptrSize, at, array)
	var radioButton, verification int32
	hr, _, _ := procTaskDialogIndirect.Call(uintptr(unsafe.Pointer(&config[0])), uintptr(unsafe.Pointer(&button)),
		uintptr(unsafe.Pointer(&radioButton)), uintptr(unsafe.Pointer(&verification)))
	return button, int32(hr), true
}

func (nativeDialogs) MessageBoxW(parent uintptr, text, caption []uint16, style uint32) int32 {
	r, _, _ := win32.ProcMessageBoxW.Call(parent, uintptr(unsafe.Pointer(&text[0])),
		uintptr(unsafe.Pointer(&caption[0])), uintptr(style))
	return int32(r)
}

// showAsync is AsyncMessageDialogImpl::show_async.
func showAsync(_ context.Context, opt AsyncMessageDialog) DialogFutureType[MessageDialogResult] {
	return future(opt.blocking, func() MessageDialogResult { return newWinMessageDialog(opt).run(nativeDialogs{}) })
}

// future shows a dialog on a thread of its own, or on that of the caller. Windows turns the loop of the thread that
// shows the dialog. The owner window needs that loop, so its thread may not just wait for another one.
func future[T any](blocking bool, fn func() T) DialogFutureType[T] {
	if blocking {
		return fn
	}
	return onThread(fn)
}

// ---- file dialogs --------------------------------------------------------------

type hresult int32

const eFail hresult = -0x7fffbffb // E_FAIL

func (hr hresult) failed() bool { return hr < 0 }

// initCom is init_com: COM lives as long as f.
func initCom(f func() hresult) hresult {
	const apartmentThreaded, disableOle1DDE = 0x2, 0x4
	r, _, _ := win32.ProcCoInitializeEx.Call(0, apartmentThreaded|disableOle1DDE)
	if hr := hresult(r); hr.failed() {
		return hr
	}
	defer func() { _, _, _ = win32.ProcCoUninitialize.Call() }()
	return f()
}

// The slots of the interfaces in com.rs.
const (
	slotRelease = 2

	slotShow                = 3
	slotSetFileTypes        = 4
	slotSetOptions          = 9
	slotSetFolder           = 12
	slotSetFileName         = 15
	slotSetTitle            = 17
	slotGetResult           = 20
	slotSetDefaultExtension = 22
	slotGetResults          = 27

	slotGetDisplayName = 5

	slotGetCount  = 7
	slotGetItemAt = 8

	sigdnFileSysPath = 0x80058000

	fosPickFolders      = 0x20
	fosAllowMultiSelect = 0x200
)

// comObject is Interface<T>: a pointer to an object that starts with the pointer to its functions.
type comObject uintptr

// call calls the function in a slot. The directive keeps the arguments where they are, as those of a system
// call.
//
//go:uintptrescapes
func (o comObject) call(slot uintptr, args ...uintptr) hresult {
	vtable := *(*uintptr)(win32.PtrFromUintptr(uintptr(o)))
	fn := *(*uintptr)(win32.PtrFromUintptr(vtable + slot*unsafe.Sizeof(vtable)))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(o)}, args...)...)
	return hresult(r)
}

// release is the drop of an interface.
func (o comObject) release() { o.call(slotRelease) }

// itemPath is IShellItem::get_path. A name that is no UTF-16, which NTFS allows, ends the thread of the dialog upstream,
// and the page reads that nothing was chosen.
func (o comObject) itemPath() (string, hresult) {
	var name *uint16
	if hr := o.call(slotGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&name))); hr.failed() {
		return "", hr
	}
	defer func() { _, _, _ = win32.ProcCoTaskMemFree.Call(uintptr(unsafe.Pointer(name))) }()
	path, ok := fromUTF16(name)
	if !ok {
		return "", eFail
	}
	return path, 0
}

func fromUTF16(p *uint16) (string, bool) {
	text := win32.UTF16PtrToString(p)
	for _, unit := range utf16.Encode([]rune(text)) {
		if unit != *p {
			return "", false
		}
		p = (*uint16)(unsafe.Add(unsafe.Pointer(p), 2))
	}
	return text, true
}

var (
	clsidFileOpenDialog = syscall.GUID{Data1: 0xdc1c5a9c, Data2: 0xe88a, Data3: 0x4dde, Data4: [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
	clsidFileSaveDialog = syscall.GUID{Data1: 0xc0b4e2f3, Data2: 0xba21, Data3: 0x4773, Data4: [8]byte{0x8d, 0xba, 0x33, 0x5e, 0xc9, 0x46, 0xeb, 0x8b}}
	iidFileOpenDialog   = syscall.GUID{Data1: 0xd57c7288, Data2: 0xd4ad, Data3: 0x4768, Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
	iidFileSaveDialog   = syscall.GUID{Data1: 0x84bccd23, Data2: 0x5fde, Data3: 0x4cdb, Data4: [8]byte{0xae, 0xa4, 0xaf, 0x64, 0xb8, 0x3d, 0x78, 0xab}}
	iidShellItem        = syscall.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
)

// iDialog is IDialog, with the DialogInner in it.
type iDialog struct {
	comObject
	parent uintptr
}

// newIDialog is new_open_dialog and new_save_dialog.
func newIDialog(opt *AsyncFileDialog, open bool) (iDialog, hresult) {
	const inprocServer = 0x1
	class, iid := &clsidFileSaveDialog, &iidFileSaveDialog
	if open {
		class, iid = &clsidFileOpenDialog, &iidFileOpenDialog
	}
	var object uintptr
	r, _, _ := win32.ProcCoCreateInstance.Call(uintptr(unsafe.Pointer(class)), 0, inprocServer,
		uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&object)))
	if hr := hresult(r); hr.failed() {
		return iDialog{}, hr
	}
	d := iDialog{comObject: comObject(object)}
	if opt.parent != nil {
		d.parent = opt.parent.HWND
	}
	return d, 0
}

// setText calls a function that takes one string.
func (d iDialog) setText(slot uintptr, text string) hresult {
	wide := strToVecU16(text)
	return d.call(slot, uintptr(unsafe.Pointer(&wide[0])))
}

// filterSpec is COMDLG_FILTERSPEC.
type filterSpec struct{ name, spec *uint16 }

// addFilters is add_filters.
func (d iDialog) addFilters(filters []Filter) hresult {
	if len(filters) > 0 && len(filters[0].Extensions) > 0 {
		if hr := d.setText(slotSetDefaultExtension, filters[0].Extensions[0]); hr.failed() {
			return hr
		}
	}
	var specs []filterSpec
	for _, f := range winFilters(filters) {
		name, spec := strToVecU16(f[0]), strToVecU16(f[1])
		specs = append(specs, filterSpec{&name[0], &spec[0]})
	}
	hr := d.call(slotSetFileTypes, uintptr(len(specs)), uintptr(unsafe.Pointer(&specs[0])))
	runtime.KeepAlive(specs)
	return hr
}

// setPath is set_path.
func (d iDialog) setPath(path *string) hresult {
	if path == nil {
		return 0
	}
	wide := strToVecU16(strings.TrimPrefix(*path, `\\?\`))
	var item uintptr
	r, _, _ := procSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(&wide[0])), 0,
		uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item)))
	if hresult(r).failed() {
		return 0
	}
	defer comObject(item).release()
	// For some reason SetDefaultFolder(), does not guarantees default path, so we use SetFolder
	return d.call(slotSetFolder, item)
}

func (d iDialog) setOptional(slot uintptr, text *string) hresult {
	if text == nil {
		return 0
	}
	return d.setText(slot, *text)
}

// getResult is get_result.
func (d iDialog) getResult() (string, hresult) {
	var item uintptr
	if hr := d.call(slotGetResult, uintptr(unsafe.Pointer(&item))); hr.failed() {
		return "", hr
	}
	defer comObject(item).release()
	return comObject(item).itemPath()
}

// getResults is get_results.
func (d iDialog) getResults() ([]string, hresult) {
	var array uintptr
	if hr := d.call(slotGetResults, uintptr(unsafe.Pointer(&array))); hr.failed() {
		return nil, hr
	}
	items := comObject(array)
	defer items.release()
	var count uint32
	if hr := items.call(slotGetCount, uintptr(unsafe.Pointer(&count))); hr.failed() {
		return nil, hr
	}
	paths := make([]string, 0, count)
	for i := range count {
		var item uintptr
		if hr := items.call(slotGetItemAt, uintptr(i), uintptr(unsafe.Pointer(&item))); hr.failed() {
			return nil, hr
		}
		path, hr := comObject(item).itemPath()
		comObject(item).release()
		if hr.failed() {
			return nil, hr
		}
		paths = append(paths, path)
	}
	return paths, 0
}

// The five kinds of dialog. Upstream has a build function for each, which differ in this.
type fileDialogKind struct {
	open, files bool // files: filters and a file name
	options     uintptr
}

var (
	winPickFile    = fileDialogKind{open: true, files: true}
	winPickFiles   = fileDialogKind{open: true, files: true, options: fosAllowMultiSelect}
	winPickFolder  = fileDialogKind{open: true, options: fosPickFolders}
	winPickFolders = fileDialogKind{open: true, options: fosPickFolders | fosAllowMultiSelect}
	winSaveFile    = fileDialogKind{files: true}
)

// build is build_pick_file, build_save_file, build_pick_folder, build_pick_folders and build_pick_files.
func (kind fileDialogKind) build(opt *AsyncFileDialog) (iDialog, hresult) {
	d, hr := newIDialog(opt, kind.open)
	if hr.failed() {
		return d, hr
	}
	steps := []func() hresult{
		func() hresult { return d.setPath(opt.startingDirectory) },
		func() hresult { return d.setOptional(slotSetTitle, opt.title) },
	}
	if kind.files {
		steps = []func() hresult{
			func() hresult { return d.addFilters(opt.filters) },
			steps[0],
			func() hresult { return d.setOptional(slotSetFileName, opt.fileName) },
			steps[1],
		}
	}
	if kind.options != 0 {
		steps = append(steps, func() hresult { return d.call(slotSetOptions, kind.options) })
	}
	for _, step := range steps {
		if hr := step(); hr.failed() {
			d.release()
			return d, hr
		}
	}
	return d, 0
}

// showFileDialog is the run function in each of the five of FilePickerDialogImpl, FolderPickerDialogImpl and
// FileSaveDialogImpl. As there, an error is the same as a dialog that was cancelled.
func showFileDialog(opt AsyncFileDialog, kind fileDialogKind, get func(iDialog) hresult) bool {
	hr := initCom(func() hresult {
		d, hr := kind.build(&opt)
		if hr.failed() {
			return hr
		}
		defer d.release()
		if hr := d.call(slotShow, d.parent); hr.failed() {
			return hr
		}
		return get(d)
	})
	return !hr.failed()
}

func winPickOne(opt AsyncFileDialog, kind fileDialogKind) DialogFutureType[*string] {
	return future(opt.blocking, func() *string {
		var path string
		if !showFileDialog(opt, kind, func(d iDialog) (hr hresult) { path, hr = d.getResult(); return hr }) {
			return nil
		}
		return &path
	})
}

func winPickMany(opt AsyncFileDialog, kind fileDialogKind) DialogFutureType[[]string] {
	return future(opt.blocking, func() []string {
		var paths []string
		if !showFileDialog(opt, kind, func(d iDialog) (hr hresult) { paths, hr = d.getResults(); return hr }) {
			return nil
		}
		return paths
	})
}

func pickFileAsync(opt AsyncFileDialog) DialogFutureType[*string] {
	return winPickOne(opt, winPickFile)
}
func pickFilesAsync(opt AsyncFileDialog) DialogFutureType[[]string] {
	return winPickMany(opt, winPickFiles)
}
func pickFolderAsync(opt AsyncFileDialog) DialogFutureType[*string] {
	return winPickOne(opt, winPickFolder)
}
func pickFoldersAsync(opt AsyncFileDialog) DialogFutureType[[]string] {
	return winPickMany(opt, winPickFolders)
}
func saveFileAsync(opt AsyncFileDialog) DialogFutureType[*string] {
	return winPickOne(opt, winSaveFile)
}
