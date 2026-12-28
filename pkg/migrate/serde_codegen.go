package migrate

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
)

// The Go json tag has no direction. Keep input-only fields off the output
// type even if a method is removed during the port. Generate extra methods
// only on structs that cannot be represented with ordinary tags.
type serdePlan struct {
	types                      map[string]RustStruct
	plan                       *normalizedCodegenPlan
	app, strict, target        bool
	decode, encode, marshalIPC bool
}

// Serde can use any string for a key. A Go json tag reserves "-" and
// commas, ignores empty and unsupported names, and lives in a raw literal.
// Emit the affected keys directly instead of changing their spelling.
func (f RustField) explicitKey() bool {
	if f.Skipped || f.Flatten {
		return false
	}
	if f.JSONName == "" || f.JSONName == "-" {
		return true
	}
	for _, r := range f.JSONName {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", r) {
			return true
		}
	}
	return false
}

func serdeMethods(s RustStruct) (decode, encode bool) {
	for _, f := range s.Fields {
		if f.Skipped {
			continue
		}
		decode = decode || f.SkipSerializing != f.SkipDeserializing || ((f.Flatten || f.explicitKey()) && !f.SkipDeserializing)
		encode = encode || ((f.Flatten || f.platform != "" || f.explicitKey()) && !f.SkipSerializing)
	}
	return
}

func planSerde(plan *normalizedCodegenPlan, app bool) serdePlan {
	p := serdePlan{types: make(map[string]RustStruct, len(plan.structs)), plan: plan, app: app}
	if app {
		for _, e := range plan.enums {
			if e.Tagged != nil {
				for _, v := range e.Tagged.Variants {
					if v.Untagged && v.Payload != nil {
						p.marshalIPC = true
					}
				}
			}
		}
	}
	for _, s := range plan.structs {
		p.types[s.Name] = s
	}
	for _, s := range plan.structs {
		if s.tuple {
			p.strict, p.marshalIPC = true, true
			continue
		}
		for _, f := range s.Fields {
			if !f.Skipped && !(f.SkipDeserializing && f.SkipSerializing) && strings.Contains(f.platform, "runtime.GOOS") {
				p.target = true
			}
		}
		if app && s.Shape != "" {
			p.strict, p.marshalIPC = true, true
			continue
		}
		decode, encode := serdeMethods(s)
		if p.needsFieldDecoder(s) {
			p.strict = true
		} else {
			p.decode = p.decode || decode
		}
		p.encode = p.encode || encode
		p.marshalIPC = p.marshalIPC || p.hasCollections(s)
	}
	return p
}

func (p serdePlan) methods(b *bytes.Buffer, s RustStruct) {
	decode, encode := serdeMethods(s)
	if p.needsFieldDecoder(s) {
		p.fieldDecoder(b, s)
	} else if decode {
		p.unmarshal(b, s)
	}
	if encode {
		p.marshal(b, s)
	} else if p.hasCollections(s) {
		fmt.Fprintf(b, "func (src %s) MarshalJSON() ([]byte,error) {\n type plain %s\nreturn ipc.MarshalTauriJSON(plain(src))\n}\n\n", s.Name, s.Name)
	}
}

func (p serdePlan) hasCollections(s RustStruct) bool {
	if !p.app {
		return false
	}
	for _, f := range s.Fields {
		if !f.Skipped && !f.SkipSerializing && (strings.Contains(f.GoType, "[]") || strings.Contains(f.GoType, "map[")) {
			return true
		}
	}
	return false
}

// In an application the Tauri decoder can also check a field's Rust type.
// Keep standalone generation independent of the application's command API.
func (p serdePlan) needsFieldDecoder(s RustStruct) bool {
	if !p.app {
		return false
	}
	if s.DenyUnknownFields || s.Default || (s.SerdeName != "" && s.SerdeName != s.Name) {
		return true
	}
	for _, f := range s.Fields {
		if !f.Skipped && !f.SkipDeserializing && (f.platform != "" || (f.Flatten && p.childHasPlatform(f)) || (!f.Flatten && (f.explicitKey() || f.InputName != nil || len(f.Aliases) > 0 || f.Default))) {
			return true
		}
	}
	return false
}

func (p serdePlan) field(b *bytes.Buffer, f RustField, dest string) {
	fmt.Fprintf(b, "tauricmd.Field{Name:%q,Dest:&%s.%s,", f.inputName(), dest, f.GoName)
	if len(f.Aliases) > 0 {
		fmt.Fprintf(b, "Aliases:%#v,", f.Aliases)
	}
	if f.Default {
		b.WriteString("Default:true,")
	}
	if f.DefaultJSON != "" {
		fmt.Fprintf(b, "DefaultJSON:%q,", f.DefaultJSON)
	}
	if hint := p.plan.scalarHint(f.RustType, f.GoType); hint != "" {
		fmt.Fprintf(b, "Integer:%q,", hint)
	}
	if f.Flatten {
		b.WriteString("Flatten:true,")
		p.flattenedKeys(b, f)
	}
}

func (p serdePlan) fieldDecoder(b *bytes.Buffer, s RustStruct) {
	name := s.SerdeName
	if name == "" {
		name = s.Name
	}
	fmt.Fprintf(b, "func (dst *%s) UnmarshalJSON(data []byte) error {\n var next %s\n", s.Name, s.Name)
	conditional := false
	for _, f := range s.Fields {
		if !f.Skipped && !f.SkipDeserializing && f.platform != "" {
			conditional = true
			break
		}
	}
	if conditional {
		fmt.Fprintf(b, "fields:=make([]tauricmd.Field,0,%d)\n", len(s.Fields))
	} else {
		fmt.Fprintf(b, "if err:=tauricmd.DecodeStruct(data,%q,%t,\n", name, s.DenyUnknownFields)
	}
	for _, f := range s.Fields {
		if f.Skipped || f.SkipDeserializing {
			continue
		}
		if f.platform != "" {
			fmt.Fprintf(b, "if %s {\n", f.platform)
		}
		if conditional {
			b.WriteString("fields=append(fields,")
		}
		p.field(b, f, "next")
		if conditional {
			b.WriteString("})\n")
		} else {
			b.WriteString("},\n")
		}
		if f.platform != "" {
			b.WriteString("}\n")
		}
	}
	if conditional {
		fmt.Fprintf(b, "if err:=tauricmd.DecodeStruct(data,%q,%t,fields...", name, s.DenyUnknownFields)
	}
	b.WriteString(");err!=nil{return err}\n*dst=next\nreturn nil\n}\n\n")
}

func (p serdePlan) unmarshal(b *bytes.Buffer, s RustStruct) {
	fmt.Fprintf(b, "func (dst *%s) UnmarshalJSON(data []byte) error {\n type plain %s\n base := plain(*dst)\n", s.Name, s.Name)
	b.WriteString("input := struct{ *plain\n")
	var extra, explicit []RustField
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
		if f.explicitKey() {
			if !f.SkipDeserializing {
				explicit = append(explicit, f)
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
		if !f.Skipped && f.SkipSerializing && !f.SkipDeserializing && !f.Flatten && !f.explicitKey() {
			fmt.Fprintf(b, "input.%s = base.%s\n", f.GoName, f.GoName)
		}
	}
	b.WriteString("if err:=json.Unmarshal(data,&input);err!=nil{return err}\n")
	for _, f := range s.Fields {
		if !f.Skipped && f.SkipSerializing && !f.SkipDeserializing && !f.Flatten && !f.explicitKey() {
			fmt.Fprintf(b, "base.%s = input.%s\n", f.GoName, f.GoName)
		}
	}
	if len(explicit)+len(extra) > 0 {
		b.WriteString("var rest map[string]json.RawMessage\nif err:=json.Unmarshal(data,&rest);err!=nil{return err}\n")
		for _, f := range explicit {
			fmt.Fprintf(b, "if raw,ok:=rest[%q];ok{ if err:=json.Unmarshal(raw,&base.%s);err!=nil{return err} }\n", f.inputName(), f.GoName)
		}
		if len(extra) > 0 {
			removeKeys(b, s)
		}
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
			fmt.Fprintf(b, "delete(rest,%q)\n", f.inputName())
		}
	}
}

func (p serdePlan) marshal(b *bytes.Buffer, s RustStruct) {
	fmt.Fprintf(b, "func (src %s) MarshalJSON() ([]byte,error) {\n type plain %s\n", s.Name, s.Name)
	// The IPC normalizer leaves user marshalers alone. Normalize the
	// method-free type here so Vec<T> still reaches the page as [].
	b.WriteString("raw,err:=ipc.MarshalTauriJSON(plain(src));if err!=nil{return nil,err}\n")
	// Serde emits fields in declaration order. If the same name appears
	// in an ordinary field and a flattened map, the page sees the last one.
	b.WriteString("var direct map[string]json.RawMessage\nif err:=json.Unmarshal(raw,&direct);err!=nil{return nil,err}\n")
	b.WriteString("object:=make(map[string]json.RawMessage,len(direct))\n")
	for _, f := range s.Fields {
		if f.Skipped || f.SkipSerializing {
			continue
		}
		guard := outputGuard(f)
		if guard != "" {
			fmt.Fprintf(b, "if %s {\n", guard)
		}
		if f.Flatten {
			fmt.Fprintf(b, `{
                raw,err:=ipc.MarshalTauriJSON(src.%s)
                if err!=nil {return nil,err}
                var entries map[string]json.RawMessage
                if err=json.Unmarshal(raw,&entries);err!=nil{return nil,err}
                for k,v:=range entries {object[k]=v}
            }
`, f.GoName)
		} else if f.platform != "" || f.explicitKey() {
			fmt.Fprintf(b, "{raw,err:=ipc.MarshalTauriJSON(src.%s);if err!=nil{return nil,err}\nobject[%q]=raw}\n", f.GoName, f.JSONName)
		} else {
			fmt.Fprintf(b, "if v,ok:=direct[%q];ok{object[%q]=v}\n", f.JSONName, f.JSONName)
		}
		if guard != "" {
			b.WriteString("}\n")
		}
	}
	b.WriteString("return json.Marshal(object)\n}\n\n")
}
