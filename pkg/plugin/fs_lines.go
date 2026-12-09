package plugin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/choism4/gouri/pkg/ipc"
)

const (
	// CmdFSCreate creates or truncates a file and returns a write-only handle.
	CmdFSCreate = "plugin:fs|create"
	// CmdFSTruncate truncates or extends the file at a path.
	CmdFSTruncate = "plugin:fs|truncate"
	// CmdFSFtruncate truncates or extends an open file handle.
	CmdFSFtruncate = "plugin:fs|ftruncate"
	// CmdFSSize returns the size of a file or, recursively, a directory.
	CmdFSSize = "plugin:fs|size"
	// CmdFSReadTextFileLines opens a line reader and returns its rid.
	CmdFSReadTextFileLines = "plugin:fs|read_text_file_lines"
	// CmdFSReadTextFileLinesNext returns the next line plus a done byte.
	CmdFSReadTextFileLinesNext = "plugin:fs|read_text_file_lines_next"
)

// fsPathOptionArgs accepts both the flattened compat payload
// ({path, baseDir, encoding}) and upstream's ({path, options: {...}}).
type fsPathOptionArgs struct {
	Path     string         `json:"path"`
	BaseDir  *BaseDirectory `json:"baseDir,omitempty"`
	Encoding string         `json:"encoding,omitempty"`
	Len      *uint64        `json:"len,omitempty"`
	Options  *struct {
		BaseDir  *BaseDirectory `json:"baseDir,omitempty"`
		Encoding string         `json:"encoding,omitempty"`
	} `json:"options,omitempty"`
}

func decodePathOptionArgs(payload json.RawMessage, op string) (fsPathOptionArgs, error) {
	var args fsPathOptionArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return args, codedErrf(ErrCodeInvalidArgs, "fs %s payload: %v", op, err)
	}
	if args.Path == "" {
		return args, codedErrf(ErrCodeInvalidArgs, "fs %s requires non-empty \"path\"", op)
	}
	if o := args.Options; o != nil {
		if args.BaseDir == nil {
			args.BaseDir = o.BaseDir
		}
		if args.Encoding == "" {
			args.Encoding = o.Encoding
		}
	}
	return args, nil
}

func (p *FSPlugin) addFileHandle(f *os.File) uint64 {
	rid := p.nextFileRID.Add(1)
	p.fileMu.Lock()
	if p.openFiles == nil {
		p.openFiles = make(map[uint64]*os.File)
	}
	p.openFiles[rid] = f
	p.fileMu.Unlock()
	return rid
}

// handleCreate mirrors upstream create: File::create, which opens the file
// write-only, creating it or truncating an existing one.
func (p *FSPlugin) handleCreate(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodePathOptionArgs(payload, "create")
	if err != nil {
		return nil, err
	}
	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(resolved, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return nil, mapFSError("create", args.Path, err)
	}
	return p.addFileHandle(f), nil
}

// handleTruncate sets the length of an existing file (default 0) without
// creating it.
func (p *FSPlugin) handleTruncate(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodePathOptionArgs(payload, "truncate")
	if err != nil {
		return nil, err
	}
	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(resolved, os.O_WRONLY, 0)
	if err != nil {
		return nil, mapFSError("truncate", args.Path, err)
	}
	defer f.Close()
	if err := truncateTo(f, args.Len); err != nil {
		return nil, mapFSError("truncate", args.Path, err)
	}
	return nil, nil
}

type ftruncateArgs struct {
	RID uint64  `json:"rid"`
	Len *uint64 `json:"len,omitempty"`
}

func (p *FSPlugin) handleFtruncate(_ context.Context, payload json.RawMessage) (any, error) {
	var args ftruncateArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs ftruncate payload: %v", err)
	}
	f, err := p.lookupOpenFile(args.RID)
	if err != nil {
		return nil, err
	}
	if err := truncateTo(f, args.Len); err != nil {
		return nil, codedErrf(ErrCodeInternal, "fs ftruncate handle %d: %v", args.RID, err)
	}
	return nil, nil
}

func truncateTo(f *os.File, n *uint64) error {
	var size uint64
	if n != nil {
		size = *n
	}
	if size > 1<<63-1 {
		return codedErrf(ErrCodeInvalidArgs, "length %d is too large", size)
	}
	return f.Truncate(int64(size))
}

// handleSize returns a file's length, or the summed length of the regular
// files below a directory. Like upstream get_dir_size, entries are not
// followed: a symlink inside the tree adds nothing.
func (p *FSPlugin) handleSize(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodePathOptionArgs(payload, "size")
	if err != nil {
		return nil, err
	}
	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, mapFSError("size", args.Path, err)
	}
	if info.Mode().IsRegular() {
		return uint64(info.Size()), nil
	}
	n, err := dirSize(resolved)
	if err != nil {
		return nil, mapFSError("size", args.Path, err)
	}
	return n, nil
}

func dirSize(dir string) (uint64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	var total uint64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			return 0, err
		}
		switch {
		case info.Mode().IsRegular():
			total += uint64(info.Size())
		case info.IsDir():
			n, err := dirSize(filepath.Join(dir, e.Name()))
			if err != nil {
				return 0, err
			}
			total += n
		}
	}
	return total, nil
}

// fsLineReader is upstream's LinesBytes: it splits on the encoding's line
// feed (aligned to its code unit) and strips one trailing carriage return.
type fsLineReader struct {
	mu     sync.Mutex
	f      *os.File
	r      *bufio.Reader
	lf, cr []byte
}

// lineBreakBytes is upstream lf_cr_bytes_for_encoding_label. The label is
// the normalized TextDecoder encoding the compat layer sends.
func lineBreakBytes(label string) (lf, cr []byte) {
	switch label {
	case "utf-16le":
		return []byte{0x0a, 0x00}, []byte{0x0d, 0x00}
	case "utf-16be":
		return []byte{0x00, 0x0a}, []byte{0x00, 0x0d}
	}
	return []byte{'\n'}, []byte{'\r'}
}

func endsWithAligned(buf, suffix []byte) bool {
	return bytes.HasSuffix(buf, suffix) && len(buf)%len(suffix) == 0
}

// next returns the next line, or ok=false at the end of the file.
func (l *fsLineReader) next() (line []byte, ok bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	last := l.lf[len(l.lf)-1]
	for {
		chunk, rerr := l.r.ReadBytes(last)
		line = append(line, chunk...)
		if rerr != nil {
			if !errors.Is(rerr, io.EOF) {
				return nil, false, rerr
			}
			break
		}
		if endsWithAligned(line, l.lf) {
			break
		}
	}
	if len(line) == 0 {
		return nil, false, nil
	}
	if endsWithAligned(line, l.lf) {
		line = line[:len(line)-len(l.lf)]
		if endsWithAligned(line, l.cr) {
			line = line[:len(line)-len(l.cr)]
		}
	}
	return line, true, nil
}

func (p *FSPlugin) handleReadTextFileLines(ctx context.Context, payload json.RawMessage) (any, error) {
	args, err := decodePathOptionArgs(payload, "readTextFileLines")
	if err != nil {
		return nil, err
	}
	resolved, err := p.resolveAndValidatePath(ctx, args.Path, args.BaseDir)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(resolved)
	if err != nil {
		return nil, mapFSError("readTextFileLines", args.Path, err)
	}
	lf, cr := lineBreakBytes(args.Encoding)
	rid := p.nextFileRID.Add(1)
	p.fileMu.Lock()
	if p.lineReaders == nil {
		p.lineReaders = make(map[uint64]*fsLineReader)
	}
	p.lineReaders[rid] = &fsLineReader{f: f, r: bufio.NewReader(f), lf: lf, cr: cr}
	p.fileMu.Unlock()
	return rid, nil
}

// handleReadTextFileLinesNext answers with the line bytes followed by 0, or
// a single 1 when the iteration is over; upstream packs the flag the same
// way. The reader is closed at the end and on a read error, so a persistent
// error (a directory) does not loop forever.
func (p *FSPlugin) handleReadTextFileLinesNext(_ context.Context, payload json.RawMessage) (any, error) {
	var args ridOnlyArgs
	if err := json.Unmarshal(payload, &args); err != nil {
		return nil, codedErrf(ErrCodeInvalidArgs, "fs readTextFileLinesNext payload: %v", err)
	}
	p.fileMu.Lock()
	l, ok := p.lineReaders[args.RID]
	p.fileMu.Unlock()
	if !ok {
		return nil, codedErrf(ErrCodeNotFound, "fs line reader %d not found", args.RID)
	}
	line, ok, err := l.next()
	if err != nil || !ok {
		p.closeLineReader(args.RID)
	}
	if err != nil {
		return nil, codedErrf(ErrCodeInternal, "fs failed to read line: %v", err)
	}
	if !ok {
		return ipc.BinaryResponse([]byte{1}), nil
	}
	return ipc.BinaryResponse(append(line, 0)), nil
}

func (p *FSPlugin) closeLineReader(rid uint64) bool {
	p.fileMu.Lock()
	l, ok := p.lineReaders[rid]
	delete(p.lineReaders, rid)
	p.fileMu.Unlock()
	if ok {
		_ = l.f.Close()
	}
	return ok
}
