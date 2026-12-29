// Copyright (c) 2017 Alexey Galakhov, 2016 Jason Housley
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from tungstenite 0.29.0, src/protocol, and tokio-tungstenite 0.29.0, src/lib.rs.

// Package tungstenite translates the client of tungstenite 0.29.0 and tokio-tungstenite 0.29.0.
package tungstenite

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sync"

	"github.com/choism4/gouri/internal/port/rustio"
)

// Kind is what a message is. Its value is the opcode.
type Kind byte

// The kinds of messages.
const (
	Text   Kind = 1
	Binary Kind = 2
	Close  Kind = 8
	Ping   Kind = 9
	Pong   Kind = 10
)

const (
	continuation Kind = 0
	maxHeader         = 14
)

// CloseFrame says why a connection ends.
type CloseFrame struct {
	Code   uint16
	Reason string
}

// Message is one message.
type Message struct {
	Kind  Kind
	Data  []byte      // of all but Close
	Close *CloseFrame // of Close, may be nil
}

// Config is WebSocketConfig, without accept_unmasked_frames, which only a server uses.
type Config struct {
	ReadBufferSize     uint64
	WriteBufferSize    uint64
	MaxWriteBufferSize uint64
	MaxMessageSize     uint64
	MaxFrameSize       uint64
}

// DefaultConfig is WebSocketConfig::default.
func DefaultConfig() Config {
	return Config{ReadBufferSize: 128 << 10, WriteBufferSize: 128 << 10, MaxWriteBufferSize: math.MaxUint64, MaxMessageSize: 64 << 20, MaxFrameSize: 16 << 20}
}

// ErrWriteBufferSizes is what assert_valid says. Rust panics, and the page never gets an answer.
var ErrWriteBufferSizes = fmt.Errorf("WebSocketConfig::max_write_buffer_size must be greater than write_buffer_size, see WebSocketConfig docs`")

type state byte

const (
	active            state = iota
	closedByUs              // We initiated a close handshake.
	closedByPeer            // The peer initiated a close handshake.
	closeAcknowledged       // The peer replied to our close handshake.
	terminated              // The connection does not exist anymore.
)

func (s state) canRead() bool { return s <= closedByUs }

// Conn is a WebSocketStream of a client. One goroutine may read while others send.
type Conn struct {
	stream io.ReadWriter
	in     frameReader
	config Config
	// Only Read uses incomplete.
	incomplete *incompleteMessage

	mu         sync.Mutex
	state      state
	additional *frame // a pong or a close that goes out with the next write
	out        []byte
	writing    bool // Somebody writes to stream, without mu.
	written    *sync.Cond
}

// NewConn makes a connection of a stream after the handshake. The stream has already given part.
func NewConn(stream io.ReadWriter, part []byte, config Config) (*Conn, error) {
	if config.MaxWriteBufferSize <= config.WriteBufferSize {
		return nil, ErrWriteBufferSizes
	}
	c := &Conn{stream: stream, config: config, in: frameReader{buffer: part, most: int(min(max(config.ReadBufferSize, maxHeader), 1<<20))}}
	c.written = sync.NewCond(&c.mu)
	return c, nil
}

// Read returns the next message. It answers a ping and a close itself, with the next call. After an error, or
// ErrConnectionClosed for the ordinary end, there is nothing more to read. If nothing can be sent either, it closes the
// stream.
func (c *Conn) Read() (Message, error) {
	for {
		err := c.answer()
		var m *Message
		if err == nil {
			m, err = c.readMessageFrame()
		}
		if err != nil {
			c.mu.Lock()
			defer c.mu.Unlock()
			if stream, ok := c.stream.(io.Closer); ok && c.state != active {
				_ = stream.Close()
			}
			return Message{}, err
		}
		if m != nil {
			return *m, nil
		}
	}
}

// answer sends what Read has to answer.
func (c *Conn) answer() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == terminated {
		return ErrAlreadyClosed
	}
	if c.additional == nil {
		return nil
	}
	if !c.state.canRead() {
		return c.flush()
	}
	// The other side may only take the pong after we have read more.
	// Do not use bufferFrame here. Its automatic flush would wait on
	// the reader's goroutine when the write threshold is reached.
	if c.queueFrame(c.additional) {
		c.additional = nil
	}
	if c.writing || len(c.out) == 0 {
		return nil // An active writer drains the queue before returning.
	}
	go func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		_ = c.writeOut() // The bytes stay for the next write, which will fail too.
	}()
	return nil
}

// Send writes a message and waits until it is on its way.
func (c *Conn) Send(m Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.write(m); err != nil {
		return err
	}
	return c.flush()
}

func (c *Conn) write(m Message) error {
	switch c.state {
	case active:
	case terminated:
		return ErrAlreadyClosed
	default:
		return SendAfterClosing
	}
	switch m.Kind {
	case Pong:
		c.setAdditional(&frame{kind: Pong, payload: m.Data})
		return c.bufferAdditional()
	case Close:
		c.state = closedByUs
		if err := c.bufferFrame(closeFrame(m.Close)); err != nil {
			return err
		}
	default:
		if err := c.bufferFrame(&frame{kind: m.Kind, payload: m.Data}); err != nil {
			return err
		}
	}
	return c.bufferAdditional()
}

func (c *Conn) flush() error {
	if err := c.bufferAdditional(); err != nil {
		return err
	}
	return c.writeOut()
}

func (c *Conn) bufferAdditional() error {
	f := c.additional
	if f == nil {
		return nil
	}
	c.additional = nil
	err := c.bufferFrame(f)
	if err == ErrWriteBufferFull {
		c.setAdditional(f)
		return nil
	}
	return err
}

// setAdditional replaces a pong, but not a close.
func (c *Conn) setAdditional(f *frame) {
	if c.additional == nil || c.additional.kind == Pong {
		c.additional = f
	}
}

// queueFrame appends without waiting for the network. A full queue
// leaves an automatic reply pending for the next write.
func (c *Conn) queueFrame(f *frame) bool {
	if uint64(f.size()+len(c.out)) > c.config.MaxWriteBufferSize {
		return false
	}
	c.out = f.appendTo(c.out)
	return true
}

func (c *Conn) bufferFrame(f *frame) error {
	if !c.queueFrame(f) {
		return ErrWriteBufferFull
	}
	if uint64(len(c.out)) > c.config.WriteBufferSize {
		return c.checkReset(c.writeOut())
	}
	return nil
}

// writeOut writes all that is buffered. It lets go of mu while it waits for the network.
func (c *Conn) writeOut() error {
	for {
		for c.writing {
			c.written.Wait()
		}
		if len(c.out) == 0 {
			return nil
		}
		out := c.out
		c.out, c.writing = nil, true
		c.mu.Unlock()
		n, err := c.stream.Write(out)
		c.mu.Lock()
		c.writing = false
		c.written.Broadcast()
		if err != nil {
			c.out = append(out[n:], c.out...)
			return ioError(err)
		}
	}
}

// checkReset is check_connection_reset: a reset after a close is an ordinary end.
func (c *Conn) checkReset(err error) error {
	if !c.state.canRead() && rustio.IsReset(err) {
		return ErrConnectionClosed
	}
	return err
}

// readMessageFrame returns nil if the frame does not end a message.
func (c *Conn) readMessageFrame() (*Message, error) {
	f, err := c.in.next(c.stream, c.config.MaxFrameSize)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		return nil, c.checkReset(err)
	}
	if f == nil { // The other side has closed the connection.
		before := c.state
		c.state = terminated
		if before == closedByPeer || before == closeAcknowledged {
			return nil, ErrConnectionClosed
		}
		return nil, ResetWithoutClosingHandshake
	}
	switch {
	case !c.state.canRead():
		return nil, ReceivedAfterClosing
	case f.reserved:
		return nil, NonZeroReservedBits
	case f.masked:
		return nil, MaskedFrameFromServer
	case f.kind < Close:
		return c.data(f)
	case f.more:
		return nil, FragmentedControlFrame
	case len(f.payload) > 125:
		return nil, ControlFrameTooBig
	case f.kind == Close:
		return c.doClose(f.payload)
	case f.kind == Ping && c.state == active:
		c.setAdditional(&frame{kind: Pong, payload: f.payload})
	}
	return &Message{Kind: f.kind, Data: f.payload}, nil
}

func (c *Conn) data(f *frame) (*Message, error) {
	if f.kind == continuation {
		if c.incomplete == nil {
			return nil, UnexpectedContinueFrame
		}
		if err := c.incomplete.extend(f.payload, c.config.MaxMessageSize); err != nil || f.more {
			return nil, err
		}
		m, err := c.incomplete.complete()
		c.incomplete = nil
		return &m, err // Read does not look at m if there is an error.
	}
	if c.incomplete != nil {
		return nil, ProtocolError("While waiting for more fragments received: " + map[Kind]string{Text: "TEXT", Binary: "BINARY"}[f.kind])
	}
	if f.more {
		c.incomplete = &incompleteMessage{kind: f.kind}
		return nil, c.incomplete.extend(f.payload, c.config.MaxMessageSize)
	}
	if size := uint64(len(f.payload)); size > c.config.MaxMessageSize {
		return nil, messageTooLong(size, c.config.MaxMessageSize)
	}
	if f.kind == Text {
		if err := checkText(f.payload); err != nil {
			return nil, err
		}
	}
	return &Message{Kind: f.kind, Data: f.payload}, nil
}

func (c *Conn) doClose(payload []byte) (*Message, error) {
	var why *CloseFrame
	switch len(payload) {
	case 0:
	case 1:
		return nil, InvalidCloseSequence
	default:
		if err := checkText(payload[2:]); err != nil {
			return nil, err
		}
		why = &CloseFrame{binary.BigEndian.Uint16(payload), string(payload[2:])}
	}
	if c.state == closedByUs {
		c.state = closeAcknowledged
		return &Message{Kind: Close, Close: why}, nil
	}
	c.state = closedByPeer
	if why != nil && !allowed(why.Code) {
		why = &CloseFrame{1002, "Protocol violation"}
	}
	c.setAdditional(closeFrame(why))
	return &Message{Kind: Close, Close: why}, nil
}

// allowed is CloseCode::is_allowed.
func allowed(code uint16) bool {
	return 1000 <= code && code <= 1003 || 1007 <= code && code <= 1013 || 3000 <= code && code <= 4999
}

type frame struct {
	kind     Kind
	more     bool // The message goes on in the next frame.
	reserved bool
	masked   bool
	payload  []byte
}

func closeFrame(why *CloseFrame) *frame {
	f := &frame{kind: Close}
	if why != nil {
		f.payload = append(binary.BigEndian.AppendUint16(nil, why.Code), why.Reason...)
	}
	return f
}

// size is the size with a mask, which each frame of a client has.
func (f *frame) size() int {
	size := 2 + 4 + len(f.payload)
	switch {
	case len(f.payload) >= 1<<16:
		return size + 8
	case len(f.payload) >= 126:
		return size + 2
	}
	return size
}

func (f *frame) appendTo(out []byte) []byte {
	out = append(out, 0x80|byte(f.kind))
	switch n := len(f.payload); {
	case n < 126:
		out = append(out, 0x80|byte(n))
	case n < 1<<16:
		out = binary.BigEndian.AppendUint16(append(out, 0x80|126), uint16(n))
	default:
		out = binary.BigEndian.AppendUint64(append(out, 0x80|127), uint64(n))
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	out = append(out, mask[:]...)
	start := len(out)
	out = append(out, f.payload...)
	for i := range out[start:] {
		out[start+i] ^= mask[i%4]
	}
	return out
}

// frameReader is the reading part of FrameCodec.
type frameReader struct {
	buffer []byte
	most   int // bytes of one read
}

// next returns nil if the stream ends before the frame does.
func (r *frameReader) next(stream io.Reader, limit uint64) (*frame, error) {
	for {
		f, start, size, err := parseHeader(r.buffer)
		if err != nil {
			return nil, err
		}
		if f != nil {
			if size > limit {
				return nil, messageTooLong(size, limit)
			}
			if have := uint64(len(r.buffer) - start); size <= have {
				end := start + int(size)
				f.payload = r.buffer[start:end:end]
				r.buffer = r.buffer[end:]
				return f, nil
			}
		}
		if len(r.buffer) == cap(r.buffer) {
			r.buffer = append(make([]byte, 0, max(2*len(r.buffer), r.most)), r.buffer...)
		}
		n, err := stream.Read(r.buffer[len(r.buffer):min(cap(r.buffer), len(r.buffer)+r.most)])
		r.buffer = r.buffer[:len(r.buffer)+n]
		if n == 0 && err == io.EOF {
			return nil, nil
		}
		if n == 0 && err != nil {
			return nil, ioError(err)
		}
	}
}

// parseHeader returns nil if b does not have all of the header.
func parseHeader(b []byte) (f *frame, start int, size uint64, err error) {
	if len(b) < 2 {
		return nil, 0, 0, nil
	}
	f = &frame{kind: Kind(b[0] & 0xf), more: b[0]&0x80 == 0, reserved: b[0]&0x70 != 0, masked: b[1]&0x80 != 0}
	start, size = 2, uint64(b[1]&0x7f)
	extra := map[uint64]int{126: 2, 127: 8}[size]
	if len(b) < start+extra {
		return nil, 0, 0, nil
	}
	if extra > 0 {
		size = 0
		for _, c := range b[start : start+extra] {
			size = size<<8 | uint64(c)
		}
		start += extra
	}
	if f.masked {
		if start += 4; len(b) < start {
			return nil, 0, 0, nil
		}
	}
	if f.kind > Pong || f.kind > Binary && f.kind < Close {
		return nil, 0, 0, ProtocolError(fmt.Sprintf("Encountered invalid opcode: %d", f.kind))
	}
	return f, start, size, nil
}
