package tauricmd

import "testing"

func TestUnitVariants(t *testing.T) {
	variants := []Variant{{Name: "light", Aliases: []string{"white", "day", "day"}}, {Name: "night", Aliases: []string{"black"}}}
	for _, tc := range []struct{ input, value, message string }{
		{`"white"`, "light", ""},
		{`{"black":null}`, "night", ""},
		{`null`, "", "invalid type: null, expected string or map"},
		{`{"night":false}`, "", "invalid type: boolean `false`, expected unit"},
		{`{}`, "", "invalid value: map, expected map with a single key"},
		{`{"light":null,"night":null}`, "", "invalid value: map, expected map with a single key"},
		{`{"Dark":1}`, "", "unknown variant `Dark`, expected one of `day`, `light`, `white`, `black`, `night`"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := UnitVariant([]byte(tc.input), variants...)
			var msg string
			if err != nil {
				msg = err.Error()
			}
			if got != tc.value || msg != tc.message {
				t.Fatalf("got (%q, %q), want (%q, %q)", got, msg, tc.value, tc.message)
			}
		})
	}
	if got, err := UnitVariant([]byte(`"extra"`), append(variants, Variant{Name: "unknown", Other: true})...); err != nil || got != "unknown" {
		t.Fatalf("fallback: %q %v", got, err)
	}
	for _, tc := range []struct {
		variants []Variant
		message  string
	}{
		{[]Variant{{Name: "a"}}, "unknown variant `b`, expected `a`"},
		{[]Variant{{Name: "a"}, {Name: "c"}}, "unknown variant `b`, expected `a` or `c`"},
	} {
		if _, err := UnitVariant([]byte(`"b"`), tc.variants...); err == nil || err.Error() != tc.message {
			t.Fatalf("got %v, want %s", err, tc.message)
		}
	}
}
