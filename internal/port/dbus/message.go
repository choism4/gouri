package dbus

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	methodCall   = 1
	methodReturn = 2
	methodError  = 3
	signalSent   = 4

	noReplyExpected = 1

	maxMessage = 128 << 20
	maxArray   = 64 << 20
)

type message struct {
	order       binary.ByteOrder
	kind, flags byte
	serial      uint32
	replyTo     uint32
	path        string
	iface       string
	member      string
	errorName   string
	destination string
	sender      string
	signature   string
	body        []byte
}

var errMessage = errors.New("invalid D-Bus message")

func (m *message) encode() ([]byte, error) {
	w := &writer{b: []byte{'l', m.kind, m.flags, 1}}
	w.uint32(uint32(len(m.body)))
	w.uint32(m.serial)
	w.uint32(0) // the length of the fields
	const start = 16
	field := func(code byte, signature, value string) {
		if value == "" {
			return
		}
		w.align(8)
		w.b = append(w.b, code, 1, signature[0], 0)
		if signature == "g" {
			w.signature(value)
		} else {
			w.string(value)
		}
	}
	field(1, "o", m.path)
	field(2, "s", m.iface)
	field(3, "s", m.member)
	field(4, "s", m.errorName)
	if m.replyTo != 0 {
		w.align(8)
		w.b = append(w.b, 5, 1, 'u', 0)
		w.uint32(m.replyTo)
	}
	field(6, "s", m.destination)
	field(8, "g", m.signature)
	binary.LittleEndian.PutUint32(w.b[12:], uint32(len(w.b)-start))
	w.align(8)
	if len(w.b)+len(m.body) > maxMessage {
		return nil, errors.New("the D-Bus message is too large")
	}
	return append(w.b, m.body...), nil
}

func readMessage(r io.Reader) (*message, error) {
	var head [16]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	m := &message{kind: head[1], flags: head[2]}
	switch head[0] {
	case 'l':
		m.order = binary.LittleEndian
	case 'B':
		m.order = binary.BigEndian
	default:
		return nil, errMessage
	}
	body, fields := m.order.Uint32(head[4:]), m.order.Uint32(head[12:])
	m.serial = m.order.Uint32(head[8:])
	if head[3] != 1 || fields > maxArray || body > maxMessage {
		return nil, errMessage
	}
	padded := (int(fields) + 7) &^ 7
	data, err := io.ReadAll(io.LimitReader(r, int64(padded)+int64(body))) // grows with what arrives
	if err != nil {
		return nil, err
	}
	if len(data) != padded+int(body) {
		return nil, io.ErrUnexpectedEOF
	}
	m.body = data[padded:]
	f := &Reader{b: data[:fields], order: m.order} // it begins at 16, so it is aligned
	for f.err == nil && f.at < len(f.b) {
		f.align(8)
		code := f.byte()
		switch signature := f.signature(); signature {
		case "s", "o":
			value := f.String()
			switch code {
			case 1:
				m.path = value
			case 2:
				m.iface = value
			case 3:
				m.member = value
			case 4:
				m.errorName = value
			case 6:
				m.destination = value
			case 7:
				m.sender = value
			}
		case "u":
			if value := f.Uint32(); code == 5 {
				m.replyTo = value
			}
		case "g":
			if value := f.signature(); code == 8 {
				m.signature = value
			}
		default:
			return nil, errMessage
		}
	}
	return m, f.err
}

type writer struct{ b []byte }

func (w *writer) align(n int) {
	for len(w.b)%n != 0 {
		w.b = append(w.b, 0)
	}
}

func (w *writer) uint32(v uint32) {
	w.align(4)
	w.b = binary.LittleEndian.AppendUint32(w.b, v)
}

func (w *writer) string(s string) {
	w.uint32(uint32(len(s)))
	w.b = append(append(w.b, s...), 0)
}

func (w *writer) signature(s string) {
	w.b = append(append(append(w.b, byte(len(s))), s...), 0)
}

// Empty is an empty dictionary of this signature.
type Empty string

// Strings is a dictionary a{sv} whose values are strings.
type Strings map[string]string

// values writes args and returns their signature.
func (w *writer) values(args []any) (string, error) {
	var signature strings.Builder
	for _, arg := range args {
		s, err := w.value(arg)
		if err != nil {
			return "", err
		}
		signature.WriteString(s)
	}
	return signature.String(), nil
}

func (w *writer) value(v any) (string, error) {
	switch v := v.(type) {
	case string:
		if !valid(v) {
			return "", fmt.Errorf("%q cannot go over D-Bus", v)
		}
		w.string(v)
		return "s", nil
	case uint32:
		w.uint32(v)
		return "u", nil
	case []string:
		w.uint32(0)
		start := len(w.b)
		for _, s := range v {
			if !valid(s) {
				return "", fmt.Errorf("%q cannot go over D-Bus", s)
			}
			w.string(s)
		}
		if len(w.b)-start > maxArray {
			return "", errors.New("the list is too long for D-Bus")
		}
		binary.LittleEndian.PutUint32(w.b[start-4:], uint32(len(w.b)-start))
		return "as", nil
	case int32:
		w.uint32(uint32(v))
		return "i", nil
	case Strings:
		w.uint32(0)
		length := len(w.b) - 4
		w.align(8) // the length does not count this
		start := len(w.b)
		for _, key := range slices.Sorted(maps.Keys(v)) {
			if !valid(key) || !valid(v[key]) {
				return "", fmt.Errorf("%q: %q cannot go over D-Bus", key, v[key])
			}
			w.align(8)
			w.string(key)
			w.signature("s")
			w.string(v[key])
		}
		binary.LittleEndian.PutUint32(w.b[length:], uint32(len(w.b)-start))
		return "a{sv}", nil
	case Empty:
		w.uint32(0)
		w.align(8)
		return string(v), nil
	}
	return "", fmt.Errorf("%T cannot go over D-Bus", v)
}

func valid(s string) bool { return utf8.ValidString(s) && strings.IndexByte(s, 0) < 0 }

// Reader reads the values of a message in their order. After an error it returns empty values, see Err.
type Reader struct {
	b     []byte
	at    int
	order binary.ByteOrder
	err   error
}

// Err is the first error of reading.
func (r *Reader) Err() error { return r.err }

func (r *Reader) take(n int) []byte {
	if r.err == nil && (n < 0 || n > len(r.b)-r.at) {
		r.err = errMessage
	}
	if r.err != nil {
		return nil
	}
	r.at += n
	return r.b[r.at-n : r.at]
}

func (r *Reader) align(n int) { r.take((n - r.at%n) % n) }

func (r *Reader) byte() byte {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

// Uint32 reads a number.
func (r *Reader) Uint32() uint32 {
	r.align(4)
	if b := r.take(4); b != nil {
		return r.order.Uint32(b)
	}
	return 0
}

// String reads a string.
func (r *Reader) String() string { return r.text(int64(r.Uint32())) }

func (r *Reader) signature() string { return r.text(int64(r.byte())) }

func (r *Reader) text(n int64) string {
	if n >= maxMessage {
		r.err = errMessage
	}
	b := r.take(int(n) + 1)
	if b == nil {
		return ""
	}
	if s := string(b[:n]); b[n] == 0 && valid(s) {
		return s
	}
	r.err = errMessage
	return ""
}

// Strings reads a list of strings.
func (r *Reader) Strings() []string {
	size := r.Uint32()
	if size > maxArray || int64(size) > int64(len(r.b)-r.at) {
		r.err = errMessage
	}
	list := []string{}
	for end := r.at + int(size); r.err == nil && r.at < end; {
		list = append(list, r.String())
	}
	return list
}
