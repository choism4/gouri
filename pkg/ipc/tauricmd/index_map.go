package tauricmd

import (
	"fmt"
	"iter"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/pkg/ipc"
)

type indexKey interface {
	bool | byte | int | uint | int64 | uint64 | string | Int128 | Uint128 | PathBuf
}

// IndexMap is the command representation of indexmap::IndexMap. It
// retains the order the Rust visitor received from serde_json, which
// depends on preserve_order. The zero value is an empty map.
// Like a Go map, copies of an initialized IndexMap share their contents.
type IndexMap[K indexKey, V any] struct {
	data *indexData[K, V]
}

type indexData[K indexKey, V any] struct {
	order  []K
	values map[K]V
}

// Len reports the number of distinct keys.
func (m IndexMap[K, V]) Len() int {
	if m.data == nil {
		return 0
	}
	return len(m.data.order)
}

// Keys returns a copy in insertion order.
func (m IndexMap[K, V]) Keys() []K {
	if m.data == nil {
		return []K{}
	}
	return slices.Clone(m.data.order)
}

// Get looks up a value without changing its position.
func (m IndexMap[K, V]) Get(key K) (value V, ok bool) {
	if m.data != nil {
		value, ok = m.data.values[port.CollectionKey(key)]
	}
	return
}

// Insert returns the old value and whether it was replaced. Replacing
// an existing key leaves it in place.
func (m *IndexMap[K, V]) Insert(key K, value V) (old V, replaced bool) {
	if m.data == nil {
		m.data = &indexData[K, V]{values: make(map[K]V)}
	}
	token := port.CollectionKey(key)
	old, replaced = m.data.values[token]
	if !replaced {
		m.data.order = append(m.data.order, key)
	}
	m.data.values[token] = value
	return
}

// ShiftRemove removes a key while keeping the other entries in order.
func (m *IndexMap[K, V]) ShiftRemove(key K) (old V, removed bool) {
	if old, removed = m.Get(key); removed {
		token := port.CollectionKey(key)
		delete(m.data.values, token)
		i := slices.IndexFunc(m.data.order, func(k K) bool { return port.CollectionKey(k) == token })
		m.data.order = slices.Delete(m.data.order, i, i+1)
	}
	return
}

// All yields entries in insertion order. Avoid structural changes to
// the map during iteration.
func (m IndexMap[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m.data == nil {
			return
		}
		for _, k := range m.data.order {
			if !yield(k, m.data.values[port.CollectionKey(k)]) {
				return
			}
		}
	}
}

func (m IndexMap[K, V]) MarshalJSON() ([]byte, error) {
	var obj ipc.TauriObject
	for k, v := range m.All() {
		obj.Field(fmt.Sprint(k), v)
	}
	return obj.MarshalJSON()
}

func (m *IndexMap[K, V]) UnmarshalJSON(data []byte) error {
	raw, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return m.UnmarshalTauriValueWithHint(Value{Value: raw}, "")
}

// UnmarshalTauriValueWithHint decodes a normalized IPC argument in
// visitation order. Finish each key and value before reading the next.
func (m *IndexMap[K, V]) UnmarshalTauriValueWithHint(input Value, hint string) error {
	obj, ok := input.Value.(*serdejson.Object)
	if !ok {
		return port.InvalidType(input.Value, "a map")
	}
	keyHint, valueHint, split := strings.Cut(hint, ":")
	if !split {
		keyHint, valueHint = "", hint
	}
	count := len(obj.Pairs)
	next := IndexMap[K, V]{data: &indexData[K, V]{order: make([]K, 0, count), values: make(map[K]V, count)}}
	for _, p := range obj.Pairs {
		key, err := port.DecodeMapKey[K](p.Key, keyHint)
		if err != nil {
			return err
		}
		var v V
		if err := port.DecodeValueWithInteger(p.Val, &v, valueHint); err != nil {
			return err
		}
		next.Insert(key, v)
	}
	*m = next
	return nil
}
