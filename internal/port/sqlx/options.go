// Copyright (c) 2020 LaunchBadge, LLC
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from sqlx-sqlite 0.8.6, src/options/parse.rs, src/options/connect.rs and src/connection/establish.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/url"
)

// options are SqliteConnectOptions, as far as an address can set them.
type options struct {
	library                                          string
	filename                                         string
	inMemory, readOnly, createIfMissing, sharedCache bool
	immutable, wal                                   bool
	vfs                                              *string
}

var inMemoryDatabases atomic.Int64

func parseOptions(address string) (*options, error) {
	for strings.HasPrefix(address, "sqlite://") {
		address = address[len("sqlite://"):]
	}
	for strings.HasPrefix(address, "sqlite:") {
		address = address[len("sqlite:"):]
	}
	database, params, _ := strings.Cut(address, "?")
	o := &options{}
	if database == ":memory:" {
		o.inMemory, o.sharedCache = true, true
		o.filename = fmt.Sprintf("file:sqlx-in-memory-%d", inMemoryDatabases.Add(1)-1)
	} else {
		name := url.PercentDecodeStr(database)
		if err := checkUTF8(name); err != nil {
			return nil, configurationError("%w", err)
		}
		o.filename = string(name)
	}
	for _, pair := range strings.Split(params, "&") {
		if pair == "" {
			continue
		}
		key, value, _ := strings.Cut(pair, "=")
		if err := o.set(formDecode(key), formDecode(value)); err != nil {
			return nil, err
		}
	}
	return o, nil
}

func (o *options) set(key, value string) error {
	known := true
	switch key {
	case "mode":
		switch value {
		case "ro":
			o.readOnly = true
		case "rw":
		case "rwc":
			o.createIfMissing = true
		case "memory":
			o.inMemory, o.sharedCache = true, true
		default:
			known = false
		}
	case "cache":
		known = value == "private" || value == "shared"
		o.sharedCache = value == "shared"
	case "immutable":
		o.immutable = value == "true" || value == "1"
		known = o.immutable || value == "false" || value == "0"
	case "vfs":
		o.vfs = &value
	default:
		return configurationError("unknown query parameter `%s` while parsing connection URL", key)
	}
	if !known {
		return configurationError("unknown value %s for `%s`", ipc.DebugString(value), key)
	}
	return nil
}

// formDecode is what form_urlencoded::parse does with a name or a value.
func formDecode(s string) string {
	return lossy(string(url.PercentDecodeStr(strings.ReplaceAll(s, "+", " "))))
}

// formEncode is form_urlencoded::byte_serialize.
func formEncode(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c == ' ':
			b.WriteByte('+')
		case alphanumeric(c) || strings.IndexByte("*-._", c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func alphanumeric(c byte) bool {
	return c|32 >= 'a' && c|32 <= 'z' || c >= '0' && c <= '9'
}

// checkUTF8 has the text of the Utf8Error of Rust.
func checkUTF8(b []byte) error {
	for i := 0; i < len(b); {
		_, size := utf8.DecodeRune(b[i:])
		if size > 1 || b[i] < utf8.RuneSelf {
			i += size
			continue
		}
		rest := b[i:]
		if !utf8.FullRune(rest) {
			return fmt.Errorf("incomplete utf-8 byte sequence from index %d", i)
		}
		wrong := 1
		for wrong < len(rest) && !utf8.FullRune(rest[:wrong+1]) {
			wrong++
		}
		return fmt.Errorf("invalid utf-8 sequence of %d bytes from index %d", wrong, i)
	}
	return nil
}

const (
	openReadOnly     = 0x1
	openReadWrite    = 0x2
	openCreate       = 0x4
	openURI          = 0x40
	openMemory       = 0x80
	openNoMutex      = 0x8000
	openSharedCache  = 0x20000
	openPrivateCache = 0x40000
)

// file returns what sqlite3_open_v2 gets.
func (o *options) file() (name string, flags int, err error) {
	flags = openURI | openNoMutex
	switch {
	case o.readOnly:
		flags |= openReadOnly
	case o.createIfMissing:
		flags |= openCreate | openReadWrite
	default:
		flags |= openReadWrite
	}
	if o.inMemory {
		flags |= openMemory
	}
	if o.sharedCache {
		flags |= openSharedCache
	} else {
		flags |= openPrivateCache
	}
	name = o.filename
	var params []string
	// A mapped absolute path no longer starts with file:. Shared memory
	// needs a named URI so separate physical connections see the same data.
	if o.inMemory && o.sharedCache && !strings.HasPrefix(name, "file:") {
		params = append(params, "mode=memory", "cache=shared")
	}
	if o.immutable {
		params = append(params, "immutable=true")
	}
	if o.vfs != nil {
		params = append(params, "vfs="+formEncode(*o.vfs))
	}
	if params != nil {
		var b strings.Builder
		for _, c := range []byte(name) {
			if alphanumeric(c) {
				b.WriteByte(c)
			} else {
				fmt.Fprintf(&b, "%%%02X", c)
			}
		}
		name = "file:" + b.String() + "?" + strings.Join(params, "&")
	}
	if strings.Contains(name, "\x00") {
		return "", 0, ioError("filename passed to SQLite must not contain nul bytes")
	}
	return name, flags, nil
}

// connect opens a connection.
func (o *options) connect() (*connection, error) {
	name, flags, err := o.file()
	if err != nil {
		return nil, err
	}
	a, err := libraryAt(o.library)
	if err != nil {
		return nil, err
	}
	h, err := openHandle(a, name, flags)
	if err != nil {
		return nil, err
	}
	c := newConnection(h)
	pragmas := "PRAGMA foreign_keys = ON; "
	if o.wal {
		pragmas = "PRAGMA journal_mode = WAL; " + pragmas
	}
	if _, err := c.run(pragmas, nil, false, nil); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}
