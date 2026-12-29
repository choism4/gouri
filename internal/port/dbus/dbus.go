// Package dbus is a small client of the session bus of Linux, for what plugins of Tauri do with the crate zbus. It
// knows strings, lists and dictionaries of strings, and numbers, not every type of D-Bus.
package dbus

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrNameTaken means that another connection owns the name.
var ErrNameTaken = errors.New("name already taken on the bus")

// Error is an error that the other side answered.
type Error struct{ Name, Message string }

func (e *Error) Error() string { return e.Name + ": " + e.Message }

// Call is a method call that arrived.
type Call struct {
	Path, Interface, Member, Signature string
	Body                               *Reader
	result                             *[]any
}

// Return sets the values of the answer, see Conn.Call.
func (c Call) Return(values ...any) { *c.result = values }

// Signal is a signal that arrived.
type Signal struct {
	Path, Interface, Member, Signature string
	Body                               *Reader
}

// Conn is a connection to the bus.
type Conn struct {
	c       net.Conn
	r       *bufio.Reader
	mu      sync.Mutex // guards what follows, and writing
	serial  uint32
	waiting map[uint32]chan *message
	err     error
	handler func(Call) error
	calls   chan *message
	done    chan struct{}

	subscribed bool
	signals    []*message    // nobody has seen them yet
	arrived    chan struct{} // has room for one
}

// setupTimeout is for the greeting, so that a bus that does not answer cannot keep an application from starting.
const setupTimeout = 10 * time.Second

// Session connects to the bus of the session. handler, which can be nil, answers the calls of others one after the
// other, also while a call of this side waits. An error of type *Error goes back as it is.
func Session(handler func(Call) error) (*Conn, error) {
	var last error
	for _, address := range strings.Split(sessionAddress(), ";") {
		network, name, err := parseAddress(address)
		if err != nil {
			last = err
			continue
		}
		c, err := net.DialTimeout(network, name, setupTimeout)
		if err != nil {
			last = err
			continue
		}
		conn, err := newConn(c, handler)
		if err != nil {
			_ = c.Close()
			last = err
			continue
		}
		return conn, nil
	}
	return nil, last
}

func sessionAddress() string {
	if a := os.Getenv("DBUS_SESSION_BUS_ADDRESS"); a != "" {
		return a
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = "/run/user/" + strconv.Itoa(os.Getuid())
	}
	return "unix:path=" + dir + "/bus"
}

func parseAddress(address string) (network, name string, err error) {
	kind, list, ok := strings.Cut(address, ":")
	if !ok {
		return "", "", fmt.Errorf("invalid D-Bus address %q", address)
	}
	keys := map[string]string{}
	for _, pair := range strings.Split(list, ",") {
		key, value, _ := strings.Cut(pair, "=")
		if value, err = url.PathUnescape(value); err != nil {
			return "", "", fmt.Errorf("invalid D-Bus address %q", address)
		}
		keys[key] = value
	}
	switch {
	case kind == "unix" && keys["path"] != "":
		return "unix", keys["path"], nil
	case kind == "unix" && keys["abstract"] != "":
		return "unix", "@" + keys["abstract"], nil
	case kind == "tcp" && keys["port"] != "":
		return "tcp", net.JoinHostPort(keys["host"], keys["port"]), nil
	}
	return "", "", fmt.Errorf("unsupported D-Bus address %q", address)
}

func newConn(c net.Conn, handler func(Call) error) (*Conn, error) {
	d := &Conn{c: c, r: bufio.NewReader(c), waiting: map[uint32]chan *message{}, handler: handler,
		calls: make(chan *message, 64), done: make(chan struct{}), arrived: make(chan struct{}, 1)}
	_ = c.SetDeadline(time.Now().Add(setupTimeout))
	if _, err := io.WriteString(c, "\x00AUTH EXTERNAL "+hex.EncodeToString([]byte(strconv.Itoa(os.Getuid())))+"\r\n"); err != nil {
		return nil, err
	}
	line, err := d.r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(line, "OK ") {
		return nil, fmt.Errorf("the D-Bus server refused the user: %s", strings.TrimSpace(line))
	}
	if _, err := io.WriteString(c, "BEGIN\r\n"); err != nil {
		return nil, err
	}
	go d.read()
	go d.serve()
	if _, err := d.bus("Hello", "", nil); err != nil {
		_ = d.Close()
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	return d, nil
}

// Close ends the connection. The bus releases its names.
func (d *Conn) Close() error {
	d.fail(net.ErrClosed)
	return d.c.Close()
}

func (d *Conn) fail(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return
	}
	d.err = err
	for _, w := range d.waiting {
		close(w)
	}
	d.waiting = nil
	close(d.done)
}

func (d *Conn) send(m *message, answer chan *message) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return d.err
	}
	d.serial++
	m.serial = d.serial
	data, err := m.encode()
	if err != nil {
		return err
	}
	if answer != nil {
		d.waiting[m.serial] = answer
	}
	_, err = d.c.Write(data)
	return err
}

// Call calls a method and waits for its answer. args are strings, lists of strings, uint32, int32, Strings and Empty.
func (d *Conn) Call(destination, path, iface, member string, args ...any) (*Reader, error) {
	w := &writer{}
	signature, err := w.values(args)
	if err != nil {
		return nil, err
	}
	return d.call(&message{kind: methodCall, destination: destination, path: path, iface: iface, member: member,
		signature: signature, body: w.b})
}

// Emit sends a signal to all who subscribed to it.
func (d *Conn) Emit(path, iface, member string, args ...any) error {
	w := &writer{}
	signature, err := w.values(args)
	if err != nil {
		return err
	}
	return d.send(&message{kind: signalSent, path: path, iface: iface, member: member, signature: signature, body: w.b}, nil)
}

// Subscribe calls handler with the signals of this object and interface, one after the other, until the connection ends.
// Call it once. The handler may call methods. No signal sent after Subscribe returned is missed.
func (d *Conn) Subscribe(path, iface string, handler func(Signal)) error {
	if err := errors.Join(CheckPath(path), CheckName(iface)); err != nil {
		return err
	}
	d.mu.Lock()
	d.subscribed = true
	d.mu.Unlock()
	if _, err := d.Call(busName, busPath, busName, "AddMatch", "type='signal',path='"+path+"',interface='"+iface+"'"); err != nil {
		return err
	}
	go func() {
		for {
			select {
			case <-d.done:
				return
			case <-d.arrived:
			}
			d.mu.Lock()
			signals := d.signals
			d.signals = nil
			d.mu.Unlock()
			for _, m := range signals {
				if m.path == path && m.iface == iface { // The bus sends some to a connection that did not ask, such as NameAcquired.
					handler(Signal{Path: m.path, Interface: m.iface, Member: m.member, Signature: m.signature, Body: &Reader{b: m.body, order: m.order}})
				}
			}
		}
	}()
	return nil
}

func (d *Conn) call(m *message) (*Reader, error) {
	answer := make(chan *message, 1)
	if err := d.send(m, answer); err != nil {
		return nil, err
	}
	a, ok := <-answer
	if !ok {
		d.mu.Lock()
		defer d.mu.Unlock()
		return nil, d.err
	}
	r := &Reader{b: a.body, order: a.order}
	if a.kind == methodError {
		e := &Error{Name: a.errorName}
		if strings.HasPrefix(a.signature, "s") {
			e.Message = r.String()
		}
		return nil, e
	}
	return r, nil
}

const (
	busName = "org.freedesktop.DBus"
	busPath = "/org/freedesktop/DBus"
)

func (d *Conn) bus(member, signature string, body []byte) (*Reader, error) {
	return d.call(&message{kind: methodCall, destination: busName, path: busPath, iface: busName, member: member,
		signature: signature, body: body})
}

// NameFlags are the flags of org.freedesktop.DBus.RequestName.
type NameFlags uint32

const (
	AllowReplacement NameFlags = 1
	ReplaceExisting  NameFlags = 2
	DoNotQueue       NameFlags = 4
)

// RequestName takes a name that nobody else has, or returns ErrNameTaken.
func (d *Conn) RequestName(name string) error {
	return d.RequestNameWithFlags(name, DoNotQueue)
}

// RequestNameWithFlags reports ErrNameTaken unless the name is ours.
func (d *Conn) RequestNameWithFlags(name string, flags NameFlags) error {
	const primaryOwner, alreadyOwner = 1, 4
	r, err := d.Call(busName, busPath, busName, "RequestName", name, uint32(flags))
	if err != nil {
		return err
	}
	if got := r.Uint32(); r.err != nil {
		return r.err
	} else if got != primaryOwner && got != alreadyOwner {
		return ErrNameTaken
	}
	return nil
}

func (d *Conn) read() {
	for {
		m, err := readMessage(d.r)
		if err != nil {
			d.fail(err)
			_ = d.c.Close()
			return
		}
		switch m.kind {
		case methodCall:
			select {
			case d.calls <- m:
			case <-d.done:
				return
			}
		case methodReturn, methodError:
			d.mu.Lock()
			answer := d.waiting[m.replyTo]
			delete(d.waiting, m.replyTo)
			d.mu.Unlock()
			if answer != nil {
				answer <- m
			}
		case signalSent:
			d.mu.Lock()
			if d.subscribed {
				d.signals = append(d.signals, m)
			}
			d.mu.Unlock()
			select {
			case d.arrived <- struct{}{}:
			default:
			}
		}
	}
}

func (d *Conn) serve() {
	for {
		select {
		case <-d.done:
			return
		case m := <-d.calls:
			err := error(&Error{Name: busName + ".Error.UnknownMethod", Message: "Unknown method '" + m.member + "'"})
			var result []any
			switch {
			case m.iface == busName+".Peer" && m.member == "Ping":
				err = nil
			case d.handler != nil:
				err = d.handler(Call{Path: m.path, Interface: m.iface, Member: m.member, Signature: m.signature,
					Body: &Reader{b: m.body, order: m.order}, result: &result})
			}
			if m.flags&noReplyExpected != 0 {
				continue
			}
			answer := &message{kind: methodReturn, destination: m.sender, replyTo: m.serial}
			if err == nil {
				w := &writer{}
				answer.signature, err = w.values(result)
				answer.body = w.b
			}
			if err != nil {
				e := new(Error)
				if !errors.As(err, &e) {
					e = &Error{Name: busName + ".Error.Failed", Message: err.Error()}
				}
				w := &writer{}
				w.string(e.Message)
				answer.kind, answer.errorName, answer.signature, answer.body = methodError, e.Name, "s", w.b
			}
			_ = d.send(answer, nil)
		}
	}
}

// UnknownMethod is the answer to a call that nothing handles.
func (c Call) UnknownMethod() error {
	return &Error{Name: busName + ".Error.UnknownMethod", Message: "Unknown method '" + c.Member + "'"}
}

// CheckName returns an error if name cannot be a well-known name of the bus.
func CheckName(name string) error {
	elements := strings.Split(name, ".")
	valid := len(name) <= 255 && len(elements) > 1
	for _, e := range elements {
		valid = valid && e != "" && (e[0] < '0' || e[0] > '9') && only(e, "_-")
	}
	if !valid {
		return fmt.Errorf("Invalid well-known bus name: %q", name) //nolint:staticcheck // the words of zbus
	}
	return nil
}

// CheckPath returns an error if path cannot be the path of an object.
func CheckPath(path string) error {
	valid := strings.HasPrefix(path, "/")
	if valid && path != "/" {
		for _, e := range strings.Split(path[1:], "/") {
			valid = valid && e != "" && only(e, "_")
		}
	}
	if !valid {
		return fmt.Errorf("Invalid object path: %q", path) //nolint:staticcheck // the words of zbus
	}
	return nil
}

func only(s, more string) bool {
	for _, c := range []byte(s) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(more, c) >= 0) {
			return false
		}
	}
	return true
}
