// Copyright (c) 2020 LaunchBadge, LLC
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from sqlx-sqlite 0.8.6, src/arguments.rs, src/connection/execute.rs, src/connection/mod.rs, src/row.rs and
// src/statement/virtual.rs, and from sqlx-core 0.8.6, src/common/statement_cache.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"container/list"
	"fmt"
	"math"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

// statement is VirtualStatement: one or more statements in one text.
type statement struct {
	query      string // the key in the cache
	persistent bool
	tail       string
	handles    []uintptr
}

func newStatement(query string, persistent bool) (*statement, error) {
	trimmed := strings.TrimSpace(query)
	if len(trimmed) > math.MaxInt32 {
		return nil, protocolError(fmt.Sprintf("query string must be smaller than %d bytes", math.MaxInt32), "statement::r#virtual:60")
	}
	return &statement{query: query, persistent: persistent, tail: trimmed}, nil
}

// at returns the statement with this index. It is 0 after the last one.
func (s *statement) at(h *handle, index int) (uintptr, error) {
	for len(s.handles) <= index {
		if s.tail == "" {
			return 0, nil
		}
		one, rest, err := h.prepareStatement(s.tail, s.persistent)
		s.tail = rest
		if err != nil {
			return 0, err
		}
		if one != 0 {
			s.handles = append(s.handles, one)
		}
	}
	return s.handles[index], nil
}

func (s *statement) rewind(h *handle) {
	for _, one := range s.handles {
		purego.SyscallN(h.reset, one)
		purego.SyscallN(h.clearBindings, one)
	}
}

func (s *statement) finalize(h *handle) {
	for _, one := range s.handles {
		purego.SyscallN(h.api.finalize, one)
	}
	s.handles = nil
}

const cachedStatements = 100

// connection is SqliteConnection.
type connection struct {
	*handle
	statements map[string]*list.Element // of *statement
	recent     *list.List               // the last used one is at the front
}

func newConnection(h *handle) *connection {
	return &connection{handle: h, statements: map[string]*list.Element{}, recent: list.New()}
}

func (c *connection) close() {
	for e := c.recent.Front(); e != nil; e = e.Next() {
		e.Value.(*statement).finalize(c.handle)
	}
	c.recent.Init()
	clear(c.statements)
	c.handle.close()
}

// statement returns the statements of a query, from the cache if they are persistent.
func (c *connection) statement(query string, persistent bool) (*statement, error) {
	if !persistent {
		return newStatement(query, false)
	}
	if e := c.statements[query]; e != nil {
		c.recent.MoveToFront(e)
		return e.Value.(*statement), nil
	}
	s, err := newStatement(query, true)
	if err != nil {
		return nil, err
	}
	if c.recent.Len() >= cachedStatements {
		oldest := c.recent.Remove(c.recent.Back()).(*statement)
		oldest.finalize(c.handle)
		delete(c.statements, oldest.query)
	}
	c.statements[query] = c.recent.PushFront(s)
	return s, nil
}

// Result is SqliteQueryResult.
type Result struct {
	RowsAffected uint64
	LastInsertID int64
}

// Row is a row of a result while run calls back.
type Row struct {
	values    []any // populated for rows returned by a server driver
	h         *handle
	statement uintptr
	names     []string
}

// Columns are the names of the columns.
func (r *Row) Columns() []string { return r.names }

// Value returns a scalar, bytes, or a decoded JSON value. SQLite strings may contain invalid UTF-8.
func (r *Row) Value(column int) any {
	if r.values != nil {
		return r.values[column]
	}
	i := uintptr(column) //nolint:gosec // not negative
	kind, _, _ := purego.SyscallN(r.h.columnType, r.statement, i)
	switch status(kind) {
	case typeInteger:
		v, _, _ := purego.SyscallN(r.h.columnInt64, r.statement, i)
		return int64(v) //nolint:gosec // an int64 of C
	case typeFloat:
		return r.h.columnDouble(r.statement, int32(column)) //nolint:gosec // SQLite allows 32767 columns
	case typeText:
		return string(r.bytes(i))
	case typeBlob:
		return append([]byte{}, r.bytes(i)...)
	}
	return nil
}

// bytes is valid until the next call for this column. SQLite turns UTF-16 into UTF-8 when it is asked for the length.
func (r *Row) bytes(i uintptr) []byte {
	n, _, _ := purego.SyscallN(r.h.columnBytes, r.statement, i)
	if status(n) <= 0 {
		return nil
	}
	p, _, _ := purego.SyscallN(r.h.columnBlob, r.statement, i)
	if p == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(at(p)), status(n))
}

// run runs a query, which may have several statements. A query without arguments is one with an empty args and not nil.
func (c *connection) run(query string, args []any, persistent bool, row func(*Row) error) (Result, error) {
	var total Result
	s, err := c.statement(query, persistent && args != nil)
	if err != nil {
		return total, err
	}
	if s.persistent {
		defer s.rewind(c.handle)
	} else {
		defer s.finalize(c.handle)
	}
	used := 0
	for index := 0; ; index++ {
		one, err := s.at(c.handle, index)
		if err != nil || one == 0 {
			return total, err
		}
		if args != nil {
			n, err := c.bind(one, args, used)
			if err != nil {
				return total, err
			}
			used += n
		}
		r := &Row{h: c.handle, statement: one}
		for {
			more, err := c.stepStatement(one)
			if err != nil {
				return total, err
			}
			if !more {
				break
			}
			if row == nil {
				continue
			}
			if r.names == nil {
				r.names = c.columnNames(one)
			}
			if err := row(r); err != nil {
				return total, err
			}
		}
		total.RowsAffected += c.changed()
		total.LastInsertID = c.lastInsertID()
	}
}

func (c *connection) columnNames(statement uintptr) []string {
	n, _, _ := purego.SyscallN(c.columnCount, statement)
	names := make([]string, max(status(n), 0))
	for i := range names {
		name, _, _ := purego.SyscallN(c.columnName, statement, uintptr(i)) //nolint:gosec // not negative
		names[i] = lossy(text(name))
	}
	return names
}

// bind binds the arguments from offset on, and returns how many went to a ? without a number.
func (c *connection) bind(statement uintptr, args []any, offset int) (int, error) {
	next := offset
	count, _, _ := purego.SyscallN(c.bindParameterCount, statement)
	for i := 1; i <= status(count); i++ {
		n := 0
		p, _, _ := purego.SyscallN(c.bindParameterName, statement, uintptr(i))
		if p == 0 {
			next++
			n = next
		} else {
			name := text(p)
			ok := false
			switch name[0] {
			case '?':
				n, ok = number(name[1:])
			case '$':
				if n, ok = number(name[1:]); !ok {
					return 0, protocolError("parameters with non-integer names are not currently supported: "+name[1:], "arguments:93")
				}
			}
			if !ok || n == 0 {
				return 0, protocolError("unsupported SQL parameter format: "+name, "arguments:99")
			}
		}
		if n > len(args) {
			break // The others stay NULL.
		}
		if err := c.bindValue(statement, i, args[n-1]); err != nil {
			return 0, err
		}
	}
	return next - offset, nil
}

// number is atoi: it reads the digits at the beginning.
func number(s string) (int, bool) {
	n := 0
	i := 0
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		if n > (math.MaxInt-9)/10 {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, i > 0
}

func (c *connection) bindValue(statement uintptr, index int, value any) error {
	i := uintptr(index) //nolint:gosec // not negative
	var r uintptr
	switch v := value.(type) {
	case nil:
		r, _, _ = purego.SyscallN(c.bindNull, statement, i)
	case int64:
		r, _, _ = purego.SyscallN(c.bindInt64, statement, i, uintptr(v)) //nolint:gosec // an int64 of C
	case float64:
		r = uintptr(c.bindDouble(statement, int32(index), v)) //nolint:gosec // SQLite has a limit of 32766
	case string:
		r, _, _ = purego.SyscallN(c.bindText, statement, i, uintptr(unsafe.Pointer(start(v))), uintptr(len(v)), transient, encodingUTF8)
	case []byte:
		r, _, _ = purego.SyscallN(c.bindBlob, statement, i, uintptr(unsafe.Pointer(start(string(v)))), uintptr(len(v)), transient)
	default:
		return fmt.Errorf("error occurred while encoding a value: %T", value)
	}
	if status(r) != resultOK {
		return databaseError(c.err())
	}
	return nil
}
