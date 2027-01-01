package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func buildTestZip(t *testing.T, entries []struct {
	name string
	body []byte
	mode os.FileMode
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			hdr.SetMode(e.mode)
		} else {
			hdr.SetMode(0o644)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if e.mode&os.ModeDir == 0 {
			if _, err := w.Write(e.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeFakeToolSpec(t *testing.T, url, strip string) (windowsToolSpec, []byte) {
	t.Helper()
	exeBody := []byte("fake-tool-binary")
	prefix := ""
	if strip != "" {
		prefix = strip + "/"
	}
	archive := buildTestZip(t, []struct {
		name string
		body []byte
		mode os.FileMode
	}{
		{name: prefix + "tool.exe", body: exeBody},
		{name: prefix + "helper.dll", body: []byte("helper")},
	})
	spec := windowsToolSpec{
		name:            "FakeTool 1.0",
		cacheDir:        "FakeTool-1.0",
		url:             url,
		sha1:            sha1Hex(archive),
		sha256:          sha256Hex(archive),
		stripPrefix:     strip,
		maxArchiveBytes: 1 << 20,
		maxExtractBytes: 1 << 20,
		installHint:     "install FakeTool or pass --no-bundle to build only the .exe",
		verifyDir: func(dir string) error {
			for _, f := range []string{"tool.exe", "helper.dll"} {
				if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
					return err
				}
			}
			return nil
		},
	}
	return spec, archive
}

func TestEnsureWindowsToolDownloadCacheAndRedownload(t *testing.T) {
	var hits atomic.Int32
	var archive []byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	spec, built := makeFakeToolSpec(t, srv.URL+"/tool.zip", "fake-1.0")
	archive = built
	toolsDir := t.TempDir()

	// 1. Fresh download verifies hashes, extracts cleanly, and publishes cache dir.
	dir, err := ensureWindowsTool(toolsDir, spec, srv.Client(), nil)
	if err != nil {
		t.Fatalf("ensureWindowsTool: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
	if err := spec.verifyDir(dir); err != nil {
		t.Fatalf("verifyDir: %v", err)
	}

	// 2. Second call uses cache without hitting network.
	dir2, err := ensureWindowsTool(toolsDir, spec, srv.Client(), nil)
	if err != nil || dir2 != dir || hits.Load() != 1 {
		t.Fatalf("expected cache hit: dir2=%q err=%v hits=%d", dir2, err, hits.Load())
	}

	// 3. Removing a required file triggers re-download.
	if err := os.Remove(filepath.Join(dir, "helper.dll")); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureWindowsTool(toolsDir, spec, srv.Client(), nil); err != nil {
		t.Fatalf("re-download failed: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits after missing file = %d, want 2", hits.Load())
	}
}

func TestEnsureWindowsToolRejectsWrongHash(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("tampered-bytes"))
	}))
	defer srv.Close()

	spec, _ := makeFakeToolSpec(t, srv.URL+"/tool.zip", "fake-1.0")
	toolsDir := t.TempDir()
	if _, err := ensureWindowsTool(toolsDir, spec, srv.Client(), nil); err == nil {
		t.Fatal("expected hash mismatch error")
	} else if !strings.Contains(err.Error(), "SHA-1") && !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("unexpected error: %v", err)
	} else if !strings.Contains(err.Error(), "--no-bundle") {
		t.Fatalf("expected --no-bundle hint in error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(toolsDir, spec.cacheDir)); !os.IsNotExist(err) {
		t.Fatal("cache dir must not exist after wrong hash")
	}
}

func TestEnsureWindowsToolRejectsTruncatedDownload(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("short"))
	}))
	defer srv.Close()

	spec, _ := makeFakeToolSpec(t, srv.URL+"/tool.zip", "fake-1.0")
	toolsDir := t.TempDir()
	if _, err := ensureWindowsTool(toolsDir, spec, srv.Client(), nil); err == nil {
		t.Fatal("expected truncated download error")
	}
	if _, err := os.Stat(filepath.Join(toolsDir, spec.cacheDir)); !os.IsNotExist(err) {
		t.Fatal("cache dir must not exist after truncated download")
	}
}

func TestExtractZipSafelyRejectsTraversalAndSymlink(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{
			name: "dotdot",
			data: buildTestZip(t, []struct {
				name string
				body []byte
				mode os.FileMode
			}{{name: "../escape.txt", body: []byte("bad")}}),
		},
		{
			name: "dotdot-under-prefix",
			data: buildTestZip(t, []struct {
				name string
				body []byte
				mode os.FileMode
			}{{name: "fake-1.0/../../escape.txt", body: []byte("bad")}}),
		},
		{
			name: "absolute",
			data: buildTestZip(t, []struct {
				name string
				body []byte
				mode os.FileMode
			}{{name: "/etc/passwd", body: []byte("bad")}}),
		},
		{
			name: "drive-letter",
			data: buildTestZip(t, []struct {
				name string
				body []byte
				mode os.FileMode
			}{{name: "C:/evil.exe", body: []byte("bad")}}),
		},
		{
			name: "symlink",
			data: buildTestZip(t, []struct {
				name string
				body []byte
				mode os.FileMode
			}{{name: "fake-1.0/link", body: []byte("/tmp/target"), mode: os.ModeSymlink | 0o777}}),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			dst := filepath.Join(parent, "out")
			if err := extractZipSafely(tc.data, dst, "fake-1.0", 1<<20); err == nil {
				t.Fatalf("%s: expected extraction error", tc.name)
			}
			if _, err := os.Stat(filepath.Join(parent, "escape.txt")); !os.IsNotExist(err) {
				t.Fatalf("%s: escaped file created outside dst", tc.name)
			}
		})
	}
}

func TestEnsureWindowsToolConcurrentBuilds(t *testing.T) {
	var archive []byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()

	spec, built := makeFakeToolSpec(t, srv.URL+"/tool.zip", "fake-1.0")
	archive = built
	toolsDir := t.TempDir()

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dir, err := ensureWindowsTool(toolsDir, spec, srv.Client(), nil)
			if err != nil {
				errs <- err
				return
			}
			if err := spec.verifyDir(dir); err != nil {
				errs <- fmt.Errorf("verify: %w", err)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent ensureWindowsTool failed: %v", err)
	}
	entries, err := os.ReadDir(toolsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("leftover temp dir: %s", e.Name())
		}
	}
}

func TestResolveGithubMirrorURL(t *testing.T) {
	t.Setenv("TAURI_BUNDLER_TOOLS_GITHUB_MIRROR_TEMPLATE", "")
	t.Setenv("TAURI_BUNDLER_TOOLS_GITHUB_MIRROR", "")

	got, err := resolveGithubMirrorURL(nsisDownloadURL)
	if err != nil || got != nsisDownloadURL {
		t.Fatalf("default URL = %q, %v", got, err)
	}

	t.Setenv("TAURI_BUNDLER_TOOLS_GITHUB_MIRROR", "https://mirror.example.com")
	got, err = resolveGithubMirrorURL(nsisDownloadURL)
	if err != nil || got != "https://mirror.example.com/"+nsisDownloadURL {
		t.Fatalf("mirror URL = %q, %v", got, err)
	}

	t.Setenv("TAURI_BUNDLER_TOOLS_GITHUB_MIRROR_TEMPLATE", "https://cdn.example.com/<owner>/<repo>/<version>/<asset>")
	got, err = resolveGithubMirrorURL(nsisDownloadURL)
	want := "https://cdn.example.com/tauri-apps/binary-releases/nsis-3.13/nsis-3.13.zip"
	if err != nil || got != want {
		t.Fatalf("template URL = %q, %v; want %q", got, err, want)
	}

	t.Setenv("TAURI_BUNDLER_TOOLS_GITHUB_MIRROR_TEMPLATE", "http://insecure.example.com/<asset>")
	if _, err := resolveGithubMirrorURL(nsisDownloadURL); err == nil {
		t.Fatal("expected non-HTTPS mirror URL rejection")
	}
}

func TestDownloadVerifiedArchiveRejectsHTTPAndHTTPRedirect(t *testing.T) {
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("insecure"))
	}))
	defer httpSrv.Close()

	if _, err := downloadVerifiedArchive(httpSrv.URL+"/a.zip", "", "", 1<<20, nil); err == nil {
		t.Fatal("expected HTTP URL rejection")
	}

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, httpSrv.URL+"/a.zip", http.StatusFound)
	}))
	defer tlsSrv.Close()

	if _, err := downloadVerifiedArchive(tlsSrv.URL+"/a.zip", "", "", 1<<20, tlsSrv.Client()); err == nil || !strings.Contains(err.Error(), "non-HTTPS") {
		t.Fatalf("expected non-HTTPS redirect rejection, got %v", err)
	}
}
