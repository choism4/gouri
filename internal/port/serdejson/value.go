package serdejson

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
)

// Features describe the source crate used by the current application.
type Features struct {
	PreserveOrder      bool
	FloatRoundtrip     bool
	ArbitraryPrecision bool
	legacyExponent     bool
	legacyDisplay      bool
	Ryu                bool
}

// UsesRyu reports whether this version predates the switch from ryu to zmij in 1.0.147.
func UsesRyu(version string) bool {
	v, err := semver.ParseVersion(version)
	return err == nil && v.Major == 1 && v.Compare(semver.Version{Major: 1, Patch: 147}) < 0
}

// WithPrecision selects the arbitrary_precision parser and Value visitor
// from the locked serde_json release. Unknown versions use current behavior.
func (f Features) WithPrecision(enabled bool, version string) Features {
	f.ArbitraryPrecision = enabled
	f.legacyExponent, f.legacyDisplay = false, false
	if !enabled {
		return f
	}
	if v, err := semver.ParseVersion(version); err == nil && v.Major == 1 && v.Minor == 0 {
		f.legacyExponent = v.Patch < 149
		f.legacyDisplay = v.Patch < 155
	}
	return f
}

// SameParser reports whether a parsed command can be reused. Object order
// and the formatter for ordinary floats are selected after parsing.
func (f Features) SameParser(other Features) bool {
	if f.ArbitraryPrecision != other.ArbitraryPrecision {
		return false
	}
	if !f.ArbitraryPrecision {
		return f.FloatRoundtrip == other.FloatRoundtrip
	}
	return f.legacyExponent == other.legacyExponent && f.legacyDisplay == other.legacyDisplay && f.Ryu == other.Ryu
}

// Number holds a validated decimal token from an arbitrary_precision Value.
// Its zero value represents 0. Parsing the number at the destination width
// avoids rounding through a float64 or rejecting a large integer up front.
type Number struct {
	token              string
	legacyDisplay, ryu bool
}

func (n Number) String() string {
	if n.token == "" {
		return "0"
	}
	return n.token
}

func (n Number) MarshalJSON() ([]byte, error) { return []byte(n.String()), nil }

func (f Features) number(token string) Number {
	if token == "-0" {
		return Number{}
	}
	if i := strings.IndexAny(token, "eE"); i >= 0 {
		exp := token[i+1:]
		if !f.legacyExponent && exp[0] != '+' && exp[0] != '-' {
			token = token[:i] + "e+" + exp
		} else if token[i] == 'E' {
			token = token[:i] + "e" + exp
		}
	}
	return Number{token, f.legacyDisplay, f.Ryu}
}

// Parse reads the input once without sorting object keys. Command
// arguments and the full Request apply ordering when consuming the tree.
func (f Features) Parse(data []byte) (any, error) {
	return f.ParseSelected(data, nil)
}

// ParseSelected applies a typed visitor with the source application's
// number parsing features. As in Parse, nested Values are still unordered.
func (f Features) ParseSelected(data []byte, selection *Selection) (any, error) {
	p := newParser(data)
	p.defaultFloats = !f.FloatRoundtrip
	p.features = f
	return p.parse(selection)
}

// ParseValue also applies the original Value's ordering and duplicate rules.
func (f Features) ParseValue(data []byte) (any, error) {
	tree, err := f.Parse(data)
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
	return normalize(v, preserve, nil)
}

// RevisitValue handles a Value command parameter. Before 1.0.155
// Number::deserialize_any would visit an f64 also when its Rust Display
// matched the token. For example, a 0.000001 argument was stored as 1e-6.
// Reading a Request or parsing a store file does not take this second step.
func RevisitValue(v any) any {
	out, _ := normalize(v, true, func(n Number) (any, bool) {
		if n.legacyDisplay && strings.Contains(n.token, ".") && !strings.Contains(n.token, "e") {
			if _, s, ok := n.floatValue(); ok && s != n.token {
				n.token = s
				return n, true
			}
		}
		return n, false
	})
	return out
}

func (n Number) floatValue() (float64, string, bool) {
	f, err := strconv.ParseFloat(n.String(), 64)
	if err != nil {
		return 0, "", false
	}
	text := Float64(f)
	if n.ryu {
		text = strings.Replace(text, "e+", "e", 1)
	}
	return f, text, text == n.token || n.legacyDisplay && strconv.FormatFloat(f, 'f', -1, 64) == n.token
}

// BufferContent mirrors Serde's Content visitor. When a variant is not
// known yet, the deserializer must use deserialize_any instead of the
// field's numeric type. Content supports integers through 64 bits.
func BufferContent(v any) (any, error) {
	var err error
	out, _ := normalize(v, true, func(n Number) (any, bool) {
		if err != nil {
			return n, false
		}
		var value any
		value, err = n.VisitAny("any value")
		return value, true
	})
	return out, err
}

// VisitAny is the arbitrary_precision representation passed to
// deserialize_any. An unsupported wide integer uses this visitor's
// expectation, which may be the name of an internally tagged enum.
func (n Number) VisitAny(expected string) (any, error) {
	s := n.String()
	if !strings.ContainsAny(s, ".e") {
		digits, negative := strings.CutPrefix(s, "-")
		kind := "u128"
		if negative {
			if i, err := strconv.ParseInt(s, 10, 64); err == nil {
				return i, nil
			}
			kind = "i128"
		} else if u, err := strconv.ParseUint(s, 10, 64); err == nil {
			return u, nil
		}
		if fits128(digits, negative, negative) {
			return nil, fmt.Errorf("invalid type: integer `%s` as %s, expected %s", s, kind, expected)
		}
	}
	if f, _, ok := n.floatValue(); ok {
		return f, nil
	}
	// A decimal that cannot round-trip as a primitive is passed to
	// deserialize_any through serde_json's private single-key map.
	return &Object{Pairs: []Pair{{Key: "$serde_json::private::Number", Val: s}}}, nil
}

func normalize(v any, preserve bool, visit func(Number) (any, bool)) (any, bool) {
	switch x := v.(type) {
	case Number:
		if visit != nil {
			return visit(x)
		}
	case []any:
		var next []any
		for i, child := range x {
			if val, changed := normalize(child, preserve, visit); changed {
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
			if val, changed := normalize(p.Val, preserve, visit); changed {
				if next == nil {
					next = slices.Clone(x.Pairs)
				}
				next[i].Val = val
			}
		}
		if visit == nil && !ordered {
			if next == nil {
				next = slices.Clone(x.Pairs)
			}
			next = orderPairs(next, preserve)
		}
		if next != nil {
			return &Object{Pairs: next, arbitraryPrecision: x.arbitraryPrecision}, true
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
