// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated subset of tauri-utils 2.10.4, src/html2.rs and
// src/pattern/isolation.{rs,js}, used by embedded_assets.go and context.go.
// (Not a separate tauri-codegen source file; implemented with stdlib only so
// no external HTML parser dependency is added to go.mod.)

package tauricodegen

import (
	"html"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// isolationIframeStyle matches tauri_utils::pattern::isolation::IFRAME_STYLE.
const isolationIframeStyle = "#__tauri_isolation__ { display: none !important }"

// isolationJSCodegenTemplate is the rendered IsolationJavascriptCodegen template
// from tauri-utils 2.10.4 src/pattern/isolation.js (no runtime fields substituted).
// Verified byte-for-byte against the Rust oracle in testdata.
const isolationJSCodegenTemplate = `// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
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

// normalizeScriptForCSP matches tauri_utils::html2::normalize_script_for_csp:
// CRLF -> LF and lone CR -> LF.
func normalizeScriptForCSP(input []byte) []byte {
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

type htmlNodeKind uint8

const (
	nodeDocument htmlNodeKind = iota
	nodeDoctype
	nodeElement
	nodeText
	nodeComment
)

type htmlAttr struct {
	name  string
	value string
}

type htmlNode struct {
	kind     htmlNodeKind
	tag      string
	attrs    []htmlAttr
	text     string
	children []*htmlNode
	parent   *htmlNode
}

func (n *htmlNode) getAttr(name string) (string, bool) {
	for _, a := range n.attrs {
		if a.name == name {
			return a.value, true
		}
	}
	return "", false
}

func (n *htmlNode) setAttr(name, val string) {
	for i := range n.attrs {
		if n.attrs[i].name == name {
			n.attrs[i].value = val
			return
		}
	}
	n.attrs = append(n.attrs, htmlAttr{name: name, value: val})
}

func (n *htmlNode) removeAttr(name string) {
	for i := range n.attrs {
		if n.attrs[i].name == name {
			n.attrs = append(n.attrs[:i], n.attrs[i+1:]...)
			return
		}
	}
}

func (n *htmlNode) appendChild(child *htmlNode) {
	child.parent = n
	n.children = append(n.children, child)
}

func (n *htmlNode) prependChild(child *htmlNode) {
	child.parent = n
	n.children = append([]*htmlNode{child}, n.children...)
}

func (n *htmlNode) setText(s string) {
	n.children = []*htmlNode{{kind: nodeText, text: s, parent: n}}
}

func (n *htmlNode) innerText() string {
	var b strings.Builder
	var walk func(*htmlNode)
	walk = func(cur *htmlNode) {
		if cur.kind == nodeText {
			b.WriteString(cur.text)
			return
		}
		for _, c := range cur.children {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

var htmlVoidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

func isRawTextElement(tag string) bool {
	return tag == "script" || tag == "style"
}

func parseDoc(src string) *htmlNode {
	// HTML5 input stream preprocessing: normalize CRLF and lone CR to LF
	// (matching html5ever / dom_query 0.28.0).
	src = string(normalizeScriptForCSP([]byte(src)))
	doc := &htmlNode{kind: nodeDocument}
	stack := []*htmlNode{doc}
	top := func() *htmlNode { return stack[len(stack)-1] }

	i := 0
	n := len(src)
	for i < n {
		if src[i] != '<' {
			j := strings.IndexByte(src[i:], '<')
			if j < 0 {
				j = n - i
			}
			txt := html.UnescapeString(src[i : i+j])
			if txt != "" {
				top().appendChild(&htmlNode{kind: nodeText, text: txt})
			}
			i += j
			continue
		}

		// Comment
		if strings.HasPrefix(src[i:], "<!--") {
			end := strings.Index(src[i+4:], "-->")
			if end < 0 {
				top().appendChild(&htmlNode{kind: nodeComment, text: src[i+4:]})
				break
			}
			top().appendChild(&htmlNode{kind: nodeComment, text: src[i+4 : i+4+end]})
			i += 4 + end + 3
			continue
		}

		// Doctype
		if len(src[i:]) >= 9 && strings.EqualFold(src[i:i+9], "<!doctype") {
			end := strings.IndexByte(src[i:], '>')
			if end < 0 {
				break
			}
			top().appendChild(&htmlNode{kind: nodeDoctype, text: "<!DOCTYPE html>"})
			i += end + 1
			continue
		}

		// End tag
		if i+1 < n && src[i+1] == '/' {
			end := strings.IndexByte(src[i:], '>')
			if end < 0 {
				break
			}
			tag := strings.ToLower(strings.TrimSpace(src[i+2 : i+end]))
			i += end + 1
			for k := len(stack) - 1; k > 0; k-- {
				if stack[k].tag == tag {
					stack = stack[:k]
					break
				}
			}
			continue
		}

		// Start tag
		if i+1 < n && isASCIIAlpha(src[i+1]) {
			tag, attrs, selfClosing, next := parseStartTag(src, i)
			if next <= i {
				i++
				continue
			}
			i = next
			elem := &htmlNode{kind: nodeElement, tag: tag, attrs: attrs}
			top().appendChild(elem)

			if htmlVoidElements[tag] || selfClosing {
				continue
			}
			if isRawTextElement(tag) {
				// Read raw text until matching </tag (case-insensitive)
				closeIdx := findRawTextClose(src, i, tag)
				if closeIdx < 0 {
					raw := src[i:]
					if raw != "" {
						elem.appendChild(&htmlNode{kind: nodeText, text: raw})
					}
					break
				}
				raw := src[i:closeIdx]
				if raw != "" {
					elem.appendChild(&htmlNode{kind: nodeText, text: raw})
				}
				gt := strings.IndexByte(src[closeIdx:], '>')
				if gt < 0 {
					break
				}
				i = closeIdx + gt + 1
				continue
			}
			stack = append(stack, elem)
			continue
		}

		// Stray '<'
		top().appendChild(&htmlNode{kind: nodeText, text: "<"})
		i++
	}

	normalizeHTMLTree(doc)
	return doc
}

func findRawTextClose(src string, start int, tag string) int {
	needle := "</" + tag
	pos := start
	for pos < len(src) {
		idx := indexFold(src[pos:], needle)
		if idx < 0 {
			return -1
		}
		at := pos + idx
		after := at + len(needle)
		if after < len(src) {
			c := src[after]
			if c == '>' || c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '/' {
				return at
			}
		}
		pos = after
	}
	return -1
}

func indexFold(haystack, needle string) int {
	if len(needle) == 0 {
		return 0
	}
	limit := len(haystack) - len(needle)
	for i := 0; i <= limit; i++ {
		if strings.EqualFold(haystack[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

func parseStartTag(src string, start int) (string, []htmlAttr, bool, int) {
	n := len(src)
	i := start + 1
	tagStart := i
	for i < n && !isHTMLSpace(src[i]) && src[i] != '>' && src[i] != '/' {
		i++
	}
	tag := strings.ToLower(src[tagStart:i])
	var attrs []htmlAttr
	selfClosing := false

	for i < n {
		for i < n && isHTMLSpace(src[i]) {
			i++
		}
		if i >= n {
			break
		}
		if src[i] == '>' {
			i++
			break
		}
		if src[i] == '/' {
			if i+1 < n && src[i+1] == '>' {
				selfClosing = true
				i += 2
				break
			}
			i++
			continue
		}
		nameStart := i
		for i < n && !isHTMLSpace(src[i]) && src[i] != '=' && src[i] != '>' && src[i] != '/' {
			i++
		}
		attrName := strings.ToLower(src[nameStart:i])
		for i < n && isHTMLSpace(src[i]) {
			i++
		}
		attrVal := ""
		if i < n && src[i] == '=' {
			i++
			for i < n && isHTMLSpace(src[i]) {
				i++
			}
			if i < n && (src[i] == '"' || src[i] == '\'') {
				q := src[i]
				i++
				valStart := i
				for i < n && src[i] != q {
					i++
				}
				attrVal = html.UnescapeString(src[valStart:i])
				if i < n {
					i++
				}
			} else {
				valStart := i
				for i < n && !isHTMLSpace(src[i]) && src[i] != '>' {
					i++
				}
				attrVal = html.UnescapeString(src[valStart:i])
			}
		}
		if attrName != "" {
			exists := false
			for _, existing := range attrs {
				if existing.name == attrName {
					exists = true
					break
				}
			}
			if !exists {
				attrs = append(attrs, htmlAttr{name: attrName, value: attrVal})
			}
		}
	}
	return tag, attrs, selfClosing, i
}

// normalizeHTMLTree ensures html, head, and body exist like html5ever/dom_query.
func normalizeHTMLTree(doc *htmlNode) {
	var htmlElem *htmlNode
	for _, c := range doc.children {
		if c.kind == nodeElement && c.tag == "html" {
			htmlElem = c
			break
		}
	}
	if htmlElem == nil {
		htmlElem = &htmlNode{kind: nodeElement, tag: "html"}
		var kept []*htmlNode
		var moved []*htmlNode
		for _, c := range doc.children {
			if c.kind == nodeDoctype || c.kind == nodeComment {
				kept = append(kept, c)
			} else {
				moved = append(moved, c)
			}
		}
		for _, m := range moved {
			htmlElem.appendChild(m)
		}
		kept = append(kept, htmlElem)
		htmlElem.parent = doc
		doc.children = kept
	}

	var headElem, bodyElem *htmlNode
	for _, c := range htmlElem.children {
		if c.kind == nodeElement && c.tag == "head" && headElem == nil {
			headElem = c
		} else if c.kind == nodeElement && c.tag == "body" && bodyElem == nil {
			bodyElem = c
		}
	}
	if headElem == nil {
		headElem = &htmlNode{kind: nodeElement, tag: "head"}
		htmlElem.prependChild(headElem)
	}
	if bodyElem == nil {
		bodyElem = &htmlNode{kind: nodeElement, tag: "body"}
		// Move non-head, non-body children into body (matching html5ever implicit body).
		var stay []*htmlNode
		for _, c := range htmlElem.children {
			if c == headElem {
				stay = append(stay, c)
			} else {
				bodyElem.appendChild(c)
			}
		}
		bodyElem.parent = htmlElem
		htmlElem.children = append(stay, bodyElem)
	}
	// Trim whitespace-only leading text inside body if no non-head nodes were moved
	_ = bodyElem
}

func (n *htmlNode) findElement(tag string) *htmlNode {
	for _, c := range n.children {
		if c.kind == nodeElement && c.tag == tag {
			return c
		}
		if found := c.findElement(tag); found != nil {
			return found
		}
	}
	return nil
}

func (n *htmlNode) walkElements(fn func(*htmlNode)) {
	for _, c := range n.children {
		if c.kind == nodeElement {
			fn(c)
		}
		c.walkElements(fn)
	}
}

func ensureHead(doc *htmlNode) *htmlNode {
	if h := doc.findElement("head"); h != nil {
		return h
	}
	htmlElem := doc.findElement("html")
	if htmlElem == nil {
		htmlElem = &htmlNode{kind: nodeElement, tag: "html"}
		doc.appendChild(htmlElem)
	}
	head := &htmlNode{kind: nodeElement, tag: "head"}
	htmlElem.prependChild(head)
	return head
}

func serializeDoc(doc *htmlNode) []byte {
	var b strings.Builder
	var write func(*htmlNode)
	write = func(n *htmlNode) {
		switch n.kind {
		case nodeDocument:
			for _, c := range n.children {
				write(c)
			}
		case nodeDoctype:
			b.WriteString(n.text)
		case nodeComment:
			b.WriteString("<!--")
			b.WriteString(n.text)
			b.WriteString("-->")
		case nodeText:
			if n.parent != nil && isRawTextElement(n.parent.tag) {
				b.WriteString(n.text)
			} else {
				b.WriteString(escapeHTMLText(n.text))
			}
		case nodeElement:
			b.WriteByte('<')
			b.WriteString(n.tag)
			for _, a := range n.attrs {
				b.WriteByte(' ')
				b.WriteString(a.name)
				b.WriteString(`="`)
				b.WriteString(escapeHTMLAttr(a.value))
				b.WriteByte('"')
			}
			b.WriteByte('>')
			if htmlVoidElements[n.tag] {
				return
			}
			for _, c := range n.children {
				write(c)
			}
			b.WriteString("</")
			b.WriteString(n.tag)
			b.WriteByte('>')
		}
	}
	write(doc)
	return []byte(b.String())
}

func escapeHTMLText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func escapeHTMLAttr(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func isASCIIAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isHTMLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

// injectNonceToken matches tauri_utils::html2::inject_nonce_token.
func injectNonceToken(doc *htmlNode, disabled DisabledCSPModificationKind) {
	if disabled.CanModify("script-src") {
		doc.walkElements(func(e *htmlNode) {
			if e.tag != "script" {
				return
			}
			src, hasSrc := e.getAttr("src")
			if !hasSrc || !strings.HasPrefix(src, "http") {
				return
			}
			if _, hasNonce := e.getAttr("nonce"); hasNonce {
				return
			}
			e.setAttr("nonce", tauriutils.ScriptNonceToken)
		})
	}
	if disabled.CanModify("style-src") {
		doc.walkElements(func(e *htmlNode) {
			if e.tag != "style" {
				return
			}
			if _, hasNonce := e.getAttr("nonce"); hasNonce {
				return
			}
			e.setAttr("nonce", tauriutils.StyleNonceToken)
		})
	}
}

// injectCodegenIsolationScript matches tauri_utils::html2::inject_codegen_isolation_script.
func injectCodegenIsolationScript(doc *htmlNode) {
	head := ensureHead(doc)
	script := &htmlNode{
		kind:  nodeElement,
		tag:   "script",
		attrs: []htmlAttr{{name: "nonce", value: tauriutils.ScriptNonceToken}},
	}
	script.setText(isolationJSCodegenTemplate)
	head.prependChild(script)
}

// inlineIsolation matches tauri_utils::html2::inline_isolation, returning an
// error instead of panicking on invalid paths or missing files.
func inlineIsolation(doc *htmlNode, dir string) error {
	var errOut error
	doc.walkElements(func(e *htmlNode) {
		if errOut != nil || e.tag != "script" {
			return
		}
		src, ok := e.getAttr("src")
		if !ok {
			return
		}
		rel := src
		if strings.HasPrefix(src, "/") {
			rel = strings.TrimPrefix(src, "/")
		} else if filepath.IsAbs(src) {
			errOut = &EmbeddedAssetsError{
				Kind:    ErrIsolation,
				Message: "Tauri \"Isolation\" Pattern only supports relative or absolute (`/`) paths.",
			}
			return
		}
		target := filepath.Join(dir, filepath.FromSlash(rel))
		content, err := os.ReadFile(target)
		if err != nil {
			errOut = &EmbeddedAssetsError{
				Kind:    ErrIsolation,
				Path:    target,
				Message: "unable to find isolation file",
				Err:     err,
			}
			return
		}
		e.setText(string(content))
		e.removeAttr("src")
	})
	return errOut
}
