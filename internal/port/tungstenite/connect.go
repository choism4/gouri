// Copyright (c) 2017 Alexey Galakhov, 2016 Jason Housley, 2017 Daniel Abramov
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from tungstenite 0.29.0, src/client.rs and src/handshake, and tokio-tungstenite 0.29.0, src/connect.rs and
// src/tls.rs.

package tungstenite

import (
	"context"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6455 wants it.
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/httparse"
	"github.com/choism4/gouri/internal/port/rustio"
)

// Request is a request for a connection. Its headers may be changed.
type Request struct {
	URI    http.URI
	Header *http.HeaderMap
}

const keyHeader = "Sec-WebSocket-Key"

// requiredHeaders are written first and with these capitals, because some servers want them so.
var requiredHeaders = []string{"Host", "Connection", "Upgrade", "Sec-WebSocket-Version", keyHeader}

// NewRequest is IntoClientRequest.
func NewRequest(address string) (*Request, error) {
	uri, err := http.ParseURI(address)
	if err != nil {
		return nil, HTTPFormatError{err}
	}
	authority, ok := uri.Authority()
	if !ok {
		return nil, NoHostName
	}
	host := authority.String()
	host = host[strings.IndexByte(host, '@')+1:]
	if host == "" {
		return nil, EmptyHostName
	}
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	r := &Request{URI: uri, Header: http.NewHeaderMap()}
	for i, value := range []string{host, "Upgrade", "websocket", "13", base64.StdEncoding.EncodeToString(key)} {
		content, err := http.ParseHeaderValue(value)
		if err != nil {
			return nil, HTTPFormatError{err}
		}
		r.Header.Insert(http.MustParseHeaderName(requiredHeaders[i]), content)
	}
	return r, nil
}

// Connect is connect_async_tls_with_config. Without a configuration of TLS the certificates are checked with those of
// the system.
func Connect(ctx context.Context, r *Request, config Config, security *tls.Config) (*Conn, error) {
	name, ok := r.URI.Host()
	if !ok {
		return nil, NoHostName
	}
	name = strings.TrimSuffix(strings.TrimPrefix(name, "["), "]")
	scheme, _ := r.URI.SchemeStr()
	port, ok := r.URI.PortUint16()
	switch {
	case ok:
	case scheme == "wss":
		port = 443
	case scheme == "ws":
		port = 80
	default:
		return nil, UnsupportedURLScheme
	}
	// As tokio, it tries one address after the other.
	dialer := net.Dialer{FallbackDelay: -1, KeepAlive: -1}
	stream, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(name, strconv.Itoa(int(port))))
	if err != nil {
		return nil, ioError(err)
	}
	c, err := handshake(ctx, stream, name, scheme, r, config, security)
	if err != nil {
		_ = stream.Close()
		return nil, err
	}
	return c, nil
}

func handshake(ctx context.Context, stream net.Conn, name, scheme string, r *Request, config Config, security *tls.Config) (*Conn, error) {
	switch scheme {
	case "ws":
	case "wss":
		if !validServerName(name) {
			return nil, InvalidDNSName
		}
		if security = security.Clone(); security == nil {
			security = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		if security.ServerName == "" {
			security.ServerName = name
		}
		raw := &rawConn{Conn: stream}
		secure := tls.Client(raw, security)
		if err := secure.HandshakeContext(ctx); err != nil {
			return nil, IOError{tlsError(err, security.Time)}
		}
		stream = secureConn{secure, raw}
	default:
		return nil, UnsupportedURLScheme
	}
	return Handshake(stream, r, config)
}

// rawConn notices when the other side closes the connection below TLS.
type rawConn struct {
	net.Conn
	ended bool
}

func (c *rawConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.ended = c.ended || err == io.EOF
	return n, err
}

// secureConn tells an end without close_notify, which rustls does not take for an ordinary one as package tls does.
type secureConn struct {
	*tls.Conn
	raw *rawConn
}

func (c secureConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if err == io.EOF && c.raw.ended {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// Handshake asks for the connection on a stream and checks the answer.
func Handshake(stream io.ReadWriter, r *Request, config Config) (*Conn, error) {
	var protocols []string
	if value, ok := r.Header.GetStr("Sec-WebSocket-Protocol"); ok {
		list, err := value.ToStr()
		if err != nil {
			return nil, Utf8Error(err.Error())
		}
		for protocol := range strings.SplitSeq(list, ",") {
			protocols = append(protocols, strings.TrimSpace(protocol))
		}
	}
	request, key, err := generateRequest(r)
	if err != nil {
		return nil, err
	}
	if _, err := stream.Write(request); err != nil {
		return nil, ioError(err)
	}
	response, rest, err := readResponse(stream)
	if err != nil {
		return nil, err
	}
	if err := verify(response, acceptKey(key), protocols); err != nil {
		return nil, err
	}
	return NewConn(stream, rest, config)
}

func generateRequest(r *Request) (request []byte, key string, err error) {
	path, ok := r.URI.PathAndQuery()
	if !ok {
		return nil, "", NoPathOrQuery
	}
	request = append(request, "GET "+path.AsStr()+" HTTP/1.1\r\n"...)
	header := r.Header.Clone()
	value, ok := header.GetStr(keyHeader)
	if !ok {
		return nil, "", invalidHeader(strings.ToLower(keyHeader))
	}
	if key, err = value.ToStr(); err != nil {
		return nil, "", Utf8Error(err.Error())
	}
	for _, name := range requiredHeaders {
		value, ok := header.RemoveStr(name)
		if !ok {
			return nil, "", invalidHeader(strings.ToLower(name))
		}
		text, err := value.ToStr()
		if err != nil {
			return nil, "", Utf8Error(fmt.Sprintf("%v for header name '%s' with value: %s", err, name, debug(value)))
		}
		request = append(request, name+": "+text+"\r\n"...)
	}
	for _, h := range header.Iter() {
		name := h.Name.String()
		switch name {
		case "sec-websocket-protocol":
			name = "Sec-WebSocket-Protocol"
		case "origin":
			name = "Origin"
		}
		request = append(append(append(request, name+": "...), h.Value.Bytes()...), "\r\n"...)
	}
	return append(request, "\r\n"...), key, nil
}

// debug is fmt::Debug of a HeaderValue.
func debug(v http.HeaderValue) string {
	out := []byte{'"'}
	for _, b := range v.Bytes() {
		switch {
		case b == '"':
			out = append(out, `\"`...)
		case b >= ' ' && b < 0x7f || b == '\t':
			out = append(out, b)
		default:
			out = fmt.Appendf(out, `\x%x`, b)
		}
	}
	return string(append(out, '"'))
}

func acceptKey(key string) string {
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")) //nolint:gosec // RFC 6455 wants it.
	return base64.StdEncoding.EncodeToString(sum[:])
}

type response struct {
	status http.StatusCode
	header *http.HeaderMap
}

// readResponse is HandshakeMachine. AttackCheck limits how many reads there are and how small they may be.
func readResponse(stream io.Reader) (*response, []byte, error) {
	const (
		maxBytes, maxPackets       = 65536, 512
		minPacketSize, checkedFrom = 128, 64
		chunk, maxHeaders          = 4096, 124
	)
	var buffer []byte
	for packets := 1; ; packets++ {
		read := make([]byte, chunk)
		n, err := stream.Read(read)
		if n == 0 && err == io.EOF {
			return nil, nil, HandshakeIncomplete
		}
		if n == 0 && err != nil {
			return nil, nil, ioError(err)
		}
		buffer = append(buffer, read[:n]...)
		if len(buffer) > maxBytes || packets > maxPackets || packets > checkedFrom && packets*minPacketSize > len(buffer) {
			return nil, nil, ErrAttackAttempt
		}
		raw, size, err := httparse.ParseResponse(buffer, maxHeaders)
		if err != nil {
			return nil, nil, httparseError(err)
		}
		if size == 0 {
			continue
		}
		if raw.Minor < 1 {
			return nil, nil, WrongHTTPVersion
		}
		r := &response{header: http.NewHeaderMap()}
		for _, h := range raw.Headers {
			name, err := http.ParseHeaderName(h.Name)
			if err != nil {
				return nil, nil, HTTPFormatError{err}
			}
			value, err := http.ParseHeaderValueBytes(h.Value)
			if err != nil {
				return nil, nil, HTTPFormatError{err}
			}
			r.header.Append(name, value)
		}
		if r.status, err = http.StatusCodeFromUint16(raw.Code); err != nil {
			return nil, nil, HTTPFormatError{err}
		}
		return r, buffer[size:], nil
	}
}

// verify is VerifyData::verify_response.
func verify(r *response, key string, protocols []string) error {
	if r.status != http.StatusSwitchingProtocols {
		return HTTPError{r.status}
	}
	is := func(name, want string) bool {
		value, _ := r.header.GetStr(name)
		text, err := value.ToStr()
		return err == nil && equalASCII(text, want)
	}
	if !is("Upgrade", "websocket") {
		return MissingUpgradeWebSocket
	}
	if !is("Connection", "Upgrade") {
		return MissingConnectionUpgrade
	}
	if value, ok := r.header.GetStr("Sec-WebSocket-Accept"); !ok || string(value.Bytes()) != key {
		return AcceptKeyMismatch
	}
	value, ok := r.header.GetStr("Sec-WebSocket-Protocol")
	switch {
	case !ok && protocols != nil:
		return NoSubProtocol
	case ok && protocols == nil:
		return SubProtocolNoneRequested
	case !ok:
		return nil
	}
	chosen, err := value.ToStr()
	if err != nil {
		return Utf8Error(err.Error())
	}
	for _, protocol := range protocols {
		if protocol == chosen {
			return nil
		}
	}
	return InvalidSubProtocol
}

// equalASCII is eq_ignore_ascii_case. strings.EqualFold also takes the Kelvin sign for a k.
func equalASCII(a, b string) bool { return len(a) == len(b) && strings.EqualFold(a, b) }

// validServerName says whether ServerName::try_from of rustls-pki-types 1.16.0 takes the name.
func validServerName(name string) bool {
	if ip, err := netip.ParseAddr(name); err == nil {
		return ip.Zone() == ""
	}
	if len(name) > 253 {
		return false
	}
	labels := strings.Split(strings.TrimSuffix(name, "."), ".")
	for i, label := range labels {
		numeric := true
		for _, b := range []byte(label) {
			digit := '0' <= b && b <= '9'
			if !digit && b != '_' && b != '-' && (b|0x20 < 'a' || b|0x20 > 'z') {
				return false
			}
			numeric = numeric && digit
		}
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' || numeric && i == len(labels)-1 {
			return false
		}
	}
	return true
}

// ioError is From<io::Error>.
func ioError(err error) error {
	if errors.Is(err, io.ErrUnexpectedEOF) { // package tls says so
		return IOError{errors.New("peer closed connection without sending TLS close_notify: https://docs.rs/rustls/latest/rustls/manual/_03_howto/index.html#unexpected-eof")}
	}
	return IOError{rustio.Error(err)}
}

// tlsError gives the common errors of a handshake the texts of rustls. The others keep that of package tls.
func tlsError(err error, clock func() time.Time) error {
	certificate := func(format string, args ...any) error {
		return fmt.Errorf("invalid peer certificate: "+format, args...)
	}
	var (
		record  tls.RecordHeaderError
		unknown x509.UnknownAuthorityError
		invalid x509.CertificateInvalidError
		host    x509.HostnameError
	)
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return errors.New("tls handshake eof")
	case errors.As(err, &record):
		return errors.New("received corrupt message of type InvalidContentType")
	case errors.As(err, &unknown):
		return certificate("UnknownIssuer")
	case errors.As(err, &host):
		names := make([]string, len(host.Certificate.DNSNames))
		for i, name := range host.Certificate.DNSNames {
			names[i] = fmt.Sprintf("DnsName(%q)", name)
		}
		valid := "is not valid for any names (according to its subjectAltName extension)"
		if n := len(names); n > 0 {
			valid = "is only valid for " + names[n-1]
			if n > 1 {
				valid = "is only valid for " + strings.Join(names[:n-1], ", ") + " or " + names[n-1]
			}
		}
		return certificate("certificate not valid for name %q; certificate %s", host.Host, valid)
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		if clock == nil {
			clock = time.Now
		}
		now := clock().Unix()
		if start := invalid.Cert.NotBefore.Unix(); now < start {
			return certificate("certificate not valid yet: verification time %d (UNIX), but certificate is not valid before %d (%d seconds in future)", now, start, start-now)
		}
		end := invalid.Cert.NotAfter.Unix()
		return certificate("certificate expired: verification time %d (UNIX), but certificate is not valid after %d (%d seconds ago)", now, end, now-end)
	}
	return rustio.Error(err)
}
