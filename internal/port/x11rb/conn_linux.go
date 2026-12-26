//go:build linux && !android

// Package x11rb does what the ports use of the crate x11rb: a connection to the X server that speaks the X protocol itself,
// without libX11, and that goroutines can share.
package x11rb

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var le = binary.LittleEndian

// The numbers of the requests and events in the X protocol.
const (
	CreateWindow       = 1
	DestroyWindow      = 4
	InternAtom         = 16
	ChangeProperty     = 18
	DeleteProperty     = 19
	GetProperty        = 20
	SetSelectionOwner  = 22
	GetSelectionOwner  = 23
	ConvertSelection   = 24
	SendEvent          = 25
	GrabKey            = 33
	UngrabKey          = 34
	GetInputFocus      = 43
	QueryExtension     = 98
	GetKeyboardMapping = 101

	DestroyNotify    = 17
	PropertyNotify   = 28
	SelectionClear   = 29
	SelectionRequest = 30
	SelectionNotify  = 31
	GenericEvent     = 35
)

// Event is one event as it comes from the server.
type Event [32]byte

func (e *Event) Kind() byte       { return e[0] & 0x7f } // The highest bit says that a program has sent it.
func (e *Event) U32(i int) uint32 { return le.Uint32(e[i:]) }

type Conn struct {
	c                      net.Conn
	Root                   uint32 // of the screen that $DISPLAY names
	MinKeycode, MaxKeycode byte
	ids, mask              uint32
	maxRequest             atomic.Int64 // in units of four bytes

	write   sync.Mutex // the order of the requests is the order of their numbers
	number  uint16
	bigOnce sync.Once

	mu      sync.Mutex
	waiting map[uint16]chan []byte // nil for an error
	events  []Event
	err     error
	more    chan struct{} // has room for one: there is something new in events or err
}

// Dial connects to the server of $DISPLAY.
func Dial() (*Conn, error) {
	display := os.Getenv("DISPLAY")
	i := strings.LastIndexByte(display, ':')
	if i < 0 {
		return nil, errors.New("no display")
	}
	host := display[:i]
	if j := strings.LastIndexByte(host, '/'); j >= 0 {
		host = host[j+1:] // the protocol
	}
	number, screenText, _ := strings.Cut(display[i+1:], ".")
	screen, err := strconv.ParseUint(cmp.Or(screenText, "0"), 10, 16)
	if err != nil {
		return nil, err
	}
	n, err := strconv.ParseUint(number, 10, 16)
	if err != nil {
		return nil, err
	}
	var addrs [][2]string
	if host == "" || host == "unix" {
		path := "/tmp/.X11-unix/X" + number
		addrs = [][2]string{{"unix", "@" + path}, {"unix", path}}
	}
	if host != "unix" && n < 1<<16-6000 {
		addrs = append(addrs, [2]string{"tcp", net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(6000+int(n)))})
	}
	err = errors.New("no address")
	for _, a := range addrs {
		var c net.Conn
		if c, err = net.DialTimeout(a[0], a[1], 5*time.Second); err != nil {
			continue
		}
		x := &Conn{c: c, waiting: map[uint16]chan []byte{}, more: make(chan struct{}, 1)}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		if err = x.setup(number, int(screen)); err != nil {
			_ = c.Close()
			return nil, err
		}
		_ = c.SetDeadline(time.Time{})
		go x.read()
		return x, nil
	}
	return nil, err
}

// Close ends the connection.
func (x *Conn) Close() error { return x.c.Close() }

// NewID is the first number that the program may give to something it makes. It is the same with each call.
func (x *Conn) NewID() uint32 { return x.ids | x.mask&-x.mask }

func pad(n int) int { return (n + 3) &^ 3 }

func (x *Conn) setup(display string, screen int) error {
	name, data := xauth(x.c.RemoteAddr(), display)
	b := []byte{'l', 0}
	b = le.AppendUint16(b, 11)
	b = le.AppendUint16(b, 0)
	b = le.AppendUint16(b, uint16(len(name)))
	b = le.AppendUint16(b, uint16(len(data)))
	b = append(b, 0, 0)
	b = append(append(b, name...), make([]byte, pad(len(name))-len(name))...)
	b = append(append(b, data...), make([]byte, pad(len(data))-len(data))...)
	if _, err := x.c.Write(b); err != nil {
		return err
	}
	head := make([]byte, 8)
	if _, err := io.ReadFull(x.c, head); err != nil {
		return err
	}
	r := make([]byte, 4*int(le.Uint16(head[6:])))
	if _, err := io.ReadFull(x.c, r); err != nil {
		return err
	}
	if head[0] != 1 {
		return fmt.Errorf("the X server refuses the connection: %s", bytes.TrimSpace(r[:min(int(head[1]), len(r))]))
	}
	if len(r) < 32 {
		return io.ErrUnexpectedEOF
	}
	x.ids, x.mask = le.Uint32(r[4:]), le.Uint32(r[8:])
	x.maxRequest.Store(int64(le.Uint16(r[18:])))
	x.MinKeycode, x.MaxKeycode = r[26], r[27]
	if screen >= int(r[20]) {
		return errors.New("no screen found")
	}
	at := 32 + pad(int(le.Uint16(r[16:]))) + 8*int(r[21])
	for ; screen > 0 && len(r) >= at+40; screen-- {
		depths := int(r[at+39])
		for at += 40; depths > 0 && len(r) >= at+8; depths-- {
			at += 8 + 24*int(le.Uint16(r[at+2:]))
		}
	}
	if screen > 0 || len(r) < at+40 {
		return errors.New("no screen found")
	}
	x.Root = le.Uint32(r[at:])
	return nil
}

// xauth finds the secret for the server in the file of the user.
func xauth(to net.Addr, display string) (name, data []byte) {
	path := os.Getenv("XAUTHORITY")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, nil
		}
		path = filepath.Join(home, ".Xauthority")
	}
	file, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	const (
		familyInternet, familyInternet6, familyLocal, familyWild = 0, 6, 256, 65535

		cookie = "MIT-MAGIC-COOKIE-1"
	)
	host, _ := os.Hostname()
	family, address := familyLocal, []byte(host)
	if a, ok := to.(*net.TCPAddr); ok && !a.IP.IsLoopback() {
		family, address = familyInternet6, a.IP.To16()
		if ip := a.IP.To4(); ip != nil {
			family, address = familyInternet, ip
		}
	}
	field := func() []byte {
		if len(file) < 2 {
			file = nil
			return nil
		}
		n := int(binary.BigEndian.Uint16(file))
		if len(file) < 2+n {
			file = nil
			return nil
		}
		f := file[2:][:n]
		file = file[2+n:]
		return f
	}
	for len(file) > 2 {
		f := int(binary.BigEndian.Uint16(file))
		file = file[2:]
		addr, number, name, data := field(), field(), field(), field()
		if string(name) == cookie && (len(number) == 0 || string(number) == display) &&
			(f == familyWild || f == family && bytes.Equal(addr, address)) {
			return name, data
		}
	}
	return nil, nil
}

// read gives the replies to those who wait for them and keeps the events.
func (x *Conn) read() {
	for {
		var e Event
		_, err := io.ReadFull(x.c, e[:])
		var rest []byte
		if err == nil && (e[0] == 1 || e.Kind() == GenericEvent) {
			rest = make([]byte, 4*uint64(e.U32(4)))
			_, err = io.ReadFull(x.c, rest)
		}
		x.mu.Lock()
		switch number := le.Uint16(e[2:]); {
		case err != nil:
			x.err = err
			for n, w := range x.waiting {
				delete(x.waiting, n)
				close(w)
			}
		case e[0] <= 1:
			if w := x.waiting[number]; w != nil {
				delete(x.waiting, number)
				w <- append(e[:], rest...)
			}
			x.mu.Unlock()
			continue
		default:
			x.events = append(x.events, e)
		}
		x.mu.Unlock()
		select {
		case x.more <- struct{}{}:
		default:
		}
		if err != nil {
			return
		}
	}
}

// Poll returns an event that has come, or nil.
func (x *Conn) Poll() (*Event, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(x.events) == 0 {
		return nil, x.err
	}
	e := x.events[0]
	x.events = x.events[1:]
	return &e, nil
}

// More has something after an event has come or the connection has ended.
func (x *Conn) More() <-chan struct{} { return x.more }

// Next waits for an event until end, or without an end if that is zero. It returns nil when the time is over.
func (x *Conn) Next(end time.Time) (*Event, error) {
	var over <-chan time.Time
	if !end.IsZero() {
		t := time.NewTimer(time.Until(end))
		defer t.Stop()
		over = t.C
	}
	for {
		if e, err := x.Poll(); e != nil || err != nil {
			return e, err
		}
		select {
		case <-x.more:
		case <-over:
			return nil, nil
		}
	}
}

// Send sends a request that has no reply. args are the values after the head: numbers, or bytes that are filled up to four.
func (x *Conn) Send(op, detail byte, args ...any) error { return x.request(nil, op, detail, args) }

// Call sends a request and waits for its reply.
func (x *Conn) Call(op, detail byte, args ...any) ([]byte, error) {
	w := make(chan []byte, 1)
	if err := x.request(w, op, detail, args); err != nil {
		return nil, err
	}
	return x.reply(<-w)
}

func (x *Conn) reply(r []byte) ([]byte, error) {
	if r == nil {
		x.mu.Lock()
		defer x.mu.Unlock()
		return nil, x.err
	}
	if r[0] == 0 {
		return nil, Error{Code: r[1], BadValue: le.Uint32(r[4:]), Minor: le.Uint16(r[8:]), Major: r[10]}
	}
	return r, nil
}

// Error is what the server answers to a request that it refuses.
type Error struct {
	Code, Major byte
	Minor       uint16
	BadValue    uint32
}

// Access is the code of the error that something belongs to another program already.
const Access = 10

func (e Error) Error() string {
	return fmt.Sprintf("X11 error %d of the request %d.%d for %d", e.Code, e.Major, e.Minor, e.BadValue)
}

// Check sends a request that has no reply, and waits until the server has done or refused it.
func (x *Conn) Check(op, detail byte, args ...any) error {
	w := make(chan []byte, 1)
	if err := x.request(w, op, detail, args); err != nil {
		return err
	}
	err := x.Sync()
	select {
	case r := <-w:
		_, err = x.reply(r)
	default:
		x.mu.Lock()
		defer x.mu.Unlock()
		for n, waiting := range x.waiting {
			if waiting == w {
				delete(x.waiting, n)
			}
		}
	}
	return err
}

func (x *Conn) request(w chan []byte, op, detail byte, args []any) error {
	b := []byte{op, detail, 0, 0}
	for _, a := range args {
		switch a := a.(type) {
		case uint32:
			b = le.AppendUint32(b, a)
		case uint16:
			b = le.AppendUint16(b, a)
		case byte:
			b = append(b, a)
		case []byte:
			b = append(append(b, a...), make([]byte, pad(len(a))-len(a))...)
		}
	}
	if int64(len(b)/4) > x.maxRequest.Load() {
		x.bigOnce.Do(x.enableBig)
		if int64(len(b)/4+1) > x.maxRequest.Load() {
			return errors.New("The request was larger than the maximum request length")
		}
		// The length zero says that it is in the next four bytes.
		b = append(append(append(make([]byte, 0, len(b)+4), b[:4]...), le.AppendUint32(nil, uint32(len(b)/4+1))...), b[4:]...)
	} else {
		le.PutUint16(b[2:], uint16(len(b)/4))
	}
	x.write.Lock()
	defer x.write.Unlock()
	x.number++
	if w != nil {
		x.mu.Lock()
		if x.err != nil {
			defer x.mu.Unlock()
			return x.err
		}
		x.waiting[x.number] = w
		x.mu.Unlock()
	}
	_, err := x.c.Write(b)
	return err
}

// Extension returns the number that the requests of an extension have.
func (x *Conn) Extension(name string) (byte, error) {
	r, err := x.Call(QueryExtension, 0, uint32(len(name)), []byte(name))
	if err != nil {
		return 0, err
	}
	if r[8] == 0 {
		return 0, errors.New("Unsupported extension") //nolint:staticcheck // the text of x11rb
	}
	return r[9], nil
}

// enableBig asks for the extension with which a request can have more than 256 KiB, for images.
func (x *Conn) enableBig() {
	op, err := x.Extension("BIG-REQUESTS")
	if err != nil {
		return
	}
	if r, err := x.Call(op, 0); err == nil {
		x.maxRequest.Store(int64(le.Uint32(r[8:])))
	}
}

func (x *Conn) Atom(name string) (uint32, error) {
	r, err := x.Call(InternAtom, 0, uint32(len(name)), []byte(name))
	if err != nil {
		return 0, err
	}
	return le.Uint32(r[8:]), nil
}

// Sync returns when the server has done all requests before it.
func (x *Conn) Sync() error {
	_, err := x.Call(GetInputFocus, 0)
	return err
}

// Property is a GetProperty for everything there is.
func (x *Conn) Property(del bool, window, property, kind uint32) (typ uint32, value []byte, err error) {
	var d byte
	if del {
		d = 1
	}
	r, err := x.Call(GetProperty, d, window, property, kind, uint32(0), uint32(1<<30-1))
	if err != nil {
		return 0, nil, err
	}
	n := uint64(le.Uint32(r[16:])) * uint64(r[1]) / 8
	return le.Uint32(r[8:]), r[32:][:min(n, uint64(len(r)-32))], nil
}

func (x *Conn) SetProperty(window, property, kind uint32, format byte, data []byte) error {
	return x.Send(ChangeProperty, 0, window, property, kind, uint32(format), uint32(len(data)/int(format/8)), data)
}
