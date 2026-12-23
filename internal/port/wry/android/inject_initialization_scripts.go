// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Translated from wry 0.57.4 src/inject_initialization_scripts.rs.
package android

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"strings"

	h "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var contentType = h.MustParseHeaderName("content-type")
var cspHeader = h.MustParseHeaderName("content-security-policy")

func InjectScriptsIntoHTML(r wry.Response[[]byte], scripts []wry.InitializationScript) wry.Response[[]byte] {
	if len(scripts) == 0 || r.Headers == nil {
		return r
	}
	ct, ok := r.Headers.Get(contentType)
	if !ok {
		return r
	}
	mime, err := ct.ToStr()
	if err != nil || !strings.HasPrefix(strings.ToLower(mime), "text/html") {
		return r
	}
	doc, err := html.Parse(bytes.NewReader(bytes.ToValidUTF8(r.Body, []byte("\uFFFD"))))
	if err != nil {
		return r
	}
	var head *html.Node
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.DataAtom == atom.Head {
			head = n
			break
		}
	}
	if head == nil {
		return r
	}
	policy, has := r.Headers.Get(cspHeader)
	var hashes []string
	for i := len(scripts) - 1; i >= 0; i-- {
		code := scripts[i].Script
		tag := &html.Node{Type: html.ElementNode, DataAtom: atom.Script, Data: "script"}
		tag.AppendChild(&html.Node{Type: html.TextNode, Data: code})
		head.InsertBefore(tag, head.FirstChild)
		if has {
			digest := sha256.Sum256([]byte(code))
			hashes = append(hashes, "'sha256-"+base64.StdEncoding.EncodeToString(digest[:])+"'")
		}
	}
	var body bytes.Buffer
	if html.Render(&body, doc) != nil {
		return r
	}
	if has {
		text, err := policy.ToStr()
		if err != nil {
			return r
		}
		directive := "script-src " + strings.Join(hashes, " ")
		if strings.Contains(text, "script-src") {
			text = strings.ReplaceAll(text, "script-src", directive)
		} else {
			text += " " + directive
		}
		value, err := h.ParseHeaderValue(text)
		if err != nil {
			return r
		}
		r.Headers = r.Headers.Clone()
		r.Headers.Insert(cspHeader, value)
	}
	r.Body = body.Bytes()
	return r
}
