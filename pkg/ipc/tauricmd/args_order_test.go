package tauricmd

import (
	"strings"
	"testing"
)

type orderEntry struct {
	Zebra string `json:"zebra"`
	Mango string `json:"mango"`
	Apple string `json:"apple"`
}

func TestObjectArgumentOrder(t *testing.T) {
	for _, tc := range []struct {
		wire  string
		dst   any
		first string
	}{
		{`{"zebra":3,"apple":1,"mango":2}`, new(orderEntry), "integer `1`"},
		{`{"mango":2,"apple":1}`, new(orderEntry), "integer `1`"},
		{`{"mango":2}`, new(orderEntry), "integer `2`"},
		{`{"apple":"ok"}`, new(orderEntry), "missing field `zebra`"},
		{`{"中":1,"가":2,"a":3}`, new(map[string]string), "integer `3`"},
		{`[{"zebra":3,"apple":1,"mango":2}]`, new([]orderEntry), "integer `1`"},
		{`{"rows":[{"zebra":3,"apple":1}]}`, new(map[string][]map[string]string), "integer `1`"},
	} {
		args := NewArgs("echo", []byte(`{"value":`+tc.wire+"}"))
		if err := args.Decode("value", "", tc.dst); err == nil || !strings.Contains(err.Error(), tc.first) {
			t.Errorf("%s: %v, expected %s", tc.wire, err, tc.first)
		}
	}
}

func TestPreserveObjectArgumentOrder(t *testing.T) {
	args := NewArgs("echo", []byte(`{"value":[{"mango":2,"apple":1,"mango":4}]}`))
	ordered := args.WithPreserveOrder(true)
	for _, tc := range []struct {
		args  Args
		first string
	}{{args, "integer `1`"}, {ordered, "integer `4`"}, {args, "integer `1`"}} {
		var value []orderEntry
		if err := tc.args.Decode("value", "", &value); err == nil || !strings.Contains(err.Error(), tc.first) {
			t.Errorf("got %v, expected %s", err, tc.first)
		}
	}
}
