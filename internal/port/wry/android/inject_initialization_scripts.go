// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Translated from wry 0.57.4 src/inject_initialization_scripts.rs.
package android

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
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
	raw := bytes.TrimPrefix(r.Body, []byte("\uFEFF"))
	var body bytes.Buffer
	if err := renderWithScripts(&body, raw, scripts); err != nil {
		slog.Warn("wry: HTML injection failed, prepending scripts", "error", err)
		body.Reset()
		offset := afterDoctype(raw)
		body.Write(raw[:offset])
		for _, script := range scripts {
			body.WriteString("<script>" + script.Script + "</script>")
		}
		body.Write(raw[offset:])
	}
	policy, has := r.Headers.Get(cspHeader)
	var hashes []string
	for i := len(scripts) - 1; i >= 0; i-- {
		code := scripts[i].Script
		if has {
			digest := sha256.Sum256([]byte(code))
			hashes = append(hashes, "'sha256-"+base64.StdEncoding.EncodeToString(digest[:])+"'")
		}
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
		others := r.Headers.GetAll(cspHeader)[1:]
		r.Headers = r.Headers.Clone()
		r.Headers.Insert(cspHeader, value)
		for _, other := range others {
			r.Headers.Append(cspHeader, other)
		}
	}
	r.Body = body.Bytes()
	return r
}

// Keep the document mode even if tree construction reaches the depth limit.
// Tokenize the prologue only, preserving its spelling, whitespace and comments.
func afterDoctype(raw []byte) int {
	z := html.NewTokenizer(bytes.NewReader(raw))
	end := 0
	for {
		kind := z.Next()
		end += len(z.Raw())
		switch kind {
		case html.DoctypeToken:
			return end
		case html.CommentToken:
		case html.TextToken:
			if len(bytes.Trim(z.Raw(), " \t\n\r\f")) != 0 {
				return 0
			}
		default:
			return 0
		}
	}
}

func renderWithScripts(body *bytes.Buffer, raw []byte, scripts []wry.InitializationScript) error {
	doc, err := html.ParseWithOptions(bytes.NewReader(bytes.ToValidUTF8(raw, []byte("\uFFFD"))), html.ParseOptionEnableScripting(false))
	if err != nil {
		return err
	}
	// dom_query parses with scripting disabled. Its serializer emits only
	// the text remaining after parsing, even when a reload consumes another LF.
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode || node.Namespace != "" {
			continue
		}
		switch node.DataAtom {
		case atom.Pre, atom.Listing, atom.Textarea:
			if c := node.FirstChild; c != nil && c.Type == html.TextNode && strings.HasPrefix(c.Data, "\n") {
				// An empty text node suppresses x/net/html's compensating LF.
				node.InsertBefore(&html.Node{Type: html.TextNode}, c)
			}
		case atom.Noscript:
			// Render treats noscript as raw text. Preserve escaped text in the
			// scripting-disabled tree so it cannot become an end tag on reload.
			for c := node.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.TextNode {
					c.Data = html.EscapeString(c.Data)
				}
			}
		}
	}
	for head := range doc.Descendants() {
		if head.Type != html.ElementNode || head.DataAtom != atom.Head {
			continue
		}
		for i := len(scripts) - 1; i >= 0; i-- {
			tag := &html.Node{Type: html.ElementNode, DataAtom: atom.Script, Data: "script"}
			tag.AppendChild(&html.Node{Type: html.TextNode, Data: scripts[i].Script})
			head.InsertBefore(tag, head.FirstChild)
		}
		return html.Render(body, doc)
	}
	return errors.New("missing HTML head")
}
