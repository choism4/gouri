package migrate

import (
	"bytes"
	"fmt"
	"strings"
)

// The Go json tag has no direction. Keep input-only fields off the output
// type even if a method is removed during the port. Generate extra methods
// only on structs that cannot be represented with ordinary tags.
type serdePlan struct {
	types          map[string]RustStruct
	decode, encode bool
}

func serdeMethods(s RustStruct) (decode, encode bool) {
	for _, f := range s.Fields {
		if f.Skipped {
			continue
		}
		decode = decode || f.SkipSerializing != f.SkipDeserializing || (f.Flatten && !f.SkipDeserializing)
		encode = encode || (f.Flatten && !f.SkipSerializing)
	}
	return
}

func planSerde(structs []RustStruct) serdePlan {
	p := serdePlan{types: make(map[string]RustStruct, len(structs))}
	for _, s := range structs {
		p.types[s.Name] = s
		decode, encode := serdeMethods(s)
		p.decode = p.decode || decode
		p.encode = p.encode || encode
	}
	return p
}

func (p serdePlan) methods(b *bytes.Buffer, s RustStruct) {
	decode, encode := serdeMethods(s)
	if decode {
		p.unmarshal(b, s)
	}
	if encode {
		p.marshal(b, s)
	}
}

func (p serdePlan) unmarshal(b *bytes.Buffer, s RustStruct) {
	fmt.Fprintf(b, "func (dst *%s) UnmarshalJSON(data []byte) error {\n type plain %s\n base := plain(*dst)\n", s.Name, s.Name)
	b.WriteString("input := struct{ *plain\n")
	var extra []RustField
	for _, f := range s.Fields {
		if f.Skipped {
			continue
		}
		if f.Flatten {
			if !f.SkipDeserializing {
				extra = append(extra, f)
			}
			continue
		}
		if f.SkipSerializing == f.SkipDeserializing {
			continue
		}
		typ := f.GoType
		if f.SkipDeserializing {
			typ = "json.RawMessage"
		}
		fmt.Fprintf(b, " %s %s `json:%q`\n", f.GoName, typ, f.JSONName)
	}
	b.WriteString("}{plain:&base}\n")
	for _, f := range s.Fields {
		if !f.Skipped && f.SkipSerializing && !f.SkipDeserializing && !f.Flatten {
			fmt.Fprintf(b, "input.%s = base.%s\n", f.GoName, f.GoName)
		}
	}
	b.WriteString("if err:=json.Unmarshal(data,&input);err!=nil{return err}\n")
	for _, f := range s.Fields {
		if !f.Skipped && f.SkipSerializing && !f.SkipDeserializing && !f.Flatten {
			fmt.Fprintf(b, "base.%s = input.%s\n", f.GoName, f.GoName)
		}
	}
	if len(extra) > 0 {
		b.WriteString("var rest map[string]json.RawMessage\nif err:=json.Unmarshal(data,&rest);err!=nil{return err}\n")
		removeKeys(b, s)
		// A flattened struct consumes its own keys. Map fields receive
		// the remaining properties, including arbitrary nested values.
		for _, f := range extra {
			fmt.Fprintf(b, "{raw,err:=json.Marshal(rest); if err!=nil{return err}; if err:=json.Unmarshal(raw,&base.%s);err!=nil{return err}}\n", f.GoName)
			if child, ok := p.types[strings.TrimPrefix(f.GoType, "*")]; ok {
				removeKeys(b, child)
			}
		}
	}
	fmt.Fprintf(b, "*dst=%s(base)\nreturn nil\n}\n\n", s.Name)
}

func removeKeys(b *bytes.Buffer, s RustStruct) {
	for _, f := range s.Fields {
		if !f.Skipped && !f.Flatten {
			fmt.Fprintf(b, "delete(rest,%q)\n", f.JSONName)
		}
	}
}

func (p serdePlan) marshal(b *bytes.Buffer, s RustStruct) {
	fmt.Fprintf(b, "func (src %s) MarshalJSON() ([]byte,error) {\n type plain %s\n", s.Name, s.Name)
	// The IPC normalizer leaves user marshalers alone. Normalize the
	// method-free type here so Vec<T> still reaches the page as [].
	b.WriteString("raw,err:=json.Marshal(ipc.NormalizeNilSlices(plain(src)));if err!=nil{return nil,err}\n")
	b.WriteString("var object map[string]json.RawMessage\nif err:=json.Unmarshal(raw,&object);err!=nil{return nil,err}\n")
	b.WriteString("for _, part := range []any{")
	for _, f := range s.Fields {
		if f.Flatten && !f.Skipped && !f.SkipSerializing {
			fmt.Fprintf(b, "src.%s,", f.GoName)
		}
	}
	b.WriteString(`} {
        raw,err:=json.Marshal(ipc.NormalizeNilSlices(part))
        if err!=nil {return nil,err}
        var entries map[string]json.RawMessage
        if err=json.Unmarshal(raw,&entries);err!=nil{return nil,err}
        for k,v:=range entries {if _,exists:=object[k];!exists {object[k]=v}}
    }
`)
	for _, f := range s.Fields {
		if !f.Skipped && !f.Flatten && f.SkipSerializing {
			fmt.Fprintf(b, "delete(object,%q)\n", f.JSONName)
		}
	}
	b.WriteString("return json.Marshal(object)\n}\n\n")
}
