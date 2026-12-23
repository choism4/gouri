// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/helpers/plist.rs.

package helpers

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PlistKind mirrors crate::helpers::plist::PlistKind.
type PlistKind struct {
	Path string
	HasP bool
	Dict map[string]any
	HasD bool
}

// PlistPath returns a PlistKind loaded from an XML plist file path.
func PlistPath(path string) PlistKind {
	return PlistKind{Path: path, HasP: true}
}

// PlistDict returns a PlistKind backed by an in-memory plist dictionary.
func PlistDict(dict map[string]any) PlistKind {
	return PlistKind{Dict: dict, HasD: true}
}

// MergePlist mirrors crate::helpers::plist::merge_plist.
// Keys from later entries overwrite earlier entries at the top level
// (matching upstream's shallow dict insert loop).
func MergePlist(src []PlistKind) (map[string]any, error) {
	merged := make(map[string]any)
	for _, kind := range src {
		var dict map[string]any
		switch {
		case kind.HasP:
			data, err := os.ReadFile(kind.Path)
			if err != nil {
				return nil, fmt.Errorf("failed to parse plist from %s: %w", kind.Path, err)
			}
			parsed, err := ParsePlistValueXML(data)
			if err != nil {
				return nil, fmt.Errorf("failed to parse plist from %s: %w", kind.Path, err)
			}
			dict, _ = parsed.(map[string]any)
		case kind.HasD:
			dict = kind.Dict
		}
		for k, v := range dict {
			merged[k] = v
		}
	}
	return merged, nil
}

// ParsePlistXML parses an Apple XML plist whose root element is a <dict>.
func ParsePlistXML(data []byte) (map[string]any, error) {
	val, err := ParsePlistValueXML(data)
	if err != nil {
		return nil, err
	}
	if val == nil {
		return map[string]any{}, nil
	}
	dict, ok := val.(map[string]any)
	if !ok {
		return nil, errors.New("plist root element is not a dictionary")
	}
	return dict, nil
}

// ParsePlistValueXML parses any Apple XML plist value.
func ParsePlistValueXML(data []byte) (any, error) {
	if bytes.HasPrefix(data, []byte("bplist")) {
		return nil, errors.New("binary plist is unsupported, convert to XML first")
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	// Ignore external DTD lookups so plist parsing never touches the network or filesystem.
	dec.Strict = true
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("empty plist document")
		}
		if err != nil {
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		wrapper := se.Name.Local == "plist"
		var v any
		if wrapper {
			v, err = decodeNextPlistValue(dec, true, 0)
		} else {
			v, err = decodePlistElement(dec, se, 0)
		}
		if err != nil {
			return nil, err
		}
		for {
			tok, e := dec.Token()
			if e == io.EOF && !wrapper {
				return v, nil
			}
			if e != nil {
				return nil, e
			}
			switch tail := tok.(type) {
			case xml.EndElement:
				if !wrapper || tail.Name.Local != "plist" {
					return nil, errors.New("unexpected plist end")
				}
				wrapper = false
			case xml.StartElement:
				return nil, errors.New("multiple plist roots")
			case xml.CharData:
				if len(bytes.TrimSpace(tail)) != 0 {
					return nil, errors.New("trailing plist data")
				}
			}
		}
	}
}

func decodeNextPlistValue(dec *xml.Decoder, insideRoot bool, depth int) (any, error) {
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			if insideRoot {
				return nil, nil
			}
			return nil, io.ErrUnexpectedEOF
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return decodePlistElement(dec, t, depth+1)
		case xml.EndElement:
			if insideRoot && t.Name.Local == "plist" {
				return nil, nil
			}
			return nil, fmt.Errorf("unexpected closing tag </%s>", t.Name.Local)
		}
	}
}

func decodePlistElement(dec *xml.Decoder, start xml.StartElement, depth int) (any, error) {
	if depth > 128 {
		return nil, errors.New("plist nesting too deep")
	}
	switch start.Name.Local {
	case "dict":
		dict := make(map[string]any)
		for {
			tok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.EndElement:
				if t.Name.Local == "dict" {
					return dict, nil
				}
				return nil, fmt.Errorf("unexpected closing tag </%s> inside <dict>", t.Name.Local)
			case xml.StartElement:
				if t.Name.Local != "key" {
					return nil, fmt.Errorf("expected <key> inside <dict>, got <%s>", t.Name.Local)
				}
				key, err := readPlistText(dec, "key")
				if err != nil {
					return nil, err
				}
				val, err := decodeNextPlistValue(dec, false, depth)
				if err != nil {
					return nil, err
				}
				dict[key] = val
			}
		}
	case "array":
		var arr []any
		for {
			tok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.EndElement:
				if t.Name.Local == "array" {
					return arr, nil
				}
				return nil, fmt.Errorf("unexpected closing tag </%s> inside <array>", t.Name.Local)
			case xml.StartElement:
				val, err := decodePlistElement(dec, t, depth+1)
				if err != nil {
					return nil, err
				}
				arr = append(arr, val)
			}
		}
	case "string":
		return readPlistText(dec, "string")
	case "date":
		s, e := readPlistText(dec, "date")
		if e != nil {
			return nil, e
		}
		return time.Parse(time.RFC3339Nano, s)
	case "integer":
		raw, err := readPlistText(dec, "integer")
		if err != nil {
			return nil, err
		}
		raw = strings.TrimSpace(raw)
		base := 10
		if strings.HasPrefix(raw, "0x") {
			base = 0
		}
		if i, err := strconv.ParseInt(raw, base, 64); err == nil {
			return i, nil
		}
		if u, err := strconv.ParseUint(raw, base, 64); err == nil {
			return u, nil
		}
		return nil, fmt.Errorf("invalid integer %q in plist", raw)
	case "real":
		raw, err := readPlistText(dec, "real")
		if err != nil {
			return nil, err
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return nil, fmt.Errorf("invalid real %q in plist: %w", raw, err)
		}
		return f, nil
	case "true":
		if err := skipToEndElement(dec, "true"); err != nil {
			return nil, err
		}
		return true, nil
	case "false":
		if err := skipToEndElement(dec, "false"); err != nil {
			return nil, err
		}
		return false, nil
	case "data":
		raw, err := readPlistText(dec, "data")
		if err != nil {
			return nil, err
		}
		cleaned := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, raw)
		return base64.StdEncoding.DecodeString(cleaned)
	default:
		return nil, fmt.Errorf("unsupported plist tag <%s>", start.Name.Local)
	}
}

func readPlistText(dec *xml.Decoder, tag string) (string, error) {
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.EndElement:
			if t.Name.Local == tag {
				return b.String(), nil
			}
			return "", fmt.Errorf("unexpected closing tag </%s> inside <%s>", t.Name.Local, tag)
		case xml.StartElement:
			return "", fmt.Errorf("unexpected nested tag <%s> inside <%s>", t.Name.Local, tag)
		}
	}
}

func skipToEndElement(dec *xml.Decoder, tag string) error {
	for {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if end, ok := tok.(xml.EndElement); ok {
			if end.Name.Local == tag {
				return nil
			}
			return fmt.Errorf("unexpected closing tag </%s> inside <%s>", end.Name.Local, tag)
		}
	}
}

// MarshalPlistXML encodes a dictionary as an Apple XML 1.0 plist with deterministic key order.
func MarshalPlistXML(dict map[string]any) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	b.WriteString("<plist version=\"1.0\">\n")
	if err := writePlistValue(&b, dict, 0); err != nil {
		return nil, err
	}
	b.WriteString("</plist>\n")
	return b.Bytes(), nil
}

func writePlistValue(b *bytes.Buffer, val any, indent int) error {
	pad := strings.Repeat("\t", indent)
	switch v := val.(type) {
	case map[string]any:
		if len(v) == 0 {
			b.WriteString(pad)
			b.WriteString("<dict/>\n")
			return nil
		}
		b.WriteString(pad)
		b.WriteString("<dict>\n")
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString(pad)
			b.WriteString("\t<key>")
			_ = xml.EscapeText(b, []byte(k))
			b.WriteString("</key>\n")
			if err := writePlistValue(b, v[k], indent+1); err != nil {
				return err
			}
		}
		b.WriteString(pad)
		b.WriteString("</dict>\n")
		return nil
	case []any:
		if len(v) == 0 {
			b.WriteString(pad)
			b.WriteString("<array/>\n")
			return nil
		}
		b.WriteString(pad)
		b.WriteString("<array>\n")
		for _, item := range v {
			if err := writePlistValue(b, item, indent+1); err != nil {
				return err
			}
		}
		b.WriteString(pad)
		b.WriteString("</array>\n")
		return nil
	case []string:
		if len(v) == 0 {
			b.WriteString(pad)
			b.WriteString("<array/>\n")
			return nil
		}
		b.WriteString(pad)
		b.WriteString("<array>\n")
		for _, item := range v {
			if err := writePlistValue(b, item, indent+1); err != nil {
				return err
			}
		}
		b.WriteString(pad)
		b.WriteString("</array>\n")
		return nil
	case time.Time:
		fmt.Fprintf(b, "%s<date>%s</date>\n", pad, v.UTC().Format(time.RFC3339Nano))
		return nil
	case string:
		b.WriteString(pad)
		b.WriteString("<string>")
		_ = xml.EscapeText(b, []byte(v))
		b.WriteString("</string>\n")
		return nil
	case bool:
		b.WriteString(pad)
		if v {
			b.WriteString("<true/>\n")
		} else {
			b.WriteString("<false/>\n")
		}
		return nil
	case int:
		fmt.Fprintf(b, "%s<integer>%d</integer>\n", pad, v)
		return nil
	case int64:
		fmt.Fprintf(b, "%s<integer>%d</integer>\n", pad, v)
		return nil
	case uint64:
		fmt.Fprintf(b, "%s<integer>%d</integer>\n", pad, v)
		return nil
	case float64:
		fmt.Fprintf(b, "%s<real>%s</real>\n", pad, strconv.FormatFloat(v, 'g', -1, 64))
		return nil
	case []byte:
		fmt.Fprintf(b, "%s<data>%s</data>\n", pad, base64.StdEncoding.EncodeToString(v))
		return nil
	default:
		return fmt.Errorf("unsupported plist value type %T", val)
	}
}
