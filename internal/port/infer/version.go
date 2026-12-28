// Copyright (c) 2019 Bojan
// SPDX-License-Identifier: MIT
//
// Matcher differences from infer 0.16.0 and 0.19.0, src/map.rs and
// src/matchers/{archive,audio,image,video}.rs.

package infer

import "bytes"

// Version selects the detector bundled with a tauri-utils release.
// The zero value uses the 0.22 matcher table.
type Version uint8

const (
	V022 Version = iota
	V019
	V016
)

func (v Version) Get(buf []byte) (Type, bool) {
	switch v {
	case V016:
		return detect(matchers016, buf)
	case V019:
		return detect(matchers019, buf)
	default:
		return Get(buf)
	}
}

var (
	matchers016 = legacyMatchers(V016)
	matchers019 = legacyMatchers(V019)
)

// Retain Rust's first-match ordering. Selecting the old PDF matcher after
// detection, for example, would lose a later HTML match for "<html>%PDF".
func legacyMatchers(v Version) []matcherEntry {
	entries := make([]matcherEntry, 0, len(matcherMap))
	for _, e := range matcherMap {
		switch e.typ.Extension {
		case "qcow2", "dwg":
			continue
		case "par2", "bz3", "lz4":
			if v == V016 {
				continue
			}
		case "heif":
			if v == V016 {
				e.matcher = func(b []byte) bool {
					return isHEIF(b) && !bytes.Equal(b[8:12], []byte("heix"))
				}
			}
		case "mkv":
			e.matcher = func(b []byte) bool {
				return bytes.HasPrefix(b, []byte("\x1a\x45\xdf\xa3\x93\x42\x82\x88matroska")) ||
					(len(b) >= 39 && bytes.Equal(b[31:39], []byte("matroska")))
			}
		case "webm":
			e.matcher = func(b []byte) bool {
				return bytes.HasPrefix(b, []byte("\x1a\x45\xdf\xa3"))
			}
		case "mp3":
			e.matcher = func(b []byte) bool {
				return len(b) >= 3 && (bytes.HasPrefix(b, []byte("ID3")) || (b[0] == 0xff && b[1] == 0xfb))
			}
		case "pdf":
			e.matcher = func(b []byte) bool {
				return bytes.HasPrefix(b, []byte("%PDF"))
			}
		}
		entries = append(entries, e)
	}
	return entries
}
