//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/minisign"
)

func TestUpdate(t *testing.T) {
	public, secret, _, err := minisign.GenerateKeyPair("")
	if err != nil {
		t.Fatal(err)
	}
	sign := func(comment string) string {
		s, err := minisign.Sign(secret, strings.NewReader("package"), comment, "")
		if err != nil {
			t.Fatal(err)
		}
		return s.TauriString()
	}
	var requests []string
	signature := sign("timestamp:1\tfile:a\tversion:2.0.0")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path+" "+r.Header.Get("X-Test"))
		if r.URL.Path == "/package" {
			_, _ = w.Write([]byte("package"))
			return
		}
		_, _ = fmt.Fprintf(w, `{"version":"2.0.0","notes":"New","pub_date":"2026-01-02T03:04:05Z","mine":1,"platforms":{%q:{"url":"http://%s/package","signature":%q}}}`,
			strings.TrimPrefix(r.URL.Path, "/for/"), r.Host, signature)
	}))
	defer server.Close()
	config := func(endpoint, key string) tauriutils.PluginConfig {
		return tauriutils.PluginConfig{"updater": map[string]any{"endpoints": []any{endpoint}, "pubkey": key, "dangerousInsecureTransportProtocol": true}}
	}
	here := UpdateExecutable(filepath.Join(t.TempDir(), "app")) // the program of a test may be behind a link, which Tauri refuses

	app, err := buildWith(t, config(server.URL+"/for/"+UpdatePlatform(), public.TauriString()), Updater(here, UpdateHeader("X-Test", "a")))
	if err != nil {
		t.Fatal(err)
	}
	u, err := CheckUpdate(t.Context(), app)
	if err != nil || u == nil {
		t.Fatal(u, err)
	}
	if u.Version != "2.0.0" || u.CurrentVersion != "1.0.0" || u.Notes != "New" || !u.Date.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) ||
		u.DownloadURL != server.URL+"/package" || u.Signature != signature || !strings.Contains(string(u.RawJSON), `"mine":1`) {
		t.Errorf("%+v", u)
	}
	var seen, size uint64
	data, err := u.Download(t.Context(), func(received, total uint64) { seen, size = received, total })
	if err != nil || string(data) != "package" || seen != 7 || size != 7 {
		t.Errorf("%q, %d of %d, %v", data, seen, size, err)
	}
	if want := []string{"/for/" + UpdatePlatform() + " a", "/package a"}; !slices.Equal(requests, want) {
		t.Errorf("%q, want %q", requests, want)
	}
	if err := u.Install([]byte("other")); err == nil || err.Error() != "The signature verification failed" {
		t.Errorf("another package: %v", err)
	}

	// The answer that was kept gives the same update without a request.
	requests = nil
	kept, err := RestoreUpdate(app, u.RawJSON)
	if err != nil || kept == nil || kept.Version != "2.0.0" || len(requests) != 0 {
		t.Fatal(kept, err, requests)
	}
	if err := kept.Verify(data); err != nil {
		t.Error(err)
	}
	unnamed := strings.Replace(string(u.RawJSON), signature, sign("timestamp:1\tfile:a"), 1)
	if kept, err = RestoreUpdate(app, []byte(unnamed)); err != nil {
		t.Fatal(err)
	}
	if err := kept.Verify(data); err == nil || !strings.Contains(err.Error(), "does not specify the version") {
		t.Errorf("a signature without a version: %v", err)
	}

	// The options of one check.
	never := func(current string, o UpdateOffer) bool {
		if current != "1.0.0" || o.Version != "2.0.0" || o.Notes != "New" || o.Date.IsZero() {
			t.Error(current, o)
		}
		return false
	}
	if u, err := CheckUpdate(t.Context(), app, UpdateIf(never)); u != nil || err != nil {
		t.Error(u, err)
	}
	if u, err := CheckUpdate(t.Context(), app, UpdateTarget("mine"), UpdateEndpoints(server.URL+"/for/{{target}}")); u == nil || err != nil {
		t.Error(u, err)
	}
	if _, err := CheckUpdate(t.Context(), app, UpdateTimeout(0)); err == nil {
		t.Error("no time is enough")
	}
	if _, err := CheckUpdate(t.Context(), app, UpdateProxy("http://127.0.0.1:1")); err == nil {
		t.Error("the proxy is not used")
	}
	if u, err := CheckUpdate(t.Context(), app, UpdateProxy(server.URL), UpdateEndpoints("http://example.invalid/for/"+UpdatePlatform())); u == nil || err != nil {
		t.Error("through a proxy", u, err)
	}
	if u, err = CheckUpdate(t.Context(), app, UpdateKey("x")); err != nil {
		t.Fatal(err)
	}
	if err := u.Verify(data); err == nil {
		t.Error("the other key is not used")
	}
	dialled := false
	if _, err := CheckUpdate(t.Context(), app, UpdateWithoutProxy(), UpdateWithoutRestart(), BeforeUpdateExit(func() {}), UpdateInstallerArgs("/D=x"),
		UpdateTransport(func(tr *http.Transport) {
			tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				dialled = true
				return new(net.Dialer).DialContext(ctx, network, address)
			}
		})); err != nil || !dialled {
		t.Error(dialled, err)
	}

	// A wrong option stops the start.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, err := buildWith(t, config(server.URL, ""), Updater(UpdateHeader("a b", "c"))); err == nil || !strings.Contains(err.Error(), "invalid HTTP header name") {
		t.Errorf("a wrong header: %v", err)
	}
}
