// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/header/map.rs.

package http

import "errors"

const (
	maxHeaderMapSize = 1 << 15                               // http 1.5.0 src/header/map.rs:289
	maxHeaderMapKeys = maxHeaderMapSize - maxHeaderMapSize/4 // usable_capacity(MAX_SIZE), map.rs:3704-3706 (24576)
)

// ErrMaxSizeReached matches http::header::MaxSizeReached (src/header/map.rs:3695).
var ErrMaxSizeReached = errors.New("max size reached")

// HeaderEntry is a single (name, value) pair yielded by HeaderMap.Iter.
type HeaderEntry struct {
	Name  HeaderName
	Value HeaderValue
}

// HeaderMap models http::HeaderMap from Rust's http 1.5.0 crate.
//
// The underlying map is unexported so callers cannot insert unvalidated or
// mixed-case literal keys that bypass case-insensitive lookup.
// Values for a single key preserve insertion order; cross-key iteration order
// is unspecified (matching http::HeaderMap, which does not sort keys).
type HeaderMap struct {
	entries map[HeaderName][]HeaderValue
}

// NewHeaderMap creates an empty HeaderMap.
func NewHeaderMap() *HeaderMap {
	return &HeaderMap{entries: make(map[HeaderName][]HeaderValue)}
}

func (m *HeaderMap) ensure() {
	if m.entries == nil {
		m.entries = make(map[HeaderName][]HeaderValue)
	}
}

// TryInsert replaces all values for name with value, returning the first
// previous value, whether name was present, and ErrMaxSizeReached when the map
// is already at http::HeaderMap's MAX_SIZE usable key limit (24576).
// Matches HeaderMap::try_insert (src/header/map.rs:1331-1338,1777-1796):
// capacity is reserved before lookup, so replacing an existing key at capacity
// also returns ErrMaxSizeReached without modifying the map.
func (m *HeaderMap) TryInsert(name HeaderName, value HeaderValue) (HeaderValue, bool, error) {
	if !name.IsValid() {
		panic("HeaderMap.TryInsert with zero HeaderName")
	}
	m.ensure()
	if len(m.entries) >= maxHeaderMapKeys {
		return HeaderValue{}, false, ErrMaxSizeReached
	}
	prev := m.entries[name]
	m.entries[name] = []HeaderValue{value.Clone()}
	if len(prev) == 0 {
		return HeaderValue{}, false, nil
	}
	return prev[0].Clone(), true, nil
}

// Insert replaces all values for name with value, returning the first previous
// value and true if name was already present (matching HeaderMap::insert).
// Panics if capacity exceeds maxHeaderMapKeys; use TryInsert to handle errors.
func (m *HeaderMap) Insert(name HeaderName, value HeaderValue) (HeaderValue, bool) {
	prev, existed, err := m.TryInsert(name, value)
	if err != nil {
		panic("size overflows MAX_SIZE")
	}
	return prev, existed
}

// TryAppend pushes value to the end of the values associated with name and
// returns whether name was previously present, or ErrMaxSizeReached when the
// map is already at http::HeaderMap's MAX_SIZE usable key limit (24576).
// Matches HeaderMap::try_append (src/header/map.rs:1474-1481,1777-1796):
// capacity is reserved before lookup, so appending to an existing key at
// capacity also returns ErrMaxSizeReached without modifying the map.
func (m *HeaderMap) TryAppend(name HeaderName, value HeaderValue) (bool, error) {
	if !name.IsValid() {
		panic("HeaderMap.TryAppend with zero HeaderName")
	}
	m.ensure()
	if len(m.entries) >= maxHeaderMapKeys {
		return false, ErrMaxSizeReached
	}
	prev := m.entries[name]
	existed := len(prev) > 0
	m.entries[name] = append(prev, value.Clone())
	return existed, nil
}

// Append pushes value to the end of the values associated with name and returns
// true if name was previously present, false otherwise (matching HeaderMap::append).
// Panics if capacity exceeds maxHeaderMapKeys; use TryAppend to handle errors.
func (m *HeaderMap) Append(name HeaderName, value HeaderValue) bool {
	existed, err := m.TryAppend(name, value)
	if err != nil {
		panic("size overflows MAX_SIZE")
	}
	return existed
}

// Get returns a copy of the first value for name, matching HeaderMap::get.
func (m *HeaderMap) Get(name HeaderName) (HeaderValue, bool) {
	if m == nil || m.entries == nil || !name.IsValid() {
		return HeaderValue{}, false
	}
	vals := m.entries[name]
	if len(vals) == 0 {
		return HeaderValue{}, false
	}
	return vals[0].Clone(), true
}

// GetStr parses name case-insensitively and returns the first value, or
// (HeaderValue{}, false) if name is invalid or absent (matching HeaderMap::get(&str)).
func (m *HeaderMap) GetStr(name string) (HeaderValue, bool) {
	n, err := ParseHeaderName(name)
	if err != nil {
		return HeaderValue{}, false
	}
	return m.Get(n)
}

// GetAll returns copies of all values for name in insertion order.
func (m *HeaderMap) GetAll(name HeaderName) []HeaderValue {
	if m == nil || m.entries == nil || !name.IsValid() {
		return nil
	}
	vals := m.entries[name]
	if len(vals) == 0 {
		return nil
	}
	out := make([]HeaderValue, len(vals))
	for i, v := range vals {
		out[i] = v.Clone()
	}
	return out
}

// GetAllStr parses name case-insensitively and returns all values in insertion order.
func (m *HeaderMap) GetAllStr(name string) []HeaderValue {
	n, err := ParseHeaderName(name)
	if err != nil {
		return nil
	}
	return m.GetAll(n)
}

// ContainsKey reports whether name is present with at least one value.
func (m *HeaderMap) ContainsKey(name HeaderName) bool {
	if m == nil || m.entries == nil || !name.IsValid() {
		return false
	}
	return len(m.entries[name]) > 0
}

// ContainsKeyStr parses name case-insensitively and checks presence.
func (m *HeaderMap) ContainsKeyStr(name string) bool {
	n, err := ParseHeaderName(name)
	if err != nil {
		return false
	}
	return m.ContainsKey(n)
}

// Remove deletes all values for name and returns the first value if present
// (matching HeaderMap::remove).
func (m *HeaderMap) Remove(name HeaderName) (HeaderValue, bool) {
	if m == nil || m.entries == nil || !name.IsValid() {
		return HeaderValue{}, false
	}
	vals := m.entries[name]
	delete(m.entries, name)
	if len(vals) == 0 {
		return HeaderValue{}, false
	}
	return vals[0].Clone(), true
}

// RemoveStr parses name case-insensitively and removes all values for it.
func (m *HeaderMap) RemoveStr(name string) (HeaderValue, bool) {
	n, err := ParseHeaderName(name)
	if err != nil {
		return HeaderValue{}, false
	}
	return m.Remove(n)
}

// Len returns the total number of (name, value) pairs stored in m.
func (m *HeaderMap) Len() int {
	if m == nil {
		return 0
	}
	n := 0
	for _, vals := range m.entries {
		n += len(vals)
	}
	return n
}

// KeysLen returns the number of distinct header names with at least one value.
func (m *HeaderMap) KeysLen() int {
	if m == nil {
		return 0
	}
	n := 0
	for _, vals := range m.entries {
		if len(vals) > 0 {
			n++
		}
	}
	return n
}

// IsEmpty reports whether m has no header values.
func (m *HeaderMap) IsEmpty() bool { return m.Len() == 0 }

// Clone returns a deep copy of m (nil stays nil).
func (m *HeaderMap) Clone() *HeaderMap {
	if m == nil {
		return nil
	}
	cp := &HeaderMap{entries: make(map[HeaderName][]HeaderValue, len(m.entries))}
	for k, vals := range m.entries {
		if len(vals) == 0 {
			continue
		}
		vc := make([]HeaderValue, len(vals))
		for i, v := range vals {
			vc[i] = v.Clone()
		}
		cp.entries[k] = vc
	}
	return cp
}

// Iter returns all (name, value) pairs. Cross-key order is unspecified (matching
// http::HeaderMap); values for a given key remain in insertion order.
func (m *HeaderMap) Iter() []HeaderEntry {
	if m == nil || len(m.entries) == 0 {
		return nil
	}
	out := make([]HeaderEntry, 0, m.Len())
	for k, vals := range m.entries {
		for _, v := range vals {
			out = append(out, HeaderEntry{Name: k, Value: v.Clone()})
		}
	}
	return out
}
