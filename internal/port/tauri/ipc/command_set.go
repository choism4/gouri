package ipc

import "slices"

// HashSet uses a stable iteration order in Go. Rust's HashSet does not
// promise an iteration order. IndexSet preserves the first insertion.
type HashSet[T SetScalar] []T
type IndexSet[T SetScalar] []T

// indexmap uses a distinct Serde visitor even for an empty input.
func (*IndexSet[T]) sequenceExpectation() string { return "a set" }

func uniqueValues[T SetScalar](values []T) []T {
	if len(values) < 2 {
		return values
	}
	seen := make(map[T]struct{})
	out := values[:0]
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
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
