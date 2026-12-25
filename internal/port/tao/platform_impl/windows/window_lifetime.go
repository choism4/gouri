// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3: the parts of src/platform_impl/windows/window.rs
// (Drop for Window) and src/platform_impl/windows/event_loop.rs
// (public_window_callback, WM_NCDESTROY, DESTROY_MSG_ID) that end a window's life.
//
// Upstream needs no type for this. The borrow checker keeps Window from being
// dropped while one of its methods runs, and WindowData is freed when the window is
// natively gone and no window procedure call is left on the stack. Go checks
// neither, so lifetime counts both.

package windows

import (
	"sync"

	"github.com/choism4/gouri/internal/port/tao"
)

// lifetime is the life of one native window. All copies of a Window and its
// WindowState share one.
//
// Asking for the destruction and the end of the native window are two different
// moments. Between them the window still exists, still gets messages and still shows
// its icons.
type lifetime struct {
	mu sync.Mutex

	operations int // methods of Window that are running, on any thread
	messages   int // recurse_depth: window procedure calls that are running

	closeRequested bool // the Window has been dropped: no new operation starts
	destroyPosted  bool // DESTROY_MSG_ID is on its way
	postDone       bool // PostMessage has returned
	destroyed      bool // userdata_removed: WM_NCDESTROY was handled, the HWND is gone
	released       bool // WindowData has been dropped

	postDestroy func() // posts DESTROY_MSG_ID to the window
	release     func() // drops what WindowState owns
}

// update changes l and then does what has become due. Neither function runs under
// the lock: both can run code of the application.
func (l *lifetime) update(change func()) {
	l.mu.Lock()
	change()
	post := l.closeRequested && !l.destroyed && !l.destroyPosted && l.operations == 0
	if post {
		l.destroyPosted = true
	}
	release := l.destroyed && !l.released && l.operations == 0 && l.messages == 0
	if release {
		l.released = true
	}
	l.mu.Unlock()

	if post {
		l.postDestroy()
		l.mu.Lock()
		l.postDone = true
		l.mu.Unlock()
	}
	if release {
		l.release()
	}
}

// begin starts an operation. It returns false when the window has been closed; then
// the caller must change neither the state nor the native window and must not call
// end. Until end, the destruction is not requested from Windows and nothing the
// window owns is released, as upstream cannot drop a Window that is borrowed.
//
// A nil lifetime belongs to a WindowState without a Window. It is always open.
func (l *lifetime) begin() bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closeRequested || l.destroyed {
		return false
	}
	l.operations++
	return true
}

func (l *lifetime) end() {
	if l != nil {
		l.update(func() { l.operations-- })
	}
}

// open reports whether the window has not been closed. An operation asks this after
// every call that can deliver messages, because a handler may have closed it.
func (l *lifetime) open() bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.closeRequested && !l.destroyed
}

// isDestroyed reports whether the native window is gone and its handle is free for
// another one.
func (l *lifetime) isDestroyed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.destroyed
}

func (l *lifetime) requestClose() { l.update(func() { l.closeRequested = true }) }

// finishDestroy records that the native window is gone.
func (l *lifetime) finishDestroy() { l.update(func() { l.destroyed = true }) }

// Close is Drop for Window: it asks the thread that owns the window to destroy it.
// The window must be destroyed from the thread that created it, so this posts a
// message that OnDestroyMsg handles.
//
// All copies of w are the same owner. Only the first Close counts, from then on
// every method refuses to do anything, and the message goes out when the methods
// that are already running have returned. What the window owns, such as the icons
// Windows still shows, is released when the native window is gone.
//
// A window that has already been destroyed gets no message. Upstream posts it anyway,
// but by then the handle can belong to another window.
func (w *Window) Close() {
	if w != nil && w.sharedWindow != nil {
		w.life.requestClose()
	}
}

// isClosed reports whether Close has been called or the native window is gone.
func (w *Window) isClosed() bool { return w.sharedWindow == nil || !w.life.open() }

func (w *Window) begin() bool { return w.sharedWindow != nil && w.life.begin() }

func (w *Window) end() { w.life.end() }

// Dispatch runs the handling of one message for the window. It is what
// public_window_callback does around public_window_callback_inner: what the window
// owns is kept until the outermost call returns. It returns false without calling
// handle when WM_NCDESTROY has already been handled, when upstream has cleared
// GWL_USERDATA and gives the message to DefWindowProcW.
func (w *Window) Dispatch(handle func()) bool {
	l := w.life
	l.mu.Lock()
	if l.destroyed {
		l.mu.Unlock()
		return false
	}
	l.messages++
	l.mu.Unlock()
	defer l.update(func() { l.messages-- })
	handle()
	return true
}

// OnDestroyMsg handles DestroyMsgID. The window procedure must return 0.
func (w *Window) OnDestroyMsg() {
	if !w.life.isDestroyed() {
		sys.DestroyWindow(w.hwnd)
	}
}

// OnNCDestroy handles WM_NCDESTROY, the last message a window gets. The window
// procedure must return 0.
func (w *Window) OnNCDestroy() { w.life.finishDestroy() }

// iconSlot is WindowState::window_icon or WindowState::taskbar_icon.
//
// WM_SETICON lends the HICON to Windows, which goes on using it until another one
// replaces it or the window is gone. Upstream sends the message first and then drops
// the old icon. Two overlapping calls can finish in another order than Windows
// handled their messages, so until it is certain which icon is installed the slot
// keeps all of them.
type iconSlot struct {
	icon    tao.Icon   // the newest icon, empty for none
	handle  HICON      // its handle
	kept    []tao.Icon // older icons Windows may still use
	sending int        // calls between their first WM_SETICON and their end
	overlap bool       // a call started while another one was sending
}

// take empties the slot and returns every icon in it.
func (s *iconSlot) take() []tao.Icon {
	icons := append(s.kept, s.icon)
	s.icon, s.handle, s.kept = tao.Icon{}, 0, nil
	return icons
}

func closeIcons(icons []tao.Icon) {
	for i := range icons {
		icons[i].Close()
	}
}

// install makes icon, which it takes over, the icon of the native window. w must be
// in an operation.
func (w *Window) install(slot *iconSlot, icon tao.Icon, handle HICON, iconType uintptr) error {
	w.state.mu.Lock()
	slot.kept = append(slot.kept, slot.icon)
	slot.icon, slot.handle = icon, handle
	slot.overlap = slot.sending > 0
	slot.sending++
	w.state.mu.Unlock()

	for {
		sys.SendMessage(w.hwnd, WM_SETICON, iconType, handle)

		w.state.mu.Lock()
		closed := w.isClosed()
		last := slot.sending == 1
		if closed || !last || !slot.overlap {
			slot.sending--
			var replaced []tao.Icon
			if last && !closed {
				replaced, slot.kept = slot.kept, nil
			}
			w.state.mu.Unlock()
			closeIcons(replaced)
			if closed {
				return ErrWindowClosed
			}
			return nil
		}
		// Another call ran meanwhile and left the rest to this one. Send the newest
		// icon again: after that it is the installed one for certain.
		slot.overlap = false
		handle = slot.handle
		w.state.mu.Unlock()
	}
}

// releaseState drops what WindowState owns.
func (w *sharedWindow) releaseState() {
	w.state.mu.Lock()
	icons := append(w.state.windowIcon.take(), w.state.taskbarIcon.take()...)
	mode := w.state.fullscreenMode
	w.state.fullscreenMode = tao.VideoMode{}
	w.state.mu.Unlock()

	closeIcons(icons)
	mode.Close()
}
