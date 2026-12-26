package dbus

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestMessage(t *testing.T) {
	w := &writer{}
	for _, v := range []any{[]string{"a", "", "ü"}, "cwd", uint32(7), Strings{"sound-name": "x", "a": ""}, int32(-1), Empty("a{sv}")} {
		if _, err := w.value(v); err != nil {
			t.Fatal(err)
		}
	}
	in := &message{kind: methodCall, serial: 3, path: "/a/b", iface: "a.b", member: "M", destination: "c.d", signature: "assua{sv}ia{sv}", body: w.b}
	data, err := in.encode()
	if err != nil {
		t.Fatal(err)
	}
	out, err := readMessage(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r := &Reader{b: out.body, order: out.order}
	if got := r.Strings(); !reflect.DeepEqual(got, []string{"a", "", "ü"}) {
		t.Error(got)
	}
	if a, b := r.String(), r.Uint32(); a != "cwd" || b != 7 || r.Err() != nil {
		t.Error(a, b, r.Err())
	}
	out.order, in.order = nil, nil
	if !reflect.DeepEqual(in, out) {
		t.Errorf("%+v, want %+v", out, in)
	}
	// Nothing that arrives may panic, whatever is broken in it.
	for i := range data {
		_, _ = readMessage(bytes.NewReader(data[:i]))
		for _, b := range []byte{0, 1, 0x7f, 0xff} {
			broken := bytes.Clone(data)
			broken[i] = b
			if m, err := readMessage(bytes.NewReader(broken)); err == nil {
				r := &Reader{b: m.body, order: m.order}
				r.Strings()
				_, _ = r.String(), r.Uint32()
			}
		}
	}
	for _, bad := range []any{"a\x00b", "\xff", []string{"\xff"}, Strings{"\xff": ""}, Strings{"": "\x00"}, 1} {
		if _, err := new(writer).value(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

// The bytes are what GLib writes for ("s", {"a": <"b">, "k": <"">}, -1), from Gio.DBusMessage.to_blob.
func TestDictionary(t *testing.T) {
	w := &writer{}
	signature, err := w.values([]any{"s", Strings{"k": "", "a": "b"}, int32(-1)})
	want := []byte{1, 0, 0, 0, 's', 0, 0, 0, 41, 0, 0, 0, 0, 0, 0, 0,
		1, 0, 0, 0, 'a', 0, 1, 's', 0, 0, 0, 0, 1, 0, 0, 0, 'b', 0, 0, 0, 0, 0, 0, 0,
		1, 0, 0, 0, 'k', 0, 1, 's', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff}
	if err != nil || signature != "sa{sv}i" || !bytes.Equal(w.b, want) {
		t.Errorf("%s %v\n%v\n%v", signature, err, w.b, want)
	}
}

func TestBigEndian(t *testing.T) {
	b := []byte{'B', methodReturn, 0, 1, 0, 0, 0, 4, 0, 0, 0, 9, 0, 0, 0, 15,
		5, 1, 'u', 0, 0, 0, 0, 2, 8, 1, 'g', 0, 1, 'u', 0, 0, 0, 0, 0, 5}
	m, err := readMessage(bytes.NewReader(b))
	if err != nil || m.replyTo != 2 || m.signature != "u" {
		t.Fatal(m, err)
	}
	if got := (&Reader{b: m.body, order: m.order}).Uint32(); got != 5 || m.order != binary.BigEndian {
		t.Error(got)
	}
}

func TestAddress(t *testing.T) {
	for address, want := range map[string]string{
		"unix:path=/run/user/1000/bus":       "unix /run/user/1000/bus",
		"unix:path=/tmp/a%20b,guid=00":       "unix /tmp/a b",
		"unix:abstract=/tmp/dbus-x,guid=ff":  "unix @/tmp/dbus-x",
		"tcp:host=127.0.0.1,port=5,family=x": "tcp 127.0.0.1:5",
	} {
		if network, name, err := parseAddress(address); err != nil || network+" "+name != want {
			t.Error(address, network, name, err)
		}
	}
	for _, bad := range []string{"", "unix", "unix:", "launchd:env=X", "unix:path=%zz"} {
		if _, _, err := parseAddress(bad); err == nil {
			t.Error(bad, "was taken")
		}
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", "/run/me")
	if got := sessionAddress(); got != "unix:path=/run/me/bus" {
		t.Error(got)
	}
}

func TestNames(t *testing.T) {
	for name, want := range map[string]bool{"com.example.my-app_1.SingleInstance": true, "one": false, "a..b": false,
		"com.1app.x": false, "com.ex ample": false, "": false, "a." + strings.Repeat("b", 254): false} {
		if got := CheckName(name) == nil; got != want {
			t.Error(name, got)
		}
	}
	for path, want := range map[string]bool{"/": true, "/a/B_1": true, "": false, "a": false, "/a/": false, "/a-b": false, "//": false} {
		if got := CheckPath(path) == nil; got != want {
			t.Error(path, got)
		}
	}
}

// bus is the other end of a connection. It answers Hello.
func bus(t *testing.T, handler func(Call) error) (*Conn, func() *message, func(*message)) {
	t.Helper()
	near, far := net.Pipe()
	_ = far.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(far)
	write := func(m *message) {
		data, err := m.encode()
		if err == nil {
			_, err = far.Write(data)
		}
		if err != nil {
			t.Error(err)
		}
	}
	read := func() *message {
		m, err := readMessage(r)
		if err != nil {
			t.Error(err)
			return &message{}
		}
		return m
	}
	go func() {
		for range 2 {
			line, _ := r.ReadString('\n')
			if strings.Contains(line, "AUTH EXTERNAL ") {
				_, _ = io.WriteString(far, "OK 1234\r\n")
			}
		}
		hello := read()
		if hello.member != "Hello" {
			t.Error("first call", hello.member)
		}
		write(&message{kind: methodReturn, serial: 1, replyTo: hello.serial, signature: "s", body: []byte{2, 0, 0, 0, ':', '1', 0}})
	}()
	d, err := newConn(near, handler)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close(); _ = far.Close() })
	return d, read, write
}

func TestConn(t *testing.T) {
	d, read, write := bus(t, func(c Call) error {
		if c.Member != "Do" {
			return c.UnknownMethod()
		}
		return errors.New("no " + c.Body.String())
	})
	for reply, want := range map[uint32]error{1: nil, 2: ErrNameTaken, 3: ErrNameTaken, 4: nil} {
		go func() {
			m := read()
			w := &writer{}
			w.uint32(reply)
			write(&message{kind: methodReturn, serial: 2, replyTo: m.serial, signature: "u", body: w.b})
		}()
		if err := d.RequestName("a.b"); !errors.Is(err, want) {
			t.Error(reply, err)
		}
	}
	w := &writer{}
	w.string("way")
	for member, want := range map[string]string{"Do": "org.freedesktop.DBus.Error.Failed: no way",
		"Other": "org.freedesktop.DBus.Error.UnknownMethod: Unknown method 'Other'"} {
		write(&message{kind: methodCall, serial: 9, sender: ":1", path: "/", member: member, signature: "s", body: w.b})
		m := read()
		got := (&Reader{b: m.body, order: m.order}).String()
		if m.kind != methodError || m.replyTo != 9 || m.errorName+": "+got != want {
			t.Errorf("%+v %s", m, got)
		}
	}
	// A call that waits ends with the connection.
	go func() { read(); _ = d.Close() }()
	if _, err := d.Call("a.b", "/", "a.b", "Never"); !errors.Is(err, net.ErrClosed) {
		t.Error(err)
	}
	if _, err := d.Call("a.b", "/", "a.b", "After"); !errors.Is(err, net.ErrClosed) {
		t.Error(err)
	}
}
