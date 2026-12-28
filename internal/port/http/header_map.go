// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/header/map.rs.

package http

import (
	"errors"
	"iter"
	"slices"
)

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

type headerBucket struct {
	key HeaderName
	// Clones may share the existing values. Never overwrite a value in
	// place. Clone clips the slice so appends on independent maps cannot
	// write to the same spare capacity.
	values []HeaderValue
}

// HeaderMap models http::HeaderMap from Rust's http 1.5.0 crate.
//
// The underlying storage is unexported so callers cannot insert unvalidated or
// mixed-case literal keys that bypass case-insensitive lookup.
//
// Cross-key iteration order matches http 1.5.0's Vec<Bucket> with swap-remove
// (src/header/map.rs:912-917,1613-1614,2326-2355): new keys append at the end,
// updating/appending an existing key keeps its bucket position, repeated values
// remain grouped in insertion order, and removing a key moves the last bucket
// into the removed slot.
//
// Always pass HeaderMap by pointer and copy with Clone(). A shallow struct
// value copy shares index while copying the buckets slice header, so later
// additions can invalidate lookups through the copy.
type HeaderMap struct {
	buckets []headerBucket
	index   map[HeaderName]int
}

// NewHeaderMap creates an empty HeaderMap.
func NewHeaderMap() *HeaderMap {
	return &HeaderMap{index: make(map[HeaderName]int)}
}

func (m *HeaderMap) ensure() {
	if m.index == nil {
		m.index = make(map[HeaderName]int)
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
	if len(m.buckets) >= maxHeaderMapKeys {
		return HeaderValue{}, false, ErrMaxSizeReached
	}
	idx, exists := m.index[name]
	if !exists {
		m.index[name] = len(m.buckets)
		m.buckets = append(m.buckets, headerBucket{
			key:    name,
			values: []HeaderValue{value.Clone()},
		})
		return HeaderValue{}, false, nil
	}
	prev := m.buckets[idx].values[0].Clone()
	m.buckets[idx].values = []HeaderValue{value.Clone()}
	return prev, true, nil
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
	if len(m.buckets) >= maxHeaderMapKeys {
		return false, ErrMaxSizeReached
	}
	idx, exists := m.index[name]
	if !exists {
		m.index[name] = len(m.buckets)
		m.buckets = append(m.buckets, headerBucket{
			key:    name,
			values: []HeaderValue{value.Clone()},
		})
		return false, nil
	}
	m.buckets[idx].values = append(m.buckets[idx].values, value.Clone())
	return true, nil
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

// SetFirst replaces only the first value associated with name, leaving any
// subsequent values and bucket order intact. Matches mutating *map.get_mut(key)
// (http 1.5.0 src/header/map.rs:844-855). Returns the previous first value and
// true if name was present, or (HeaderValue{}, false) otherwise.
func (m *HeaderMap) SetFirst(name HeaderName, value HeaderValue) (HeaderValue, bool) {
	if m == nil || m.index == nil || !name.IsValid() {
		return HeaderValue{}, false
	}
	idx, exists := m.index[name]
	if !exists || len(m.buckets[idx].values) == 0 {
		return HeaderValue{}, false
	}
	prev := m.buckets[idx].values[0].Clone()
	m.buckets[idx].values = slices.Clone(m.buckets[idx].values)
	m.buckets[idx].values[0] = value.Clone()
	return prev, true
}

// SetFirstStr parses name case-insensitively and replaces only its first value.
func (m *HeaderMap) SetFirstStr(name string, value HeaderValue) (HeaderValue, bool) {
	n, err := ParseHeaderName(name)
	if err != nil {
		return HeaderValue{}, false
	}
	return m.SetFirst(n, value)
}

// Get returns a copy of the first value for name, matching HeaderMap::get.
func (m *HeaderMap) Get(name HeaderName) (HeaderValue, bool) {
	if m == nil || m.index == nil || !name.IsValid() {
		return HeaderValue{}, false
	}
	idx, exists := m.index[name]
	if !exists || len(m.buckets[idx].values) == 0 {
		return HeaderValue{}, false
	}
	return m.buckets[idx].values[0].Clone(), true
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
	if m == nil || m.index == nil || !name.IsValid() {
		return nil
	}
	idx, exists := m.index[name]
	if !exists || len(m.buckets[idx].values) == 0 {
		return nil
	}
	vals := m.buckets[idx].values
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
	if m == nil || m.index == nil || !name.IsValid() {
		return false
	}
	idx, exists := m.index[name]
	return exists && len(m.buckets[idx].values) > 0
}

// ContainsKeyStr parses name case-insensitively and checks presence.
func (m *HeaderMap) ContainsKeyStr(name string) bool {
	n, err := ParseHeaderName(name)
	if err != nil {
		return false
	}
	return m.ContainsKey(n)
}

// Remove deletes all values for name using swap-remove on the bucket slice
// (matching HeaderMap::remove / remove_found at src/header/map.rs:1585-1615)
// and returns the first value if present.
func (m *HeaderMap) Remove(name HeaderName) (HeaderValue, bool) {
	if m == nil || m.index == nil || !name.IsValid() {
		return HeaderValue{}, false
	}
	idx, exists := m.index[name]
	if !exists {
		return HeaderValue{}, false
	}
	prev := m.buckets[idx].values[0].Clone()
	delete(m.index, name)

	last := len(m.buckets) - 1
	if idx != last {
		moved := m.buckets[last]
		m.buckets[idx] = moved
		m.index[moved.key] = idx
	}
	m.buckets[last] = headerBucket{}
	m.buckets = m.buckets[:last]
	return prev, true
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
	for i := range m.buckets {
		n += len(m.buckets[i].values)
	}
	return n
}

// KeysLen returns the number of distinct header names with at least one value.
func (m *HeaderMap) KeysLen() int {
	if m == nil {
		return 0
	}
	return len(m.buckets)
}

// IsEmpty reports whether m has no header values.
func (m *HeaderMap) IsEmpty() bool { return m.Len() == 0 }

// Clone returns a deep copy of m preserving exact bucket and value order (nil stays nil).
func (m *HeaderMap) Clone() *HeaderMap {
	if m == nil {
		return nil
	}
	cp := &HeaderMap{
		buckets: make([]headerBucket, len(m.buckets)),
		index:   make(map[HeaderName]int, len(m.buckets)),
	}
	for i, b := range m.buckets {
		cp.buckets[i] = headerBucket{key: b.key, values: slices.Clip(b.values)}
		cp.index[b.key] = i
	}
	return cp
}

// Iter returns all (name, value) pairs in deterministic bucket order matching
// http 1.5.0's Vec<Bucket> with swap-remove, keeping repeated values grouped
// in insertion order.
func (m *HeaderMap) Iter() []HeaderEntry {
	if m == nil || len(m.buckets) == 0 {
		return nil
	}
	out := make([]HeaderEntry, 0, m.Len())
	for name, value := range m.All() {
		out = append(out, HeaderEntry{Name: name, Value: value})
	}
	return out
}

// All yields headers in the same order as Iter, without allocating a snapshot.
// The map must not be changed during iteration.
func (m *HeaderMap) All() iter.Seq2[HeaderName, HeaderValue] {
	return func(yield func(HeaderName, HeaderValue) bool) {
		if m == nil {
			return
		}
		for _, b := range m.buckets {
			for _, v := range b.values {
				if !yield(b.key, v) {
					return
				}
			}
		}
	}
}
