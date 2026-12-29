// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// Copyright 2018-2023 the Deno authors.
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-fs 2.7.1, src/commands.rs.

package tauripluginfs

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/glob"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	fsfile "github.com/choism4/gouri/internal/port/tauripluginfs/filepath"
	"github.com/choism4/gouri/internal/port/url"
)

type (
	call = plugincommand.Call
	// baseDir is path.BaseDirectory, but refuses a number that is none.
	baseDir path.BaseDirectory

	baseOptions struct {
		BaseDir *baseDir `json:"baseDir"`
	}
	copyFileOptions struct {
		FromPathBaseDir *baseDir `json:"fromPathBaseDir"`
		ToPathBaseDir   *baseDir `json:"toPathBaseDir"`
	}
	mkdirOptions struct {
		BaseDir   *baseDir `json:"baseDir"`
		Mode      *uint32  `json:"mode"`
		Recursive *bool    `json:"recursive"`
	}
	linesOptions struct {
		BaseDir  *baseDir `json:"baseDir"`
		Encoding *string  `json:"encoding"`
	}
	removeOptions struct {
		BaseDir   *baseDir `json:"baseDir"`
		Recursive *bool    `json:"recursive"`
	}
	renameOptions struct {
		NewPathBaseDir *baseDir `json:"newPathBaseDir"`
		OldPathBaseDir *baseDir `json:"oldPathBaseDir"`
	}
	writeFileOptions struct {
		BaseDir   *baseDir `json:"baseDir"`
		Append    *bool    `json:"append"`
		Create    *bool    `json:"create"`
		CreateNew *bool    `json:"createNew"`
		Mode      *uint32  `json:"mode"`
	}
	// openOptionsArg is OpenOptions of the command open. Only Rust can set custom_flags.
	openOptionsArg struct {
		BaseDir   *baseDir `json:"baseDir"`
		Read      *bool    `json:"read"`
		Write     *bool    `json:"write"`
		Append    *bool    `json:"append"`
		Truncate  *bool    `json:"truncate"`
		Create    *bool    `json:"create"`
		CreateNew *bool    `json:"createNew"`
		Mode      *uint32  `json:"mode"`
	}
	dirEntry struct {
		Name        string `json:"name"`
		IsDirectory bool   `json:"isDirectory"`
		IsFile      bool   `json:"isFile"`
		IsSymlink   bool   `json:"isSymlink"`
	}

	// openOptions is OpenOptions: how a file is opened.
	openOptions struct {
		read, write, append, truncate, create, createNew bool

		mode        *uint32
		customFlags int // native OpenOptions only
	}

	// fileInfo is FileInfo. The name fileAttribues is that of the original.
	fileInfo struct {
		IsFile      bool    `json:"isFile"`
		IsDirectory bool    `json:"isDirectory"`
		IsSymlink   bool    `json:"isSymlink"`
		Size        uint64  `json:"size"`
		Mtime       *uint64 `json:"mtime"` // in milliseconds
		Atime       *uint64 `json:"atime"`
		Birthtime   *uint64 `json:"birthtime"`
		Readonly    bool    `json:"readonly"`
		// Only on Windows.
		FileAttributes *uint32 `json:"fileAttribues"`
		// Only on Unix.
		Dev     *uint64 `json:"dev"`
		Ino     *uint64 `json:"ino"`
		Mode    *uint32 `json:"mode"`
		Nlink   *uint64 `json:"nlink"`
		UID     *uint32 `json:"uid"`
		GID     *uint32 `json:"gid"`
		Rdev    *uint64 `json:"rdev"`
		Blksize *uint64 `json:"blksize"`
		Blocks  *uint64 `json:"blocks"`
	}
)

func is(v *bool) bool { return v != nil && *v }

// msec is to_msec. The time before 1970 has no sign.
func msec(nanoseconds int64) *uint64 {
	if nanoseconds < 0 {
		nanoseconds = -nanoseconds
	}
	v := uint64(nanoseconds / 1e6) //nolint:gosec // is not negative
	return &v
}

var (
	errNoAccess   = errors.New("must specify at least one of read, write, or append access")
	errNoWrite    = errors.New("creating or truncating a file requires write or append access")
	errAppendZero = errors.New("append and truncate cannot both be enabled")
	errNotFile    = errors.New("the source path is neither a regular file nor a symlink to a regular file")
)

// check has the rules of std::fs::OpenOptions.
func (o openOptions) check() error {
	switch {
	case !o.write && !o.append && (o.create || o.createNew || o.truncate):
		return errNoWrite
	case o.append && o.truncate && !o.createNew:
		return errAppendZero
	case !o.read && !o.write && !o.append:
		return errNoAccess
	}
	return nil
}

// file is StdFileResource.
type file struct {
	mu sync.Mutex
	*os.File
}

func (*file) ResourceName() string { return "tauri_plugin_fs::commands::StdFileResource" }
func (f *file) Close()             { _ = f.File.Close() }

// on is a command for an open file, which one call at a time has.
func on(run func(*file, *call) (any, error)) plugincommand.Command {
	return func(c *call) (any, error) {
		var rid resources.ResourceId
		if err := c.Args("rid", &rid); err != nil {
			return nil, err
		}
		f, err := resources.Get[*file](c.Table, rid)
		if err != nil {
			return nil, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		return run(f, c)
	}
}

func raw(b []byte) ipc.Response { return ipc.NewResponse(ipc.NewInvokeResponseBodyRaw(b)) }

func (p *plugin) commands() map[string]plugincommand.Command {
	return map[string]plugincommand.Command{
		"watch": p.watch,
		"create": func(c *call) (any, error) {
			name, err := p.path(c, "create")
			if err != nil {
				return nil, err
			}
			f, err := openFile(name, openOptions{write: true, create: true, truncate: true})
			if err != nil {
				return nil, fmt.Errorf("failed to create file at path: %s with error: %w", name, rustio.Error(err))
			}
			return c.Table.Add(&file{File: f}), nil
		},
		"open": func(c *call) (any, error) {
			var name fsfile.SafeFilePath
			var o *openOptionsArg
			if err := c.Args("path", &name, "options", &o); err != nil {
				return nil, err
			}
			if o == nil {
				o = &openOptionsArg{}
			}
			f, _, err := p.open(c, "open", name, o.BaseDir, openOptions{
				read: o.Read == nil || *o.Read, write: is(o.Write), append: is(o.Append), truncate: is(o.Truncate),
				create: is(o.Create), createNew: is(o.CreateNew), mode: o.Mode,
			})
			if err != nil {
				return nil, err
			}
			return c.Table.Add(&file{File: f}), nil
		},
		"copy_file": func(c *call) (any, error) {
			var from, to fsfile.SafeFilePath
			var o *copyFileOptions
			if err := c.Args("fromPath", &from, "toPath", &to, "options", &o); err != nil {
				return nil, err
			}
			if o == nil {
				o = &copyFileOptions{}
			}
			a, b, err := p.resolveBoth(c, "copy-file", from, o.FromPathBaseDir, to, o.ToPathBaseDir)
			if err != nil {
				return nil, err
			}
			if err := copyFile(a, b); err != nil {
				return nil, fmt.Errorf("failed to copy file from path: %s, to path: %s with error: %w", a, b, rustio.Error(err))
			}
			return nil, nil
		},
		"mkdir": func(c *call) (any, error) {
			var name fsfile.SafeFilePath
			var o *mkdirOptions
			if err := c.Args("path", &name, "options", &o); err != nil {
				return nil, err
			}
			if o == nil {
				o = &mkdirOptions{}
			}
			at, err := p.resolve(c, "mkdir", name, o.BaseDir)
			if err != nil {
				return nil, err
			}
			mode := uint32(0o777)
			if o.Mode != nil {
				mode &= *o.Mode
			}
			create := mkdir
			if is(o.Recursive) {
				create = mkdirAll
			}
			if err := create(at, mode); err != nil {
				return nil, fmt.Errorf("failed to create directory at path: %s with error: %w", at, rustio.Error(err))
			}
			return nil, nil
		},
		"read_dir": func(c *call) (any, error) {
			at, err := p.path(c, "read-dir")
			if err != nil {
				return nil, err
			}
			entries, err := readDir(at)
			if err != nil {
				return nil, fmt.Errorf("failed to read directory at path: %s with error: %w", at, rustio.Error(err))
			}
			return entries, nil
		},
		"read": on(func(f *file, c *call) (any, error) {
			var length uint64
			if err := c.Args("len", &length); err != nil {
				return nil, err
			}
			size := f.cappedReadLen(length)
			if p.api.readPadded {
				// Old readers expect the whole requested buffer, even at EOF.
				// Keep a bound on padding for a page-supplied length.
				size = max(size, min(length, maxReadLenUnknownSize))
			}
			data := make([]byte, size, size+8)
			n := 0
			if len(data) > 0 {
				var err error
				if n, err = f.Read(data); err != nil && !errors.Is(err, io.EOF) {
					if p.api.readPadded {
						return nil, fmt.Errorf("faied to read bytes from file with error: %w", rustio.Error(err))
					}
					return nil, fmt.Errorf("failed to read bytes from file with error: %w", rustio.Error(err))
				}
			}
			if p.api.jsonFileIO {
				return [2]any{data, n}, nil
			}
			if !p.api.readPadded {
				data = data[:n]
			}
			// The page finds the number of bytes at the end.
			return raw(binary.BigEndian.AppendUint64(data, uint64(n))), nil //nolint:gosec // is not negative
		}),
		"read_file":                 func(c *call) (any, error) { return p.readFile(c, "read-file") },
		"read_text_file":            func(c *call) (any, error) { return p.readFile(c, "read-text-file") },
		"read_text_file_lines":      p.readTextFileLines,
		"read_text_file_lines_next": p.readTextFileLinesNext,
		"remove": func(c *call) (any, error) {
			var name fsfile.SafeFilePath
			var o *removeOptions
			if err := c.Args("path", &name, "options", &o); err != nil {
				return nil, err
			}
			if o == nil {
				o = &removeOptions{}
			}
			at, err := p.resolve(c, "remove", name, o.BaseDir)
			if err != nil {
				return nil, err
			}
			info, err := metadata(at, false)
			if err != nil {
				return nil, fmt.Errorf("failed to get metadata of path: %s with error: %w", at, rustio.Error(err))
			}
			const directory = 0x10 // FILE_ATTRIBUTE_DIRECTORY
			switch {
			case info.IsFile:
				err = removeFile(at)
			case is(o.Recursive):
				err = removeDirAll(at, info)
			case info.IsDirectory, info.IsSymlink && info.FileAttributes != nil && *info.FileAttributes&directory != 0:
				err = removeDir(at)
			default: // links, pipes, sockets
				err = removeFile(at)
			}
			if err != nil {
				return nil, fmt.Errorf("failed to remove path: %s with error: %w", at, rustio.Error(err))
			}
			return nil, nil
		},
		"rename": func(c *call) (any, error) {
			var from, to fsfile.SafeFilePath
			var o *renameOptions
			if err := c.Args("oldPath", &from, "newPath", &to, "options", &o); err != nil {
				return nil, err
			}
			if o == nil {
				o = &renameOptions{}
			}
			a, b, err := p.resolveBoth(c, "rename", from, o.OldPathBaseDir, to, o.NewPathBaseDir)
			if err != nil {
				return nil, err
			}
			if err := rename(a, b); err != nil {
				return nil, fmt.Errorf("failed to rename old path: %s to new path: %s with error: %w", a, b, rustio.Error(err))
			}
			return nil, nil
		},
		"seek": seek,
		"stat": func(c *call) (any, error) { return p.stat(c, "stat", true) },
		"lstat": func(c *call) (any, error) {
			return p.stat(c, "lstat", false)
		},
		"fstat": on(func(f *file, _ *call) (any, error) {
			info, err := fileMetadata(f.File)
			if err != nil {
				return nil, fmt.Errorf("failed to get metadata of file with error: %w", rustio.Error(err))
			}
			return info, nil
		}),
		"truncate": func(c *call) (any, error) {
			var name fsfile.SafeFilePath
			var length *uint64
			var o *baseOptions
			if err := c.Args("path", &name, "len", &length, "options", &o); err != nil {
				return nil, err
			}
			at, err := p.resolve(c, "truncate", name, o.base())
			if err != nil {
				return nil, err
			}
			f, err := openFile(at, openOptions{write: true})
			if err != nil {
				return nil, fmt.Errorf("failed to open file at path: %s with error: %w", at, rustio.Error(err))
			}
			defer f.Close()
			if err := setLen(f, length); err != nil {
				return nil, fmt.Errorf("failed to truncate file at path: %s with error: %w", at, rustio.Error(err))
			}
			return nil, nil
		},
		"ftruncate": on(func(f *file, c *call) (any, error) {
			var length *uint64
			if err := c.Args("len", &length); err != nil {
				return nil, err
			}
			if err := setLen(f.File, length); err != nil {
				return nil, fmt.Errorf("failed to truncate file with error: %w", rustio.Error(err))
			}
			return nil, nil
		}),
		"write": on(func(f *file, c *call) (any, error) {
			var data []byte
			if err := c.Args("data", &data); err != nil {
				return nil, err
			}
			n, err := f.Write(data)
			if err != nil && n == 0 {
				return nil, fmt.Errorf("failed to write bytes to file with error: %w", rustio.Error(err))
			}
			return n, nil
		}),
		"write_file":      func(c *call) (any, error) { return nil, p.writeFile(c, "write-file") },
		"write_text_file": func(c *call) (any, error) { return nil, p.writeFile(c, "write-text-file") },
		"exists": func(c *call) (any, error) {
			at, err := p.path(c, "exists")
			if err != nil {
				return nil, err
			}
			_, err = os.Stat(at)
			return err == nil, nil
		},
		"size": func(c *call) (any, error) {
			at, err := p.path(c, "size")
			if err != nil {
				return nil, err
			}
			info, err := os.Stat(at)
			if err != nil {
				return nil, rustio.Error(err)
			}
			if info.Mode().IsRegular() {
				return info.Size(), nil
			}
			size, err := dirSize(at)
			if err != nil {
				return nil, fmt.Errorf("failed to get size at path: %s with error: %w", at, rustio.Error(err))
			}
			return size, nil
		},
		// Only iOS has these resources.
		"start_accessing_security_scoped_resource": securityScoped,
		"stop_accessing_security_scoped_resource":  securityScoped,
	}
}

func securityScoped(c *call) (any, error) {
	var name fsfile.SafeFilePath
	return nil, c.Args("path", &name)
}

func (o *baseOptions) base() *baseDir {
	if o == nil {
		return nil
	}
	return o.BaseDir
}

// path reads the arguments path and options.baseDir and returns the path when the scope allows it.
func (p *plugin) path(c *call, permission string) (string, error) {
	var name fsfile.SafeFilePath
	var o *baseOptions
	if err := c.Args("path", &name, "options", &o); err != nil {
		return "", err
	}
	return p.resolve(c, permission, name, o.base())
}

func (p *plugin) resolveBoth(c *call, permission string, a fsfile.SafeFilePath, baseA *baseDir, b fsfile.SafeFilePath, baseB *baseDir) (from, to string, err error) {
	if from, err = p.resolve(c, permission, a, baseA); err == nil {
		to, err = p.resolve(c, permission, b, baseB)
	}
	return from, to, err
}

// open is resolve_file.
func (p *plugin) open(c *call, permission string, name fsfile.SafeFilePath, base *baseDir, o openOptions) (*os.File, string, error) {
	at, err := p.resolve(c, permission, name, base)
	if err != nil {
		return nil, "", err
	}
	f, err := openFile(at, o)
	if err != nil {
		return nil, "", fmt.Errorf("failed to open file at path: %s with error: %w", at, rustio.Error(err))
	}
	return f, at, nil
}

func (p *plugin) readFile(c *call, permission string) (any, error) {
	var name fsfile.SafeFilePath
	var o *baseOptions
	if err := c.Args("path", &name, "options", &o); err != nil {
		return nil, err
	}
	f, at, err := p.open(c, permission, name, o.base(), openOptions{read: true})
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var data bytes.Buffer
	if info, err := f.Stat(); err == nil && info.Mode().IsRegular() && info.Size() < 1<<31 {
		data.Grow(int(info.Size()) + bytes.MinRead)
	}
	if _, err := data.ReadFrom(f); err != nil {
		return nil, fmt.Errorf("failed to read file as text at path: %s with error: %w", at, rustio.Error(err))
	}
	if p.api.jsonText && permission == "read-text-file" {
		if !utf8.Valid(data.Bytes()) {
			return nil, fmt.Errorf("failed to read file as text at path: %s with error: stream did not contain valid UTF-8", at)
		}
		return data.String(), nil
	}
	return raw(data.Bytes()), nil
}

const (
	maxReadLenUnknownSize = 64 << 20
	minReadLen            = 64 << 10
)

// cappedReadLen: the page chooses the length, so it cannot be taken as it is.
func (f *file) cappedReadLen(length uint64) uint64 {
	limit := uint64(maxReadLenUnknownSize)
	if info, err := f.Stat(); err == nil && info.Mode().IsRegular() {
		if position, err := f.Seek(0, io.SeekCurrent); err == nil {
			limit = uint64(max(info.Size()-position, minReadLen)) //nolint:gosec // is not negative
		}
	}
	return min(length, limit)
}

func setLen(f *os.File, length *uint64) error {
	if length == nil {
		return f.Truncate(0)
	}
	if *length > 1<<63-1 {
		return errors.New("out of range integral type conversion attempted")
	}
	return f.Truncate(int64(*length)) //nolint:gosec // see above
}

// enum reads a number from first to last, as serde_repr does.
func enum(data []byte, first, last uint16) (n uint16, err error) {
	v, err := serdejson.Parse(data)
	if err == nil {
		err = ipc.DecodeValue(v, &n)
	}
	if err == nil && (n < first || n > last) {
		text := ""
		for i := first; i <= last; i++ {
			text += fmt.Sprintf(", %d", i)
		}
		err = fmt.Errorf("invalid value: %d, expected one of: %s", n, text[2:])
	}
	return n, err
}

func (b *baseDir) UnmarshalJSON(data []byte) error {
	n, err := enum(data, uint16(path.BaseDirectoryAudio), uint16(path.BaseDirectoryTemplate))
	*b = baseDir(n)
	return err
}

type seekMode int

func (m *seekMode) UnmarshalJSON(data []byte) error {
	n, err := enum(data, 0, 2)
	*m = seekMode(n)
	return err
}

func seek(c *call) (any, error) {
	var rid resources.ResourceId
	var offset int64
	var whence seekMode // has the numbers of package io
	if err := c.Args("rid", &rid, "offset", &offset, "whence", &whence); err != nil {
		return nil, err
	}
	if whence == io.SeekStart && offset < 0 {
		return nil, fmt.Errorf("invalid seek offset %d: it must not be negative with SeekMode.Start", offset)
	}
	return on(func(f *file, _ *call) (any, error) {
		position, err := f.Seek(offset, int(whence))
		if err != nil {
			return nil, fmt.Errorf("failed to seek file with error: %w", rustio.Error(err))
		}
		return position, nil
	})(c)
}

func (p *plugin) stat(c *call, permission string, follow bool) (any, error) {
	at, err := p.path(c, permission)
	if err != nil {
		return nil, err
	}
	info, err := metadata(at, follow)
	if err != nil {
		return nil, fmt.Errorf("failed to get metadata of path: %s with error: %w", at, rustio.Error(err))
	}
	return info, nil
}

// writeFile accepts the 2.0.0–2.0.1 text command as JSON. The binary
// command and newer text commands carry the path and options in headers.
func (p *plugin) writeFile(c *call, permission string) error {
	if p.api.jsonFileIO && permission == "write-text-file" {
		var name fsfile.SafeFilePath
		var text string
		var o *writeFileOptions
		if err := c.Args("path", &name, "data", &text, "options", &o); err != nil {
			return err
		}
		return p.writeFileInner(c, permission, name, o, []byte(text), nil)
	}
	request, err := ipc.RequestFromCommand(ipc.CommandItem{Name: c.Invoke.Message.Command(), Key: "request", Message: &c.Invoke.Message})
	if err != nil {
		return err
	}
	body := request.Body()
	var data []byte
	if p.api.bodyFirst {
		// Through 2.4.2 an unexpected body fails before creating the file.
		if data, err = bodyBytes(body, p.api.looseWrites); err != nil {
			return err
		}
		body = nil
	}
	header := request.Headers().Values("path")
	if len(header) == 0 {
		return errors.New("missing file path")
	}
	text := url.PercentDecodeStr(header[0])
	if !utf8.Valid(text) {
		return errors.New("path is not a valid UTF-8")
	}
	name, err := fsfile.ParseSafe(string(text))
	if err != nil {
		return err
	}
	var o *writeFileOptions
	if header := request.Headers().Values("options"); len(header) > 0 {
		if o, err = parseWriteFileOptions(header[0]); err != nil && !p.api.looseWrites {
			return err
		}
	}
	return p.writeFileInner(c, permission, name, o, data, body)
}

func (p *plugin) writeFileInner(c *call, permission string, name fsfile.SafeFilePath, o *writeFileOptions, data []byte, body *ipc.InvokeBody) error {
	if o == nil {
		o = &writeFileOptions{}
	}
	f, at, err := p.open(c, permission, name, o.BaseDir, openOptions{
		write: true, create: o.Create == nil || *o.Create, truncate: !is(o.Append), append: is(o.Append), createNew: is(o.CreateNew), mode: o.Mode,
	})
	if err != nil {
		return err
	}
	defer f.Close()
	if body != nil {
		if data, err = bodyBytes(body, p.api.looseWrites); err != nil {
			return err
		}
	}
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("failed to write bytes to file at path: %s with error: %w", at, rustio.Error(err))
	}
	return nil
}

func bodyBytes(body *ipc.InvokeBody, loose bool) ([]byte, error) {
	if body.Kind == ipc.InvokeBodyRaw {
		return body.Raw, nil
	}
	v, err := serdejson.Parse(body.JSON)
	if err != nil {
		return nil, err
	}
	list, ok := v.([]any)
	if !ok {
		return nil, errors.New("unexpected invoke body")
	}
	data := make([]byte, 0, len(list))
	for _, v := range list {
		// Before 2.6 the array decoder filtered to u64 and used "as u8".
		if n, ok := v.(uint64); ok && (loose || n < 256) {
			data = append(data, byte(n&0xff))
		} else if n, ok := v.(int64); ok && n >= 0 && (loose || n < 256) {
			data = append(data, byte(n&0xff))
		} else if !loose {
			text, _ := serdejson.Marshal(v)
			return nil, fmt.Errorf("invalid byte in the data to write: %s", text)
		}
	}
	return data, nil
}

func parseWriteFileOptions(header string) (*writeFileOptions, error) {
	o := &writeFileOptions{}
	text := strings.TrimSpace(header)
	switch text {
	case "", "undefined", "null": // JSON.stringify(undefined) is undefined
		return o, nil
	}
	v, err := serdejson.Parse([]byte(text))
	if err == nil {
		err = ipc.DecodeValue(v, o)
	}
	if err != nil {
		return nil, fmt.Errorf("invalid write file options %s: %w", text, err)
	}
	return o, nil
}

func readDir(at string) ([]dirEntry, error) {
	f, err := os.Open(at)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	list, err := f.ReadDir(-1) // in the order of the system
	if err != nil && len(list) == 0 {
		return nil, err
	}
	entries := make([]dirEntry, 0, len(list))
	for _, e := range list {
		if !utf8.ValidString(e.Name()) {
			continue
		}
		link := isLink(at, e)
		entries = append(entries, dirEntry{Name: e.Name(), IsDirectory: e.IsDir() && !link, IsFile: e.Type().IsRegular() && !link, IsSymlink: link})
	}
	return entries, nil
}

// dirSize adds the files of a folder. Links count nothing.
func dirSize(at string) (size int64, err error) {
	list, err := os.ReadDir(at)
	if err != nil {
		return 0, err
	}
	for _, e := range list {
		info, err := e.Info()
		if err != nil {
			return 0, err
		}
		if info.Mode().IsRegular() {
			size += info.Size()
		} else if info.IsDir() {
			below, err := dirSize(rustpath.Host.Join(at, e.Name()))
			if err != nil {
				return 0, err
			}
			size += below
		}
	}
	return size, nil
}

// resolve is resolve_path: the path that the file system gets, when the scope allows what is behind it.
func (p *plugin) resolve(c *call, permission string, name fsfile.SafeFilePath, base *baseDir) (string, error) {
	at, err := name.IntoPath()
	if err != nil {
		return "", err
	}
	if base != nil {
		if at, err = p.paths().Resolve(at, path.BaseDirectory(*base)); err != nil {
			return "", err
		}
	}
	allow, deny, err := p.entries(c.Invoke)
	if err != nil {
		return "", err
	}
	given, err := p.newScope(allow, deny)
	if err != nil {
		return "", err
	}
	forbidden := fmt.Errorf("forbidden path: %s", at)
	// The path that the system works on, with every link resolved, also those above a file that does not exist yet. A loop of
	// links is forbidden.
	real, err := resolveRealPath(at, 0)
	if err != nil {
		return "", forbidden
	}
	for _, s := range []*scope.Scope{p.scope, given} {
		// What is denied holds for the path as it was given, so that a pattern can name a link, and for what is behind it.
		if p.matchesForbidden(s, at) || p.matchesForbidden(s, real) {
			return "", forbidden
		}
	}
	if p.scope.IsAllowed(real) || given.IsAllowed(real) {
		return at, nil
	}
	if p.dev {
		return "", fmt.Errorf("forbidden path: %s, maybe it is not allowed on the scope for `allow-%s` permission in your capability file", at, permission)
	}
	return "", forbidden
}

const maxSymlinkFollows = 40

// resolveRealPath gives the canonical path. Of a path that does not exist, it is that of the nearest folder above which
// exists, with the rest behind it. A link to nothing is followed, from the folder of the link.
func resolveRealPath(name string, followed int) (string, error) {
	sys := rustpath.Host
	if real, err := scope.Canonicalize(name); err == nil {
		return real, nil
	}
	if scope.IsSymlink(name) {
		if followed >= maxSymlinkFollows {
			return "", errors.New("too many levels of symbolic links")
		}
		target, err := os.Readlink(name)
		if err != nil {
			return "", err
		}
		if parent, ok := sys.Parent(name); ok && !sys.IsAbsolute(target) {
			target = sys.Join(parent, target)
		}
		return resolveRealPath(target, followed+1)
	}
	it := sys.Components(name)
	last, ok := it.NextBack()
	parent := it.Path()
	if !ok || parent == "" {
		return name, nil
	}
	switch last.Kind {
	case rustpath.Normal, rustpath.ParentDir, rustpath.CurDir:
	default:
		return name, nil
	}
	real, err := resolveRealPath(parent, followed)
	if err != nil {
		return "", err
	}
	switch last.Kind {
	case rustpath.Normal:
		return sys.Join(real, last.Text), nil
	case rustpath.ParentDir:
		sys.Pop(&real)
	}
	return real, nil
}

// matchesForbidden asks the patterns that deny, with the path as it is.
func (p *plugin) matchesForbidden(s *scope.Scope, name string) bool {
	sys, plain := rustpath.Host, ""
	for it := sys.Components(name); ; {
		c, ok := it.Next()
		if !ok {
			break
		}
		sys.Push(&plain, c.Text)
	}
	for _, pattern := range s.ForbiddenPatterns() {
		// The separator is literal, so /dir/* does not match /dir/subdir/file.txt (GHSA-6mv3-wm7j-h4w5).
		if pattern.MatchesPathWith(plain, glob.MatchOptions{RequireLiteralSeparator: true, RequireLiteralLeadingDot: p.leadingDot()}) {
			return true
		}
	}
	return false
}

// lines is StdLinesResource: the lines of a file as bytes, in the encoding of the file.
type lines struct {
	mu     sync.Mutex
	r      *bufio.Reader
	file   io.Closer
	lf, cr []byte
}

func (*lines) ResourceName() string { return "tauri_plugin_fs::commands::StdLinesResource" }
func (l *lines) Close()             { _ = l.file.Close() }

func (p *plugin) readTextFileLines(c *call) (any, error) {
	var name fsfile.SafeFilePath
	o := &linesOptions{}
	if p.api.byteLines {
		var base *baseOptions
		if err := c.Args("path", &name, "options", &base); err != nil {
			return nil, err
		}
		o.BaseDir = base.base()
	} else {
		if err := c.Args("path", &name, "options", &o); err != nil {
			return nil, err
		}
		if o == nil {
			o = &linesOptions{}
		}
	}
	f, _, err := p.open(c, "read-text-file-lines", name, o.BaseDir, openOptions{read: true})
	if err != nil {
		return nil, err
	}
	lf, cr := lfCRBytes(o.Encoding)
	return c.Table.Add(&lines{r: bufio.NewReader(f), file: f, lf: lf, cr: cr}), nil
}

// lfCRBytes knows the encodings of the web whose line ends are not those of ASCII.
func lfCRBytes(label *string) (lf, cr []byte) {
	if label != nil {
		switch *label {
		case "utf-16le":
			return []byte{'\n', 0}, []byte{'\r', 0}
		case "utf-16be":
			return []byte{0, '\n'}, []byte{0, '\r'}
		}
	}
	return []byte{'\n'}, []byte{'\r'}
}

// next returns io.EOF after the last line.
func (l *lines) next() ([]byte, error) {
	var line []byte
	for {
		part, err := l.r.ReadBytes(l.lf[len(l.lf)-1])
		line = append(line, part...)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if err != nil && len(line) == 0 {
			return nil, io.EOF
		}
		// In UTF-16 only two bytes at an even place are a line end: 0x0A 0x00 can be in two other characters.
		if endsWithAligned(line, l.lf) {
			line = line[:len(line)-len(l.lf)]
			if endsWithAligned(line, l.cr) {
				line = line[:len(line)-len(l.cr)]
			}
			return line, nil
		}
		if err != nil {
			return line, nil
		}
	}
}

func endsWithAligned(line, end []byte) bool {
	return bytes.HasSuffix(line, end) && len(line)%len(end) == 0
}

// readTextFileLinesNext returns a line and a byte that says whether it was after the last one.
func (p *plugin) readTextFileLinesNext(c *call) (any, error) {
	var rid resources.ResourceId
	if err := c.Args("rid", &rid); err != nil {
		return nil, err
	}
	l, err := resources.Get[*lines](c.Table, rid)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	line, err := l.next()
	if err == nil {
		if p.api.jsonText {
			if !utf8.Valid(line) {
				return [2]any{nil, false}, nil
			}
			return [2]any{string(line), false}, nil
		}
		return raw(append(line, 0)), nil
	}
	// The error may stay, as with a folder, and a page would ask for ever.
	if e := c.Table.Close(rid); e != nil {
		return nil, e
	}
	if errors.Is(err, io.EOF) {
		if p.api.jsonText {
			return [2]any{nil, true}, nil
		}
		return raw([]byte{1}), nil
	}
	return nil, fmt.Errorf("failed to read line with error: %w", rustio.Error(err))
}

// mkdirAll is DirBuilder::create_dir_all.
func mkdirAll(name string, mode uint32) error {
	if name == "" {
		return nil
	}
	isDir := func() bool { info, err := os.Stat(name); return err == nil && info.IsDir() }
	err := mkdir(name, mode)
	if err == nil || isDir() {
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent, ok := rustpath.Host.Parent(name)
	if !ok {
		return errors.New("failed to create whole tree")
	}
	if err := mkdirAll(parent, mode); err != nil {
		return err
	}
	if err := mkdir(name, mode); err != nil && !isDir() {
		return err
	}
	return nil
}
