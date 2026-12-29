package migrate

import "strings"

// The two rename rules can be set independently. An explicit empty name
// is a key, so it must be distinguished from an absent override.
type serdeRename struct {
	serialize, deserialize *string
	aliases                []string
}

func (n *serdeRename) read(param, key string) bool {
	param = strings.TrimSpace(param)
	if k, raw, ok := strings.Cut(param, "="); ok && strings.TrimSpace(k) == key {
		name, ok := extractRustStringLiteral(raw)
		if !ok {
			return false
		}
		n.serialize = &name
		n.input(name)
		return true
	}
	k, args, ok := strings.Cut(param, "(")
	if !ok || strings.TrimSpace(k) != key || !strings.HasSuffix(args, ")") {
		return false
	}
	for _, part := range splitTopLevel(strings.TrimSuffix(args, ")"), ',') {
		if strings.TrimSpace(part) == "" {
			continue
		}
		direction, raw, _ := strings.Cut(part, "=")
		name, ok := extractRustStringLiteral(raw)
		if !ok {
			return false
		}
		switch strings.TrimSpace(direction) {
		case "serialize":
			n.serialize = &name
		case "deserialize":
			n.input(name)
		default:
			return false
		}
	}
	return true
}

func (n *serdeRename) input(name string) {
	if n.deserialize != nil {
		n.aliases = append(n.aliases, name)
	} else {
		n.deserialize = &name
	}
}

func spelling(override *string, fallback string) string {
	if override != nil {
		return *override
	}
	return fallback
}

func (n serdeRename) names(rustName string, rules serdeRename, convert func(string, string) string) (string, *string) {
	out := spelling(n.serialize, convert(rustName, spelling(rules.serialize, "")))
	in := spelling(n.deserialize, convert(rustName, spelling(rules.deserialize, "")))
	if out == in {
		return out, nil
	}
	return out, &in
}

func (f RustField) inputName() string   { return spelling(f.InputName, f.JSONName) }
func (v RustVariant) inputName() string { return spelling(v.InputName, v.JSONName) }

func extractSerdeRenameAll(attrs []rustAttr) serdeRename {
	var rule serdeRename
	for _, a := range attrs {
		params, ok := enumSerdeArgs(strings.TrimSpace(a.content))
		if !ok {
			continue
		}
		for _, part := range params {
			rule.read(part, "rename_all")
		}
	}
	return rule
}

// Serde's case conversion preserves existing capitals inside a Rust field.
// Go identifier handling (such as ID and URL) does not apply to JSON keys.
func serdeFieldName(name, rule string) string {
	switch rule {
	case "camelCase", "PascalCase":
		var b strings.Builder
		capitalize := true
		for _, c := range name {
			if c == '_' {
				capitalize = true
				continue
			}
			switch {
			case b.Len() == 0 && rule == "camelCase":
				if 'A' <= c && c <= 'Z' {
					c += 'a' - 'A'
				}
			case capitalize:
				if 'a' <= c && c <= 'z' {
					c -= 'a' - 'A'
				}
			}
			b.WriteRune(c)
			capitalize = false
		}
		return b.String()
	case "kebab-case":
		return strings.ReplaceAll(name, "_", "-")
	case "SCREAMING-KEBAB-CASE":
		return strings.ReplaceAll(asciiUpper(name), "_", "-")
	case "UPPERCASE", "SCREAMING_SNAKE_CASE":
		return asciiUpper(name)
	default:
		return name
	}
}

func asciiUpper(s string) string {
	return strings.Map(func(c rune) rune {
		if 'a' <= c && c <= 'z' {
			return c - ('a' - 'A')
		}
		return c
	}, s)
}
