package migrate

import (
	"bytes"
	"fmt"
	"strings"
)

// A struct with unnamed fields is distinct from a tuple. In particular
// its one-field form is a newtype, and its empty form is distinct from
// a unit struct. Named transparent wrappers also use the scalar path.
func (p serdePlan) positionalStruct(b *bytes.Buffer, s RustStruct) {
	if s.Shape == "newtype" && len(s.Fields) == 1 && s.Fields[0].platform != "" {
		s.Shape = "tuple"
	}
	name := s.SerdeName
	if name == "" {
		name = s.Name
	}
	fmt.Fprintf(b, "type %s struct {\n", s.Name)
	for _, f := range s.Fields {
		fmt.Fprintf(b, "%s %s\n", f.GoName, f.GoType)
	}
	fmt.Fprintf(b, "}\n\nfunc(dst *%s) UnmarshalJSON(data []byte) error {\nvar next %s\n", s.Name, s.Name)
	switch s.Shape {
	case "unit":
		fmt.Fprintf(b, "if err:=tauricmd.DecodeUnitStruct(data,%q);err!=nil{return err}\n", name)
	case "transparent", "newtype":
		if f, ok := wrappedField(s, false); ok {
			b.WriteString("if err:=tauricmd.DecodeNewtype(data,")
			p.field(b, f, "next")
			b.WriteString("});err!=nil{return err}\n")
		} else {
			fmt.Fprintf(b, "if err:=tauricmd.DecodeUnitStruct(data,%q);err!=nil{return err}\n", name)
		}
	default:
		p.conditionalNewtype(b, s, false)
		p.readPositionalFields(b, s.Fields, "next")
		fmt.Fprintf(b, "if err:=tauricmd.DecodeTupleStruct(data,%q,fields...);err!=nil{return err}\n", name)
	}
	b.WriteString("*dst=next\nreturn nil\n}\n\n")
	fmt.Fprintf(b, "func(src %s) MarshalJSON()([]byte,error){\n", s.Name)
	switch s.Shape {
	case "unit":
		b.WriteString("return ipc.MarshalTauriJSON(nil)\n")
	case "transparent", "newtype":
		if f, ok := wrappedField(s, true); ok {
			fmt.Fprintf(b, "return ipc.MarshalTauriJSON(src.%s)\n", f.GoName)
		} else {
			b.WriteString("return ipc.MarshalTauriJSON(nil)\n")
		}
	default:
		p.conditionalNewtype(b, s, true)
		writeTupleItems(b, s.Fields)
		b.WriteString("return ipc.MarshalTauriJSON(items)\n")
	}
	b.WriteString("}\n\n")
}

// Serde derives a newtype visitor when cfg leaves a single unnamed
// field. Skipping a field during serialization does not change the shape.
func (p serdePlan) conditionalNewtype(b *bytes.Buffer, s RustStruct, encode bool) {
	for i, field := range s.Fields {
		var guard []string
		for j, f := range s.Fields {
			if i == j {
				if f.platform != "" {
					guard = append(guard, "("+f.platform+")")
				}
			} else if f.platform == "" {
				guard = nil
				break
			} else {
				guard = append(guard, "!("+f.platform+")")
			}
		}
		if len(guard) == 0 {
			continue
		}
		fmt.Fprintf(b, "if %s {\n", strings.Join(guard, " && "))
		if encode {
			fmt.Fprintf(b, "return ipc.MarshalTauriJSON(src.%s)\n", field.GoName)
		} else {
			b.WriteString("if err:=tauricmd.DecodeNewtype(data,")
			p.field(b, field, "next")
			b.WriteString("});err!=nil{return err}\n*dst=next\nreturn nil\n")
		}
		b.WriteString("}\n")
	}
}

func wrappedField(s RustStruct, encode bool) (RustField, bool) {
	if s.Shape == "newtype" && len(s.Fields) == 1 {
		return s.Fields[0], true
	}
	for _, f := range s.Fields {
		if f.Skipped || (encode && f.SkipSerializing) || (!encode && f.SkipDeserializing) {
			continue
		}
		if s.Shape == "transparent" && !encode && f.Default {
			continue
		}
		return f, true
	}
	return RustField{}, false
}

func (p serdePlan) readPositionalFields(b *bytes.Buffer, fs []RustField, dest string) {
	fmt.Fprintf(b, "fields:=make([]tauricmd.Field,0,%d)\n", len(fs))
	for _, f := range fs {
		if f.Skipped || f.SkipDeserializing {
			continue
		}
		if f.platform != "" {
			fmt.Fprintf(b, "if %s {\n", f.platform)
		}
		b.WriteString("fields=append(fields,")
		p.field(b, f, dest)
		b.WriteString("})\n")
		if f.platform != "" {
			b.WriteString("}\n")
		}
	}
}

func writeTupleItems(b *bytes.Buffer, fs []RustField) {
	fmt.Fprintf(b, "items:=make([]any,0,%d)\n", len(fs))
	for _, f := range fs {
		if f.Skipped || f.SkipSerializing {
			continue
		}
		if f.platform == "" && omitSerdeField(f) {
			f.platform = "true"
		}
		guard := outputGuard(f)
		if guard != "" {
			fmt.Fprintf(b, "if %s {\n", guard)
		}
		fmt.Fprintf(b, "items=append(items,src.%s)\n", f.GoName)
		if guard != "" {
			b.WriteString("}\n")
		}
	}
}
