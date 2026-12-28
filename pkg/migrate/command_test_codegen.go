package migrate

import (
	"bytes"
	"fmt"
	"strings"
)

// A response with #[serde(skip_serializing)] fields need not be legal
// input to the same Rust type. Construct an input object separately only
// where fields differ by direction. Use the actual IPC codecs in both
// cases, including for map keys that encoding/json cannot decode.
type testInputs struct {
	setup  map[string]string
	target bool
}

func commandTestInputs(p *normalizedCodegenPlan) testInputs {
	p.platformFields()
	types := make(map[string]RustStruct)
	aliases := make(map[string]string)
	in := testInputs{setup: map[string]string{}}
	for _, s := range p.structs {
		types[s.Name] = s
	}
	for _, a := range p.typeAliases {
		aliases[a.Name] = a.GoTarget
	}
	for _, cmd := range p.commands {
		if len(cmd.Params) == 0 {
			continue
		}
		s := RustStruct{Name: p.argsStructMap[cmd.GoMethodName]}
		for _, f := range cmd.Params {
			s.Fields = append(s.Fields, RustField{JSONName: f.JSONName, GoName: f.GoName, GoType: f.GoType})
		}
		types[s.Name] = s
	}
	// Closures below walk zero-value, non-optional records. Pointers are
	// absent and collections have no elements in the generated examples.
	active := map[string]bool{}
	// Shared symmetric types need no setup. Do not expand a tree of
	// identical records once per path. Flattened fields still need keys.
	symmetric := map[string]bool{}
	var object func(string, string, string, int, bool) (string, bool)
	object = func(src, typ, dest string, depth int, flatten bool) (string, bool) {
		if active[typ] || (!flatten && symmetric[typ]) {
			return "", false
		}
		active[typ] = true
		defer delete(active, typ)
		if target, ok := aliases[typ]; ok {
			return object(src, target, dest, depth, flatten)
		}
		s, ok := types[typ]
		if !ok || s.Shape != "" || s.tuple {
			return "", false
		}
		var b strings.Builder
		directional := false
		for _, f := range s.Fields {
			if f.Skipped || f.SkipDeserializing {
				directional = directional || f.SkipDeserializing && s.DenyUnknownFields
				continue
			}
			value := src + "." + f.GoName
			if f.platform != "" {
				fmt.Fprintf(&b, "if %s {\n", f.platform)
			}
			if f.Flatten {
				child, changed := object(value, f.GoType, dest, depth, true)
				b.WriteString(child)
				directional = directional || changed
			} else {
				nested := fmt.Sprintf("fields%d", depth+1)
				child, changed := object(value, f.GoType, nested, depth+1, false)
				directional = directional || changed || (!f.Default && !f.Optional && (f.SkipSerializing || omitSerdeField(f)))
				if changed {
					fmt.Fprintf(&b, "{\n%s:=map[string]any{}\n%s%s[%q]=%s\n}\n", nested, child, dest, f.JSONName, nested)
				} else {
					fmt.Fprintf(&b, "%s[%q]=%s\n", dest, f.JSONName, value)
				}
			}
			if f.platform != "" {
				b.WriteString("}\n")
			}
		}
		if !directional {
			symmetric[typ] = true
		}
		return b.String(), directional
	}
	setup := func(typ, src string) {
		if body, changed := object(src, typ, "fields", 0, false); changed {
			in.setup[typ] = body
			in.target = in.target || strings.Contains(body, "runtime.GOOS")
		}
	}
	for _, s := range p.structs {
		setup(s.Name, "in")
	}
	for _, cmd := range p.commands {
		if len(cmd.Params) > 0 {
			setup(p.argsStructMap[cmd.GoMethodName], "input")
		}
	}
	return in
}

func (in testInputs) roundTrip(b *bytes.Buffer, src, dst, typ string) {
	fmt.Fprintf(b, "var %s %s\n", dst, typ)
	// Marshal the result even when the input has to be constructed separately.
	fmt.Fprintf(b, "raw, err := ipc.MarshalTauriJSON(%s)\nif err!=nil{t.Fatalf(\"marshal %s: %%v\",err)}\n", src, typ)
	if setup, ok := in.setup[typ]; ok {
		fmt.Fprintf(b, "fields:=map[string]any{}\n%sraw,err=ipc.MarshalTauriJSON(fields)\nif err!=nil{t.Fatalf(\"input %s: %%v\",err)}\n", setup, typ)
	}
	fmt.Fprintf(b, "if err:=tauricmd.DecodeNewtype(raw,tauricmd.Field{Dest:&%s});err!=nil{t.Fatalf(\"unmarshal %s: %%v\",err)}\n", dst, typ)
}
