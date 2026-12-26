package plugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/choism4/gouri/internal/scopedfile"
	"github.com/choism4/gouri/pkg/ipc"
)

// FSFileInfo represents file metadata returned by plugin:fs|stat, lstat, and fstat.
type FSFileInfo struct {
	IsFile      bool   `json:"isFile"`
	IsDirectory bool   `json:"isDirectory"`
	IsSymlink   bool   `json:"isSymlink"`
	Size        int64  `json:"size"`
	Mtime       *int64 `json:"mtime"`
	Atime       *int64 `json:"atime"`
	Birthtime   *int64 `json:"birthtime"`
	Readonly    bool   `json:"readonly"`
	Mode        uint32 `json:"mode"`
}

func fileInfoFromOS(path string, info os.FileInfo) (FSFileInfo, error) {
	mode, err := entryMode(path, info.Mode())
	if err != nil {
		return FSFileInfo{}, err
	}
	mtime := info.ModTime().UnixMilli()
	return FSFileInfo{
		IsFile:      mode.IsRegular(),
		IsDirectory: mode.IsDir(),
		IsSymlink:   mode&os.ModeSymlink != 0,
		Size:        info.Size(),
		Mtime:       &mtime,
		Atime:       &mtime,
		Birthtime:   &mtime,
		Readonly:    mode.Perm()&0o200 == 0,
		Mode:        uint32(mode.Perm()),
	}, nil
}

func (p *FSPlugin) handleReadFile(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodePathArgs(payload, "readFile")
	if err != nil {
		return nil, err
	}
	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}
	data, err := scopedfile.ReadFile(resolved)
	if err != nil {
		return nil, mapFSError("readFile", args.Path, err)
	}
	return ipc.BinaryResponse(data), nil
}

type writeFileArgs struct {
	Path      string          `json:"path"`
	Data      json.RawMessage `json:"data"`
	DataB64   string          `json:"dataBase64,omitempty"`
	BaseDir   *BaseDirectory  `json:"baseDir,omitempty"`
	Append    bool            `json:"append,omitempty"`
	Create    *bool           `json:"create,omitempty"`
	CreateNew bool            `json:"createNew,omitempty"`
	Mode      *uint32         `json:"mode,omitempty"`
}

func decodeBinaryArg(raw json.RawMessage, b64 string) ([]byte, error) {
	if b64 != "" {
		return base64.StdEncoding.DecodeString(b64)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return []byte{}, nil
	}
	if b, ok := ipc.DecodeRawBody(trimmed); ok {
		return b, nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil, err
		}
		return base64.StdEncoding.DecodeString(s)
	}
	var arr []uint8
	if err := json.Unmarshal(trimmed, &arr); err != nil {
		return nil, err
	}
	return arr, nil
}

func (p *FSPlugin) handleWriteFile(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "fs writeFile requires path and data")
	}
	var args writeFileArgs
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs writeFile payload: %v", err)
	}
	if args.Path == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "fs writeFile requires non-empty path")
	}
	data, err := decodeBinaryArg(args.Data, args.DataB64)
	if err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs writeFile data: %v", err)
	}
	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}
	perm := defaultFileMode
	if args.Mode != nil {
		perm = os.FileMode(*args.Mode) & os.ModePerm
	}
	createAllowed := args.Create == nil || *args.Create
	if args.Append || args.CreateNew || !createAllowed {
		flags := os.O_WRONLY
		switch {
		case args.Append:
			flags |= os.O_APPEND
			if createAllowed {
				flags |= os.O_CREATE
			}
		case args.CreateNew:
			flags |= os.O_CREATE | os.O_EXCL
		default:
			flags |= os.O_TRUNC
		}
		f, err := scopedfile.Open(resolved, flags, perm)
		if err != nil {
			return nil, mapFSError("writeFile", args.Path, err)
		}
		_, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr != nil {
			return nil, mapFSError("writeFile", args.Path, writeErr)
		}
		if closeErr != nil {
			return nil, mapFSError("writeFile", args.Path, closeErr)
		}
		return nil, nil
	}
	if err := writeFileAtomic(resolved, data, perm); err != nil {
		return nil, mapFSError("writeFile", args.Path, err)
	}
	return nil, nil
}

type renameArgs struct {
	OldPath        string         `json:"oldPath"`
	NewPath        string         `json:"newPath"`
	OldPathBaseDir *BaseDirectory `json:"oldPathBaseDir,omitempty"`
	NewPathBaseDir *BaseDirectory `json:"newPathBaseDir,omitempty"`
}

func (p *FSPlugin) handleRename(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "fs rename requires oldPath and newPath")
	}
	var args renameArgs
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs rename payload: %v", err)
	}
	if args.OldPath == "" || args.NewPath == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "fs rename requires non-empty oldPath and newPath")
	}
	oldResolved, err := p.resolveScopedPath(ctx, args.OldPath, args.OldPathBaseDir, false)
	if err != nil {
		return nil, err
	}
	// Authorize both the entry and its target, but move only the entry.
	if _, err := p.resolveAndValidatePath(ctx, args.OldPath, args.OldPathBaseDir); err != nil {
		return nil, err
	}
	newResolved, err := p.resolveScopedPath(ctx, args.NewPath, args.NewPathBaseDir, false)
	if err != nil {
		return nil, err
	}
	// Keep the requested final spelling for case-only and normalization-only
	// changes. Both the existing entry and the requested name must be in scope.
	leaf := filepath.Base(args.NewPath)
	if leaf == "." || leaf == ".." || leaf == string(filepath.Separator) {
		return nil, codedErr(ErrCodeInvalidArgs, "rename requires a destination name")
	}
	requested := filepath.Join(filepath.Dir(newResolved), leaf)
	if requested != newResolved {
		if _, err := p.resolveScopedPath(ctx, requested, nil, false); err != nil {
			return nil, err
		}
		if err := p.enforceACLScope(ctx, args.NewPath, requested, requested); err != nil {
			return nil, err
		}
	}
	if err := scopedfile.Rename(oldResolved, requested); err != nil {
		return nil, mapFSError("rename", args.OldPath, err)
	}
	return nil, nil
}

func (p *FSPlugin) handleStat(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodePathArgs(payload, "stat")
	if err != nil {
		return nil, err
	}
	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}
	info, err := scopedfile.Lstat(resolved)
	if err != nil {
		return nil, mapFSError("stat", args.Path, err)
	}
	return fileInfoFromOS(resolved, info)
}

func (p *FSPlugin) handleLstat(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodePathArgs(payload, "lstat")
	if err != nil {
		return nil, err
	}
	resolved, err := p.resolveScopedPath(ctx, args.Path, args.BaseDir, false)
	if err != nil {
		return nil, err
	}
	info, err := scopedfile.Lstat(resolved)
	if err != nil {
		return nil, mapFSError("lstat", args.Path, err)
	}
	return fileInfoFromOS(resolved, info)
}

type openFileArgs struct {
	Path      string         `json:"path"`
	BaseDir   *BaseDirectory `json:"baseDir,omitempty"`
	Read      bool           `json:"read,omitempty"`
	Write     bool           `json:"write,omitempty"`
	Append    bool           `json:"append,omitempty"`
	Truncate  bool           `json:"truncate,omitempty"`
	Create    bool           `json:"create,omitempty"`
	CreateNew bool           `json:"createNew,omitempty"`
	Mode      *uint32        `json:"mode,omitempty"`
}

func (p *FSPlugin) handleOpen(ctx context.Context, payload json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, codedErr(ErrCodeInvalidArgs, "fs open requires path")
	}
	var args openFileArgs
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs open payload: %v", err)
	}
	if args.Path == "" {
		return nil, codedErr(ErrCodeInvalidArgs, "fs open requires non-empty path")
	}
	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}

	flags := 0
	switch {
	case args.Read && (args.Write || args.Append):
		flags = os.O_RDWR
	case args.Write || args.Append:
		flags = os.O_WRONLY
	default:
		flags = os.O_RDONLY
	}
	if args.Append {
		flags |= os.O_APPEND
	}
	if args.Truncate {
		flags |= os.O_TRUNC
	}
	if args.CreateNew {
		flags |= os.O_CREATE | os.O_EXCL
	} else if args.Create {
		flags |= os.O_CREATE
	}
	perm := defaultFileMode
	if args.Mode != nil {
		perm = os.FileMode(*args.Mode) & os.ModePerm
	}

	f, err := scopedfile.Open(resolved, flags, perm)
	if err != nil {
		return nil, mapFSError("open", args.Path, err)
	}
	rid := p.nextFileRID.Add(1)
	p.fileMu.Lock()
	if p.openFiles == nil {
		p.openFiles = make(map[uint64]*os.File)
	}
	p.openFiles[rid] = f
	p.fileMu.Unlock()
	return rid, nil
}

func (p *FSPlugin) lookupOpenFile(rid uint64) (*os.File, error) {
	p.fileMu.Lock()
	defer p.fileMu.Unlock()
	f, ok := p.openFiles[rid]
	if !ok || f == nil {
		return nil, codedErrf(ErrCodeNotFound, "fs file handle %d not found", rid)
	}
	return f, nil
}

type readHandleArgs struct {
	RID uint64 `json:"rid"`
	Len int    `json:"len"`
}

func (p *FSPlugin) handleReadHandle(_ context.Context, payload json.RawMessage) (any, error) {
	var args readHandleArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs read payload: %v", err)
	}
	if args.Len < 0 {
		return nil, codedErr(ErrCodeInvalidArgs, "fs read len must be >= 0")
	}
	f, err := p.lookupOpenFile(args.RID)
	if err != nil {
		return nil, err
	}
	if args.Len == 0 {
		return map[string]any{"bytesBase64": "", "n": 0, "eof": false}, nil
	}
	buf := make([]byte, args.Len)
	n, err := f.Read(buf)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, codedErrf(ErrCodeInternal, "fs read handle %d: %v", args.RID, err)
	}
	if n == 0 && errors.Is(err, io.EOF) {
		return map[string]any{"bytesBase64": "", "n": 0, "eof": true}, nil
	}
	return map[string]any{
		"bytesBase64": base64.StdEncoding.EncodeToString(buf[:n]),
		"n":           n,
		"eof":         false,
	}, nil
}

type writeHandleArgs struct {
	RID     uint64          `json:"rid"`
	Data    json.RawMessage `json:"data"`
	DataB64 string          `json:"dataBase64,omitempty"`
}

func (p *FSPlugin) handleWriteHandle(_ context.Context, payload json.RawMessage) (any, error) {
	var args writeHandleArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs write payload: %v", err)
	}
	f, err := p.lookupOpenFile(args.RID)
	if err != nil {
		return nil, err
	}
	data, err := decodeBinaryArg(args.Data, args.DataB64)
	if err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs write data: %v", err)
	}
	n, err := f.Write(data)
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "fs write handle %d: %v", args.RID, err)
	}
	return n, nil
}

type seekHandleArgs struct {
	RID    uint64 `json:"rid"`
	Offset int64  `json:"offset"`
	Whence int    `json:"whence"`
}

func (p *FSPlugin) handleSeekHandle(_ context.Context, payload json.RawMessage) (any, error) {
	var args seekHandleArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs seek payload: %v", err)
	}
	f, err := p.lookupOpenFile(args.RID)
	if err != nil {
		return nil, err
	}
	whence := io.SeekStart
	switch args.Whence {
	case 0:
		whence = io.SeekStart
	case 1:
		whence = io.SeekCurrent
	case 2:
		whence = io.SeekEnd
	default:
		return nil, codedErrf(ErrCodeInvalidArgs, "invalid seek whence %d", args.Whence)
	}
	pos, err := f.Seek(args.Offset, whence)
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "fs seek handle %d: %v", args.RID, err)
	}
	return pos, nil
}

type ridOnlyArgs struct {
	RID uint64 `json:"rid"`
}

func (p *FSPlugin) handleFstatHandle(_ context.Context, payload json.RawMessage) (any, error) {
	var args ridOnlyArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs fstat payload: %v", err)
	}
	f, err := p.lookupOpenFile(args.RID)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "fs fstat handle %d: %v", args.RID, err)
	}
	return fileInfoFromOS(f.Name(), info)
}

func (p *FSPlugin) handleCloseHandle(_ context.Context, payload json.RawMessage) (any, error) {
	var args ridOnlyArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs close payload: %v", err)
	}
	if p.closeLineReader(args.RID) {
		return nil, nil
	}
	p.fileMu.Lock()
	f, ok := p.openFiles[args.RID]
	delete(p.openFiles, args.RID)
	p.fileMu.Unlock()
	if !ok || f == nil {
		return nil, nil
	}
	if err := f.Close(); err != nil {
		return nil, codedErrf(ErrCodeInternal, "fs close handle %d: %v", args.RID, err)
	}
	return nil, nil
}
