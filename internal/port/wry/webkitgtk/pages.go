// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/http"
	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
)

// viewPage is the committed page of one web view. All but current is for the thread of GTK only.
type viewPage struct {
	download func(ID)
	url      string
	commits  uint64
	current  atomic.Uint64 // commits, and 0 when the web view is gone
}

// pages has the web views that are not destroyed.
var pages = map[ID]*viewPage{}

// trackPages follows the commits of a web view until it is destroyed: by Close, or with its parent. That takes the
// handlers away too, so no commit comes after it.
func trackPages(webview ID) {
	v := &viewPage{}
	pages[webview] = v
	sys.OnDisposed(webview, func() {
		v.download = nil
		v.current.Store(0)
		delete(pages, webview)
	})
	sys.OnLoadChanged(webview, func(event int) {
		if event != native.LoadCommitted {
			return
		}
		v.url, _ = sys.ViewURI(webview)
		v.commits++
		v.current.Store(v.commits)
	})
}

// withPage puts the CommittedPage of a web view into a request, if it has one.
func withPage(builder *http.RequestBuilder, webview ID) *http.RequestBuilder {
	if v := pages[webview]; v != nil && v.commits != 0 {
		return builder.Extension(CommittedPage{URL: v.url, Generation: v.commits, current: &v.current})
	}
	return builder
}
