package ipc

import (
	"slices"

	"github.com/choism4/gouri/internal/port/rustpath"
)

// PathBuf is a path in a collection. Keep the original spelling of the first
// insertion even when another path has the same components.
type PathBuf string

func orderedPaths(values []PathBuf) int {
	paths := make(map[PathBuf]rustpath.Components, len(values))
	for _, name := range values {
		paths[name] = rustpath.Host.Components(string(name))
	}
	compare := func(a, b PathBuf) int { return paths[a].Compare(paths[b]) }
	slices.SortStableFunc(values, compare)
	return len(slices.CompactFunc(values, func(a, b PathBuf) bool { return compare(a, b) == 0 }))
}

// HashSet uses a stable iteration order in Go. Rust's HashSet does not
// promise an iteration order. IndexSet preserves the first insertion.
type HashSet[T SetScalar] []T
type IndexSet[T SetScalar] []T

// indexmap uses a distinct Serde visitor even for an empty input.
func (*IndexSet[T]) sequenceExpectation() string { return "a set" }

// CollectionKey is the comparable value for a key or set element.
// Keep the original spelling separately for iteration and serialization.
func CollectionKey[T SetScalar](v T) T {
	if path, ok := any(v).(PathBuf); ok {
		return any(PathBuf(rustpath.Host.ComponentKey(string(path)))).(T)
	}
	return v
}

func uniqueValues[T SetScalar](values []T) []T {
	if len(values) < 2 {
		return values
	}
	seen := make(map[T]struct{})
	out := values[:0]
	for _, v := range values {
		key := CollectionKey(v)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, v)
	}
	clear(values[len(out):])
	return out
}

func (s *HashSet[T]) finishSet()  { *s = uniqueValues([]T(*s)) }
func (s *IndexSet[T]) finishSet() { *s = uniqueValues([]T(*s)) }

// Outbound values can come from ordinary Go slices. Make a copy before
// dropping duplicates to leave application state and shared arrays alone.
func (s HashSet[T]) MarshalJSON() ([]byte, error) {
	return marshalSet(uniqueValues(slices.Clone([]T(s))))
}
func (s IndexSet[T]) MarshalJSON() ([]byte, error) {
	return marshalSet(uniqueValues(slices.Clone([]T(s))))
}
