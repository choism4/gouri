package tauricmd

import (
	"fmt"
	"maps"
	"slices"

	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/pkg/ipc"
)

// BTreeMap uses Rust key order when sending a reply. Go range over
// the map itself still has ordinary Go map iteration semantics.
// Use distinct path components for keys when building a reply by hand.
type BTreeMap[K indexKey, V any] map[K]V

func (m BTreeMap[K, V]) MarshalJSON() ([]byte, error) {
	keys := port.SortedUnique(slices.Collect(maps.Keys(m)))
	if len(keys) != len(m) {
		// A manually constructed Go map has no insertion order. Never pick
		// a random value when different spellings represent the same path.
		return nil, fmt.Errorf("BTreeMap contains equivalent path keys")
	}
	var obj ipc.TauriObject
	for _, key := range keys {
		obj.Field(fmt.Sprint(key), m[key])
	}
	return obj.MarshalJSON()
}
