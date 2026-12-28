// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package shellencoding supplies the text encodings for tauri-plugin-shell.
// Keeping the conversion tables here avoids including them in applications
// that only use other translated plugins.
package shellencoding

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
)

// Lookup returns a decoder for a WHATWG label, or nil for an unknown name.
// Use it with tauriplugin.ShellWithDecoder. Each stdout or stderr record is
// decoded independently, just like Encoding::decode_with_bom_removal.
func Lookup(label string) func([]byte) (string, error) {
	label = strings.Trim(label, " \f\n\r\t")
	// encoding_rs strips ASCII whitespace and folds ASCII letters only.
	for i := 0; i < len(label); i++ {
		if label[i] < 0x21 || label[i] > 0x7e {
			return nil
		}
	}
	enc, err := htmlindex.Get(label)
	if err != nil {
		return nil
	}
	name, err := htmlindex.Name(enc)
	if err != nil {
		return nil
	}
	// Logical and visual Hebrew share a character map.
	if name == "iso-8859-8-i" {
		enc = charmap.ISO8859_8
	}
	// The web indexes preserve otherwise unmapped C1 control codes.
	// x/text's legacy charsets use a replacement character instead.
	if table, ok := enc.(*charmap.Charmap); ok {
		return func(b []byte) (string, error) {
			var out strings.Builder
			out.Grow(len(b))
			for _, c := range b {
				r := table.DecodeByte(c)
				if r == utf8.RuneError && 0x80 <= c && c < 0xa0 {
					r = rune(c)
				}
				out.WriteRune(r)
			}
			return out.String(), nil
		}
	}
	var bom []byte
	switch name {
	case "iso-2022-jp":
		return decodeISO2022JP
	case "shift_jis", "big5", "euc-jp":
		return multibyte(name, enc)
	case "gbk", "gb18030":
		return decodeGB
	case "utf-8":
		bom = []byte{0xef, 0xbb, 0xbf}
	case "utf-16be":
		return utf16Decoder(binary.BigEndian)
	case "utf-16le":
		return utf16Decoder(binary.LittleEndian)
	}
	return func(b []byte) (string, error) {
		b = bytes.TrimPrefix(b, bom)
		if len(b) == 0 {
			return "", nil
		}
		data, err := enc.NewDecoder().Bytes(b)
		return string(data), err
	}
}

// A high surrogate followed by just one byte at EOF forms a single
// incomplete sequence. A complete non-trail starts a new character.
func utf16Decoder(order binary.ByteOrder) func([]byte) (string, error) {
	return func(src []byte) (string, error) {
		if len(src) >= 2 && order.Uint16(src) == 0xfeff {
			src = src[2:]
		}
		var out strings.Builder
		out.Grow(len(src))
		for len(src) >= 2 {
			c := rune(order.Uint16(src))
			src = src[2:]
			if 0xd800 <= c && c <= 0xdbff {
				if len(src) < 2 {
					out.WriteRune(utf8.RuneError)
					return out.String(), nil
				}
				trail := rune(order.Uint16(src))
				if 0xdc00 <= trail && trail <= 0xdfff {
					c = utf16.DecodeRune(c, trail)
					src = src[2:]
				}
			}
			out.WriteRune(c) // WriteRune replaces isolated surrogates.
		}
		if len(src) != 0 {
			out.WriteRune(utf8.RuneError)
		}
		return out.String(), nil
	}
}
