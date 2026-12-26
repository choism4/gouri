//go:build linux && !android

// SPDX-License-Identifier: MIT

package rfd

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"
)

func TestGTKRejectsNonUTF8Filename(t *testing.T) {
	old := gtk
	defer func() { gtk = old }()
	bad, good := []byte{'a', 0xff, 0}, []byte{'b', 0}
	names := &slist{data: unsafe.Pointer(&bad[0]), next: &slist{data: unsafe.Pointer(&good[0])}}
	var freed, lists int
	gtk.filename = func(uintptr) *byte { return &bad[0] }
	gtk.filenames = func(uintptr) *slist { return names }
	gtk.free = func(unsafe.Pointer) { freed++ }
	gtk.slistFree = func(*slist) { lists++ }

	d := gtkFileDialog(1)
	if path := d.getResult(); path != nil {
		t.Errorf("returned unrepresentable path %q", *path)
	}
	if paths := d.getResults(); len(paths) != 1 || paths[0] != "b" {
		t.Errorf("multiple selection returned %q", paths)
	}
	if freed != 3 || lists != 1 {
		t.Errorf("freed %d names and %d lists", freed, lists)
	}
	gtk.filename = func(uintptr) *byte { return nil } // the file is on another computer
	if path := d.getResult(); path != nil {
		t.Errorf("no path is %q", *path)
	}
}

func TestGTKAllFilesIncludesExtensionless(t *testing.T) {
	old := gtk
	defer func() { gtk = old }()
	var patterns []string
	gtk.filterNew = func() uintptr { return 1 }
	gtk.filterSetName = func(uintptr, string) {}
	gtk.filterAddPattern = func(_ uintptr, p string) { patterns = append(patterns, p) }
	gtk.addFilter = func(uintptr, uintptr) {}
	filters := []Filter{{Name: "All Files", Extensions: []string{"*"}}, {Name: "Text", Extensions: []string{"txt"}}}
	addGtkFilters(1, filters, true)
	if len(patterns) != 2 || patterns[0] != "*" || patterns[1] != "*.txt" {
		t.Fatalf("GTK patterns %q", patterns)
	}
	patterns = nil
	addGtkFilters(1, filters, false)
	if len(patterns) != 2 || patterns[0] != "*.*" || patterns[1] != "*.txt" {
		t.Fatalf("rfd patterns %q", patterns)
	}
}

// TestGTKFileNames has what CString::new refuses, and the names of a dialog that saves.
func TestGTKFileNames(t *testing.T) {
	old := gtk
	defer func() { gtk = old }()
	var calls []string
	say := func(name string) func(uintptr, string) {
		return func(_ uintptr, text string) { calls = append(calls, name+" "+text) }
	}
	returning := func(f func(uintptr, string)) func(uintptr, string) int32 {
		return func(d uintptr, text string) int32 { f(d, text); return 1 }
	}
	gtk.fileChooserNew = func(string, uintptr, int32, uintptr, uintptr) uintptr { return 1 }
	gtk.setOverwrite = func(uintptr, int32) {}
	gtk.filterNew = func() uintptr { return 1 }
	gtk.filterSetName, gtk.filterAddPattern = say("filter"), say("pattern")
	gtk.addFilter = func(uintptr, uintptr) {}
	gtk.setFilename, gtk.setCurrentFolder, gtk.setCurrentName = returning(say("file")), returning(say("folder")), say("name")

	// link/.. is the folder above the one that the link leads to.
	root := t.TempDir()
	if err := errors.Join(os.MkdirAll(filepath.Join(root, "real", "deep"), 0o700), os.MkdirAll(filepath.Join(root, "here"), 0o700),
		os.Symlink(filepath.Join(root, "real", "deep"), filepath.Join(root, "here", "link")), os.WriteFile(filepath.Join(root, "real", "a"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	here, zero := filepath.Join(root, "here"), "a\x00b"
	for _, tc := range []struct {
		action int32
		folder *string
		name   string
		want   []string
	}{
		{gtkActionSave, &here, "link/../a", []string{"folder " + here, "file " + here + "/link/../a"}},
		{gtkActionSave, &here, "new", []string{"folder " + here, "name new"}},
		{gtkActionSave, &here, "a\x00b", []string{"folder " + here}},
		{gtkActionSave, nil, "/a", []string{"name /a"}},
		{gtkActionOpen, &here, "a", []string{"folder " + here, "file " + here + "/a"}},
		{gtkActionOpen, &here, "/a", []string{"folder " + here, "file /a"}},
		{gtkActionOpen, nil, "a\x00b", nil},
		{gtkActionOpen, &zero, "/a", []string{"file /a"}},
	} {
		calls = nil
		newGtkFileDialog(&AsyncFileDialog{startingDirectory: tc.folder, fileName: &tc.name}, "", tc.action, false)
		if !slices.Equal(calls, tc.want) {
			t.Errorf("%q: %q, want %q", tc.name, calls, tc.want)
		}
	}
	calls = nil
	addGtkFilters(1, []Filter{{Name: "a\x00b", Extensions: []string{"x"}}, {Name: "c", Extensions: []string{"d\x00", "e"}}}, false)
	if want := []string{"filter c", "pattern *.e"}; !slices.Equal(calls, want) {
		t.Errorf("filters %q, want %q", calls, want)
	}
}

func TestGTKMessageIsNoFormat(t *testing.T) {
	old := gtk
	defer func() { gtk = old }()
	var texts []string
	gtk.messageDialogNew = func(_ uintptr, _, _, _ int32, format, title string) uintptr {
		texts = append(texts, format, title)
		return 1
	}
	gtk.messageArea = func(uintptr) uintptr { return 1 }
	gtk.children = func(uintptr) *slist { return nil }
	gtk.listFree = func(*slist) {}
	gtk.setTitle = func(uintptr, string) {}
	gtk.formatSecondary = func(_ uintptr, format, message string) { texts = append(texts, format, message) }
	newGtkMessageDialog(AsyncMessageDialog{title: "50 %s", description: "100 %n"})
	if want := []string{"%s", "50 %s", "%s", "100 %n"}; !slices.Equal(texts, want) {
		t.Errorf("%q, want %q", texts, want)
	}
}
