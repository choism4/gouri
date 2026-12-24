// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// A webview on a phone gets its pages from the development server: the address with its query, the
// certificate of the program, and an error of the server as an answer.
func TestDevServer(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, r.URL.RequestURI(), " ", r.Header.Get("X-Asked"))
	}))
	defer server.Close()
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	address := server.URL + "/"
	m := &AppManager{context: &Context{Dev: true, DevRootCertificate: certificate}}
	m.context.Config = tauriutils.DefaultConfig()
	m.context.Config.Build.DevURL = &address
	ask := func(origin string) protocol.Response {
		t.Helper()
		d, err := newDevServer(m, origin)
		if err != nil {
			t.Fatal(err)
		}
		hook := func(_ protocol.Request, r *protocol.Response) { r.AddHeader("X-Hook", "ran") }
		return protocol.GetTauriResponse(d, origin, true, hook, protocol.Request{
			URI: "tauri://localhost/a%20b?q=1", Headers: []protocol.Header{{Name: "X-Asked", Value: "yes"}},
		})
	}
	origin := "tauri://localhost"
	r := ask(origin)
	allowed, _ := r.GetHeader("Access-Control-Allow-Origin")
	hook, _ := r.GetHeader("X-Hook")
	if r.Status != 200 || string(r.Body) != "/a%20b?q=1 yes" || allowed != origin || hook != "ran" {
		t.Errorf("tauri origin: %d %q %v", r.Status, r.Body, r.Headers)
	}
	origin = "https://localhost"
	r = ask(origin)
	allowed, _ = r.GetHeader("Access-Control-Allow-Origin")
	hook, _ = r.GetHeader("X-Hook")
	if r.Status != 200 || string(r.Body) != "/a%20b?q=1 yes" || allowed != origin || hook != "ran" {
		t.Errorf("%d %q %v", r.Status, r.Body, r.Headers)
	}
	m.context.DevRootCertificate = nil
	if r := ask(origin); r.Status != 500 || !strings.HasPrefix(string(r.Body), "Failed to request "+address+"a%20b?q=1") {
		t.Errorf("without the certificate: %d %q", r.Status, r.Body)
	}
	m.context.DevRootCertificate = []byte("no certificate")
	if _, err := newDevServer(m, origin); err == nil {
		t.Error("a broken certificate is accepted")
	}
	httpAddress := "http://127.0.0.1:1234/"
	m.context.Config.Build.DevURL = &httpAddress
	if _, err := newDevServer(m, "tauri://localhost"); err != nil {
		t.Error("http dev server needs no certificate:", err)
	}
}
