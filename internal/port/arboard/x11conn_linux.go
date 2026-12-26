//go:build linux && !android

// What arboard uses of x11rb: a connection to the X server that speaks the X protocol itself, without libX11, and that
// goroutines can share.

package arboard

import (
	"bytes"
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

// The numbers of the requests and events in the X protocol.
const (
	xCreateWindow      = 1
	xDestroyWindow     = 4
	xInternAtom        = 16
	xChangeProperty    = 18
	xDeleteProperty    = 19
	xGetProperty       = 20
	xSetSelectionOwner = 22
	xGetSelectionOwner = 23
	xConvertSelection  = 24
	xSendEvent         = 25
	xGetInputFocus     = 43
	xQueryExtension    = 98

	evDestroyNotify    = 17
	evPropertyNotify   = 28
	evSelectionClear   = 29
	evSelectionRequest = 30
	evSelectionNotify  = 31
	evGeneric          = 35
)

// xevent is one event as it comes from the server.
type xevent [32]byte

func (e *xevent) kind() byte       { return e[0] & 0x7f } // The highest bit says that a program has sent it.
func (e *xevent) u32(i int) uint32 { return le.Uint32(e[i:]) }

type xconn struct {
	c          net.Conn
	root       uint32
	ids, mask  uint32
	maxRequest atomic.Int64 // in units of four bytes

	write   sync.Mutex // the order of the requests is the order of their numbers
	number  uint16
	bigOnce sync.Once

	mu      sync.Mutex
	waiting map[uint16]chan []byte // nil for an error
	events  []xevent
	err     error
	more    chan struct{} // has room for one: there is something new in events or err
}

// dialX connects to the server of $DISPLAY.
func dialX() (*xconn, error) {
	display := os.Getenv("DISPLAY")
	i := strings.LastIndexByte(display, ':')
	if i < 0 {
		return nil, errors.New("no display")
	}
	host := display[:i]
	if j := strings.LastIndexByte(host, '/'); j >= 0 {
		host = host[j+1:] // the protocol
	}
	number, _, _ := strings.Cut(display[i+1:], ".")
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
		x := &xconn{c: c, waiting: map[uint16]chan []byte{}, more: make(chan struct{}, 1)}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		if err = x.setup(number); err != nil {
			_ = c.Close()
			return nil, err
		}
		_ = c.SetDeadline(time.Time{})
		go x.read()
		return x, nil
	}
	return nil, err
}

func pad(n int) int { return (n + 3) &^ 3 }

func (x *xconn) setup(display string) error {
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
	screen := 32 + pad(int(le.Uint16(r[16:]))) + 8*int(r[21])
	if r[20] == 0 || len(r) < screen+4 {
		return errors.New("no screen found")
	}
	// The windows of the clipboard are never shown: it does not matter which screen they are on.
	x.root = le.Uint32(r[screen:])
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
func (x *xconn) read() {
	for {
		var e xevent
		_, err := io.ReadFull(x.c, e[:])
		var rest []byte
		if err == nil && (e[0] == 1 || e.kind() == evGeneric) {
			rest = make([]byte, 4*uint64(e.u32(4)))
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
				if e[0] == 1 {
					w <- append(e[:], rest...)
				} else {
					close(w)
				}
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

// next waits for an event until end, or without an end if that is zero. It returns nil when the time is over.
func (x *xconn) next(end time.Time) (*xevent, error) {
	var over <-chan time.Time
	if !end.IsZero() {
		t := time.NewTimer(time.Until(end))
		defer t.Stop()
		over = t.C
	}
	for {
		x.mu.Lock()
		if len(x.events) > 0 {
			e := x.events[0]
			x.events = x.events[1:]
			x.mu.Unlock()
			return &e, nil
		}
		err := x.err
		x.mu.Unlock()
		if err != nil {
			return nil, err
		}
		select {
		case <-x.more:
		case <-over:
			return nil, nil
		}
	}
}

// send sends a request that has no reply. args are the values after the head: numbers of four bytes or bytes.
func (x *xconn) send(op, detail byte, args ...any) error { return x.request(nil, op, detail, args) }

// call sends a request and waits for its reply.
func (x *xconn) call(op, detail byte, args ...any) ([]byte, error) {
	w := make(chan []byte, 1)
	if err := x.request(w, op, detail, args); err != nil {
		return nil, err
	}
	r, ok := <-w
	if !ok {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.err != nil {
			return nil, x.err
		}
		return nil, errors.New("X11 error")
	}
	return r, nil
}

func (x *xconn) request(w chan []byte, op, detail byte, args []any) error {
	b := []byte{op, detail, 0, 0}
	for _, a := range args {
		switch a := a.(type) {
		case uint32:
			b = le.AppendUint32(b, a)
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

// enableBig asks for the extension with which a request can have more than 256 KiB, for images.
func (x *xconn) enableBig() {
	const name = "BIG-REQUESTS"
	r, err := x.call(xQueryExtension, 0, uint32(len(name)), []byte(name))
	if err != nil || r[8] == 0 {
		return
	}
	if r, err = x.call(r[9], 0); err == nil {
		x.maxRequest.Store(int64(le.Uint32(r[8:])))
	}
}

func (x *xconn) atom(name string) (uint32, error) {
	r, err := x.call(xInternAtom, 0, uint32(len(name)), []byte(name))
	if err != nil {
		return 0, err
	}
	return le.Uint32(r[8:]), nil
}

// sync returns when the server has done all requests before it.
func (x *xconn) sync() error {
	_, err := x.call(xGetInputFocus, 0)
	return err
}

// property is a GetProperty for everything there is.
func (x *xconn) property(del bool, window, property, kind uint32) (typ uint32, value []byte, err error) {
	var d byte
	if del {
		d = 1
	}
	r, err := x.call(xGetProperty, d, window, property, kind, uint32(0), uint32(1<<30-1))
	if err != nil {
		return 0, nil, err
	}
	n := uint64(le.Uint32(r[16:])) * uint64(r[1]) / 8
	return le.Uint32(r[8:]), r[32:][:min(n, uint64(len(r)-32))], nil
}

func (x *xconn) changeProperty(window, property, kind uint32, format byte, data []byte) error {
	return x.send(xChangeProperty, 0, window, property, kind, uint32(format), uint32(len(data)/int(format/8)), data)
}
