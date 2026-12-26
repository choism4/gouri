package updater_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/plugin/updater"
)

// Another port of the same host is another origin, which net/http does not see as one.
func TestRedirectKeepsSecretsAtTheirOrigin(t *testing.T) {
	got := map[string]http.Header{}
	var other *httptest.Server
	other = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got[r.URL.Path] = r.Header.Clone()
		_ = json.NewEncoder(w).Encode(map[string]string{"version": "2.0.0", "url": strings.Replace(other.URL, "http://", "http://user:hush@", 1) + "/file"})
	}))
	defer other.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	defer first.Close()

	p := updater.New(updater.WithCurrentVersion("1.0.0"), updater.WithoutSignatureVerification(), updater.WithDownloadDir(t.TempDir()),
		updater.WithHeaders(map[string]string{"Authorization": "secret", "Cookie": "secret", "X-Other": "1"}))
	info, err := p.Check(context.Background(), updater.CheckOptions{Endpoints: []string{first.URL + "/check"}})
	if err != nil {
		t.Fatal(err)
	}
	rid := p.AddPending(updater.UpdateInfo{Version: info.Version, DownloadURL: first.URL + "/download"})
	if _, err := p.Download(context.Background(), rid, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/check", "/download"} {
		if h := got[path]; h == nil || h.Get("Authorization") != "" || h.Get("Cookie") != "" || h.Get("X-Other") != "1" {
			t.Errorf("%s: %v", path, h)
		}
	}
}

func TestErrorsDoNotShowTheLogin(t *testing.T) {
	answer, status := "", http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	host := strings.TrimPrefix(server.URL, "http://")
	p := updater.New(updater.WithCurrentVersion("1.0.0"), updater.WithoutSignatureVerification(), updater.WithDownloadDir(t.TempDir()))
	check := func(name, endpoint string) {
		t.Helper()
		_, err := p.Check(context.Background(), updater.CheckOptions{Endpoints: []string{endpoint}})
		if err == nil || strings.Contains(err.Error(), "hush") {
			t.Errorf("%s: %v", name, err)
		}
		if _, err = p.Download(context.Background(), p.AddPending(updater.UpdateInfo{Version: "2.0.0", DownloadURL: endpoint}), nil, nil); err != nil && strings.Contains(err.Error(), "hush") {
			t.Errorf("%s, the download: %v", name, err)
		}
	}
	for _, login := range []string{"user:hush@", "hush@"} {
		address := "http://" + login + host + "/"
		for name, body := range map[string]string{"no JSON": "x", "no version": "{}", "a bad version": `{"version":"x"}`} {
			answer = body
			check(name, address)
		}
		status = http.StatusNotFound
		check("a status", address)
		status = http.StatusOK
	}
	check("a bad address", "http://user:hush/x@"+host+"/")
	server.Close()
	check("no server", "http://user:hush@"+host+"/")
	check("no server, a token", "http://hush@"+host+"/")
}

func TestMalformedRedirectDoesNotExposeLogin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://user:hush@example.invalid:bad/file")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()
	p := updater.New(updater.WithCurrentVersion("1.0.0"), updater.WithEndpoints(srv.URL), updater.WithoutSignatureVerification())
	defer p.CloseAll()
	check := func(op string, err error) {
		t.Helper()
		if err == nil || strings.Contains(err.Error(), "hush") || strings.Contains(err.Error(), "user:") {
			t.Errorf("%s: unsafe redirect error: %v", op, err)
		}
	}
	_, err := p.Check(context.Background(), updater.CheckOptions{})
	check("check", err)
	rid := p.AddPending(updater.UpdateInfo{Version: "2.0.0", DownloadURL: srv.URL})
	_, err = p.Download(context.Background(), rid, nil, nil)
	check("download", err)
}
