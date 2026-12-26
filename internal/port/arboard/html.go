// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Copyright 2022 The Arboard contributors
//
// Translated from arboard 3.7.0, src/platform/windows.rs (wrap_html) and src/platform/osx.rs (Set::html).

package arboard

import "fmt"

// wrapHTML makes what Windows calls "HTML Format": the page with the places of its parts before it.
func wrapHTML(content string) string {
	const (
		head      = "Version:0.9\r\nStartHTML:%010d\r\nEndHTML:%010d\r\nStartFragment:%010d\r\nEndFragment:%010d"
		headLen   = len(head) - 4*len("%010d") + 4*10
		startFrag = "\r\n<html>\r\n<body>\r\n<!--StartFragment-->\r\n"
		endFrag   = "\r\n<!--EndFragment-->\r\n</body>\r\n</html>"
	)
	frag := headLen + len(startFrag)
	end := frag + len(content)
	return fmt.Sprintf(head, headLen+2, end+len(endFrag), frag, end) + startFrag + content + endFrag
}

// appleHTML says that the text is UTF-8, as it may be interpreted as Windows Latin 1 otherwise. See
// https://bugzilla.mozilla.org/show_bug.cgi?id=466599 and https://bugs.chromium.org/p/chromium/issues/detail?id=11957
func appleHTML(content string) string {
	return `<html><head><meta http-equiv="content-type" content="text/html; charset=utf-8"></head><body>` + content + `</body></html>`
}
