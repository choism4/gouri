//go:build linux && !android

// SPDX-License-Identifier: MIT

package rfd

import (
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
