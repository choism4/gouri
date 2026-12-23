// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/linux/xdg.rs.

package osutil

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

var (
	xdgFileArgRe     = regexp.MustCompile(`%u|%U|%f|%F`)
	xdgIconRe        = regexp.MustCompile(`%i`)
	xdgDesktopPathRe = regexp.MustCompile(`%k`)
	xdgOtherFlagRe   = regexp.MustCompile(`%[^%]`)
	xdgDoublePctRe   = regexp.MustCompile(`%%`)
)

// QueryMimeEntry mirrors src/os/linux/xdg.rs::query_mime_entry using runner.
func QueryMimeEntry(runner util.Runner, mimeType string) (string, bool) {
	out, err := util.RunCommand(runner, util.Command{Program: "xdg-mime", Args: []string{"query", "default", mimeType}})
	if err != nil {
		return "", false
	}
	s := strings.TrimSpace(string(out.Stdout))
	if s == "" {
		return "", false
	}
	return s, true
}

// GetXDGDataDirs mirrors src/os/linux/xdg.rs::get_xdg_data_dirs with injectable env.
func GetXDGDataDirs(envLookup func(string) (string, bool), home string) []string {
	var result []string
	if home != "" {
		if xdgHome, ok := envLookup("XDG_DATA_HOME"); ok {
			result = append(result, xdgHome)
		} else {
			result = append(result, path.Join(home, ".local", "share"))
		}
	}
	if v, ok := envLookup("XDG_DATA_DIRS"); ok {
		result = append(result, strings.Split(v, ":")...)
	} else {
		result = append(result, "/usr/local/share", "/usr/share")
	}
	return result
}

func parseQuotedText(text, argument, icon, desktopEntryPath string) string {
	var b strings.Builder
	escaping := false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if escaping {
			b.WriteByte(c)
			escaping = false
		} else if c == '\\' {
			escaping = true
		} else {
			b.WriteByte(c)
		}
	}
	return parseUnquotedText(b.String(), argument, icon, desktopEntryPath)
}

func parseUnquotedText(text, argument, icon, desktopEntryPath string) string {
	res := xdgFileArgRe.ReplaceAllLiteralString(text, argument)
	res = xdgIconRe.ReplaceAllLiteralString(res, icon)
	res = xdgDesktopPathRe.ReplaceAllLiteralString(res, desktopEntryPath)
	res = xdgOtherFlagRe.ReplaceAllLiteralString(res, "")
	res = xdgDoublePctRe.ReplaceAllLiteralString(res, "%")
	return res
}

// ParseXDGCommand mirrors src/os/linux/xdg.rs::parse_command.
func ParseXDGCommand(command, argument, icon, desktopEntryPath string) []string {
	var (
		escapeChar          bool
		readingQuoted       bool
		readingSingleQuoted bool
		parsedParts         []string
		atom                strings.Builder
	)
	for i := 0; i < len(command); i++ {
		c := command[i]
		if escapeChar {
			atom.WriteByte(c)
			escapeChar = false
		} else if c == '\\' {
			escapeChar = true
		} else if readingQuoted {
			if c != '"' {
				atom.WriteByte(c)
			} else {
				if atom.Len() > 0 {
					parsedParts = append(parsedParts, parseQuotedText(atom.String(), argument, icon, desktopEntryPath))
					atom.Reset()
				}
				readingQuoted = false
			}
		} else if readingSingleQuoted {
			if c != '\'' {
				atom.WriteByte(c)
			} else {
				if atom.Len() > 0 {
					parsedParts = append(parsedParts, parseQuotedText(atom.String(), argument, icon, desktopEntryPath))
					atom.Reset()
				}
				readingSingleQuoted = false
			}
		} else if c == ' ' || c == '\t' || c == '\n' {
			if atom.Len() > 0 {
				parsedParts = append(parsedParts, parseUnquotedText(atom.String(), argument, icon, desktopEntryPath))
				atom.Reset()
			}
		} else {
			switch c {
			case '"':
				readingQuoted = true
			case '\'':
				readingSingleQuoted = true
			default:
				atom.WriteByte(c)
			}
		}
	}
	if atom.Len() > 0 {
		parsedParts = append(parsedParts, parseUnquotedText(atom.String(), argument, icon, desktopEntryPath))
	}
	return parsedParts
}

// DesktopEntry holds parsed INI sections/attributes from a FreeDesktop .desktop file.
type DesktopEntry struct {
	Sections map[string]map[string][]string
}

// Section returns the attribute map for section name.
func (e DesktopEntry) Section(name string) (map[string][]string, bool) {
	s, ok := e.Sections[name]
	return s, ok
}

// AttrFirst returns the first attribute value for key inside section.
func (e DesktopEntry) AttrFirst(section, key string) (string, bool) {
	s, ok := e.Sections[section]
	if !ok {
		return "", false
	}
	vals, ok := s[key]
	if !ok || len(vals) == 0 {
		return "", false
	}
	return vals[0], true
}

// ParseDesktopEntry mirrors src/os/linux/xdg.rs::parse.
func ParseDesktopEntry(entryPath string) (DesktopEntry, error) {
	data, err := os.ReadFile(entryPath)
	if err != nil {
		return DesktopEntry{}, err
	}
	sections := make(map[string]map[string][]string)
	cur := ""
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			cur = strings.TrimSpace(line[1 : len(line)-1])
			if _, ok := sections[cur]; !ok {
				sections[cur] = make(map[string][]string)
			}
			continue
		}
		if cur == "" {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		k := strings.TrimSpace(line[:eq])
		v := strings.TrimSpace(line[eq+1:])
		sections[cur][k] = append(sections[cur][k], v)
	}
	return DesktopEntry{Sections: sections}, nil
}

// FindEntryInDir mirrors src/os/linux/xdg.rs::find_entry_in_dir.
func FindEntryInDir(dirPath, target string) (string, bool, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return "", false, err
	}
	for _, e := range entries {
		full := filepath.Join(dirPath, e.Name())
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		if info.Mode().IsRegular() && e.Name() == target {
			return full, true, nil
		}
		if info.IsDir() {
			if found, ok, err := FindEntryInDir(full, target); err != nil {
				return "", false, err
			} else if ok {
				return found, true, nil
			}
		}
	}
	return "", false, nil
}

// FindEntryByAppName mirrors src/os/linux/xdg.rs::find_entry_by_app_name.
func FindEntryByAppName(dirPath, appName string) (DesktopEntry, string, bool) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return DesktopEntry{}, "", false
	}
	for _, e := range entries {
		full := filepath.Join(dirPath, e.Name())
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		if info.Mode().IsRegular() {
			parsed, err := ParseDesktopEntry(full)
			if err == nil {
				if name, ok := parsed.AttrFirst("Desktop Entry", "Name"); ok && name == appName {
					return parsed, full, true
				}
			}
		} else if info.IsDir() {
			if parsed, found, ok := FindEntryByAppName(full, appName); ok {
				return parsed, found, true
			}
		}
	}
	return DesktopEntry{}, "", false
}
