// SPDX-License-Identifier: CC0-1.0
//
// Translated from notify 8.2.2, src/lib.rs and src/error.rs, and notify-types 2.3.1, src/event.rs.

// Package notify translates notify 8.2.2: it tells what happens to files, with the means of each system.
package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/rustio"
)

// Kind is EventKind. JSON has it as notify does with serialization-compat-6.
type Kind struct{ Type, Kind, Mode string }

// The kinds that the systems report.
var (
	Any            = Kind{Type: "any"}
	Other          = Kind{Type: "other"}
	Open           = Kind{"access", "open", "any"}
	CloseRead      = Kind{"access", "close", "read"}
	CloseWrite     = Kind{"access", "close", "write"}
	CreateAny      = Kind{Type: "create", Kind: "any"}
	CreateFile     = Kind{Type: "create", Kind: "file"}
	CreateFolder   = Kind{Type: "create", Kind: "folder"}
	CreateOther    = Kind{Type: "create", Kind: "other"}
	RemoveAny      = Kind{Type: "remove", Kind: "any"}
	RemoveFile     = Kind{Type: "remove", Kind: "file"}
	RemoveFolder   = Kind{Type: "remove", Kind: "folder"}
	RemoveOther    = Kind{Type: "remove", Kind: "other"}
	ModifyAny      = Kind{Type: "modify", Kind: "any"}
	DataAny        = Kind{"modify", "data", "any"}
	DataContent    = Kind{"modify", "data", "content"}
	MetadataAny    = Kind{"modify", "metadata", "any"}
	MetadataOther  = Kind{"modify", "metadata", "other"}
	MetadataOwner  = Kind{"modify", "metadata", "ownership"}
	MetadataXattrs = Kind{"modify", "metadata", "extended"}
	RenameAny      = Kind{"modify", "rename", "any"}
	RenameFrom     = Kind{"modify", "rename", "from"}
	RenameTo       = Kind{"modify", "rename", "to"}
	RenameBoth     = Kind{"modify", "rename", "both"}
)

func (k Kind) MarshalJSON() ([]byte, error) {
	if k.Kind == "" {
		return json.Marshal(k.Type)
	}
	return json.Marshal(map[string]any{k.Type: struct {
		Kind string `json:"kind"`
		Mode string `json:"mode,omitempty"`
	}{k.Kind, k.Mode}})
}

// Event is Event. Tracker connects the two sides of a rename.
type Event struct {
	Kind    Kind
	Paths   []string
	Tracker *uint32
	Rescan  bool // events were lost
	Info    string
}

func (e Event) MarshalJSON() ([]byte, error) {
	type attrs struct {
		Tracker *uint32 `json:"tracker,omitempty"`
		Flag    string  `json:"flag,omitempty"`
		Info    string  `json:"info,omitempty"`
	}
	a := attrs{Tracker: e.Tracker, Info: e.Info}
	if e.Rescan {
		a.Flag = "Rescan"
	}
	paths := e.Paths
	if paths == nil {
		paths = []string{}
	}
	return json.Marshal(struct {
		Type  Kind     `json:"type"`
		Paths []string `json:"paths"`
		Attrs attrs    `json:"attrs"`
	}{e.Kind, paths, a})
}

// Error is Error.
type Error struct {
	Err   error
	Paths []string
}

// The errors with a name in notify.
var (
	ErrPathNotFound  = errors.New("No path was found.")           //nolint:staticcheck // the text of notify
	ErrMaxFilesWatch = errors.New("OS file watch limit reached.") //nolint:staticcheck // the text of notify
)

func (e *Error) Unwrap() error { return e.Err }
func (e *Error) Error() string {
	if len(e.Paths) == 0 {
		return e.Err.Error()
	}
	text := ""
	for _, p := range e.Paths {
		text += ", " + strconv.Quote(p)
	}
	return fmt.Sprintf("%v about [%s]", e.Err, text[2:])
}

func ioError(err error, paths ...string) error { return &Error{rustio.Error(err), paths} }

// watchError is io_watch.
func watchError(err error, paths ...string) error {
	if errors.Is(err, fs.ErrNotExist) {
		return &Error{ErrPathNotFound, paths}
	}
	return ioError(err, paths...)
}

// Handler gets an event, or an error. It has one call at a time.
type Handler func(Event, error)

// Walk visits a path and, up to a depth, what is below. It follows links, and leaves out what it cannot read and links to
// a folder above them, also above the first path, as walkdir 2.5.1 does. An error of visit ends it.
func Walk(path string, depth int, visit func(path string, info os.FileInfo) error) error {
	outside := sync.OnceValue(func() (out []os.FileInfo) {
		real, err := filepath.EvalSymlinks(path)
		for up := filepath.Dir(real); err == nil && up != real; up = filepath.Dir(real) {
			if info, err := os.Stat(up); err == nil {
				out = append(out, info)
			}
			real = up
		}
		return out
	})
	return walk(path, depth, nil, outside, visit)
}

func walk(path string, depth int, above []os.FileInfo, outside func() []os.FileInfo, visit func(string, os.FileInfo) error) error {
	info, err := os.Stat(path)
	if err != nil {
		return nil //nolint:nilerr // see above
	}
	if info.IsDir() && len(above) > 0 {
		if l, err := os.Lstat(path); err != nil || !l.IsDir() {
			same := func(a os.FileInfo) bool { return os.SameFile(a, info) }
			if slices.ContainsFunc(above, same) || slices.ContainsFunc(outside(), same) {
				return nil
			}
		}
	}
	if !info.IsDir() || depth == 0 {
		return visit(path, info)
	}
	// It is open before the visit, so a watch does not see that, and is read after it, so nothing new is missed.
	folder, openErr := os.Open(path)
	if err := visit(path, info); err != nil || openErr != nil {
		_ = folder.Close()
		return err
	}
	list, _ := folder.ReadDir(-1)
	_ = folder.Close()
	slices.SortFunc(list, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	above = append(above[:len(above):len(above)], info)
	for _, e := range list {
		if err := walk(filepath.Join(path, e.Name()), depth-1, above, outside, visit); err != nil {
			return err
		}
	}
	return nil
}

func absolute(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	here, err := os.Getwd()
	if err != nil {
		return "", ioError(err)
	}
	return filepath.Join(here, path), nil
}
