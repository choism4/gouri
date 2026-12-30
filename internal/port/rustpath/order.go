package rustpath

import (
	"cmp"
	"strings"
)

// Compare orders components as in std::path::Components. A prefix retains
// its spelling for display but its normalized fields determine its order.
func (it Components) Compare(other Components) int {
	for {
		a, ok := it.Next()
		b, more := other.Next()
		if !ok {
			if more {
				return -1
			}
			return 0
		}
		if !more {
			return 1
		}
		if n := cmp.Compare(a.Kind, b.Kind); n != 0 {
			return n
		}
		if a.Kind == PrefixComponent {
			if n := cmp.Compare(a.Prefix.Kind, b.Prefix.Kind); n != 0 {
				return n
			}
			if n := strings.Compare(a.Prefix.Name, b.Prefix.Name); n != 0 {
				return n
			}
			if n := strings.Compare(a.Prefix.Share, b.Prefix.Share); n != 0 {
				return n
			}
		} else if n := strings.Compare(a.Text, b.Text); n != 0 {
			return n
		}
	}
}
