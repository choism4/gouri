// SPDX-License-Identifier: MIT OR Apache-2.0

package tungstenite

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeStream gives in and keeps what is written.
type fakeStream struct {
	in  io.Reader
	mu  sync.Mutex
	out bytes.Buffer
	err error // of a write
}

func (s *fakeStream) Read(b []byte) (int, error) { return s.in.Read(b) }

func (s *fakeStream) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return 0, s.err
	}
	return s.out.Write(b)
}

// frames undoes the masks of what a client wrote.
func (s *fakeStream) frames(t *testing.T) string {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []string
	for b := s.out.Bytes(); len(b) > 0; {
		f, start, size, err := parseHeader(b)
		if err != nil || f == nil || !f.masked || f.more || f.reserved {
			t.Fatalf("% x: %+v %v", b, f, err)
		}
		payload := bytes.Clone(b[start : start+int(size)])
		for i := range payload {
			payload[i] ^= b[start-4+i%4]
		}
		if len(payload) > 200 {
			payload = fmt.Appendf(nil, "%d bytes", len(payload))
		}
		all = append(all, fmt.Sprintf("%d %q", f.kind, payload))
		b = b[start+int(size):]
	}
	return strings.Join(all, ", ")
}

// readAll reads until there is an error, which is the last line.
func readAll(c *Conn) string {
	var all []string
	for {
		m, err := c.Read()
		if err != nil {
			return strings.Join(append(all, err.Error()), "\n")
		}
		text := fmt.Sprintf("%d %q", m.Kind, m.Data)
		if m.Kind == Close {
			text = fmt.Sprintf("close %v", m.Close)
			if m.Close != nil {
				text = fmt.Sprintf("close %d %q", m.Close.Code, m.Close.Reason)
			}
		}
		all = append(all, text)
	}
}

func TestRead(t *testing.T) {
	const (
		noClose = "WebSocket protocol error: Connection reset without closing handshake"
		normal  = "Connection closed normally"
	)
	for _, c := range []struct {
		in, want, wrote string
		config          func(*Config)
	}{
		{in: "\x89\x02\x01\x02\x8a\x01\x03\x01\x07Hello, \x80\x06World!\x82\x03\x01\x02\x03",
			want: "9 \"\\x01\\x02\"\n10 \"\\x03\"\n1 \"Hello, World!\"\n2 \"\\x01\\x02\\x03\"\n" + noClose, wrote: `10 "\x01\x02"`},
		{in: "\x01\x07Hello, \x80\x06World!", want: "Space limit exceeded: Message too long: 13 > 10", config: func(c *Config) { c.MaxMessageSize = 10 }},
		{in: "\x82\x03abc", want: "Space limit exceeded: Message too long: 3 > 2", config: func(c *Config) { c.MaxMessageSize = 2 }},
		{in: "\x82\x07abcdefg", want: "Space limit exceeded: Message too long: 7 > 5", config: func(c *Config) { c.MaxFrameSize = 5 }},
		{in: "\x82\xff\xff\xff\xff\xff\xff\xff\xff\xff\x00\x00\x00\x00", want: "Space limit exceeded: Message too long: 18446744073709551615 > 16777216"},
		{in: "\x81\x7e\x00\x80" + strings.Repeat("x", 128), want: "1 \"" + strings.Repeat("x", 128) + "\"\n" + noClose},
		{in: "\x81\x03ab", want: noClose},
		{in: "\x83\x00", want: "WebSocket protocol error: Encountered invalid opcode: 3"},
		{in: "\x8b\x00", want: "WebSocket protocol error: Encountered invalid opcode: 11"},
		{in: "\xc1\x00", want: "WebSocket protocol error: Reserved bits are non-zero"},
		{in: "\x81\x81abcdX", want: "WebSocket protocol error: Received a masked frame from server"},
		{in: "\x09\x00", want: "WebSocket protocol error: Fragmented control frame"},
		{in: "\x89\x7e\x00\x7e" + strings.Repeat("x", 126), want: "WebSocket protocol error: Control frame too big (payload must be 125 bytes or less)"},
		{in: "\x80\x00", want: "WebSocket protocol error: Continue frame but nothing to continue"},
		{in: "\x01\x01a\x89\x01b\x81\x01c", want: "9 \"b\"\nWebSocket protocol error: While waiting for more fragments received: TEXT", wrote: `10 "b"`},
		{in: "\x02\x01a\x82\x01c", want: "WebSocket protocol error: While waiting for more fragments received: BINARY"},
		{in: "\x02\x01\xff\x00\x01\xfe\x80\x01\x00", want: "2 \"\\xff\\xfe\\x00\"\n" + noClose},
		// Text
		{in: "\x81\x04ab\xff\xfe", want: "UTF-8 encoding error: invalid utf-8 sequence of 1 bytes from index 2"},
		{in: "\x81\x05ab\xe2\x82c", want: "UTF-8 encoding error: invalid utf-8 sequence of 2 bytes from index 2"},
		{in: "\x81\x01\xff", want: "UTF-8 encoding error: invalid utf-8 sequence of 1 bytes from index 0"},
		{in: "\x81\x04ab\xe2\x82", want: "UTF-8 encoding error: incomplete utf-8 byte sequence from index 2"},
		{in: "\x01\x02a\xe2\x00\x01\x82\x80\x02\xacb", want: "1 \"a€b\"\n" + noClose},
		{in: "\x01\x02a\xe2\x80\x01x", want: "UTF-8 encoding error: �"},
		{in: "\x01\x02a\xff", want: "UTF-8 encoding error: �"},
		{in: "\x01\x03a\xe2\x82\x80\x00", want: "UTF-8 encoding error: incomplete string: Incomplete { buffer: [226, 130, 0, 0], buffer_len: 2 }"},
		// Close
		{in: "\x88\x00", want: "close <nil>\n" + normal, wrote: `8 ""`},
		{in: "\x88\x05\x03\xe8bye", want: "close 1000 \"bye\"\n" + normal, wrote: `8 "\x03\xe8bye"`},
		{in: "\x88\x02\x03\xed", want: "close 1002 \"Protocol violation\"\n" + normal, wrote: `8 "\x03\xeaProtocol violation"`},
		{in: "\x88\x01a", want: "WebSocket protocol error: Invalid close sequence"},
		{in: "\x88\x03\x03\xe8\xff", want: "UTF-8 encoding error: invalid utf-8 sequence of 1 bytes from index 0"},
		{in: "\x88\x00\x81\x01a", want: "close <nil>\nWebSocket protocol error: Remote sent after having closed", wrote: `8 ""`},
		{in: "\x89\x01p\x88\x00", want: "9 \"p\"\nclose <nil>\n" + normal, wrote: `10 "p", 8 ""`},
	} {
		config := DefaultConfig()
		if c.config != nil {
			c.config(&config)
		}
		for _, first := range []int{0, 1, len(c.in)} { // The handshake may have read a part.
			s := &fakeStream{in: strings.NewReader(c.in[first:])}
			conn, err := NewConn(s, []byte(c.in[:first]), config)
			if err != nil {
				t.Fatal(err)
			}
			if got := readAll(conn); got != c.want {
				t.Errorf("% x: %s\nwant %s", c.in, got, c.want)
			}
			for range 100 { // A pong goes out beside the reading.
				if s.frames(t) == c.wrote {
					break
				}
				time.Sleep(time.Millisecond)
			}
			if got := s.frames(t); got != c.wrote {
				t.Errorf("% x: wrote %s, want %s", c.in, got, c.wrote)
			}
		}
	}
}

func TestSend(t *testing.T) {
	s := &fakeStream{in: strings.NewReader("\x88\x02\x03\xe8")}
	c, err := NewConn(s, nil, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	long := bytes.Repeat([]byte("x"), 1<<16)
	for _, m := range []Message{{Kind: Text, Data: []byte("a")}, {Kind: Binary, Data: long[:126]}, {Kind: Binary, Data: long}, {Kind: Ping, Data: []byte("p")},
		{Kind: Pong, Data: []byte("q")}, {Kind: Close, Close: &CloseFrame{1000, "bye"}}} {
		if err := c.Send(m); err != nil {
			t.Error(err)
		}
	}
	if got, want := s.frames(t), `1 "a", 2 "`+string(long[:126])+`", 2 "65536 bytes", 9 "p", 10 "q", 8 "\x03\xe8bye"`; got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	if err := c.Send(Message{Kind: Text}); err != SendAfterClosing {
		t.Error(err)
	}
	if got := readAll(c); got != "close 1000 \"\"\nConnection closed normally" {
		t.Error(got)
	}
	if err := c.Send(Message{Kind: Text}); err != ErrAlreadyClosed {
		t.Error(err)
	}
	if _, err := c.Read(); err != ErrAlreadyClosed {
		t.Error(err)
	}

	config := DefaultConfig()
	config.WriteBufferSize, config.MaxWriteBufferSize = 0, 10
	s = &fakeStream{}
	if c, err = NewConn(s, nil, config); err != nil {
		t.Fatal(err)
	}
	for size, want := range map[int]error{4: nil, 5: ErrWriteBufferFull} { // and 6 for the header
		if err := c.Send(Message{Kind: Text, Data: long[:size]}); err != want {
			t.Errorf("%d: %v, want %v", size, err, want)
		}
	}
	if err := c.Send(Message{Kind: Pong, Data: long[:5]}); err != nil || s.frames(t) != `1 "xxxx"` {
		t.Error("a pong that is too large waits:", err)
	}
	s.err = errors.New("no way")
	if err := c.Send(Message{Kind: Ping}); err == nil || err.Error() != "IO error: no way" {
		t.Error(err)
	}
	s.err = nil
	if err := c.Send(Message{Kind: Pong}); err != nil || s.frames(t) != `1 "xxxx", 9 ""` { // The pong has no room beside it.
		t.Error("what was not written comes later:", err, s.frames(t))
	}
	config.MaxWriteBufferSize = 0
	if _, err := NewConn(s, nil, config); err != ErrWriteBufferSizes {
		t.Error(err)
	}
}

func TestSizeOfFrames(t *testing.T) {
	for _, n := range []int{0, 125, 126, 1<<16 - 1, 1 << 16} {
		f := &frame{kind: Binary, payload: make([]byte, n)}
		if got := len(f.appendTo(nil)); got != f.size() {
			t.Errorf("%d: %d bytes, not %d", n, got, f.size())
		}
	}
}

// The server sent a ping followed by a message, and will only read our
// pong after that message has been delivered. A synchronous write on
// the reader blocks both ends, even if the next frame is already here.
func TestAutomaticPongDoesNotBlockRead(t *testing.T) {
	for _, buffered := range []bool{false, true} {
		t.Run(fmt.Sprintf("buffered=%t", buffered), func(t *testing.T) {
			client, peer := net.Pipe()
			defer client.Close()
			defer peer.Close()
			deadline := time.Now().Add(2 * time.Second)
			if err := client.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}
			if err := peer.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}
			config := DefaultConfig()
			config.WriteBufferSize = 0
			if buffered {
				config.WriteBufferSize = 7
			}
			c, err := NewConn(client, []byte("\x89\x01p\x81\x02ok"), config)
			if err != nil {
				t.Fatal(err)
			}
			want := `10 "p"`
			size := 7
			if buffered {
				if err := c.write(Message{Kind: Text, Data: []byte("x")}); err != nil {
					t.Fatal(err)
				}
				size += 7
				want = `1 "x", ` + want
			}
			if m, err := c.Read(); err != nil || m.Kind != Ping || string(m.Data) != "p" {
				t.Fatalf("ping: %v %v", m, err)
			}
			if m, err := c.Read(); err != nil || m.Kind != Text || string(m.Data) != "ok" {
				t.Fatalf("message before peer reads the pong: %v %v", m, err)
			}
			sent := &fakeStream{}
			if _, err := io.CopyN(sent, peer, int64(size)); err != nil {
				t.Fatal(err)
			}
			if got := sent.frames(t); got != want {
				t.Fatalf("wrote %s, want %s", got, want)
			}
		})
	}
}
