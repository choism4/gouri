// Copyright (c) 2017 Alexey Galakhov, 2016 Jason Housley
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from tungstenite 0.29.0, src/utf8.rs and src/protocol/message.rs.

package tungstenite

import (
	"fmt"
	"unicode/utf8"
)

// validUpTo does what Utf8Error of Rust says: how long the valid beginning of b is, and how long the wrong sequence
// after it. That is 0 if b is valid, or if more bytes could make it valid.
func validUpTo(b []byte) (valid, wrong int) {
	for valid < len(b) {
		_, size := utf8.DecodeRune(b[valid:])
		if size > 1 || b[valid] < utf8.RuneSelf {
			valid += size
			continue
		}
		rest := b[valid:]
		if !utf8.FullRune(rest) {
			return valid, 0
		}
		for wrong = 1; wrong < len(rest) && !utf8.FullRune(rest[:wrong+1]); {
			wrong++
		}
		return valid, wrong
	}
	return valid, 0
}

// checkText checks the text of a message in one frame.
func checkText(b []byte) error {
	valid, wrong := validUpTo(b)
	switch {
	case valid == len(b):
		return nil
	case wrong == 0:
		return Utf8Error(fmt.Sprintf("incomplete utf-8 byte sequence from index %d", valid))
	default:
		return Utf8Error(fmt.Sprintf("invalid utf-8 sequence of %d bytes from index %d", wrong, valid))
	}
}

// incompleteMessage is IncompleteMessage. The bytes of a text are checked when they come.
type incompleteMessage struct {
	kind       Kind
	data       []byte
	incomplete []byte // the beginning of a character of a text
}

func (m *incompleteMessage) extend(tail []byte, limit uint64) error {
	size := uint64(len(m.data) + len(m.incomplete))
	portion := uint64(len(tail))
	if size > limit || portion > limit-size {
		return messageTooLong(size+portion, limit)
	}
	if m.kind == Binary {
		m.data = append(m.data, tail...)
		return nil
	}
	if had := len(m.incomplete); had > 0 {
		spliced := append(m.incomplete, tail[:min(utf8.UTFMax-had, len(tail))]...)
		valid, wrong := validUpTo(spliced)
		switch {
		case valid > 0:
			m.data = append(m.data, spliced[:valid]...)
			m.incomplete, tail = nil, tail[valid-had:]
		case wrong > 0:
			return Utf8Error("\uFFFD")
		default:
			m.incomplete = spliced
			return nil
		}
	}
	valid, wrong := validUpTo(tail)
	m.data = append(m.data, tail[:valid]...)
	if wrong > 0 {
		return Utf8Error("\uFFFD")
	}
	m.incomplete = append([]byte(nil), tail[valid:]...)
	return nil
}

func (m *incompleteMessage) complete() (Message, error) {
	if n := len(m.incomplete); n > 0 {
		var buffer [utf8.UTFMax]byte
		copy(buffer[:], m.incomplete)
		return Message{}, Utf8Error(fmt.Sprintf("incomplete string: Incomplete { buffer: [%d, %d, %d, %d], buffer_len: %d }", buffer[0], buffer[1], buffer[2], buffer[3], n))
	}
	return Message{Kind: m.kind, Data: m.data}, nil
}
