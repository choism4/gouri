package migrate

import (
	"bytes"
	"fmt"
	"slices"
)

// Bind each variant payload before resolving tuples, aliases and widths.
// Payload fields then use the same encoders as ordinary application types.
func bindTaggedEnums(structs []RustStruct, enums []RustEnum, declared map[string]bool) []RustStruct {
	for i, e := range enums {
		if e.Tagged == nil {
			continue
		}
		layout := *e.Tagged
		layout.Variants = slices.Clone(layout.Variants)
		enums[i].Tagged = &layout
		for j := range layout.Variants {
			v := &layout.Variants[j]
			base := e.Name + sanitizeGoIdent(rustIdentToGoPascal(v.RustName), "Variant")
			name := base
			for n := 2; declared[name]; n++ {
				name = fmt.Sprintf("%s%d", base, n)
			}
			declared[name] = true
			v.goName = name
			if v.Payload == nil {
				continue
			}
			s := *v.Payload
			s.Name = name
			s.serializeOnly = e.serializeOnly
			s.Fields = slices.Clone(s.Fields)
			v.Payload = &s
			structs = append(structs, s)
		}
	}
	return structs
}

// A closed interface keeps each case's data together. The variant type
// remains exported so the ported command can inspect or return a value.
func (p serdePlan) taggedEnum(b *bytes.Buffer, e RustEnum) {
	l := e.Tagged
	fmt.Fprintf(b, "type %s struct { Variant interface { is%s() } }\n\n", e.Name, e.Name)
	fmt.Fprintf(b, "func (%s) wire() tauricmd.Enum {return tauricmd.Enum{Name:%q,Tag:%q,Content:%q,DenyUnknownFields:%t}}\n\n", e.Name, e.RustName, l.Tag, l.Content, l.DenyUnknownFields)
	withPayload := false
	for _, v := range l.Variants {
		if v.Payload == nil {
			fmt.Fprintf(b, "type %s struct{}\n\n", v.goName)
		} else {
			withPayload = true
		}
		fmt.Fprintf(b, "func (%s) is%s() {}\n\n", v.goName, e.Name)
	}
	if !e.serializeOnly {
		split := slices.IndexFunc(l.Variants, func(v RustVariant) bool { return v.Untagged })
		if split == -1 {
			split = len(l.Variants)
		}
		if split > 0 {
			if split < len(l.Variants) {
				fmt.Fprintf(b, "func(dst *%s) decodeTagged(data tauricmd.Value)error{\n", e.Name)
			} else {
				emitValueVisitor(b, e.Name)
			}
			fmt.Fprintf(b, "variant,err:= (%s{}).wire().DecodeValue(data,\n", e.Name)
			emitVariantNames(b, l.Variants[:split])
			b.WriteString(")\nif err!=nil{return err}\nswitch variant.Name{\n")
			for _, v := range l.Variants[:split] {
				fmt.Fprintf(b, "case %q:\n", v.inputName())
				p.decodeVariant(b, v)
				b.WriteString("if err==nil{dst.Variant=next}\n")
			}
			b.WriteString("}\nreturn err\n}\n\n")
		}
		if split < len(l.Variants) {
			emitValueVisitor(b, e.Name)
			if split > 0 {
				b.WriteString("if err:=dst.decodeTagged(data);err==nil{return nil}\n")
			}
			// Serde tries each untagged case on the original value. Never let
			// fields written by a failed attempt reach another alternative.
			fmt.Fprintf(b, "variant,err:=(%s{}).wire().UntaggedValue(data)\nif err!=nil{return err}\n", e.Name)
			for _, v := range l.Variants[split:] {
				b.WriteString("{\n")
				p.decodeVariant(b, v)
				b.WriteString("if err==nil{dst.Variant=next;return nil}\n}\n")
			}
			fmt.Fprintf(b, "return fmt.Errorf(%q)\n}\n\n", "data did not match any variant of untagged enum "+e.RustName)
		}
	}
	fmt.Fprintf(b, "func(src %s) MarshalJSON()([]byte,error){\nswitch ", e.Name)
	if withPayload {
		b.WriteString("value:=")
	}
	b.WriteString("src.Variant.(type){\n")
	for _, v := range l.Variants {
		fmt.Fprintf(b, "case %s,*%s:\n", v.goName, v.goName)
		if v.Untagged {
			if v.Payload == nil {
				b.WriteString("return []byte(\"null\"),nil\n")
			} else {
				b.WriteString("return ipc.MarshalTauriJSON(value)\n")
			}
			continue
		}
		fmt.Fprintf(b, "return src.wire().Marshal(%q", v.JSONName)
		if v.Payload != nil {
			b.WriteString(",value")
		}
		b.WriteString(")\n")
	}
	fmt.Fprintf(b, "}\nreturn nil,fmt.Errorf(%q)\n}\n\n", e.Name+" needs a variant")
}

func (p serdePlan) decodeVariant(b *bytes.Buffer, v RustVariant) {
	fmt.Fprintf(b, "var next %s\n", v.goName)
	if v.Payload == nil {
		fmt.Fprintf(b, "err=variant.Unit(%q)\n", v.RustName)
	} else {
		s := p.types[v.goName]
		switch s.Shape {
		case "newtype":
			b.WriteString("err=variant.Newtype(")
			p.field(b, s.Fields[0], "next")
			b.WriteString("})\n")
		case "tuple":
			p.readFields(b, s.Fields, "next")
			fmt.Fprintf(b, "err=variant.Tuple(%q,fields...)\n", v.RustName)
		default:
			p.readFields(b, s.Fields, "next")
			fmt.Fprintf(b, "err=variant.Struct(%q,fields...)\n", v.RustName)
		}
	}
}
