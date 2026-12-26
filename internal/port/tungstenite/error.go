// Copyright (c) 2017 Alexey Galakhov, 2016 Jason Housley
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from tungstenite 0.29.0, src/error.rs.

package tungstenite

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/httparse"
)

// The errors without a cause. Pages see the texts of all errors, so they are those of Rust.
var (
	ErrConnectionClosed = errors.New("Connection closed normally")
	ErrAlreadyClosed    = errors.New("Trying to work with closed connection")
	ErrWriteBufferFull  = errors.New("Write buffer is full")
	ErrAttackAttempt    = errors.New("Attack attempt detected")
)

// IOError is Error::Io.
type IOError struct{ Err error }

func (e IOError) Error() string { return "IO error: " + e.Err.Error() }
func (e IOError) Unwrap() error { return e.Err }

// Utf8Error is Error::Utf8.
type Utf8Error string

func (e Utf8Error) Error() string { return "UTF-8 encoding error: " + string(e) }

// HTTPError is Error::Http: the server answered, but not with a change of the protocol.
type HTTPError struct{ Status http.StatusCode }

func (e HTTPError) Error() string { return "HTTP error: " + e.Status.String() }

// HTTPFormatError is Error::HttpFormat.
type HTTPFormatError struct{ Err error }

func (e HTTPFormatError) Error() string { return "HTTP format error: " + e.Err.Error() }
func (e HTTPFormatError) Unwrap() error { return e.Err }

// CapacityError is Error::Capacity.
type CapacityError string

func (e CapacityError) Error() string { return "Space limit exceeded: " + string(e) }

func messageTooLong(size, max uint64) error {
	return CapacityError(fmt.Sprintf("Message too long: %d > %d", size, max))
}

// ProtocolError is Error::Protocol.
type ProtocolError string

func (e ProtocolError) Error() string { return "WebSocket protocol error: " + string(e) }

// The errors of the protocol that have no number in them.
const (
	WrongHTTPVersion             ProtocolError = "HTTP version must be 1.1 or higher"
	MissingConnectionUpgrade     ProtocolError = `No "Connection: upgrade" header`
	MissingUpgradeWebSocket      ProtocolError = `No "Upgrade: websocket" header`
	AcceptKeyMismatch            ProtocolError = `Key mismatch in "Sec-WebSocket-Accept" header`
	SubProtocolNoneRequested     ProtocolError = "SubProtocol error: Server sent a subprotocol but none was requested"
	InvalidSubProtocol           ProtocolError = "SubProtocol error: Server sent an invalid subprotocol"
	NoSubProtocol                ProtocolError = "SubProtocol error: Server sent no subprotocol"
	HandshakeIncomplete          ProtocolError = "Handshake not finished"
	SendAfterClosing             ProtocolError = "Sending after closing is not allowed"
	ReceivedAfterClosing         ProtocolError = "Remote sent after having closed"
	NonZeroReservedBits          ProtocolError = "Reserved bits are non-zero"
	MaskedFrameFromServer        ProtocolError = "Received a masked frame from server"
	FragmentedControlFrame       ProtocolError = "Fragmented control frame"
	ControlFrameTooBig           ProtocolError = "Control frame too big (payload must be 125 bytes or less)"
	UnexpectedContinueFrame      ProtocolError = "Continue frame but nothing to continue"
	ResetWithoutClosingHandshake ProtocolError = "Connection reset without closing handshake"
	InvalidCloseSequence         ProtocolError = "Invalid close sequence"
)

// invalidHeader is ProtocolError::InvalidHeader.
func invalidHeader(name string) error {
	return ProtocolError("Missing, duplicated or incorrect header " + name)
}

// httparseError is From<httparse::Error>.
func httparseError(err error) error {
	if err == httparse.ErrTooManyHeaders {
		return CapacityError("Too many headers")
	}
	return ProtocolError("httparse error: " + err.Error())
}

// URLError is Error::Url.
type URLError string

func (e URLError) Error() string { return "URL error: " + string(e) }

// The errors of an address.
const (
	NoHostName           URLError = "No host name in the URL"
	UnsupportedURLScheme URLError = "URL scheme not supported"
	EmptyHostName        URLError = "URL contains empty host name"
	NoPathOrQuery        URLError = "No path/query in URL"
)

// InvalidDNSName is Error::Tls with TlsError::InvalidDnsName.
var InvalidDNSName = errors.New("TLS error: Invalid DNS name")
