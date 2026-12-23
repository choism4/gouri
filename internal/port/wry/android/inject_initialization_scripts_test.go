// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// wry 0.57.4 inject_initialization_scripts.rs tests.
package android

import (
	h "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
	"strings"
	"testing"
)

func TestInjectScriptsIntoHTML(t *testing.T) {
	const doc = "<html><head></head><body>Content</body></html>"
	const script = "console.log('test');"
	for _, tt := range []struct {
		name, body, mime string
		scripts          []string
		expected         string
	}{
		{"no_scripts_returns_original_response", doc, "text/html", nil, doc},
		{"non_html_response_not_modified", `{"key": "value"}`, "application/json", []string{script}, `{"key": "value"}`},
		{"inject_single_script", doc, "text/html", []string{"console.log('injected');"}, "<html><head><script>console.log('injected');</script></head><body>Content</body></html>"},
		{"inject_multiple_scripts", doc, "text/html", []string{"var first = 1;", "let second = 2;", "const third = 3;", "window.test = () => console.log('test');"}, "<html><head><script>var first = 1;</script><script>let second = 2;</script><script>const third = 3;</script><script>window.test = () => console.log('test');</script></head><body>Content</body></html>"},
		{"inject_script_creates_head_if_missing", "<html><body>Content</body></html>", "text/html", []string{script}, "<html><head><script>console.log('test');</script></head><body>Content</body></html>"},
		{"inject_script_creates_html_structure_if_missing", "Just some text", "text/html", []string{script}, "<html><head><script>console.log('test');</script></head><body>Just some text</body></html>"},
		{"csp_header_updated_with_script_hashes", doc, "text/html", []string{script}, "<html><head><script>console.log('test');</script></head><body>Content</body></html>"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := h.NewResponse([]byte(tt.body))
			r.Headers.Insert(contentType, h.MustHeaderValue(tt.mime))
			if tt.name == "csp_header_updated_with_script_hashes" {
				r.Headers.Insert(cspHeader, h.MustHeaderValue("default-src 'self'"))
			}
			var scripts []wry.InitializationScript
			for _, code := range tt.scripts {
				scripts = append(scripts, wry.InitializationScript{Script: code, ForMainFrameOnly: true})
			}
			out := InjectScriptsIntoHTML(r, scripts)
			if string(out.Body) != tt.expected {
				t.Fatal(string(out.Body))
			}
			if tt.name == "csp_header_updated_with_script_hashes" {
				c, _ := out.Headers.Get(cspHeader)
				text, _ := c.ToStr()
				if text != "default-src 'self' script-src 'sha256-3x8DE279hr8o/Aq0dEdH4WApIwn5rbRKhugPzn6Bofw='" {
					t.Fatal(text)
				}
			}
		})
	}
}

func TestBOMDepthAndRepeatedCSP(t *testing.T) {
	const first = "script-src 'self'"
	const last = "default-src 'none'"
	const tags = "<script>A</script><script>B</script>"
	for _, deep := range []bool{false, true} {
		raw := "<!doctype html><html><head><title>t</title></head><body></body></html>"
		if deep {
			raw = strings.Repeat("<div>", 2000)
		}
		r := h.NewResponse([]byte("\uFEFF" + raw))
		r.Headers.Insert(contentType, h.MustHeaderValue("TEXT/HTML; charset=utf-8"))
		r.Headers.Append(cspHeader, h.MustHeaderValue(first))
		r.Headers.Append(cspHeader, h.MustHeaderValue(last))
		out := InjectScriptsIntoHTML(r, []wry.InitializationScript{{Script: "A"}, {Script: "B"}})
		want := "<!DOCTYPE html><html><head>" + tags + "<title>t</title></head><body></body></html>"
		if deep {
			want = tags + raw
		}
		if string(out.Body) != want {
			t.Fatalf("deep=%t %.96s", deep, out.Body)
		}
		original, _ := r.Headers.Get(cspHeader)
		if s, _ := original.ToStr(); s != first {
			t.Fatalf("changed original %s", s)
		}
		headers := out.Headers.GetAll(cspHeader)
		if len(headers) != 2 {
			t.Fatal(headers)
		}
		if s, _ := headers[0].ToStr(); s != "script-src 'sha256-335w5QIVRPSDS77mSp43if68S+gUcN9inK1t2wMyClw=' 'sha256-VZrq0IJk1XldOQlxjN0Fq9SVcuhP5VWQ7vMaiKCP3/0=' 'self'" {
			t.Fatal(s)
		}
		if response, ok := resourceResponse(out); !ok || response.Headers["content-security-policy"] != last {
			t.Fatal(response.Headers)
		}
	}
}
