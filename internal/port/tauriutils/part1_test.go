package tauriutils

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestComparePart1WithRustOracle(t *testing.T) {
	dir := os.Getenv("PART1_ORACLE_DIR")
	if dir == "" {
		t.Skip("PART1_ORACLE_DIR not set; nothing was checked (tauri-utils 2.10.4 Part 1 oracle comparison skipped)")
	}

	t.Run("mime_ext", func(t *testing.T) {
		var rows []struct {
			URI         string `json:"uri"`
			Mime        string `json:"mime"`
			MimeOctetFB string `json:"mime_octet_fb"`
		}
		mustReadJSON(t, filepath.Join(dir, "mime_ext.json"), &rows)
		if len(rows) < 25 {
			t.Fatalf("missing mime_ext rows: %d", len(rows))
		}
		for _, r := range rows {
			if got := ParseMimeTypeFromURI(r.URI).String(); got != r.Mime {
				t.Errorf("ParseMimeTypeFromURI(%q)=%q want %q", r.URI, got, r.Mime)
			}
			if got := ParseMimeTypeFromURIWithFallback(r.URI, MimeOctetStream).String(); got != r.MimeOctetFB {
				t.Errorf("ParseMimeTypeFromURIWithFallback(%q)=%q want %q", r.URI, got, r.MimeOctetFB)
			}
		}
	})

	t.Run("mime_headers", func(t *testing.T) {
		var rows []struct {
			Name  string            `json:"name"`
			Len   int               `json:"len"`
			Bytes []byte            `json:"bytes"`
			ByURI map[string]string `json:"by_uri"`
		}
		mustReadJSON(t, filepath.Join(dir, "mime_headers.json"), &rows)
		if len(rows) < 500 {
			t.Fatalf("missing mime_headers rows: %d", len(rows))
		}
		mismatches := 0
		for _, r := range rows {
			for u, want := range r.ByURI {
				if got := ParseMimeType(r.Bytes, u); got != want {
					if mismatches < 20 {
						t.Errorf("%s[len=%d] uri=%q: got=%q want=%q", r.Name, r.Len, u, got, want)
					}
					mismatches++
				}
			}
		}
		t.Logf("mime_headers compared=%d mismatches=%d", len(rows)*8, mismatches)
	})

	t.Run("assets_keys", func(t *testing.T) {
		var rows []struct {
			In  string `json:"in"`
			Out string `json:"out"`
		}
		mustReadJSON(t, filepath.Join(dir, "assets_keys.json"), &rows)
		if len(rows) < 8 {
			t.Fatalf("missing assets_keys rows: %d", len(rows))
		}
		for _, r := range rows {
			if got := NewAssetKey(r.In).String(); got != r.Out {
				t.Errorf("NewAssetKey(%q)=%q want %q", r.In, got, r.Out)
			}
		}
	})

	t.Run("io_readline", func(t *testing.T) {
		var rows []struct {
			Input []byte   `json:"input"`
			Lines [][]byte `json:"lines"`
		}
		mustReadJSON(t, filepath.Join(dir, "io_readline.json"), &rows)
		if len(rows) < 5 {
			t.Fatalf("missing io_readline rows: %d", len(rows))
		}
		for i, r := range rows {
			br := bufio.NewReader(bytes.NewReader(r.Input))
			var got [][]byte
			for {
				var buf []byte
				n, err := ReadLine(br, &buf)
				if err != nil {
					t.Fatalf("case %d: %v", i, err)
				}
				if n == 0 {
					break
				}
				got = append(got, buf)
			}
			if len(r.Lines) == 0 && len(got) == 0 {
				continue
			}
			if !reflect.DeepEqual(got, r.Lines) {
				t.Errorf("case %d: got len=%d want len=%d", i, len(got), len(r.Lines))
			}
		}
	})

	t.Run("resources_cases", func(t *testing.T) {
		var tc struct {
			Root     string   `json:"root"`
			Patterns []string `json:"patterns"`
			SliceAllow []struct {
				OK     bool   `json:"ok"`
				Path   string `json:"path"`
				Target string `json:"target"`
				Error  string `json:"error"`
			} `json:"slice_allow"`
			SliceNowalk []struct {
				OK     bool   `json:"ok"`
				Path   string `json:"path"`
				Target string `json:"target"`
				Error  string `json:"error"`
			} `json:"slice_nowalk"`
			Relpaths []struct {
				In  string `json:"in"`
				Out string `json:"out"`
			} `json:"relpaths"`
			ExtBins    []string `json:"ext_bins"`
			ExtBinsWin []string `json:"ext_bins_win"`
		}
		mustReadJSON(t, filepath.Join(dir, "resources_cases.json"), &tc)
		for _, r := range tc.Relpaths {
			if got := ResourceRelPath(r.In); got != r.Out {
				t.Errorf("ResourceRelPath(%q)=%q want %q", r.In, got, r.Out)
			}
		}
		if got := ExternalBinaries([]string{"bin/mytool"}, "aarch64-apple-darwin", false); !reflect.DeepEqual(got, tc.ExtBins) {
			t.Errorf("ext_bins=%v want %v", got, tc.ExtBins)
		}
		if got := ExternalBinaries([]string{"bin/mytool"}, "x86_64-pc-windows-msvc", true); !reflect.DeepEqual(got, tc.ExtBinsWin) {
			t.Errorf("ext_bins_win=%v want %v", got, tc.ExtBinsWin)
		}

		// Compare sets (directory walk entry order is OS-dependent in WalkDir).
		check := func(name string, allow bool, wantRows []struct {
			OK     bool   `json:"ok"`
			Path   string `json:"path"`
			Target string `json:"target"`
			Error  string `json:"error"`
		}) {
			t.Run(name, func(t *testing.T) {
				res, errs := NewResourcePaths(tc.Patterns, allow).Collect()
				var gotOK, wantOK []string
				var gotErr, wantErr []string
				for _, x := range res {
					gotOK = append(gotOK, x.Path+"=>"+x.Target)
				}
				for _, e := range errs {
					gotErr = append(gotErr, e.Error())
				}
				cyclicSkipped := 0
				for _, w := range wantRows {
					if w.OK {
						// glob 0.3.4 follows directory symlinks until OS ELOOP (macOS SYMLOOP_MAX=32).
						// walkDirNoFollow intentionally does not follow directory symlinks to prevent cycles.
						if strings.Contains(w.Path, "/cycle/") {
							cyclicSkipped++
							continue
						}
						wantOK = append(wantOK, w.Path+"=>"+w.Target)
					} else {
						wantErr = append(wantErr, w.Error)
					}
				}
				sort.Strings(gotOK)
				sort.Strings(wantOK)
				sort.Strings(gotErr)
				sort.Strings(wantErr)
				if !reflect.DeepEqual(gotOK, wantOK) {
					t.Errorf("ok mismatch:\n got=%v\nwant=%v", gotOK, wantOK)
				}
				if !reflect.DeepEqual(gotErr, wantErr) {
					t.Errorf("err mismatch:\n got=%v\nwant=%v", gotErr, wantErr)
				}
				t.Logf("%s: non_cycle_ok=%d errs=%d rust_cyclic_symlink_rows_not_followed=%d", name, len(gotOK), len(gotErr), cyclicSkipped)
			})
		}
		check("slice_allow", true, tc.SliceAllow)
		check("slice_nowalk", false, tc.SliceNowalk)
	})
}

func TestMimeParserForVersion(t *testing.T) {
	for _, tc := range []struct{ version, uri, data, want string }{
		{"2.1.1", "bin.dat", "BZ3v1", "text/html"},
		{"2.2.0", "bin.dat", "BZ3v1", "application/vnd.bzip3"},
		{"2.9.3", "song.txt", "\xff\xf3\x10", "text/plain"},
		{"2.10.0", "song.txt", "\xff\xf3\x10", "audio/mpeg"},
		{"2.10.2", "x.svg", "%PDF", "image/svg+xml"},
		{"2.10.2", "x.SVG", "%PDF", "application/pdf"},
		{"2.10.3", "x.SVG", "%PDF", "image/svg+xml"},
		{"2.10.3", "svg", "%PDF", "application/pdf"},
		{"2.10.3", "app.MjS", "%PDF", "application/pdf"},
		{"2.10.4", "app.MjS", "%PDF", "text/javascript"},
		{"2.11.1", "film.mp4", "%PDF", "application/pdf"},
		{"unknown", "x.TXT", "%PDF", "text/plain"},
	} {
		if got := MimeParserForVersion(tc.version).Parse([]byte(tc.data), tc.uri); got != tc.want {
			t.Errorf("%s %s: got %q, want %q", tc.version, tc.uri, got, tc.want)
		}
	}
}

func TestPart1UnitAndEdgeCases(t *testing.T) {
	// Text extension preference over sniffed bytes (upstream mime_type.rs test).
	if got := ParseMimeType([]byte("/* %PDF-1.7 */ a{}"), "/assets/x.css"); got != "text/css" {
		t.Fatalf("css sniff override: %q", got)
	}
	if got := ParseMimeType([]byte("\x00asm\x01\x00\x00\x00"), "/app.wasm"); got != "application/wasm" {
		t.Fatalf("wasm sniff: %q", got)
	}
	// Compressed EmbeddedAssets without BrotliDecompressor refuses to return raw compressed bytes.
	ea := NewCompressedEmbeddedAssets(
		map[string][]byte{"/index.html": []byte("compressed")},
		[]CspHash{{Kind: CspHashScript, Value: "'sha256-g'"}},
		map[string][]CspHash{"/index.html": {{Kind: CspHashStyle, Value: "'sha256-s'"}}},
		nil,
	)
	if _, ok := ea.Get(NewAssetKey("index.html")); ok {
		t.Fatal("compressed EmbeddedAssets without decompressor must refuse Get")
	}
	hashes := ea.CspHashes(NewAssetKey("index.html"))
	if len(hashes) != 2 || hashes[0].Directive() != "script-src" || hashes[1].Directive() != "style-src" {
		t.Fatalf("unexpected csp hashes: %+v", hashes)
	}
	// Uncompressed EmbeddedAssets returns bytes cleanly.
	eu := NewEmbeddedAssets(map[string][]byte{"/index.html": []byte("hi")}, nil, nil)
	if data, ok := eu.Get(NewAssetKey("index.html")); !ok || string(data) != "hi" {
		t.Fatalf("uncompressed Get failed: %q %v", data, ok)
	}
	// Vanished file & symlink cycle safety.
	tmp := t.TempDir()
	sub := filepath.Join(tmp, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(tmp, filepath.Join(sub, "loop")); err != nil {
		t.Fatal(err)
	}
	if _, errs := NewResourcePaths([]string{tmp}, true).Collect(); len(errs) != 0 {
		t.Fatalf("symlink cycle produced error: %v", errs)
	}
	// Windows AssetKey normalization.
	if got := newAssetKeyForOS(`a\b\c\`, true).String(); got != "/a/b/c" {
		t.Fatalf("windows AssetKey=%q", got)
	}
	// ReadLine checks '\n' before '\r' within the buffered chunk (matching io.rs:22-37).
	br := bufio.NewReader(bytes.NewReader([]byte("one\rtwo\nthree")))
	var out []string
	for {
		var buf []byte
		n, err := ReadLine(br, &buf)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
		out = append(out, string(buf))
	}
	if !reflect.DeepEqual(out, []string{"one\rtwo\n", "three"}) {
		t.Fatalf("ReadLine=%q", out)
	}
	// ResourcePaths map form.
	f := filepath.Join(tmp, "f.txt")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, errs := NewResourcePathsFromMap(map[string]string{f: ""}, false).Collect()
	if len(errs) != 0 || len(res) != 1 || res[0].Target != "f.txt" {
		t.Fatalf("map resource: res=%+v errs=%v", res, errs)
	}
	// ResourcePaths vanished file error.
	missing := filepath.Join(tmp, "gone.txt")
	_, errs = NewResourcePaths([]string{missing}, false).Collect()
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), missing) {
		t.Fatalf("expected ResourcePathNotFound error for %s, got %v", missing, errs)
	}
	if _, ok := errs[0].(*ResourcePathNotFoundError); !ok {
		t.Fatalf("expected *ResourcePathNotFoundError, got %T", errs[0])
	}
	// ResourcePaths map form: directory walk preserves relative structure; glob puts files under dest.
	dirSrc := filepath.Join(tmp, "dirsrc")
	if err := os.MkdirAll(filepath.Join(dirSrc, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirSrc, "nested", "x.dat"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	resDir, errs := NewResourcePathsFromMap(map[string]string{dirSrc: "bundle/"}, true).Collect()
	if len(errs) != 0 || len(resDir) != 1 || resDir[0].Target != filepath.Join("bundle", "nested", "x.dat") {
		t.Fatalf("map dir walk: res=%+v errs=%v", resDir, errs)
	}
	resGlob, errs := NewResourcePathsFromMap(map[string]string{filepath.Join(dirSrc, "**", "*.dat"): "flat/"}, true).Collect()
	if len(errs) != 0 || len(resGlob) != 1 || resGlob[0].Target != filepath.Join("flat", "x.dat") {
		t.Fatalf("map glob: res=%+v errs=%v", resGlob, errs)
	}
	// EmbeddedAssets with explicit BrotliDecompressor returns decompressed bytes.
	eaDec := NewCompressedEmbeddedAssets(
		map[string][]byte{"/index.html": []byte("RAW")},
		nil,
		nil,
		testBrotliDecomp{},
	)
	if data, ok := eaDec.Get(NewAssetKey("index.html")); !ok || string(data) != "DEC:RAW" {
		t.Fatalf("decompressor hook failed: %q %v", data, ok)
	}
}

type testBrotliDecomp struct{}

func (testBrotliDecomp) Decompress(b []byte) ([]byte, error) {
	return append([]byte("DEC:"), b...), nil
}

func mustReadJSON(t *testing.T, path string, dst any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, dst); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}
