// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/html2.rs and
// src/pattern/isolation.{rs,js}, using golang.org/x/net/html for HTML5 tree
// construction and serialization (matching html5ever / dom_query 0.28.0).
// Kept separate from the Android Wry injector in PR 200.

// Package html2 implements Tauri's build-time HTML manipulation helpers.
package html2

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"

	"github.com/choism4/gouri/internal/port/rustpath"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// IsolationIframeStyle matches tauri_utils::pattern::isolation::IFRAME_STYLE.
const IsolationIframeStyle = "#__tauri_isolation__ { display: none !important }"

// IsolationJSCodegenTemplate is the rendered IsolationJavascriptCodegen template
// from tauri-utils 2.10.4 src/pattern/isolation.js (no runtime fields substituted).
const IsolationJSCodegenTemplate = `// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

/**
 * IMPORTANT: See ipc.js for the main frame implementation.
 * main frame -> isolation frame = isolation payload
 * isolation frame -> main frame = isolation message
 */

;(async function () {
  /**
   * Sends the message to the isolation frame.
   * @param {any} message
   */
  function sendMessage(message) {
    window.parent.postMessage(message, '*')
  }

  /**
   * @type {string} - The main frame origin.
   */
  const origin = __TEMPLATE_origin__

  /**
   * @type {Uint8Array} - Injected by Tauri during runtime
   */
  const aesGcmKeyRaw = new Uint8Array(__TEMPLATE_runtime_aes_gcm_key__)

  /**
   * @type {CryptoKey}
   */
  const aesGcmKey = await window.crypto.subtle.importKey(
    'raw',
    aesGcmKeyRaw,
    'AES-GCM',
    false,
    ['encrypt']
  )

  /**
   * @param {object} data
   * @return {Promise<{nonce: number[], payload: number[]}>}
   */
  async function encrypt(payload) {
    const algorithm = Object.create(null)
    algorithm.name = 'AES-GCM'
    algorithm.iv = window.crypto.getRandomValues(new Uint8Array(12))

    const { contentType, data } = __RAW_process_ipc_message_fn__(payload)

    const message =
      typeof data === 'string'
        ? new TextEncoder().encode(data)
        : ArrayBuffer.isView(data) || data instanceof ArrayBuffer
          ? data
          : new Uint8Array(data)

    return window.crypto.subtle
      .encrypt(algorithm, aesGcmKey, message)
      .then((payload) => {
        const result = Object.create(null)
        result.nonce = Array.from(new Uint8Array(algorithm.iv))
        result.payload = Array.from(new Uint8Array(payload))
        result.contentType = contentType
        return result
      })
  }

  /**
   * Detects if a message event is a valid isolation message.
   *
   * @param {MessageEvent<object>} event - a message event that is expected to be an isolation message
   * @return {boolean} - if the event was a valid isolation message
   */
  function isIsolationMessage(data) {
    if (typeof data === 'object' && typeof data.payload === 'object') {
      const keys = data.payload ? Object.keys(data.payload) : []
      return (
        keys.length > 0
        && keys.every(
          (key) => key === 'nonce' || key === 'payload' || key === 'contentType'
        )
      )
    }
    return false
  }

  /**
   * Detect if a message event is a valid isolation payload.
   *
   * @param {MessageEvent<object>} event - a message event that is expected to be an isolation payload
   * @return boolean
   */
  function isIsolationPayload(data) {
    return (
      typeof data === 'object'
      && 'callback' in data
      && 'error' in data
      && !isIsolationMessage(data)
    )
  }

  /**
   * Handle incoming payload events.
   * @param {MessageEvent<any>} event
   */
  async function payloadHandler(event) {
    if (event.origin !== origin || !isIsolationPayload(event.data)) {
      return
    }

    let data = event.data

    if (typeof window.__TAURI_ISOLATION_HOOK__ === 'function') {
      // await even if it's not async so that we can support async ones
      data = await window.__TAURI_ISOLATION_HOOK__(data)
    }

    const message = Object.create(null)
    message.cmd = data.cmd
    message.callback = data.callback
    message.error = data.error
    message.options = data.options
    message.payload = await encrypt(data.payload)
    sendMessage(message)
  }

  window.addEventListener('message', payloadHandler, false)

  /**
   * @type {number} - How many milliseconds to wait between ready checks
   */
  const readyIntervalMs = 50

  /**
   * Wait until this Isolation context is ready to receive messages, and let the main frame know.
   */
  function waitUntilReady() {
    // consider either a function or an explicitly set null value as the ready signal
    if (
      typeof window.__TAURI_ISOLATION_HOOK__ === 'function'
      || window.__TAURI_ISOLATION_HOOK__ === null
    ) {
      sendMessage('__TAURI_ISOLATION_READY__')
    } else {
      setTimeout(waitUntilReady, readyIntervalMs)
    }
  }

  setTimeout(waitUntilReady, readyIntervalMs)
})()

document.currentScript?.remove()
`

// FromUTF8Lossy replaces each invalid UTF-8 maximal subpart with U+FFFD,
// matching Rust's String::from_utf8_lossy.
func FromUTF8Lossy(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var out strings.Builder
	out.Grow(len(b))
	for i := 0; i < len(b); {
		if b[i] < utf8.RuneSelf {
			out.WriteByte(b[i])
			i++
			continue
		}
		r, size := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || size != 1 {
			out.Write(b[i : i+size])
			i += size
			continue
		}
		// Advance across the maximal valid prefix of a truncated multibyte sequence.
		subpart := 1
		b0 := b[i]
		if b0 >= 0xc2 && b0 <= 0xdf {
			subpart = 1
		} else if b0 >= 0xe0 && b0 <= 0xef && i+1 < len(b) {
			b1 := b[i+1]
			valid2 := (b0 == 0xe0 && b1 >= 0xa0 && b1 <= 0xbf) ||
				(b0 == 0xed && b1 >= 0x80 && b1 <= 0x9f) ||
				(b0 != 0xe0 && b0 != 0xed && b1 >= 0x80 && b1 <= 0xbf)
			if valid2 {
				subpart = 2
			}
		} else if b0 >= 0xf0 && b0 <= 0xf4 && i+1 < len(b) {
			b1 := b[i+1]
			valid2 := (b0 == 0xf0 && b1 >= 0x90 && b1 <= 0xbf) ||
				(b0 == 0xf4 && b1 >= 0x80 && b1 <= 0x8f) ||
				(b0 >= 0xf1 && b0 <= 0xf3 && b1 >= 0x80 && b1 <= 0xbf)
			if valid2 {
				subpart = 2
				if i+2 < len(b) && b[i+2] >= 0x80 && b[i+2] <= 0xbf {
					subpart = 3
				}
			}
		}
		out.WriteRune(utf8.RuneError)
		i += subpart
	}
	return out.String()
}

// ParseDoc parses an HTML string using HTML5 tree construction
// (golang.org/x/net/html) with scripting disabled and one leading U+FEFF
// stripped, matching tauri_utils::html2::parse_doc / html5ever.
func ParseDoc(src string) (*html.Node, error) {
	src = strings.TrimPrefix(src, "\ufeff")
	return html.ParseWithOptions(strings.NewReader(src), html.ParseOptionEnableScripting(false))
}

// SerializeDoc serializes doc to HTML bytes matching dom_query / html5ever.
// Uses golang.org/x/net/html for tree construction while matching html5ever's
// serialization rules: no trailing slash on void elements, literal `'` in
// double-quoted attributes (not `&#39;`), `&nbsp;` for U+00A0 in normal text
// and attribute values, and unescaped raw-text element bodies.
func SerializeDoc(doc *html.Node) []byte {
	var b strings.Builder
	serializeNode(&b, doc)
	return []byte(b.String())
}

var htmlVoidElements = map[string]bool{
	"area": true, "base": true, "basefont": true, "bgsound": true,
	"br": true, "col": true, "embed": true, "frame": true,
	"hr": true, "img": true, "input": true, "keygen": true,
	"link": true, "meta": true, "param": true, "source": true,
	"track": true, "wbr": true,
}

func isRawTextTag(tag string) bool {
	switch tag {
	case "script", "style", "xmp", "iframe", "noembed", "noframes", "plaintext":
		return true
	}
	return false
}

func serializeNode(b *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.DocumentNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			serializeNode(b, c)
		}
	case html.DoctypeNode:
		b.WriteString("<!DOCTYPE ")
		b.WriteString(n.Data)
		b.WriteByte('>')
	case html.CommentNode:
		b.WriteString("<!--")
		b.WriteString(n.Data)
		b.WriteString("-->")
	case html.TextNode:
		if n.Parent != nil && n.Parent.Type == html.ElementNode && n.Parent.Namespace == "" && isRawTextTag(n.Parent.Data) {
			b.WriteString(n.Data)
		} else {
			writeEscapedText(b, n.Data)
		}
	case html.ElementNode:
		b.WriteByte('<')
		b.WriteString(n.Data)
		for _, a := range n.Attr {
			b.WriteByte(' ')
			if a.Namespace != "" {
				b.WriteString(a.Namespace)
				b.WriteByte(':')
			}
			b.WriteString(a.Key)
			b.WriteString(`="`)
			writeEscapedAttr(b, a.Val)
			b.WriteByte('"')
		}
		b.WriteByte('>')
		if n.Namespace == "" && htmlVoidElements[n.Data] {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			serializeNode(b, c)
		}
		b.WriteString("</")
		b.WriteString(n.Data)
		b.WriteByte('>')
	}
}

func writeEscapedText(b *strings.Builder, s string) {
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '\u00a0':
			b.WriteString("&nbsp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(r)
		}
	}
}

func writeEscapedAttr(b *strings.Builder, s string) {
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '\u00a0':
			b.WriteString("&nbsp;")
		case '"':
			b.WriteString("&quot;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(r)
		}
	}
}

// NormalizeScriptForCSP matches tauri_utils::html2::normalize_script_for_csp:
// CRLF -> LF and lone CR -> LF.
func NormalizeScriptForCSP(input []byte) []byte {
	out := make([]byte, 0, len(input))
	for i := 0; i < len(input); i++ {
		if input[i] == '\r' {
			if i+1 < len(input) && input[i+1] == '\n' {
				out = append(out, '\n')
				i++
			} else {
				out = append(out, '\n')
			}
			continue
		}
		out = append(out, input[i])
	}
	return out
}

func getAttr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func setAttr(n *html.Node, key, val string) {
	for i := range n.Attr {
		if n.Attr[i].Key == key {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

func removeAttr(n *html.Node, key string) {
	for i := range n.Attr {
		if n.Attr[i].Key == key {
			n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
			return
		}
	}
}

func setElementText(n *html.Node, s string) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		n.RemoveChild(c)
		c = next
	}
	if s != "" {
		n.AppendChild(&html.Node{Type: html.TextNode, Data: s})
	}
}

func elementText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
			return
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// walkSelectorElements walks HTML elements in document order, skipping the
// contents of <template> elements (matching dom_query / browsers where
// document.select does not pierce template content fragments).
func walkSelectorElements(n *html.Node, fn func(*html.Node)) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			fn(c)
			if c.Namespace == "" && c.Data == "template" {
				continue
			}
		}
		walkSelectorElements(c, fn)
	}
}

func findElement(n *html.Node, tag string) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == tag {
			return c
		}
		if found := findElement(c, tag); found != nil {
			return found
		}
	}
	return nil
}

func ensureHead(doc *html.Node) *html.Node {
	if h := findElement(doc, "head"); h != nil {
		return h
	}
	htmlElem := findElement(doc, "html")
	if htmlElem == nil {
		htmlElem = &html.Node{Type: html.ElementNode, Data: "html"}
		doc.AppendChild(htmlElem)
	}
	head := &html.Node{Type: html.ElementNode, Data: "head"}
	htmlElem.InsertBefore(head, htmlElem.FirstChild)
	return head
}

// InjectNonceToken matches tauri_utils::html2::inject_nonce_token.
func InjectNonceToken(doc *html.Node, modifyScriptSrc, modifyStyleSrc bool) {
	if modifyScriptSrc {
		walkSelectorElements(doc, func(e *html.Node) {
			if e.Data != "script" {
				return
			}
			src, hasSrc := getAttr(e, "src")
			if !hasSrc || !strings.HasPrefix(src, "http") {
				return
			}
			if _, hasNonce := getAttr(e, "nonce"); hasNonce {
				return
			}
			setAttr(e, "nonce", tauriutils.ScriptNonceToken)
		})
	}
	if modifyStyleSrc {
		walkSelectorElements(doc, func(e *html.Node) {
			if e.Data != "style" {
				return
			}
			if _, hasNonce := getAttr(e, "nonce"); hasNonce {
				return
			}
			setAttr(e, "nonce", tauriutils.StyleNonceToken)
		})
	}
}

// InjectCSP matches tauri_utils::html2::inject_csp.
func InjectCSP(doc *html.Node, csp string) {
	head := ensureHead(doc)
	meta := &html.Node{
		Type: html.ElementNode,
		Data: "meta",
		Attr: []html.Attribute{
			{Key: "http-equiv", Val: "Content-Security-Policy"},
			{Key: "content", Val: csp},
		},
	}
	head.AppendChild(meta)
}

// AppendScriptToHead matches tauri_utils::html2::append_script_to_head.
func AppendScriptToHead(doc *html.Node, script string) {
	head := ensureHead(doc)
	el := &html.Node{Type: html.ElementNode, Data: "script"}
	setElementText(el, script)
	head.InsertBefore(el, head.FirstChild)
}

// InjectCodegenIsolationScript matches tauri_utils::html2::inject_codegen_isolation_script.
func InjectCodegenIsolationScript(doc *html.Node) {
	head := ensureHead(doc)
	script := &html.Node{
		Type: html.ElementNode,
		Data: "script",
		Attr: []html.Attribute{{Key: "nonce", Val: tauriutils.ScriptNonceToken}},
	}
	setElementText(script, IsolationJSCodegenTemplate)
	head.InsertBefore(script, head.FirstChild)
}

// SelectScriptTextsNotEmpty returns text contents of every <script:not(:empty)>
// outside <template> elements, matching document.select("script:not(:empty)").
func SelectScriptTextsNotEmpty(doc *html.Node) []string {
	var out []string
	walkSelectorElements(doc, func(e *html.Node) {
		if e.Data != "script" {
			return
		}
		txt := elementText(e)
		if strings.TrimSpace(txt) == "" {
			return
		}
		out = append(out, txt)
	})
	return out
}

// InlineIsolation matches tauri_utils::html2::inline_isolation using sys.Join
// (preserving `..` components after symlinks instead of cleaning early).
func InlineIsolation(doc *html.Node, dir string, sys rustpath.System) error {
	var errOut error
	walkSelectorElements(doc, func(e *html.Node) {
		if errOut != nil || e.Data != "script" {
			return
		}
		src, ok := getAttr(e, "src")
		if !ok {
			return
		}
		rel := src
		if sys.HasRoot(src) {
			stripped, ok := sys.StripPrefix(src, "/")
			if !ok {
				errOut = fmt.Errorf("Tauri \"Isolation\" Pattern only supports relative or absolute (`/`) paths.")
				return
			}
			rel = stripped
		}
		target := sys.Join(dir, rel)
		content, err := os.ReadFile(target)
		if err != nil {
			errOut = fmt.Errorf("unable to find isolation file %s: %w", target, err)
			return
		}
		setElementText(e, string(content))
		removeAttr(e, "src")
	})
	return errOut
}
