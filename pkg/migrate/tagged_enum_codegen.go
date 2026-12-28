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
	fmt.Fprintf(b, "func(dst *%s) UnmarshalJSON(data []byte)error{\nvariant,err:= (%s{}).wire().Decode(data,\n", e.Name, e.Name)
	emitVariantNames(b, l.Variants)
	b.WriteString(")\nif err!=nil{return err}\nswitch variant.Name{\n")
	for _, v := range l.Variants {
		fmt.Fprintf(b, "case %q:\nvar next %s\n", v.JSONName, v.goName)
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
		b.WriteString("if err==nil{dst.Variant=next}\n")
	}
	b.WriteString("}\nreturn err\n}\n\n")
	fmt.Fprintf(b, "func(src %s) MarshalJSON()([]byte,error){\nswitch ", e.Name)
	if withPayload {
		b.WriteString("value:=")
	}
	b.WriteString("src.Variant.(type){\n")
	for _, v := range l.Variants {
		fmt.Fprintf(b, "case %s,*%s:\nreturn src.wire().Marshal(%q", v.goName, v.goName, v.JSONName)
		if v.Payload != nil {
			b.WriteString(",value")
		}
		b.WriteString(")\n")
	}
	fmt.Fprintf(b, "}\nreturn nil,fmt.Errorf(%q)\n}\n\n", e.Name+" needs a variant")
}
