// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import "sync/atomic"

// CommittedPage is what WebKitGTK knows about the page behind a request. It is an extension of the requests that
// the message handler and the custom protocol handlers of a web view get, read when the engine delivers them:
//
//	page, ok := http.GetExtension[webkitgtk.CommittedPage](request.Extensions)
//
// Not part of wry. The address in the request of a message is the one of the web view, as upstream, and during a
// navigation that can be the one asked for. This one is of the last page that was committed. Without a committed
// page there is no extension.
//
// It does not say which frame sent the request, and WebKitGTK does not tell. It does not say either that the
// initialization scripts have run in the page.
type CommittedPage struct {
	// URL is the address at the last commit of the main frame. A change without a commit, as with
	// history.pushState, is not followed; it cannot change the origin.
	URL string
	// Generation counts the commits of the web view, from 1.
	Generation uint64

	current *atomic.Uint64 // the generation of the web view now; 0 when it is gone
}

// IsCurrent reports whether the web view still shows this page: no newer commit, not closed, not destroyed. It may
// be called on any thread.
func (p CommittedPage) IsCurrent() bool {
	return p.current != nil && p.Generation != 0 && p.current.Load() == p.Generation
}
