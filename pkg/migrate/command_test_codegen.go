package migrate

import (
	"bytes"
	"fmt"
	"strings"
)

// Some Serde visitors reject a Go zero value. Supply valid test data
// without changing what an application sees for missing fields.
func commandTestSample(b *bytes.Buffer, dst, typ, hint string) {
	switch typ {
	case "tauricmd.Config", "tauricmd.AppConfig", "tauricmd.BuildConfig", "tauricmd.BundleConfig", "tauricmd.SecurityConfig", "tauricmd.PluginConfig":
		version, _, _ := strings.Cut(hint, "|")
		section := ""
		if typ != "tauricmd.Config" {
			section = strings.TrimPrefix(typ, "tauricmd") + "()"
		}
		fmt.Fprintf(b, "%s=tauricmd.DefaultConfig(%q)%s\n", dst, version, section)
	case "tauriplugin.LocationPermission":
		fmt.Fprintf(b, "%s=%q\n", dst, "location")
	case "tauriplugin.PickerMode":
		fmt.Fprintf(b, "%s=%q\n", dst, "document")
	case "tauriplugin.FileAccessMode":
		fmt.Fprintf(b, "%s=%q\n", dst, "copy")
	case "tauricmd.WindowConfig":
		fmt.Fprintf(b, "%s=tauricmd.DefaultWindowConfig(%q)\n", dst, hint)
	case "tauricmd.Size":
		fmt.Fprintf(b, "%s.Physical=new(tauricmd.PhysicalSize[uint32])\n", dst)
	case "tauricmd.Position":
		fmt.Fprintf(b, "%s.Physical=new(tauricmd.PhysicalPosition[int32])\n", dst)
	case "tauricmd.PixelUnit":
		fmt.Fprintf(b, "%s.Physical=new(int32)\n", dst)
	case "tauricmd.EventTarget":
		fmt.Fprintf(b, "%s.Kind=\"Any\"\n", dst)
	case "tauricmd.BaseDirectory":
		fmt.Fprintf(b, "%s=1\n", dst)
	case "string":
		var value string
		switch hint {
		case "char":
			value = "\x00"
		case "Url":
			value = "https://example.org/"
		case "Uuid", "UuidBefore120", "Uuid120", "Uuid1230", "Uuid1232":
			value = "00000000-0000-0000-0000-000000000000"
		case "NaiveDate":
			value = "1970-01-01"
		case "NaiveTime":
			value = "00:00:00"
		case "NaiveDateTime":
			value = "1970-01-01T00:00:00"
		case "DateTimeUtc", "DateTimeFixedOffset", "DateTimeLocal":
			value = "1970-01-01T00:00:00Z"
		case "IpAddr", "Ipv4Addr":
			value = "127.0.0.1"
		case "Ipv6Addr":
			value = "::1"
		case "SocketAddr", "SocketAddrV4":
			value = "127.0.0.1:0"
		case "SocketAddrV6":
			value = "[::1]:0"
		case "WindowEffect", "ClassicWindowEffect":
			value = "appearanceBased"
		case "WindowEffectState":
			value = "active"
		case "ProgressBarStatus":
			value = "none"
		case "UserAttentionType":
			value = "Informational"
		default:
			return
		}
		fmt.Fprintf(b, "%s=%q\n", dst, value)
	case "tauricmd.Int128", "tauricmd.Uint128":
		if strings.HasPrefix(hint, "NonZero") {
			fmt.Fprintf(b, "%s,_=tauricmd.Parse%s(\"1\")\n", dst, strings.TrimPrefix(typ, "tauricmd."))
		}
	case "int", "uint", "int64", "uint64":
		if strings.HasPrefix(hint, "NonZero") {
			fmt.Fprintf(b, "%s=1\n", dst)
		}
	}
}

// A response with #[serde(skip_serializing)] fields need not be legal
// input to the same Rust type. Construct an input object separately only
// where fields differ by direction. Use the actual IPC codecs in both
// cases, including for map keys that encoding/json cannot decode.
type testInputs struct {
	setup  map[string]string
	target bool
}

func commandTestInputs(p *normalizedCodegenPlan) testInputs {
	types := make(map[string]RustStruct)
	aliases := make(map[string]string)
	enums := map[string]RustEnum{}
	for _, e := range p.enums {
		enums[e.Name] = e
	}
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
			s.Fields = append(s.Fields, RustField{JSONName: f.JSONName, GoName: f.GoName, GoType: f.GoType, RustType: f.RustType})
		}
		types[s.Name] = s
	}
	// Closures below walk zero-value, non-optional records. Pointers are
	// absent and collections have no elements in the generated examples.
	active := map[string]bool{}
	// Shared symmetric types need no setup. Do not expand a tree of
	// identical records once per path. Flattened fields still need keys.
	symmetric := map[string]bool{}
	var object sampleObject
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
			fieldType := f.GoType
			for i := 0; i < len(aliases) && aliases[fieldType] != ""; i++ {
				fieldType = aliases[fieldType]
			}
			// SafeFilePath takes a string but serializes a tagged enum.
			if fieldType == "tauricmd.SafeFilePath" {
				value += ".String()"
				directional = true
			}
			// UserAttentionType derives Deserialize with an internal tag.
			if fieldType == "string" && p.scalarHint(f.RustType, f.GoType) == "UserAttentionType" {
				value = `map[string]any{"type":` + value + "}"
				directional = true
			}
			if e, ok := enums[fieldType]; ok && !f.Flatten {
				var changed bool
				value, changed = e.sampleInput(&b, object, value, fmt.Sprintf("payload%d_%s", depth, f.GoName), depth)
				directional = directional || changed
			}
			if f.Flatten {
				child, changed := object(value, f.GoType, dest, depth, true)
				b.WriteString(child)
				directional = directional || changed
			} else {
				nested := fmt.Sprintf("fields%d", depth+1)
				child, changed := object(value, f.GoType, nested, depth+1, false)
				directional = directional || changed || f.InputName != nil || (!f.Default && !f.Optional && (f.SkipSerializing || omitSerdeField(f)))
				if changed {
					fmt.Fprintf(&b, "{\n%s:=map[string]any{}\n%s%s[%q]=%s\n}\n", nested, child, dest, f.inputName(), nested)
				} else {
					fmt.Fprintf(&b, "%s[%q]=%s\n", dest, f.inputName(), value)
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

type sampleObject func(src, typ, dest string, depth int, flatten bool) (string, bool)

// sampleInput encodes the same example case that testSamples selected,
// using the input discriminator and the payload's own input field names.
func (e RustEnum) sampleInput(b *strings.Builder, object sampleObject, src, dest string, depth int) (string, bool) {
	if len(e.Variants) > 0 && e.Variants[0].InputName != nil {
		return fmt.Sprintf("%q", e.Variants[0].inputName()), true
	}
	v := e.sampleVariant()
	if v == nil {
		return src, false
	}
	l := e.Tagged
	internal := !v.Untagged && l.Tag != "" && l.Content == ""
	item := src + ".Variant.(" + v.goName + ")"
	body, changed := object(item, v.goName, dest, depth+1, internal)
	if !changed && (v.InputName == nil || v.Untagged) {
		return src, false
	}
	if changed || internal && v.Payload != nil {
		fmt.Fprintf(b, "%s:=map[string]any{}\n%s", dest, body)
		item = dest
	}
	switch {
	case v.Untagged:
		return item, true
	case l.Tag == "" && v.Payload == nil:
		return fmt.Sprintf("%q", v.inputName()), true
	case l.Tag == "":
		return fmt.Sprintf("map[string]any{%q:%s}", v.inputName(), item), true
	case v.Payload == nil:
		return fmt.Sprintf("map[string]any{%q:%q}", l.Tag, v.inputName()), true
	case internal:
		fmt.Fprintf(b, "%s[%q]=%q\n", item, l.Tag, v.inputName())
		return item, true
	default:
		return fmt.Sprintf("map[string]any{%q:%q,%q:%s}", l.Tag, v.inputName(), l.Content, item), true
	}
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
