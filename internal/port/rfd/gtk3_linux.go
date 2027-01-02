//go:build linux && !android

// SPDX-License-Identifier: MIT
//
// Translated from rfd 0.17.2, src/backend/gtk3/{message_dialog,gtk_future,file_dialog,utils}.rs and
// file_dialog/dialog_ffi.rs.

package rfd

import (
	"context"
	"os"
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/sys/gobject"
	"github.com/ebitengine/purego"
)

const (
	gtkDialogModal = 1

	gtkMessageInfo    = 0
	gtkMessageWarning = 1
	gtkMessageError   = 3

	gtkActionOpen         = 0
	gtkActionSave         = 1
	gtkActionSelectFolder = 2
)

// slist is GSList and GList, as far as both are the same.
type slist struct {
	data unsafe.Pointer
	next *slist
}

var gtk struct {
	g *gobject.API

	messageDialogNew func(parent uintptr, flags, level, buttons int32, format, title string) uintptr
	formatSecondary  func(dialog uintptr, format, text string)
	messageArea      func(dialog uintptr) uintptr
	children         func(container uintptr) *slist
	labelGetType     func() uintptr
	setSelectable    func(label uintptr, on int32)
	setTitle         func(window uintptr, title string)
	addButton        func(dialog uintptr, label string, response int32) uintptr
	showAll          func(widget uintptr)
	widgetDestroy    func(widget uintptr)
	initCheck        func(argc, argv uintptr) int32
	iterate          func(block int32) int32

	fileChooserNew   func(title string, parent uintptr, action int32, accept, cancel uintptr) uintptr
	nativeShow       func(dialog uintptr)
	nativeDestroy    func(dialog uintptr)
	filterNew        func() uintptr
	filterSetName    func(filter uintptr, name string)
	filterAddPattern func(filter uintptr, pattern string)
	addFilter        func(chooser, filter uintptr)
	setFilename      func(chooser uintptr, name string) int32
	setCurrentName   func(chooser uintptr, name string)
	setCurrentFolder func(chooser uintptr, path string) int32
	setOverwrite     func(chooser uintptr, on int32)
	setMultiple      func(chooser uintptr, on int32)
	filename         func(chooser uintptr) *byte
	filenames        func(chooser uintptr) *slist

	free      func(unsafe.Pointer)
	slistFree func(*slist)
	listFree  func(*slist)
	connect   func(object uintptr, signal string, trampoline, data, destroy uintptr, flags uint32) uint64

	onResponse, onDestroy uintptr
}

var loadGtk = sync.OnceValue(func() error {
	g, err := gobject.Load()
	if err != nil {
		return err
	}
	gtk.g = g
	for name, funcs := range map[string]map[string]any{
		"libgtk-3.so.0": {
			"gtk_message_dialog_new":                         &gtk.messageDialogNew,
			"gtk_message_dialog_format_secondary_text":       &gtk.formatSecondary,
			"gtk_message_dialog_get_message_area":            &gtk.messageArea,
			"gtk_container_get_children":                     &gtk.children,
			"gtk_label_get_type":                             &gtk.labelGetType,
			"gtk_label_set_selectable":                       &gtk.setSelectable,
			"gtk_window_set_title":                           &gtk.setTitle,
			"gtk_dialog_add_button":                          &gtk.addButton,
			"gtk_widget_show_all":                            &gtk.showAll,
			"gtk_widget_destroy":                             &gtk.widgetDestroy,
			"gtk_init_check":                                 &gtk.initCheck,
			"gtk_main_iteration_do":                          &gtk.iterate,
			"gtk_file_chooser_native_new":                    &gtk.fileChooserNew,
			"gtk_native_dialog_show":                         &gtk.nativeShow,
			"gtk_native_dialog_destroy":                      &gtk.nativeDestroy,
			"gtk_file_filter_new":                            &gtk.filterNew,
			"gtk_file_filter_set_name":                       &gtk.filterSetName,
			"gtk_file_filter_add_pattern":                    &gtk.filterAddPattern,
			"gtk_file_chooser_add_filter":                    &gtk.addFilter,
			"gtk_file_chooser_set_filename":                  &gtk.setFilename,
			"gtk_file_chooser_set_current_name":              &gtk.setCurrentName,
			"gtk_file_chooser_set_current_folder":            &gtk.setCurrentFolder,
			"gtk_file_chooser_set_do_overwrite_confirmation": &gtk.setOverwrite,
			"gtk_file_chooser_set_select_multiple":           &gtk.setMultiple,
			"gtk_file_chooser_get_filename":                  &gtk.filename,
			"gtk_file_chooser_get_filenames":                 &gtk.filenames,
		},
		"libglib-2.0.so.0": {
			"g_free":       &gtk.free,
			"g_slist_free": &gtk.slistFree,
			"g_list_free":  &gtk.listFree,
		},
		"libgobject-2.0.so.0": {"g_signal_connect_data": &gtk.connect},
	} {
		if err := gobject.Bind(name, funcs); err != nil {
			return err
		}
	}
	gtk.onResponse = purego.NewCallback(func(_ uintptr, response int32, key uintptr) {
		if fn, ok := responses.Load(key); ok {
			fn.(func(int32))(response)
		}
	})
	gtk.onDestroy = purego.NewCallback(func(key, _ uintptr) { responses.Delete(key) })
	return nil
})

// responses are the closures of connect_response, by the number that GTK keeps instead.
var (
	responses    sync.Map
	lastResponse uintptr // on the thread of GTK
)

func connectResponse(dialog uintptr, fn func(int32)) {
	lastResponse++
	responses.Store(lastResponse, fn)
	gtk.connect(dialog, "response", gtk.onResponse, lastResponse, gtk.onDestroy, 0)
}

// gtkDialog is AsGtkDialog.
type gtkDialog interface {
	ptr() uintptr
	show()
	drop()
}

// newGtkDialogFuture is GtkDialogFuture::new. Upstream has GtkGlobalThread iterate the default main context
// from a thread of its own, for programs that have no GTK. The application that calls this owns that context
// and iterates it, so the thread would wait at it for ever: g_idle_add runs build where upstream does. With blocking the
// caller is the one who iterates it, and goes on with that until the answer is there, as gtk_dialog_run does.
func newGtkDialogFuture[D gtkDialog, R any](blocking bool, build func() D, cb func(D, int32) R) DialogFutureType[R] {
	answer := make(chan R, 1)
	if err := loadGtk(); err != nil {
		panic(err)
	}
	if blocking && gtk.initCheck(0, 0) == 0 { // the application may not have begun, and there may be no display
		var none D
		return func() R { return cb(none, gtkResponseDeleteEvent) }
	}
	gtk.g.Idle(func() bool {
		dialog := build()
		dialog.show()
		done := false
		connectResponse(dialog.ptr(), func(response int32) {
			if done {
				return
			}
			done = true
			data := cb(dialog, response)
			dialog.drop()
			answer <- data
		})
		return false
	})
	return func() R {
		for blocking && len(answer) == 0 {
			gtk.iterate(1)
		}
		return <-answer
	}
}

// ---- messages ------------------------------------------------------------------

type gtkMessageDialog uintptr

func (d gtkMessageDialog) ptr() uintptr { return uintptr(d) }
func (d gtkMessageDialog) show()        { gtk.showAll(uintptr(d)) }
func (d gtkMessageDialog) drop()        { gtk.widgetDestroy(uintptr(d)) }

// newGtkMessageDialog is GtkMessageDialog::new.
func newGtkMessageDialog(opt AsyncMessageDialog) gtkMessageDialog {
	level := map[MessageLevel]int32{Info: gtkMessageInfo, Warning: gtkMessageWarning, Error: gtkMessageError}[opt.level]
	system, custom := gtkButtons(opt.buttons)
	dialog := gtk.messageDialogNew(0, gtkDialogModal, level, system, "%s", opt.title)
	setChildLabelsSelectable(dialog)
	// Also set the window title, otherwise it would be empty
	gtk.setTitle(dialog, opt.title)
	for _, button := range custom {
		gtk.addButton(dialog, button.label, button.response)
	}
	// Upstream passes the description as the format, where a percent sign reads arguments that are not there.
	gtk.formatSecondary(dialog, "%s", opt.description)
	return gtkMessageDialog(dialog)
}

// setChildLabelsSelectable is set_child_labels_selectable.
func setChildLabelsSelectable(dialog uintptr) {
	children := gtk.children(gtk.messageArea(dialog))
	for child := children; child != nil; child = child.next {
		// GTypeInstance starts with its class, and GTypeClass with its type.
		if **(**uintptr)(child.data) == gtk.labelGetType() {
			gtk.setSelectable(uintptr(child.data), 1)
		}
	}
	gtk.listFree(children)
}

// showAsync is AsyncMessageDialogImpl::show_async.
func showAsync(_ context.Context, opt AsyncMessageDialog) DialogFutureType[MessageDialogResult] {
	return newGtkDialogFuture(opt.blocking, func() gtkMessageDialog { return newGtkMessageDialog(opt) },
		func(_ gtkMessageDialog, response int32) MessageDialogResult { return gtkResult(response) })
}

// ---- files ---------------------------------------------------------------------

type gtkFileDialog uintptr

func (d gtkFileDialog) ptr() uintptr { return uintptr(d) }
func (d gtkFileDialog) show()        { gtk.nativeShow(uintptr(d)) }

// drop also gives back the reference that gtk_file_chooser_native_new returned, which upstream leaks.
func (d gtkFileDialog) drop() {
	gtk.nativeDestroy(uintptr(d))
	gtk.g.Unref(uintptr(d))
}

// newGtkFileDialog is the five build functions, which differ in the action and in this order of calls.
func newGtkFileDialog(opt *AsyncFileDialog, title string, action int32, multiple bool) gtkFileDialog {
	if opt.title != nil {
		title = *opt.title
	}
	// passing null for the texts will use the default text, which has full support for i18n
	dialog := gtk.fileChooserNew(title, 0, action, 0, 0)
	if action == gtkActionSave {
		gtk.setOverwrite(dialog, 1)
	}
	if multiple {
		gtk.setMultiple(dialog, 1)
	}
	if action != gtkActionSelectFolder {
		addGtkFilters(dialog, opt.filters, opt.gtkAllFiles)
	}
	// CString::new refuses a text with a zero in it, and the dialog does without it.
	isC := func(text string) bool { return !strings.Contains(text, "\x00") }
	if opt.startingDirectory != nil && isC(*opt.startingDirectory) {
		gtk.setCurrentFolder(dialog, *opt.startingDirectory)
	}
	if opt.fileName == nil {
		return gtkFileDialog(dialog)
	}
	path, edited := *opt.fileName, action != gtkActionSave
	if opt.startingDirectory != nil {
		path = rustpath.Unix.Join(*opt.startingDirectory, path) // which keeps ".." for the system
		if !edited {
			_, err := os.Stat(path)
			edited = err == nil
		}
	}
	if !isC(*opt.fileName) || edited && !isC(path) {
		return gtkFileDialog(dialog)
	}
	if edited {
		// the user edited an existing document
		gtk.setFilename(dialog, path)
	} else {
		// the user just created a new document
		gtk.setCurrentName(dialog, *opt.fileName)
	}
	return gtkFileDialog(dialog)
}

// addGtkFilters is add_filters.
func addGtkFilters(dialog uintptr, filters []Filter, allFiles bool) {
	for _, f := range filters {
		if strings.Contains(f.Name, "\x00") {
			continue
		}
		filter := gtk.filterNew()
		gtk.filterSetName(filter, f.Name)
		for _, ext := range f.Extensions {
			if strings.Contains(ext, "\x00") {
				continue
			}
			pattern := "*." + ext
			if allFiles && ext == "*" {
				pattern = "*"
			}
			gtk.filterAddPattern(filter, pattern)
		}
		gtk.addFilter(dialog, filter)
	}
}

func takeString(s *byte) *string {
	defer gtk.free(unsafe.Pointer(s))
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(s), n)) != 0 {
		n++
	}
	path := string(unsafe.Slice(s, n))
	if !utf8.ValidString(path) {
		return nil
	}
	return &path
}

// getResult is get_result. A file that is not on this computer has no path.
func (d gtkFileDialog) getResult() *string {
	name := gtk.filename(uintptr(d))
	if name == nil {
		return nil
	}
	return takeString(name)
}

// getResults is get_results.
func (d gtkFileDialog) getResults() []string {
	names := gtk.filenames(uintptr(d))
	defer gtk.slistFree(names)
	paths := []string{}
	for item := names; item != nil; item = item.next {
		if item.data != nil {
			if path := takeString((*byte)(item.data)); path != nil {
				paths = append(paths, *path)
			}
		}
	}
	return paths
}

func gtkFileFuture[R any](opt AsyncFileDialog, title string, action int32, multiple bool, result func(gtkFileDialog) R) DialogFutureType[R] {
	return newGtkDialogFuture(opt.blocking, func() gtkFileDialog { return newGtkFileDialog(&opt, title, action, multiple) },
		func(d gtkFileDialog, response int32) (none R) {
			if response == gtkResponseAccept {
				return result(d)
			}
			return none
		})
}

func pickFileAsync(opt AsyncFileDialog) DialogFutureType[*string] {
	return gtkFileFuture(opt, "Open File", gtkActionOpen, false, gtkFileDialog.getResult)
}

func pickFilesAsync(opt AsyncFileDialog) DialogFutureType[[]string] {
	return gtkFileFuture(opt, "Open File", gtkActionOpen, true, gtkFileDialog.getResults)
}

func pickFolderAsync(opt AsyncFileDialog) DialogFutureType[*string] {
	return gtkFileFuture(opt, "Select Folder", gtkActionSelectFolder, false, gtkFileDialog.getResult)
}

func pickFoldersAsync(opt AsyncFileDialog) DialogFutureType[[]string] {
	return gtkFileFuture(opt, "Select Folder", gtkActionSelectFolder, true, gtkFileDialog.getResults)
}

func saveFileAsync(opt AsyncFileDialog) DialogFutureType[*string] {
	return gtkFileFuture(opt, "Save File", gtkActionSave, false, gtkFileDialog.getResult)
}
