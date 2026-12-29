package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

type plistData string
type plistDate string

var canonicalPlistTopKeys = []string{
	"CFBundleName",
	"CFBundleDisplayName",
	"CFBundleIdentifier",
	"CFBundleVersion",
	"CFBundleShortVersionString",
	"CFBundleExecutable",
	"CFBundleIconFile",
	"CFBundlePackageType",
	"NSHighResolutionCapable",
	"LSMinimumSystemVersion",
}

func renderInfoPlist(cfg core.Config, executableName string, iconBundled bool) (string, error) {
	return renderInfoPlistWithDir("", cfg, executableName, iconBundled)
}

func renderInfoPlistWithDir(appDir string, cfg core.Config, executableName string, iconBundled bool) (string, error) {
	base := map[string]any{
		"CFBundleName":               cfg.ProductName,
		"CFBundleDisplayName":        cfg.ProductName,
		"CFBundleIdentifier":         cfg.Identifier,
		"CFBundleVersion":            cfg.Version,
		"CFBundleShortVersionString": cfg.Version,
		"CFBundleExecutable":         executableName,
		"CFBundlePackageType":        "APPL",
		"NSHighResolutionCapable":    true,
		"LSMinimumSystemVersion":     "12.0",
	}
	category, err := categoryFor(cfg)
	if err != nil {
		return "", err
	}
	if category.mac != "" {
		base["LSApplicationCategoryType"] = "public.app-category." + category.mac
	}
	associations, err := fileAssociations(cfg)
	if err != nil {
		return "", err
	}
	if len(associations) > 0 {
		maps.Copy(base, tauriutils.FileAssociationsPlist(associations))
	}
	tauri := cfg.App.TauriWindowDefaults
	if tauri {
		// Defaults in tauri-bundler 2.10.6, bundle/macos/app.rs.
		base["CFBundleDevelopmentRegion"] = "English"
		base["CFBundleInfoDictionaryVersion"] = "6.0"
		base["CSResourcesFileMapped"] = true
		base["LSRequiresCarbon"] = true
		base["LSMinimumSystemVersion"] = "10.13"
		protocols, err := deepLinkDesktopProtocols(cfg)
		if err != nil {
			return "", err
		}
		if protocols != nil {
			types := make([]any, 0, len(protocols))
			for _, protocol := range protocols {
				if len(protocol.Schemes) == 0 {
					continue
				}
				name := cfg.Identifier + " " + protocol.Schemes[0]
				if protocol.Name != nil {
					name = *protocol.Name
				}
				types = append(types, map[string]any{
					"CFBundleURLName":    name,
					"CFBundleURLSchemes": protocol.Schemes,
					"CFBundleTypeRole":   string(protocol.Role),
				})
			}
			base["CFBundleURLTypes"] = types
		}
		if cfg.Bundle.Copyright != "" {
			base["NSHumanReadableCopyright"] = cfg.Bundle.Copyright
		}
	}
	if iconBundled {
		base["CFBundleIconFile"] = "AppIcon"
		if tauri {
			base["CFBundleIconFile"] = bundleIconName(cfg, findIconSource(appDir, cfg.Bundle.Icon))
		}
	}
	if m := cfg.Bundle.MacOS; m != nil {
		if m.BundleName != nil {
			base["CFBundleName"] = *m.BundleName
		}
		if m.BundleVersion != nil {
			base["CFBundleVersion"] = *m.BundleVersion
		}
		if v := m.MinimumSystemVersion; v != nil {
			if *v == "" {
				delete(base, "LSMinimumSystemVersion")
			} else {
				base["LSMinimumSystemVersion"] = *v
			}
		}
		if m.ExceptionDomain != nil {
			base["NSAppTransportSecurity"] = map[string]any{
				"NSExceptionDomains": map[string]any{
					*m.ExceptionDomain: map[string]any{
						"NSExceptionAllowsInsecureHTTPLoads": true,
						"NSIncludesSubdomains":               true,
					},
				},
			}
		}
		// Tauri replaces top-level keys, including whole dictionaries.
		// Native Gouri plist overrides merge nested dictionaries.
		merge := mergePlistDicts
		if tauri {
			merge = func(dst, src map[string]any) { maps.Copy(dst, src) }
		}
		paths := []string{m.BaseInfoPlist}
		if m.InfoPlist != nil {
			paths = append(paths, m.InfoPlist.Path)
		}
		for _, name := range paths {
			if name == "" {
				continue
			}
			values, err := loadBundlePlist(appDir, name)
			if err != nil {
				return "", err
			}
			merge(base, values)
		}
		if m.InfoPlist != nil {
			merge(base, m.InfoPlist.Values)
		}
	}
	return renderPlistXML(base)
}

func loadBundlePlist(appDir, path string) (map[string]any, error) {
	srcPath := filepath.Clean(filepath.FromSlash(path))
	if !filepath.IsAbs(srcPath) && appDir != "" {
		primary := filepath.Clean(filepath.Join(appDir, srcPath))
		if _, statErr := os.Stat(primary); statErr == nil {
			srcPath = primary
		} else {
			fallback := filepath.Clean(filepath.Join(appDir, "..", "src-tauri", srcPath))
			if _, fbErr := os.Stat(fallback); fbErr == nil {
				srcPath = fallback
			} else {
				srcPath = primary
			}
		}
	}
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, fmt.Errorf("read custom Info.plist %q: %w", srcPath, err)
	}
	parsed, err := parsePlistXML(raw)
	if err != nil {
		return nil, fmt.Errorf("parse custom Info.plist %q: %w", srcPath, err)
	}
	return parsed, nil
}

func mergePlistDicts(dst, src map[string]any) {
	for k, v := range src {
		if srcSub, ok := v.(map[string]any); ok {
			if dstSub, ok := dst[k].(map[string]any); ok {
				merged := make(map[string]any, len(dstSub)+len(srcSub))
				for dk, dv := range dstSub {
					merged[dk] = dv
				}
				mergePlistDicts(merged, srcSub)
				dst[k] = merged
				continue
			}
		}
		dst[k] = v
	}
}

func parsePlistXML(raw []byte) (map[string]any, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, errors.New("empty plist XML")
			}
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "plist":
			val, err := parseNextPlistValue(dec)
			if err != nil {
				return nil, err
			}
			dict, ok := val.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("plist root element must be <dict>, got %T", val)
			}
			return dict, nil
		case "dict":
			return parsePlistDict(dec)
		default:
			return nil, fmt.Errorf("unexpected root element <%s>", se.Name.Local)
		}
	}
}

func parseNextPlistValue(dec *xml.Decoder) (any, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		return parsePlistElement(dec, se)
	}
}

func parsePlistElement(dec *xml.Decoder, se xml.StartElement) (any, error) {
	switch se.Name.Local {
	case "dict":
		return parsePlistDict(dec)
	case "array":
		return parsePlistArray(dec)
	case "string":
		return readElementText(dec, "string")
	case "integer":
		txt, err := readElementText(dec, "integer")
		if err != nil {
			return nil, err
		}
		n, err := strconv.ParseInt(strings.TrimSpace(txt), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid plist integer %q: %w", txt, err)
		}
		return n, nil
	case "real":
		txt, err := readElementText(dec, "real")
		if err != nil {
			return nil, err
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(txt), 64)
		if err != nil {
			return nil, fmt.Errorf("invalid plist real %q: %w", txt, err)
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
		txt, err := readElementText(dec, "data")
		if err != nil {
			return nil, err
		}
		return plistData(strings.TrimSpace(txt)), nil
	case "date":
		txt, err := readElementText(dec, "date")
		if err != nil {
			return nil, err
		}
		return plistDate(strings.TrimSpace(txt)), nil
	default:
		return nil, fmt.Errorf("unsupported plist tag <%s>", se.Name.Local)
	}
}

func parsePlistDict(dec *xml.Decoder) (map[string]any, error) {
	out := make(map[string]any)
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name.Local == "dict" {
				return out, nil
			}
			return nil, fmt.Errorf("unexpected closing tag </%s> inside <dict>", t.Name.Local)
		case xml.StartElement:
			if t.Name.Local != "key" {
				return nil, fmt.Errorf("expected <key> inside <dict>, got <%s>", t.Name.Local)
			}
			key, err := readElementText(dec, "key")
			if err != nil {
				return nil, err
			}
			val, err := parseNextPlistValue(dec)
			if err != nil {
				return nil, fmt.Errorf("plist key %q: %w", key, err)
			}
			out[key] = val
		}
	}
}

func parsePlistArray(dec *xml.Decoder) ([]any, error) {
	out := []any{}
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name.Local == "array" {
				return out, nil
			}
			return nil, fmt.Errorf("unexpected closing tag </%s> inside <array>", t.Name.Local)
		case xml.StartElement:
			val, err := parsePlistElement(dec, t)
			if err != nil {
				return nil, err
			}
			out = append(out, val)
		}
	}
}

func readElementText(dec *xml.Decoder, tag string) (string, error) {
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
			return "", fmt.Errorf("unexpected closing tag </%s>, want </%s>", t.Name.Local, tag)
		}
	}
}

func skipToEndElement(dec *xml.Decoder, tag string) error {
	for {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if ee, ok := tok.(xml.EndElement); ok && ee.Name.Local == tag {
			return nil
		}
	}
}

func renderPlistXML(root map[string]any) (string, error) {
	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	buf.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	buf.WriteString(`<plist version="1.0">` + "\n")
	if err := writePlistDict(&buf, root, 0, true); err != nil {
		return "", err
	}
	buf.WriteString("</plist>\n")
	return buf.String(), nil
}

func orderedPlistKeys(m map[string]any, topLevel bool) []string {
	keys := make([]string, 0, len(m))
	if !topLevel {
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return keys
	}

	seen := make(map[string]struct{}, len(m))
	for _, k := range canonicalPlistTopKeys {
		if _, ok := m[k]; ok {
			keys = append(keys, k)
			seen[k] = struct{}{}
		}
	}
	var rest []string
	for k := range m {
		if _, ok := seen[k]; !ok {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(keys, rest...)
}

func writePlistDict(buf *bytes.Buffer, m map[string]any, depth int, topLevel bool) error {
	indent := strings.Repeat("  ", depth)
	childIndent := strings.Repeat("  ", depth+1)
	buf.WriteString(indent + "<dict>\n")
	for _, k := range orderedPlistKeys(m, topLevel) {
		val := m[k]
		if val == nil {
			continue
		}
		escKey, err := xmlEscapeString(k)
		if err != nil {
			return err
		}
		buf.WriteString(childIndent + "<key>" + escKey + "</key>\n")
		if err := writePlistValue(buf, val, depth+1); err != nil {
			return fmt.Errorf("plist key %q: %w", k, err)
		}
	}
	buf.WriteString(indent + "</dict>\n")
	return nil
}

func writePlistValue(buf *bytes.Buffer, v any, depth int) error {
	indent := strings.Repeat("  ", depth)
	switch val := v.(type) {
	case string:
		esc, err := xmlEscapeString(val)
		if err != nil {
			return err
		}
		buf.WriteString(indent + "<string>" + esc + "</string>\n")
		return nil
	case bool:
		if val {
			buf.WriteString(indent + "<true/>\n")
		} else {
			buf.WriteString(indent + "<false/>\n")
		}
		return nil
	case int:
		buf.WriteString(indent + "<integer>" + strconv.Itoa(val) + "</integer>\n")
		return nil
	case int64:
		buf.WriteString(indent + "<integer>" + strconv.FormatInt(val, 10) + "</integer>\n")
		return nil
	case uint64:
		buf.WriteString(indent + "<integer>" + strconv.FormatUint(val, 10) + "</integer>\n")
		return nil
	case float64:
		if val == float64(int64(val)) {
			buf.WriteString(indent + "<integer>" + strconv.FormatInt(int64(val), 10) + "</integer>\n")
		} else {
			buf.WriteString(indent + "<real>" + strconv.FormatFloat(val, 'f', -1, 64) + "</real>\n")
		}
		return nil
	case json.Number:
		raw := strings.TrimSpace(val.String())
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
			buf.WriteString(indent + "<integer>" + strconv.FormatInt(n, 10) + "</integer>\n")
			return nil
		}
		if f, err := strconv.ParseFloat(raw, 64); err == nil {
			buf.WriteString(indent + "<real>" + strconv.FormatFloat(f, 'f', -1, 64) + "</real>\n")
			return nil
		}
		return fmt.Errorf("invalid json.Number %q", raw)
	case plistData:
		esc, err := xmlEscapeString(string(val))
		if err != nil {
			return err
		}
		buf.WriteString(indent + "<data>" + esc + "</data>\n")
		return nil
	case plistDate:
		esc, err := xmlEscapeString(string(val))
		if err != nil {
			return err
		}
		buf.WriteString(indent + "<date>" + esc + "</date>\n")
		return nil
	case []string:
		buf.WriteString(indent + "<array>\n")
		for _, item := range val {
			if err := writePlistValue(buf, item, depth+1); err != nil {
				return err
			}
		}
		buf.WriteString(indent + "</array>\n")
		return nil
	case []any:
		buf.WriteString(indent + "<array>\n")
		for _, item := range val {
			if err := writePlistValue(buf, item, depth+1); err != nil {
				return err
			}
		}
		buf.WriteString(indent + "</array>\n")
		return nil
	case map[string]any:
		return writePlistDict(buf, val, depth, false)
	default:
		return fmt.Errorf("unsupported plist value type %T", v)
	}
}

func xmlEscapeString(s string) (string, error) {
	var buf bytes.Buffer
	if err := xml.EscapeText(&buf, []byte(s)); err != nil {
		return "", err
	}
	return buf.String(), nil
}
