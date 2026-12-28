package serdejson

import (
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
)

// Features describe the source crate used by the current application.
type Features struct {
	PreserveOrder  bool
	FloatRoundtrip bool
	Ryu            bool
}

// UsesRyu reports whether this version predates the switch from ryu to zmij in 1.0.147.
func UsesRyu(version string) bool {
	v, err := semver.ParseVersion(version)
	return err == nil && v.Major == 1 && v.Compare(semver.Version{Major: 1, Patch: 147}) < 0
}

// ParseValue decodes the original JSON once using the selected parser.
// Already decoded values must not go through the default float conversion twice.
func (f Features) ParseValue(data []byte) (any, error) {
	parse := ParseCommand
	if f.FloatRoundtrip {
		parse = Parse
	}
	tree, err := parse(data)
	if err != nil {
		return nil, err
	}
	v, _ := NormalizeValue(tree, f.PreserveOrder)
	return v, nil
}

// NormalizeValue applies serde_json::Value duplicate and ordering rules.
// It reports whether the input was changed in the result.
// The parsed message can be shared with a Request or another command
// visitor. Copy just the branches whose order or contents must change.
func NormalizeValue(v any, preserve bool) (any, bool) {
	switch x := v.(type) {
	case []any:
		var next []any
		for i, child := range x {
			if val, changed := NormalizeValue(child, preserve); changed {
				if next == nil {
					next = slices.Clone(x)
				}
				next[i] = val
			}
		}
		if next != nil {
			return next, true
		}
	case *Object:
		var next []Pair
		ordered := true
		for i, p := range x.Pairs {
			if i > 0 && x.Pairs[i-1].Key >= p.Key {
				ordered = false
			}
			if val, changed := NormalizeValue(p.Val, preserve); changed {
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
			return &Object{Pairs: next}, true
		}
	}
	return v, false
}

// A Value retains the last value for a repeated key. With preserve_order
// the entry remains in the position of its first occurrence.
func orderPairs(pairs []Pair, preserve bool) []Pair {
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
	slices.SortStableFunc(pairs, func(a, b Pair) int { return strings.Compare(a.Key, b.Key) })
	out := pairs[:0]
	for i, p := range pairs {
		if i+1 == len(pairs) || pairs[i+1].Key != p.Key {
			out = append(out, p)
		}
	}
	return out
}
