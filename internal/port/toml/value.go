// Copyright (c) Individual contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from toml 1.0.6+spec-1.1.0, src/value.rs and src/map.rs
// (with preserve_order enabled, matching cargo-mobile2 0.22.5).

package toml

// Value is the sealed interface for toml::Value.
type Value interface {
	tomlValue()
	TypeName() string
}

// StringValue is Value::String.
type StringValue string

func (StringValue) tomlValue()       {}
func (StringValue) TypeName() string { return "string" }

// IntegerValue is Value::Integer (i64).
type IntegerValue int64

func (IntegerValue) tomlValue()       {}
func (IntegerValue) TypeName() string { return "integer" }

// FloatValue is Value::Float (f64).
type FloatValue float64

func (FloatValue) tomlValue()       {}
func (FloatValue) TypeName() string { return "float" }

// BooleanValue is Value::Boolean.
type BooleanValue bool

func (BooleanValue) tomlValue()       {}
func (BooleanValue) TypeName() string { return "boolean" }

// DatetimeValue is Value::Datetime.
type DatetimeValue Datetime

func (DatetimeValue) tomlValue()       {}
func (DatetimeValue) TypeName() string { return "datetime" }

// ArrayValue is Value::Array.
type ArrayValue struct {
	Items         []Value
	itemSpans     []Span
	arrayOfTables bool
}

func (*ArrayValue) tomlValue()       {}
func (*ArrayValue) TypeName() string { return "array" }

// Entry is a single key-value pair in an ordered Table.
type Entry struct {
	Key   string
	Value Value
}

// Table is Value::Table preserving insertion order (feature = "preserve_order").
type Table struct {
	entries  []Entry
	index    map[string]int
	implicit bool
	dotted   bool
	inline   bool
	span     Span
	input    string
	keySpans map[string]Span
	valSpans map[string]Span
}

// NewTable creates an empty ordered Table.
func NewTable() *Table {
	return &Table{index: make(map[string]int)}
}

func (*Table) tomlValue()       {}
func (*Table) TypeName() string { return "table" }

// Len returns the number of entries in t.
func (t *Table) Len() int {
	if t == nil {
		return 0
	}
	return len(t.entries)
}

// Get returns the value for key and whether it exists.
func (t *Table) Get(key string) (Value, bool) {
	if t == nil || t.index == nil {
		return nil, false
	}
	i, ok := t.index[key]
	if !ok {
		return nil, false
	}
	return t.entries[i].Value, true
}

// Set inserts or updates key while preserving existing insertion order.
func (t *Table) Set(key string, val Value) {
	if t.index == nil {
		t.index = make(map[string]int)
	}
	if i, ok := t.index[key]; ok {
		t.entries[i].Value = val
		return
	}
	t.index[key] = len(t.entries)
	t.entries = append(t.entries, Entry{Key: key, Value: val})
}

// Delete removes key from t while preserving the order of remaining entries.
func (t *Table) Delete(key string) bool {
	if t == nil || t.index == nil {
		return false
	}
	i, ok := t.index[key]
	if !ok {
		return false
	}
	t.entries = append(t.entries[:i], t.entries[i+1:]...)
	delete(t.index, key)
	for j := i; j < len(t.entries); j++ {
		t.index[t.entries[j].Key] = j
	}
	return true
}

// Entries returns a copy of t's key-value pairs in insertion order.
func (t *Table) Entries() []Entry {
	if t == nil || len(t.entries) == 0 {
		return nil
	}
	out := make([]Entry, len(t.entries))
	copy(out, t.entries)
	return out
}

// Keys returns the keys of t in insertion order.
func (t *Table) Keys() []string {
	if t == nil || len(t.entries) == 0 {
		return nil
	}
	out := make([]string, len(t.entries))
	for i, e := range t.entries {
		out[i] = e.Key
	}
	return out
}

func (t *Table) setKeySpan(key string, sp Span) {
	if t.keySpans == nil {
		t.keySpans = make(map[string]Span)
	}
	t.keySpans[key] = sp
}

func (t *Table) setValSpan(key string, sp Span) {
	if t.valSpans == nil {
		t.valSpans = make(map[string]Span)
	}
	t.valSpans[key] = sp
}
