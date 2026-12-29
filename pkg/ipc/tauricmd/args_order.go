package tauricmd

// WithPreserveOrder selects serde_json's preserve_order feature for this
// command. By default its Value uses a BTreeMap, so the first invalid field
// can differ even when the object members have the same names and values.
func (a Args) WithPreserveOrder(enabled bool) Args {
	a.preserveOrder = enabled
	return a
}
