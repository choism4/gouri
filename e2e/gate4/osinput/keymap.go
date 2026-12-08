package osinput

// usKey describes how to produce an ASCII character on a US keyboard layout:
// the unshifted base character of its key and whether Shift is needed.
type usKey struct {
	base  rune
	shift bool
}

const shiftedPairs = "~`!1@2#3$4%5^6&7*8(9)0_-+={[}]|\\:;\"'<,>.?/"

// usLayout maps a printable ASCII rune to its key on a US layout.
func usLayout(r rune) (usKey, bool) {
	switch {
	case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == ' ':
		return usKey{base: r}, true
	case r >= 'A' && r <= 'Z':
		return usKey{base: r - 'A' + 'a', shift: true}, true
	}
	for i := 0; i+1 < len(shiftedPairs); i += 2 {
		if rune(shiftedPairs[i]) == r {
			return usKey{base: rune(shiftedPairs[i+1]), shift: true}, true
		}
		if rune(shiftedPairs[i+1]) == r {
			return usKey{base: r}, true
		}
	}
	return usKey{}, false
}
