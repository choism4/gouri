//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Copyright 2022 The Arboard contributors
//
// Translated from arboard 3.7.0, src/platform/linux/x11.rs.
//
// More info about using the clipboard on X11:
// https://tronche.com/gui/x/icccm/sec-2.html#s-2.6
// https://freedesktop.org/wiki/ClipboardManager/

package arboard

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/internal/port/x11rb"
)

const (
	// Some clipboard items, like images, may take a very long time to produce a SelectionNotify. Multiple seconds long.
	longTimeout = 4000 * time.Millisecond
	// The time for the next piece of something that comes in pieces. It is 10 ms in arboard, after which a program that
	// is only slow loses its content.
	pieceTimeout = time.Second
	// The time for the program that manages the clipboard.
	handoverTimeout = 100 * time.Millisecond
)

type xatoms struct {
	clipboard, clipboardManager, saveTargets, targets, atom, incr uint32

	utf8String, utf8MIME0, utf8MIME1, latin1, text, textUnknown uint32

	html, png, secret, property uint32
}

func newAtoms(x *x11rb.Conn) (a xatoms, err error) {
	for _, n := range []struct {
		to   *uint32
		name string
	}{
		{&a.clipboard, "CLIPBOARD"}, {&a.clipboardManager, "CLIPBOARD_MANAGER"}, {&a.saveTargets, "SAVE_TARGETS"},
		{&a.targets, "TARGETS"}, {&a.atom, "ATOM"}, {&a.incr, "INCR"},
		{&a.utf8String, "UTF8_STRING"}, {&a.utf8MIME0, "text/plain;charset=utf-8"}, {&a.utf8MIME1, "text/plain;charset=UTF-8"},
		{&a.latin1, "STRING"}, {&a.text, "TEXT"}, {&a.textUnknown, "text/plain"},
		{&a.html, mimeHTML}, {&a.png, mimePNG}, {&a.secret, kdeExclusionMIME},
		// Some name for the property on our window into which the owner writes the data we requested.
		{&a.property, "ARBOARD_CLIPBOARD"},
	} {
		if *n.to, err = x.Atom(n.name); err != nil {
			return a, err
		}
	}
	return a, nil
}

// xcontext is a connection with a window that nobody sees.
type xcontext struct {
	*x11rb.Conn
	window uint32
}

func newContext() (*xcontext, error) {
	x, err := x11rb.Dial()
	if err != nil {
		return nil, unknown("X11 server connection timed out because it was unreachable")
	}
	const eventMask, propertyChange, structureNotify = 1 << 11, 1 << 22, 1 << 17
	w := x.NewID()
	if err := x.Send(x11rb.CreateWindow, 0, w, x.Root, uint32(0), uint32(1|1<<16), uint32(0), uint32(0), uint32(eventMask), uint32(propertyChange|structureNotify)); err != nil {
		_ = x.Close()
		return nil, unknown(err.Error())
	}
	return &xcontext{x, w}, nil
}

type clipboardData struct {
	format uint32
	bytes  []byte
}

// x11Clipboard serves what the application has put on the clipboard to the programs that ask for it.
type x11Clipboard struct {
	server *xcontext
	atoms  xatoms

	mu   sync.RWMutex
	data []clipboardData // nil if another program owns the clipboard

	handover chan struct{} // receives when the manager of the clipboard has the content
	asked    atomic.Bool   // it was asked to take it
	served   chan struct{} // closed when serve has ended
}

func newX11() (*x11Clipboard, error) {
	server, err := newContext()
	if err != nil {
		return nil, err
	}
	atoms, err := newAtoms(server.Conn)
	if err != nil {
		_ = server.Close()
		return nil, unknown(err.Error())
	}
	c := &x11Clipboard{server: server, atoms: atoms, handover: make(chan struct{}, 1), served: make(chan struct{})}
	go c.serve()
	return c, nil
}

// own changes the owner of the clipboard. It waits until the server has done so, which arboard does not: a program that
// looks right after this would find the old content.
func (c *x11Clipboard) own(window uint32) error {
	if err := c.server.Send(x11rb.SetSelectionOwner, 0, window, c.atoms.clipboard, uint32(0)); err != nil {
		return err
	}
	return c.server.Sync()
}

func (c *x11Clipboard) Clear() error {
	if err := c.own(0); err != nil {
		return unknown(err.Error())
	}
	return nil
}

func (c *x11Clipboard) set(data ...clipboardData) error {
	select {
	case <-c.served:
		return unknown("The clipboard handler thread seems to have stopped. Logging messages may reveal the cause. (See the `log` crate.)")
	default:
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data = data
	// ICCCM version 2, section 2.6.1.3 states that we should re-assert ownership whenever data changes.
	if err := c.own(c.server.window); err != nil {
		return ErrClipboardOccupied
	}
	return nil
}

func (c *x11Clipboard) isOwner() (bool, error) {
	r, err := c.server.Call(x11rb.GetSelectionOwner, 0, c.atoms.clipboard)
	if err != nil {
		return false, unknown(err.Error())
	}
	return le.Uint32(r[8:]) == c.server.window, nil
}

// get returns the content in the first of the formats that the owner has.
func (c *x11Clipboard) get(formats ...uint32) (clipboardData, error) {
	// If we are the current owner, we can get the current clipboard ourselves.
	owner, err := c.isOwner()
	if err != nil {
		return clipboardData{}, err
	}
	c.mu.RLock()
	data := c.data
	c.mu.RUnlock()
	if owner && data != nil { // Without data, another program has taken the clipboard since we asked.
		for _, d := range data {
			if slices.Contains(formats, d.format) {
				return d, nil
			}
		}
		return clipboardData{}, ErrContentNotAvailable
	}
	reader, err := newContext()
	if err != nil {
		return clipboardData{}, err
	}
	defer reader.Close()
	for _, f := range formats {
		b, err := c.getSingle(reader, f)
		if err == ErrContentNotAvailable {
			continue
		}
		return clipboardData{f, b}, err
	}
	return clipboardData{}, ErrContentNotAvailable
}

func (c *x11Clipboard) getSingle(reader *xcontext, format uint32) ([]byte, error) {
	fail := func(err error) ([]byte, error) { return nil, unknown(err.Error()) }
	// Delete the property so that we can detect (using property notify) when the selection owner receives our request.
	if err := reader.Send(x11rb.DeleteProperty, 0, reader.window, c.atoms.property); err != nil {
		return fail(err)
	}
	if err := reader.Send(x11rb.ConvertSelection, 0, reader.window, c.atoms.clipboard, format, c.atoms.property, uint32(0)); err != nil {
		return fail(err)
	}
	if err := reader.Sync(); err != nil {
		return fail(err)
	}
	var pieces []byte
	incr := false
	end := time.Now().Add(longTimeout)
	for {
		e, err := reader.Next(end)
		if err != nil {
			return fail(err)
		}
		if e == nil {
			return nil, ErrContentNotAvailable // The time is over.
		}
		switch e.Kind() {
		case x11rb.SelectionNotify: // the first response after requesting a selection
			target, property := e.U32(16), e.U32(20)
			// The property being set to NONE means that the conversion failed.
			if property == 0 || target != format {
				return nil, ErrContentNotAvailable
			}
			if e.U32(12) != c.atoms.clipboard || incr {
				continue
			}
			typ, value, err := reader.Property(true, e.U32(8), property, target)
			if err != nil {
				return fail(err)
			}
			switch typ {
			case format:
				return value, nil
			case c.atoms.incr:
				// Deleting the property says that we are ready, and that needs its real type.
				if _, _, err = reader.Property(true, e.U32(8), property, c.atoms.incr); err != nil {
					return fail(err)
				}
				incr = true
				end = end.Add(pieceTimeout)
			default:
				return nil, unknown("incorrect type received from clipboard")
			}
		case x11rb.PropertyNotify: // Each piece comes in one.
			if !incr || e.U32(8) != c.atoms.property || e[16] != 0 {
				continue
			}
			_, value, err := reader.Property(true, e.U32(4), e.U32(8), format)
			if err != nil {
				return fail(err)
			}
			if len(value) == 0 {
				return pieces, nil // All the data has been sent.
			}
			pieces = append(pieces, value...)
			end = time.Now().Add(pieceTimeout)
		}
	}
}

// answer is handle_selection_request.
func (c *x11Clipboard) answer(e *x11rb.Event) error {
	at, requestor, selection, target, property := e.U32(4), e.U32(12), e.U32(16), e.U32(20), e.U32(24)
	if selection != c.atoms.clipboard {
		return nil
	}
	c.mu.RLock()
	data := c.data
	c.mu.RUnlock()

	success := false
	if target == c.atoms.targets {
		var targets []byte
		add := func(atoms ...uint32) {
			for _, a := range atoms {
				targets = le.AppendUint32(targets, a)
			}
		}
		excluded := false
		for _, d := range data {
			add(d.format)
			switch d.format {
			case c.atoms.utf8String: // It is all of these.
				add(c.atoms.utf8MIME0, c.atoms.utf8MIME1)
			case c.atoms.secret:
				excluded = true
			}
		}
		add(c.atoms.targets)
		// It tells the manager of the clipboard that we may ask it to take the content, which we do not with a secret.
		if !excluded {
			add(c.atoms.saveTargets)
		}
		if err := c.server.SetProperty(requestor, property, c.atoms.atom, 32, targets); err != nil {
			return err
		}
		success = true
	} else if i := slices.IndexFunc(data, func(d clipboardData) bool { return d.format == target }); i >= 0 {
		if err := c.server.SetProperty(requestor, property, target, 8, data[i].bytes); err != nil {
			return err
		}
		success = true
	}
	if !success {
		property = 0
	}
	// Tell the requestor that we finished sending data.
	var n x11rb.Event
	n[0] = x11rb.SelectionNotify
	copy(n[2:4], e[2:4])
	for i, v := range []uint32{at, requestor, selection, target, property} {
		le.PutUint32(n[4+4*i:], v)
	}
	return c.server.Send(x11rb.SendEvent, 0, requestor, uint32(0), n[:])
}

// serve is serve_requests.
func (c *x11Clipboard) serve() {
	defer close(c.served)
	written, notified := false, false
	for {
		e, err := c.server.Next(time.Time{})
		if err != nil {
			return
		}
		switch e.Kind() {
		case x11rb.DestroyNotify:
			return
		case x11rb.SelectionClear:
			// Another program has the clipboard now, unless we took it back before we read this event. arboard does not
			// ask, and has lost the new content then.
			c.mu.Lock()
			if owner, err := c.isOwner(); err != nil || !owner {
				c.data = nil
			}
			c.mu.Unlock()
		case x11rb.SelectionRequest:
			if c.answer(e) != nil {
				continue
			}
			if c.asked.Load() && e.U32(20) != c.atoms.targets {
				written = true // the content, and not only the list of formats
			}
		case x11rb.SelectionNotify:
			// This goroutine does not read the clipboard: it is the answer of the manager. It can say that it failed and
			// ask for the content after that, as on KDE Plasma 5.18.
			if e.U32(12) == c.atoms.clipboardManager {
				notified = true
			}
		}
		if c.asked.Load() && written && notified {
			select {
			case c.handover <- struct{}{}:
			default:
			}
		}
	}
}

// giveToManager is ask_clipboard_manager_to_request_our_data.
func (c *x11Clipboard) giveToManager() {
	if owner, err := c.isOwner(); err != nil || !owner {
		return
	}
	c.mu.RLock()
	data := c.data
	c.mu.RUnlock()
	if len(data) == 0 {
		return
	}
	if slices.ContainsFunc(data, func(d clipboardData) bool { return d.format == c.atoms.secret }) {
		// Without this, some managers may think that our process crashed, since the window is destroyed without changing
		// the selection owner first, and try to save the data.
		_ = c.Clear()
		return
	}
	c.asked.Store(true)
	if c.server.Send(x11rb.ConvertSelection, 0, c.server.window, c.atoms.clipboardManager, c.atoms.saveTargets, c.atoms.property, uint32(0)) != nil {
		return
	}
	select {
	case <-c.handover:
	case <-c.served:
	case <-time.After(handoverTimeout):
	}
}

func (c *x11Clipboard) Close() {
	c.giveToManager()
	if c.server.Send(x11rb.DestroyWindow, 0, c.server.window) == nil {
		select {
		case <-c.served:
		case <-time.After(longTimeout):
		}
	}
	_ = c.server.Close()
}

func (c *x11Clipboard) Text() (string, error) {
	a := &c.atoms
	d, err := c.get(a.utf8String, a.utf8MIME0, a.utf8MIME1, a.latin1, a.text, a.textUnknown)
	if err != nil {
		return "", err
	}
	if d.format == a.latin1 {
		r := make([]rune, len(d.bytes))
		for i, b := range d.bytes {
			r[i] = rune(b)
		}
		return string(r), nil
	}
	return validText(d.bytes)
}

func (c *x11Clipboard) SetText(text string) error {
	return c.set(clipboardData{c.atoms.utf8String, []byte(text)})
}

func (c *x11Clipboard) SetSecret(text string) error {
	return c.set(clipboardData{c.atoms.utf8String, []byte(text)}, clipboardData{c.atoms.secret, []byte(kdeExclusionHint)})
}

func (c *x11Clipboard) SetHTML(html string, alt *string) error {
	var data []clipboardData
	if alt != nil {
		data = append(data, clipboardData{c.atoms.utf8String, []byte(*alt)})
	}
	return c.set(append(data, clipboardData{c.atoms.html, []byte(html)})...)
}

func (c *x11Clipboard) Image() (ImageData, error) {
	d, err := c.get(c.atoms.png)
	if err != nil {
		return ImageData{}, err
	}
	return decodePNG(d.bytes)
}

func (c *x11Clipboard) SetImage(img ImageData) error {
	png, err := encodePNG(img)
	if err != nil {
		return err
	}
	return c.set(clipboardData{c.atoms.png, png})
}
