package tauricmd

import (
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
)

// WithPreserveOrder selects serde_json's preserve_order feature for this
// command. By default its Value uses a BTreeMap, so the first invalid field
// can differ even when the object members have the same names and values.
func (a Args) WithPreserveOrder(enabled bool) Args {
	a.preserveOrder = enabled
	return a
}

// The parsed message can be shared with a Request or another command
// visitor. Copy just the branches whose order or contents must change.
func argumentValue(v any, preserve bool) (any, bool) {
	switch x := v.(type) {
	case []any:
		var next []any
		for i, child := range x {
			if val, changed := argumentValue(child, preserve); changed {
				if next == nil {
					next = slices.Clone(x)
				}
				next[i] = val
			}
		}
		if next != nil {
			return next, true
		}
	case *serdejson.Object:
		var next []serdejson.Pair
		ordered := true
		for i, p := range x.Pairs {
			if i > 0 && x.Pairs[i-1].Key >= p.Key {
				ordered = false
			}
			if val, changed := argumentValue(p.Val, preserve); changed {
				if next == nil {
					next = slices.Clone(x.Pairs)
				}
				next[i].Val = val
			}
		}
		if !ordered {
			if next == nil {
				next = slices.Clone(x.Pairs)
			}
			next = orderPairs(next, preserve)
		}
		if next != nil {
			return &serdejson.Object{Pairs: next}, true
		}
	}
	return v, false
}

// A Value retains the last value for a repeated key. With preserve_order
// the entry remains in the position of its first occurrence.
func orderPairs(pairs []serdejson.Pair, preserve bool) []serdejson.Pair {
	if preserve {
		first := make(map[string]int, len(pairs))
		out := pairs[:0]
		for _, p := range pairs {
			if i, seen := first[p.Key]; seen {
				out[i].Val = p.Val
			} else {
				first[p.Key] = len(out)
				out = append(out, p)
			}
		}
		return out
	}
	slices.SortStableFunc(pairs, func(a, b serdejson.Pair) int { return strings.Compare(a.Key, b.Key) })
	out := pairs[:0]
	for i, p := range pairs {
		if i+1 == len(pairs) || pairs[i+1].Key != p.Key {
			out = append(out, p)
		}
	}
	return out
}
