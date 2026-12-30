//go:build darwin && !ios

// SPDX-License-Identifier: MIT
//
// Translated from rfd 0.17.2, src/backend/macos/{message_dialog,modal_future,file_dialog}.rs,
// file_dialog/panel_ffi.rs, utils.rs and utils/{focus_manager,policy_manager,user_alert}.rs.

package rfd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	modalResponseOK = 1

	activationPolicyAccessory  = 1
	activationPolicyProhibited = 2
)

func send(id pureobjc.ID, sel string, args ...any) pureobjc.ID {
	return id.Send(objc.Sel(sel), args...)
}

func class(name string) pureobjc.ID { return pureobjc.ID(objc.Class(name)) }

func sharedApplication() pureobjc.ID { return send(class("NSApplication"), "sharedApplication") }

// activateCocoaMultithreading is activate_cocoa_multithreading: AppKit takes its locks once there has been an
// NSThread.
func activateCocoaMultithreading() {
	thread := send(class("NSThread"), "new")
	send(thread, "start")
	objc.Release(thread)
}

// windowFromRawWindowHandle is window_from_raw_window_handle, for a caller that releases it. Upstream panics if
// the view has left its window; here that is no window.
func windowFromRawWindowHandle(h *RawWindowHandle) pureobjc.ID {
	if h == nil || h.NSView == 0 {
		return 0
	}
	return objc.Retain(send(pureobjc.ID(h.NSView), "window"))
}

// focusManager is FocusManager.
type focusManager struct{ keyWindow pureobjc.ID }

func newFocusManager() focusManager {
	return focusManager{objc.Retain(send(sharedApplication(), "keyWindow"))}
}

func (f focusManager) drop() {
	if f.keyWindow != 0 {
		send(f.keyWindow, "makeKeyAndOrderFront:", pureobjc.ID(0))
		objc.Release(f.keyWindow)
	}
}

// policyManager is PolicyManager.
type policyManager struct{ initial int }

func newPolicyManager() policyManager {
	initial := pureobjc.Send[int](sharedApplication(), objc.Sel("activationPolicy"))
	if initial == activationPolicyProhibited {
		send(sharedApplication(), "setActivationPolicy:", activationPolicyAccessory)
	}
	return policyManager{initial}
}

func (p policyManager) drop() { send(sharedApplication(), "setActivationPolicy:", p.initial) }

// modal is AsModal and InnerModal: an NSAlert or an NSSavePanel with what must be put back after it.
type modal struct {
	id     pureobjc.ID // retained
	parent pureobjc.ID // retained
	focus  focusManager
	policy policyManager
}

func (m *modal) drop() {
	objc.Release(m.id)
	objc.Release(m.parent)
	m.focus.drop()
	m.policy.drop()
}

// newModalFuture is ModalFuture::new, or with blocking the run of Alert and Panel, without their sheet. win is retained
// and released here.
func newModalFuture[R any](ctx context.Context, blocking bool, win pureobjc.ID, buildModal func() *modal, cb func(*modal, int) R) DialogFutureType[R] {
	answer := make(chan R, 1)
	// run_on_main of dispatch2, around all of it.
	objc.DispatchMainSync(func() {
		activateCocoaMultithreading()

		var m *modal
		var stop func() bool
		dialogCallback := func(result int) {
			taken := m
			m = nil
			if taken == nil {
				return
			}
			if stop != nil {
				stop()
			}
			data := cb(taken, result)
			taken.drop()
			answer <- data
		}

		app := sharedApplication()
		if win == 0 {
			win = send(app, "mainWindow")
			if win == 0 {
				win = send(send(app, "windows"), "firstObject")
			}
			objc.Retain(win)
		}
		defer objc.Release(win)

		// if async exec is possible start sheet modal
		// otherwise fallback to sync
		m = buildModal()
		if !blocking && pureobjc.Send[bool](app, objc.Sel("isRunning")) && win != 0 {
			completion := pureobjc.NewBlock(func(_ pureobjc.Block, result int) {
				objc.AutoreleasePool(func() { dialogCallback(result) })
			})
			defer completion.Release()
			send(m.id, "beginSheetModalForWindow:completionHandler:", win, completion)
			if ctx.Done() != nil && m != nil {
				stop = context.AfterFunc(ctx, func() {
					objc.DispatchMainAsync(func() {
						if m != nil {
							send(win, "endSheet:returnCode:", send(m.id, "window"), 0)
						}
					})
				})
			}
		} else {
			if !blocking {
				fmt.Fprint(os.Stderr, "\n Hi! It looks like you are running async dialog in unsupported environment, I will fallback to sync dialog for you. \n\n")
			}
			dialogCallback(pureobjc.Send[int](m.id, objc.Sel("runModal")))
		}
	})
	return func() R { return <-answer }
}

// ---- messages ------------------------------------------------------------------

// newAlert is Alert::new.
func newAlert(opt AsyncMessageDialog) *modal {
	policy := newPolicyManager()
	alert := send(class("NSAlert"), "new")
	send(alert, "setAlertStyle:", alertStyle(opt.level))
	for _, title := range alertButtons(opt.buttons) {
		send(alert, "addButtonWithTitle:", objc.NSString(title))
	}
	send(alert, "setMessageText:", objc.NSString(opt.title))
	send(alert, "setInformativeText:", objc.NSString(opt.description))
	return &modal{id: alert, focus: newFocusManager(), policy: policy, parent: windowFromRawWindowHandle(opt.parent)}
}

// showAsync is AsyncMessageDialogImpl::show_async.
func showAsync(ctx context.Context, opt AsyncMessageDialog) DialogFutureType[MessageDialogResult] {
	if opt.parent == nil && !opt.blocking {
		return asyncPopDialog(opt)
	}
	return newModalFuture(ctx, opt.blocking, windowFromRawWindowHandle(opt.parent),
		func() *modal { return newAlert(opt) },
		func(_ *modal, ret int) MessageDialogResult {
			return alertResult(opt.buttons, ret-alertFirstButtonReturn)
		})
}

var userNotificationDisplayAlert = sync.OnceValue(func() (f func(timeout float64, flags uintptr, icon, sound, localization, header, message, defaultButton, alternate, other pureobjc.ID, response *uintptr) int32) {
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	purego.RegisterLibFunc(&f, cf, "CFUserNotificationDisplayAlert")
	return f
})

// asyncPopDialog is async_pop_dialog with UserAlert: the system shows the alert, on behalf of no window.
func asyncPopDialog(opt AsyncMessageDialog) DialogFutureType[MessageDialogResult] {
	answer := make(chan MessageDialogResult, 1)
	spawnThread(func() {
		objc.AutoreleasePool(func() {
			var titles [3]pureobjc.ID
			for i, title := range userAlertButtons(opt.buttons) {
				if title != nil {
					titles[i] = objc.NSString(*title)
				}
			}
			var response uintptr
			failed := userNotificationDisplayAlert()(0, alertLevel(opt.level), 0, 0, 0, objc.NSString(opt.title),
				objc.NSString(opt.description), titles[0], titles[1], titles[2], &response)
			if failed != 0 || response == userNotificationCancelResponse {
				answer <- MessageDialogResult{Kind: ResultCancel}
				return
			}
			answer <- alertResult(opt.buttons, int(response))
		})
	})
	return func() MessageDialogResult { return <-answer }
}

// ---- files ---------------------------------------------------------------------

var shieldingWindowLevel = sync.OnceValue(func() (f func() int32) {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	purego.RegisterLibFunc(&f, cg, "CGShieldingWindowLevel")
	return f
})

// panelKind is what differs between build_pick_file, build_save_file, build_pick_folder, build_pick_folders and
// build_pick_files.
type panelKind struct {
	save, folders, multiple bool
}

// newPanel is one of the five, with Panel::new at the end.
func newPanel(opt *AsyncFileDialog, kind panelKind) *modal {
	var panel pureobjc.ID
	if kind.save {
		panel = send(class("NSSavePanel"), "savePanel")
	} else {
		panel = send(class("NSOpenPanel"), "openPanel")
	}
	objc.Retain(panel)

	if !kind.folders && len(opt.filters) > 0 {
		array := send(class("NSMutableArray"), "array")
		for _, filter := range opt.filters {
			for _, ext := range filter.Extensions {
				send(array, "addObject:", objc.NSString(ext))
			}
		}
		send(panel, "setAllowedFileTypes:", array)
	}
	if opt.startingDirectory != nil {
		url := send(class("NSURL"), "fileURLWithPath:isDirectory:",
			objc.NSString(panelPath(*opt.startingDirectory, opt.fileName)), true)
		send(panel, "setDirectoryURL:", url)
	}
	if opt.fileName != nil && !kind.folders && !kind.multiple {
		send(panel, "setNameFieldStringValue:", objc.NSString(*opt.fileName))
	}
	if opt.title != nil {
		send(panel, "setMessage:", objc.NSString(*opt.title))
	}
	if opt.canCreateDirectories != nil || kind.folders {
		send(panel, "setCanCreateDirectories:", opt.canCreateDirectories == nil || *opt.canCreateDirectories)
	}
	if !kind.save {
		send(panel, "setCanChooseDirectories:", kind.folders)
		send(panel, "setCanChooseFiles:", !kind.folders)
		if kind.multiple {
			send(panel, "setAllowsMultipleSelection:", true)
		}
	}

	m := &modal{id: panel, policy: newPolicyManager(), focus: newFocusManager()}
	send(panel, "setLevel:", int(shieldingWindowLevel()()))
	m.parent = windowFromRawWindowHandle(opt.parent)
	return m
}

// panelPath is what set_path makes of the directory and the file name.
func panelPath(path string, fileName *string) string {
	// if file_name is some, and path is a dir
	if fileName != nil {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			if filepath.IsAbs(*fileName) { // PathBuf::push
				return *fileName
			}
			// add a name to the end of path
			return strings.TrimSuffix(path, "/") + "/" + *fileName
		}
	}
	return path
}

func urlPath(url pureobjc.ID) string { return objc.GoString(send(url, "path")) }

func panelFuture[R any](opt AsyncFileDialog, kind panelKind, result func(*modal) R) DialogFutureType[R] {
	return newModalFuture(context.Background(), opt.blocking, windowFromRawWindowHandle(opt.parent),
		func() *modal { return newPanel(&opt, kind) },
		func(m *modal, ret int) (none R) {
			if ret == modalResponseOK {
				return result(m)
			}
			return none
		})
}

// getResult is Panel::get_result.
func (m *modal) getResult() *string {
	path := urlPath(send(m.id, "URL"))
	return &path
}

// getResults is Panel::get_results.
func (m *modal) getResults() []string {
	urls := send(m.id, "URLs")
	count := pureobjc.Send[uint](urls, objc.Sel("count"))
	paths := make([]string, 0, count)
	for i := range count {
		paths = append(paths, urlPath(send(urls, "objectAtIndex:", i)))
	}
	return paths
}

func pickFileAsync(opt AsyncFileDialog) DialogFutureType[*string] {
	return panelFuture(opt, panelKind{}, (*modal).getResult)
}

func pickFilesAsync(opt AsyncFileDialog) DialogFutureType[[]string] {
	return panelFuture(opt, panelKind{multiple: true}, (*modal).getResults)
}

func pickFolderAsync(opt AsyncFileDialog) DialogFutureType[*string] {
	return panelFuture(opt, panelKind{folders: true}, (*modal).getResult)
}

func pickFoldersAsync(opt AsyncFileDialog) DialogFutureType[[]string] {
	return panelFuture(opt, panelKind{folders: true, multiple: true}, (*modal).getResults)
}

func saveFileAsync(opt AsyncFileDialog) DialogFutureType[*string] {
	return panelFuture(opt, panelKind{save: true}, (*modal).getResult)
}
