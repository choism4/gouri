//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Copyright 2022 The Arboard contributors
//
// Translated from arboard 3.7.0, src/platform/linux/wayland.rs, and from what it uses of wl-clipboard-rs 0.9.5
// (Apache-2.0 OR MIT, Copyright Ivan Molodetskikh): src/common.rs, src/copy.rs, src/paste.rs and src/utils.rs.
//
// Only the protocols ext-data-control and wlr-data-control let a program without a focused window use the clipboard.
// As in wl-clipboard-rs, each operation has its own connection.

package arboard

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

type waylandClipboard struct{}

func newWayland() (*waylandClipboard, error) {
	w, err := dialWayland()
	if err != nil {
		return nil, err
	}
	w.close()
	return &waylandClipboard{}, nil
}

func (*waylandClipboard) Close() {}

func (*waylandClipboard) Clear() error {
	w, err := dialWayland()
	if err != nil {
		return err
	}
	defer w.close()
	for _, s := range w.seats {
		w.send(s.device, 0, uint32(0)) // set_selection
	}
	return w.roundtrip()
}

func (*waylandClipboard) Text() (string, error) {
	b, err := pasteWayland(textMIME)
	if err != nil {
		return "", err
	}
	return validText(b)
}

func (*waylandClipboard) Image() (ImageData, error) {
	b, err := pasteWayland(func(offered []string) string {
		if slices.Contains(offered, mimePNG) {
			return mimePNG
		}
		return ""
	})
	if err != nil {
		return ImageData{}, err
	}
	return decodePNG(b)
}

type mimeSource struct {
	mime string
	data []byte
}

func (*waylandClipboard) SetText(text string) error { return copyWayland(textSource(text)) }

func (*waylandClipboard) SetSecret(text string) error {
	return copyWayland(textSource(text), mimeSource{kdeExclusionMIME, []byte(kdeExclusionHint)})
}

func (*waylandClipboard) SetHTML(html string, alt *string) error {
	var sources []mimeSource
	if alt != nil {
		sources = append(sources, textSource(*alt))
	}
	return copyWayland(append(sources, mimeSource{mimeHTML, []byte(html)})...)
}

func (*waylandClipboard) SetImage(img ImageData) error {
	png, err := encodePNG(img)
	if err != nil {
		return err
	}
	return copyWayland(mimeSource{mimePNG, png})
}

func textSource(text string) mimeSource { return mimeSource{"text/plain", []byte(text)} }

func isText(mime string) bool {
	switch mime {
	case "TEXT", "STRING", "UTF8_STRING":
		return true
	}
	if strings.HasPrefix(mime, "text/") || strings.Contains(mime, "json") {
		return true
	}
	return slices.ContainsFunc([]string{"script", "xml", "yaml", "csv", "ini"}, func(end string) bool { return strings.HasSuffix(mime, end) })
}

// textMIME is select_mime_type for MimeType::Text. It returns "" if there is no text.
func textMIME(offered []string) string {
	for _, m := range []string{"text/plain;charset=utf-8", "UTF8_STRING"} {
		if slices.Contains(offered, m) {
			return m
		}
	}
	if i := slices.IndexFunc(offered, isText); i >= 0 {
		return offered[i]
	}
	return ""
}

// pasteWayland is get_contents, for the first seat.
func pasteWayland(choose func(offered []string) string) ([]byte, error) {
	w, err := dialWayland()
	if err != nil {
		return nil, err
	}
	defer w.close()
	offer := w.seats[0].offer
	if offer == 0 {
		return nil, ErrContentNotAvailable
	}
	mime := choose(w.offers[offer])
	if mime == "" {
		return nil, ErrContentNotAvailable
	}
	r, to, err := os.Pipe()
	if err != nil {
		return nil, unknown("Couldn't create a pipe for content transfer")
	}
	defer r.Close()
	w.sendFile(to, offer, 0, mime) // receive
	_ = to.Close()
	if err := w.roundtrip(); err != nil {
		return nil, err
	}
	return readAll(r, 4*time.Second, time.Minute)
}

// readAll reads what another program writes. In Rust it can take for ever, and with it every later command.
func readAll(r *os.File, idle, total time.Duration) ([]byte, error) {
	var b bytes.Buffer
	for end := time.Now().Add(total); ; {
		next := time.Now().Add(idle)
		if end.Before(next) {
			next = end
		}
		if err := r.SetReadDeadline(next); err != nil {
			return nil, unknown(err.Error())
		}
		switch n, err := io.CopyN(&b, r, 64<<10); {
		case err == io.EOF:
			return b.Bytes(), nil
		case errors.Is(err, os.ErrDeadlineExceeded) && n > 0 && time.Now().Before(end):
		case err != nil:
			return nil, unknown(err.Error())
		}
		if b.Len() > 1<<30 {
			return nil, unknown("The clipboard is too large")
		}
	}
}

// copyWayland is copy_multi for all seats: it returns when the compositor has the new content, and a goroutine goes on to
// give it to the programs that ask for it, until something else is copied.
func copyWayland(sources ...mimeSource) error {
	w, err := dialWayland()
	if err != nil {
		return err
	}
	w.sources = sources
	if i := slices.IndexFunc(sources, func(s mimeSource) bool { return isText(s.mime) }); i >= 0 {
		for _, m := range []string{"text/plain;charset=utf-8", "text/plain", "STRING", "UTF8_STRING", "TEXT"} {
			if !slices.ContainsFunc(w.sources, func(s mimeSource) bool { return s.mime == m }) {
				w.sources = append(w.sources, mimeSource{m, sources[i].data})
			}
		}
	}
	// The mark for the managers of clipboards comes last, for the programs that take the first one.
	slices.SortStableFunc(w.sources, func(a, b mimeSource) int {
		if a.mime != kdeExclusionMIME && b.mime == kdeExclusionMIME {
			return -1
		} else if a.mime == kdeExclusionMIME && b.mime != kdeExclusionMIME {
			return 1
		}
		return 0
	})
	for _, s := range w.seats {
		source := w.newID()
		w.send(w.manager, 0, source) // create_data_source
		for _, s := range w.sources {
			w.send(source, 0, s.mime) // offer
		}
		w.send(s.device, 0, source) // set_selection
		w.serving = append(w.serving, source)
	}
	if err := w.roundtrip(); err != nil {
		w.close()
		return err
	}
	go func() {
		defer w.close()
		for len(w.serving) > 0 && w.dispatch() == nil {
		}
	}()
	return nil
}

type wlSeat struct {
	id, device, offer uint32
}

// wlConn is a connection to the compositor, used by one goroutine.
type wlConn struct {
	c    *net.UnixConn
	last uint32 // the last object of ours
	in   []byte
	fds  []int
	err  error

	registry, manager, callback uint32

	done    bool // the answer to a roundtrip has come
	globals []wlGlobal
	seats   []wlSeat
	offers  map[uint32][]string
	sources []mimeSource
	serving []uint32 // our sources that are on the clipboard
	writers chan struct{}
}

type wlGlobal struct {
	name    uint32
	kind    string
	version uint32
}

func waylandError(text string) error { return unknown(text) }

// dialWayland is initialize with the devices of the seats, and with what they offer.
func dialWayland() (*wlConn, error) {
	name := os.Getenv("WAYLAND_DISPLAY")
	if !filepath.IsAbs(name) {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if name == "" || !filepath.IsAbs(dir) {
			return nil, waylandError("Couldn't connect to the Wayland compositor")
		}
		name = filepath.Join(dir, name)
	}
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: name, Net: "unix"})
	if err != nil {
		return nil, waylandError("Couldn't connect to the Wayland compositor")
	}
	w := &wlConn{c: c, last: 1, offers: map[uint32][]string{}, writers: make(chan struct{}, 256)}
	w.registry = w.newID()
	w.send(1, 1, w.registry) // wl_display.get_registry
	if err := w.roundtrip(); err != nil {
		w.close()
		return nil, err
	}
	for _, kind := range []string{"ext_data_control_manager_v1", "zwlr_data_control_manager_v1"} {
		i := slices.IndexFunc(w.globals, func(g wlGlobal) bool { return g.kind == kind })
		if i >= 0 && w.manager == 0 {
			w.manager = w.bind(w.globals[i], 1)
		}
	}
	if w.manager == 0 {
		w.close()
		return nil, waylandError("A required Wayland protocol (ext-data-control, or wlr-data-control version 1) is not supported by the compositor")
	}
	for _, g := range w.globals {
		if g.kind == "wl_seat" && g.version >= 2 {
			w.seats = append(w.seats, wlSeat{id: w.bind(g, 2)})
		}
	}
	if len(w.seats) == 0 {
		w.close()
		return nil, waylandError("There are no seats")
	}
	for i := range w.seats {
		w.seats[i].device = w.newID()
		w.send(w.manager, 1, w.seats[i].device, w.seats[i].id) // get_data_device
	}
	if err := w.roundtrip(); err != nil {
		w.close()
		return nil, err
	}
	return w, nil
}

func (w *wlConn) close() {
	_ = w.c.Close()
	for _, fd := range w.fds {
		_ = syscall.Close(fd)
	}
	w.fds = nil
}

func (w *wlConn) newID() uint32 {
	w.last++
	return w.last
}

func (w *wlConn) bind(g wlGlobal, version uint32) uint32 {
	id := w.newID()
	w.send(w.registry, 0, g.name, g.kind, version, id)
	return id
}

// send sends a request. The first error is in w.err, which roundtrip returns.
func (w *wlConn) send(object uint32, opcode uint16, args ...any) {
	w.sendFile(nil, object, opcode, args...)
}

func pad(n int) int { return (n + 3) &^ 3 }

func (w *wlConn) sendFile(f *os.File, object uint32, opcode uint16, args ...any) {
	b := le.AppendUint32(nil, object)
	b = le.AppendUint32(b, 0)
	for _, a := range args {
		switch a := a.(type) {
		case uint32:
			b = le.AppendUint32(b, a)
		case string:
			b = le.AppendUint32(b, uint32(len(a)+1))
			b = append(append(b, a...), make([]byte, pad(len(a)+1)-len(a))...)
		}
	}
	le.PutUint32(b[4:], uint32(len(b))<<16|uint32(opcode))
	var rights []byte
	if f != nil {
		rights = syscall.UnixRights(int(f.Fd()))
	}
	if _, _, err := w.c.WriteMsgUnix(b, rights, nil); err != nil && w.err == nil {
		w.err = err
	}
}

var errWaylandCommunication = waylandError("Wayland compositor communication error")

// roundtrip handles all events until the compositor has done the requests before it.
func (w *wlConn) roundtrip() error {
	w.callback, w.done = w.newID(), false
	w.send(1, 0, w.callback) // wl_display.sync
	for w.err == nil && !w.done {
		w.err = w.dispatch()
	}
	if w.err != nil {
		return errWaylandCommunication
	}
	return nil
}

// dispatch waits for one event and handles it.
func (w *wlConn) dispatch() error {
	for len(w.in) < 8 || len(w.in) < int(le.Uint32(w.in[4:])>>16) {
		if len(w.in) >= 8 && le.Uint32(w.in[4:])>>16 < 8 {
			return errors.New("an event is too short")
		}
		b, oob := make([]byte, 4096), make([]byte, syscall.CmsgSpace(28*4)) // libwayland sends up to 28 files at once
		n, m, _, _, err := w.c.ReadMsgUnix(b, oob)
		if err != nil {
			return err
		}
		if n == 0 && m == 0 {
			return io.EOF
		}
		w.in = append(w.in, b[:n]...)
		messages, err := syscall.ParseSocketControlMessage(oob[:m])
		if err != nil {
			return err
		}
		for _, msg := range messages {
			if fds, err := syscall.ParseUnixRights(&msg); err == nil {
				w.fds = append(w.fds, fds...)
			}
		}
	}
	size := int(le.Uint32(w.in[4:]) >> 16)
	object, opcode := le.Uint32(w.in), le.Uint32(w.in[4:])&0xffff
	args := wlArgs{w.in[8:size]}
	w.in = w.in[size:]
	return w.event(object, opcode, &args)
}

type wlArgs struct{ b []byte }

func (a *wlArgs) uint() uint32 {
	if len(a.b) < 4 {
		a.b = nil
		return 0
	}
	v := le.Uint32(a.b)
	a.b = a.b[4:]
	return v
}

func (a *wlArgs) string() string {
	n := int(a.uint())
	if n <= 0 || len(a.b) < pad(n) {
		a.b = nil
		return ""
	}
	s := string(a.b[:n-1])
	a.b = a.b[pad(n):]
	return s
}

func (w *wlConn) event(object, opcode uint32, args *wlArgs) error {
	switch {
	case object == 1:
		if opcode == 0 { // error
			return errors.New("the compositor reports an error of the protocol")
		}
	case object == w.registry:
		if opcode == 0 { // global
			w.globals = append(w.globals, wlGlobal{args.uint(), args.string(), args.uint()})
		}
	case object == w.callback:
		w.done = true
	case slices.Contains(w.serving, object):
		switch opcode {
		case 0: // send
			if len(w.fds) == 0 {
				return errors.New("a file is missing")
			}
			to := w.fds[0]
			w.fds = w.fds[1:]
			// The program can take its time to read. Until then, another one can ask.
			mime := args.string()
			for _, s := range w.sources {
				if s.mime == mime {
					select {
					case w.writers <- struct{}{}:
						go func() {
							writeTo(to, s.data, 30*time.Second)
							<-w.writers
						}()
					default: // Nobody needs so many at once.
						_ = syscall.Close(to)
					}
					return nil
				}
			}
			_ = syscall.Close(to)
		case 1: // cancelled
			w.send(object, 1) // destroy
			w.serving = slices.DeleteFunc(w.serving, func(id uint32) bool { return id == object })
		}
	default:
		if offered, ok := w.offers[object]; ok {
			if opcode == 0 { // offer
				w.offers[object] = append(offered, args.string())
			}
			return nil
		}
		for i := range w.seats {
			if s := &w.seats[i]; s.device == object {
				switch opcode {
				case 0: // data_offer: what follows is about this object.
					if id := args.uint(); len(w.sources) > 0 {
						w.send(id, 1) // destroy: this connection only copies.
					} else {
						w.offers[id] = nil
					}
				case 1: // selection
					s.offer = args.uint()
				}
			}
		}
	}
	return nil
}

// writeTo ends when the program closes the file or reads nothing for the time idle.
func writeTo(fd int, data []byte, idle time.Duration) {
	_ = syscall.SetNonblock(fd, true) // so that no thread waits and the deadline works
	f := os.NewFile(uintptr(fd), "clipboard")
	defer f.Close()
	for len(data) > 0 {
		_ = f.SetWriteDeadline(time.Now().Add(idle)) // not for a file on a disk
		n, err := f.Write(data[:min(len(data), 64<<10)])
		if err != nil {
			return
		}
		data = data[n:]
	}
}
