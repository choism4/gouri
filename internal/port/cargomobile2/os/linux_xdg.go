// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/linux/xdg.rs.

package osutil

import (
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
			result = append(result, filepath.Join(home, ".local", "share"))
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
