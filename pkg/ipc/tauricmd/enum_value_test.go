package tauricmd

import "testing"

func TestEnumPayloads(t *testing.T) {
	action := Enum{Name: "Action", Tag: "kind"}
	answer := Enum{Name: "Action", Tag: "kind", Content: "data", DenyUnknownFields: true}
	plain := Enum{Name: "Action"}
	variants := []Variant{{Name: "reset"}, {Name: "scale", Aliases: []string{"zoom"}}, {Name: "pan"}, {Name: "add"}}
	for _, tc := range []struct {
		enum        Enum
		input, want string
	}{
		{plain, `"reset"`, `"reset"`},
		{plain, `{"reset":null}`, `"reset"`},
		{plain, `"zoom"`, "invalid type: unit variant, expected newtype variant"},
		{plain, `{"zoom":7}`, `{"scale":7}`},
		{plain, `{"scale":256}`, "invalid value: integer `256`, expected u8"},
		{plain, `{"pan":[]}`, "invalid type: null, expected tuple variant Action::Pan"},
		{plain, `{"pan":[1]}`, "invalid length 1, expected tuple variant Action::Pan with 2 elements"},
		{plain, `{"pan":[0,true]}`, `{"pan":[0,true]}`},
		{plain, `{"add":[]}`, "invalid type: sequence, expected struct variant"},
		{plain, `{"add":{"xx":2}}`, `{"add":{"x":2}}`},
		{action, `null`, "invalid type: null, expected internally tagged enum Action"},
		{action, `{}`, "missing field `kind`"},
		{action, `{"kind":0}`, "invalid type: integer `0`, expected variant identifier"},
		{action, `{"kind":"reset","other":1}`, `{"kind":"reset"}`},
		{action, `{"kind":"add","x":3}`, `{"kind":"add","x":3}`},
		{action, `["add",1]`, `{"kind":"add","x":1}`},
		{action, `["reset",0]`, "invalid length 1, expected 0 elements in sequence"},
		{action, `["add",1,2]`, "invalid length 2, expected 1 element in sequence"},
		{answer, `["reset"]`, "invalid length 1, expected adjacently tagged enum Action"},
		{answer, `{"kind":"reset","data":false}`, "invalid type: boolean `false`, expected unit variant Action::Reset"},
		{answer, `{"kind":"reset","z":0}`, `invalid value: string "z", expected "kind" or "data"`},
		{answer, `{"kind":"add","data":["x"]}`, "invalid type: sequence, expected struct variant Action::Add"},
		{answer, `{"kind":"add","data":{"xx":3}}`, `{"data":{"x":3},"kind":"add"}`},
		{answer, `{"kind":"scale"}`, "missing field `data`"},
		{answer, `{"kind":"scale","data":null}`, "invalid type: null, expected u8"},
		{answer, `["zoom",3]`, `{"data":3,"kind":"scale"}`},
		{answer, `["pan",[0,true],0]`, "invalid length 3, expected fewer elements in array"},
		{answer, `["pan",[]]`, "invalid length 0, expected tuple variant Action::Pan with 2 elements"},
		{answer, `["pan",3]`, "invalid type: integer `3`, expected tuple variant Action::Pan"},
		{answer, `["scale",-1,3]`, "invalid value: integer `-1`, expected u8"},
	} {
		v, err := tc.enum.Decode([]byte(tc.input), variants...)
		var n uint
		var on bool
		if err == nil {
			var payload []any
			switch v.Name {
			case "reset":
				err = v.Unit("Reset")
			case "scale":
				err = v.Newtype(Field{Dest: &n, Integer: "u8"})
				payload = []any{n}
			case "pan":
				err = v.Tuple("Pan", Field{Dest: &n}, Field{Dest: &on})
				payload = []any{[]any{n, on}}
			case "add":
				err = v.Struct("Add", Field{Name: "x", Aliases: []string{"xx"}, Dest: &n})
				payload = []any{map[string]any{"x": n}}
			default:
				t.Fatalf("variant not selected for %s", tc.input)
			}
			if err == nil {
				var data []byte
				data, err = tc.enum.Marshal(v.Name, payload...)
				if err == nil {
					if string(data) != tc.want {
						t.Errorf("%s: got %s, want %s", tc.input, data, tc.want)
					}
					continue
				}
			}
		}
		if err.Error() != tc.want {
			t.Errorf("%s: got %v, want %s", tc.input, err, tc.want)
		}
	}
}

func TestEnumOptionalPayload(t *testing.T) {
	e := Enum{Name: "Reply", Tag: "kind", Content: "value"}
	var text *string
	for _, data := range []string{`{"kind":"label"}`, `{"kind":"label","value":null}`} {
		v, err := e.Decode([]byte(data), Variant{Name: "label"})
		if err != nil {
			t.Fatal(err)
		}
		if err = v.Newtype(Field{Dest: &text}); err != nil || text != nil {
			t.Fatalf("%s: %v %v", data, text, err)
		}
		out, err := e.Marshal(v.Name, text)
		if err != nil || string(out) != `{"kind":"label","value":null}` {
			t.Fatalf("got %s, %v", out, err)
		}
	}
}
