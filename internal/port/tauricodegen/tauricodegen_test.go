// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauricodegen

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/tauriutils/html2"
)

type oracleRecordings struct {
	BLAKE3                   map[string]string   `json:"blake3"`
	IsolationIframeStyle     string              `json:"isolation_iframe_style"`
	IsolationIframeStyleHash string              `json:"isolation_iframe_style_hash"`
	IsolationJSCodegen       string              `json:"isolation_js_codegen"`
	Sites                    []oracleSite        `json:"sites"`
	Icons                    []oracleIcon        `json:"icons"`
	CompressionSizes         []oracleCompression `json:"compression_sizes"`
}

type oracleSite struct {
	Name               string              `json:"name"`
	Mode               string              `json:"mode"`
	CSP                bool                `json:"csp"`
	DisabledCSP        string              `json:"disabled_csp"`
	Files              map[string]string   `json:"files"`
	FilesB64           map[string]string   `json:"files_b64"`
	OutputAssets       map[string]string   `json:"output_assets"`
	OutputAssetHashes  map[string]string   `json:"output_asset_hashes"`
	ScriptHashes       []string            `json:"script_hashes"`
	StyleHashes        []string            `json:"style_hashes"`
	InlineScriptHashes map[string][]string `json:"inline_script_hashes"`
}

type oracleIcon struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	InputB64  string `json:"input_b64"`
	OK        bool   `json:"ok"`
	Width     uint32 `json:"width"`
	Height    uint32 `json:"height"`
	OutputB64 string `json:"output_b64"`
	Checksum  string `json:"checksum"`
	ErrorHint string `json:"error_hint"`
}

type oracleCompression struct {
	Site              string `json:"site"`
	UncompressedBytes int    `json:"uncompressed_bytes"`
	BrotliQ2Bytes     int    `json:"brotli_q2_bytes"`
	BrotliQ9Bytes     int    `json:"brotli_q9_bytes"`
}

func loadRecordings(t *testing.T) oracleRecordings {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "recordings.json"))
	if err != nil {
		t.Fatalf("read testdata/recordings.json: %v", err)
	}
	var rec oracleRecordings
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatalf("unmarshal testdata/recordings.json: %v", err)
	}
	return rec
}

func parseDisabledCSP(label string) DisabledCSPModificationKind {
	switch {
	case label == "false":
		return DisabledCSPModificationFlag(false)
	case label == "true":
		return DisabledCSPModificationFlag(true)
	case strings.HasPrefix(label, "list:"):
		parts := strings.Split(strings.TrimPrefix(label, "list:"), ",")
		return DisabledCSPModificationList(parts...)
	default:
		panic("unknown disabled_csp label: " + label)
	}
}

func TestOracleBLAKE3AndIsolationTemplate(t *testing.T) {
	rec := loadRecordings(t)

	vectors := map[string][]byte{
		"empty": {},
		"abc":   []byte("abc"),
		"hello": []byte("hello world"),
		"64b":   seqBytes(64, 256),
		"65b":   seqBytes(65, 256),
		"1024b": seqBytes(1024, 251),
		"1025b": seqBytes(1025, 251),
		"4096b": seqBytes(4096, 251),
	}
	for name, data := range vectors {
		want, ok := rec.BLAKE3[name]
		if !ok {
			t.Fatalf("missing oracle blake3 vector %q", name)
		}
		if got := Checksum(data); got != want {
			t.Errorf("blake3(%s) = %s, want %s", name, got, want)
		}
	}

	if html2.IsolationIframeStyle != rec.IsolationIframeStyle {
		t.Errorf("IsolationIframeStyle mismatch:\ngot:  %q\nwant: %q", html2.IsolationIframeStyle, rec.IsolationIframeStyle)
	}
	sum := sha256.Sum256([]byte(html2.IsolationIframeStyle))
	gotStyleHash := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	if gotStyleHash != rec.IsolationIframeStyleHash {
		t.Errorf("isolation iframe style hash = %s, want %s", gotStyleHash, rec.IsolationIframeStyleHash)
	}
	if html2.IsolationJSCodegenTemplate != rec.IsolationJSCodegen {
		t.Errorf("IsolationJSCodegenTemplate mismatch:\ngot len=%d want len=%d", len(html2.IsolationJSCodegenTemplate), len(rec.IsolationJSCodegen))
		minLen := len(html2.IsolationJSCodegenTemplate)
		if len(rec.IsolationJSCodegen) < minLen {
			minLen = len(rec.IsolationJSCodegen)
		}
		for i := 0; i < minLen; i++ {
			if html2.IsolationJSCodegenTemplate[i] != rec.IsolationJSCodegen[i] {
				t.Errorf("first diff at byte %d: got %q want %q", i, html2.IsolationJSCodegenTemplate[i:], rec.IsolationJSCodegen[i:])
				break
			}
		}
	}
}

func seqBytes(n, mod int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % mod)
	}
	return b
}

func TestOracleSites(t *testing.T) {
	rec := loadRecordings(t)

	for _, site := range rec.Sites {
		t.Run(site.Name, func(t *testing.T) {
			root := t.TempDir()
			siteDir := filepath.Join(root, "dist")
			outDir := filepath.Join(root, "out")
			skippedKeys := make(map[string]bool)
			for rel, content := range site.Files {
				if runtime.GOOS == "windows" && strings.HasSuffix(rel, ".") {
					// Win32 silently strips trailing dots from filenames when creating files.
					skippedKeys["/"+rel] = true
					t.Logf("skipping %q on windows (Win32 strips trailing dots from filenames)", rel)
					continue
				}
				p := filepath.Join(siteDir, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for rel, b64 := range site.FilesB64 {
				raw, err := base64.StdEncoding.DecodeString(b64)
				if err != nil {
					t.Fatalf("decode files_b64[%q]: %v", rel, err)
				}
				p := filepath.Join(siteDir, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, raw, 0o644); err != nil {
					t.Fatal(err)
				}
			}

			opts := NewAssetOptions(PatternKind{Use: PatternBrownfield}).
				WithDangerousDisableAssetCSPModification(parseDisabledCSP(site.DisabledCSP))
			opts.OutDir = outDir
			if site.CSP {
				opts = opts.WithCSP()
			}

			var mapFn AssetMapFunc
			if site.Mode == "isolation" {
				mapFn = mapIsolation(siteDir)
			} else {
				mapFn = mapCoreAssets(&opts)
			}

			ea, err := NewEmbeddedAssets(EmbeddedAssetsInput{siteDir}, &opts, mapFn)
			if err != nil {
				t.Fatalf("NewEmbeddedAssets: %v", err)
			}

			gotAssets := make(map[string]string, len(ea.Assets))
			gotHashes := make(map[string]string, len(ea.Assets))
			var prevKey string
			for i, entry := range ea.Assets {
				k := entry.Key.String()
				if i > 0 && k <= prevKey {
					t.Errorf("assets not strictly sorted: %q after %q", k, prevKey)
				}
				prevKey = k
				gotAssets[k] = string(entry.Data)
				gotHashes[k] = Checksum(entry.Data)
				if strings.Contains(entry.RelPath, "\\") {
					t.Errorf("asset RelPath contains backslash: %q", entry.RelPath)
				}
				if strings.HasPrefix(entry.RelPath, "/") {
					t.Errorf("asset RelPath is absolute: %q", entry.RelPath)
				}
				// Verify written file exists on disk with exact content.
				disk, err := os.ReadFile(entry.OutPath)
				if err != nil {
					t.Fatalf("read written asset %s: %v", entry.OutPath, err)
				}
				if !bytes.Equal(disk, entry.Data) {
					t.Errorf("disk bytes mismatch for %s", k)
				}
			}

			wantAssets := make(map[string]string, len(site.OutputAssets))
			wantHashes := make(map[string]string, len(site.OutputAssetHashes))
			for k, v := range site.OutputAssets {
				if !skippedKeys[k] {
					wantAssets[k] = v
				}
			}
			for k, v := range site.OutputAssetHashes {
				if !skippedKeys[k] {
					wantHashes[k] = v
				}
			}
			if !reflect.DeepEqual(gotAssets, wantAssets) {
				for k, want := range wantAssets {
					if got, ok := gotAssets[k]; !ok {
						t.Errorf("missing asset key %q", k)
					} else if got != want {
						t.Errorf("asset %q content mismatch:\ngot:  %q\nwant: %q", k, got, want)
					}
				}
				for k := range gotAssets {
					if _, ok := wantAssets[k]; !ok {
						t.Errorf("unexpected extra asset key %q", k)
					}
				}
			}

			if !reflect.DeepEqual(gotHashes, wantHashes) {
				t.Errorf("output asset hashes mismatch:\ngot:  %#v\nwant: %#v", gotHashes, wantHashes)
			}

			gotScripts := append([]string(nil), ea.CSPHashes.Scripts...)
			sort.Strings(gotScripts)
			wantScripts := append([]string(nil), site.ScriptHashes...)
			sort.Strings(wantScripts)
			if len(gotScripts) == 0 && len(wantScripts) == 0 {
				// ok
			} else if !reflect.DeepEqual(gotScripts, wantScripts) {
				t.Errorf("script hashes mismatch:\ngot:  %#v\nwant: %#v", gotScripts, wantScripts)
			}

			gotStyles := append([]string(nil), ea.CSPHashes.Styles...)
			sort.Strings(gotStyles)
			wantStyles := append([]string(nil), site.StyleHashes...)
			sort.Strings(wantStyles)
			if len(gotStyles) == 0 && len(wantStyles) == 0 {
				// ok
			} else if !reflect.DeepEqual(gotStyles, wantStyles) {
				t.Errorf("style hashes mismatch:\ngot:  %#v\nwant: %#v", gotStyles, wantStyles)
			}

			gotInline := ea.CSPHashes.InlineScripts
			if len(gotInline) == 0 && len(site.InlineScriptHashes) == 0 {
				// ok
			} else if !reflect.DeepEqual(gotInline, site.InlineScriptHashes) {
				t.Errorf("inline script hashes mismatch:\ngot:  %#v\nwant: %#v", gotInline, site.InlineScriptHashes)
			}

			// EmitGo determinism check: calling twice gives identical bytes with no absolute path.
			src1 := ea.EmitGo("assets", "Site")
			src2 := ea.EmitGo("assets", "Site")
			if !bytes.Equal(src1, src2) {
				t.Errorf("EmitGo is not deterministic")
			}
			if bytes.Contains(src1, []byte(root)) {
				t.Errorf("EmitGo leaked absolute path %q", root)
			}
		})
	}
}

func TestOracleIcons(t *testing.T) {
	rec := loadRecordings(t)
	for _, tc := range rec.Icons {
		t.Run(tc.Name, func(t *testing.T) {
			root := t.TempDir()
			outDir := filepath.Join(root, "out")
			input, err := base64.StdEncoding.DecodeString(tc.InputB64)
			if err != nil {
				t.Fatal(err)
			}
			iconPath := filepath.Join(root, tc.Name+"."+tc.Kind)
			if err := os.WriteFile(iconPath, input, 0o644); err != nil {
				t.Fatal(err)
			}

			got, err := NewCachedIcon(outDir, iconPath)
			if !tc.OK {
				if err == nil {
					t.Fatalf("expected error (%s), got nil", tc.ErrorHint)
				}
				return
			}
			if err != nil {
				t.Fatalf("NewCachedIcon unexpected error: %v", err)
			}
			wantBytes, err := base64.StdEncoding.DecodeString(tc.OutputB64)
			if err != nil {
				t.Fatal(err)
			}
			if got.Width != tc.Width || got.Height != tc.Height {
				t.Errorf("dims = %dx%d, want %dx%d", got.Width, got.Height, tc.Width, tc.Height)
			}
			if got.Cache.Checksum != tc.Checksum {
				t.Errorf("checksum = %s, want %s", got.Cache.Checksum, tc.Checksum)
			}
			if !bytes.Equal(got.Data, wantBytes) {
				t.Errorf("icon bytes mismatch: got len=%d want len=%d", len(got.Data), len(wantBytes))
			}
		})
	}
}

func TestBackdateAndCacheReuse(t *testing.T) {
	root := t.TempDir()
	outDir := filepath.Join(root, "out")
	distDir := filepath.Join(root, "dist")
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(distDir, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := NewCached(outDir, []byte{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	opts := NewAssetOptions(PatternKind{Use: PatternBrownfield})
	opts.OutDir = outDir
	ea, err := NewEmbeddedAssets(EmbeddedAssetsInput{distDir}, &opts, nil)
	if err != nil {
		t.Fatal(err)
	}

	wantTime := time.Unix(946_684_800, 0).UTC()
	for _, p := range []string{filepath.Join(outDir, c.Checksum), ea.Assets[0].OutPath} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().UTC().Equal(wantTime) {
			t.Errorf("%s modtime = %v, want %v", p, info.ModTime().UTC(), wantTime)
		}
	}

	// Modify cached file in place; calling NewEmbeddedAssets again reuses existing file.
	sentinel := []byte("cached-sentinel")
	if err := os.WriteFile(ea.Assets[0].OutPath, sentinel, 0o644); err != nil {
		t.Fatal(err)
	}
	ea2, err := NewEmbeddedAssets(EmbeddedAssetsInput{distDir}, &opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ea2.Assets[0].Data, sentinel) {
		t.Errorf("expected cached file reuse, got %q", ea2.Assets[0].Data)
	}
}

func TestCompressionSettingsAndMissingEncoder(t *testing.T) {
	dbg := CompressionSettingsForProfile(true)
	if dbg.Quality != 2 || dbg.LGWin != 22 || dbg.LGBlock != 0 || dbg.Mode != "generic" || !dbg.UseDictionary || dbg.LargeWindow {
		t.Errorf("unexpected debug compression settings: %+v", dbg)
	}
	rel := CompressionSettingsForProfile(false)
	if rel.Quality != 9 || rel.LGWin != 22 || rel.LGBlock != 0 || rel.Mode != "generic" || !rel.UseDictionary || rel.LargeWindow {
		t.Errorf("unexpected release compression settings: %+v", rel)
	}

	root := t.TempDir()
	distDir := filepath.Join(root, "dist")
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(distDir, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := NewAssetOptions(PatternKind{Use: PatternBrownfield})
	opts.OutDir = filepath.Join(root, "out")
	opts.Compress = true
	_, err := NewEmbeddedAssets(EmbeddedAssetsInput{distDir}, &opts, nil)
	if !errors.Is(err, ErrMissingBrotliCompressor) {
		t.Fatalf("expected ErrMissingBrotliCompressor, got %v", err)
	}

	// Custom compressor is called with profile settings.
	var seenSettings CompressionSettings
	opts.Compressor = fakeCompressor{fn: func(src []byte, s CompressionSettings) ([]byte, error) {
		seenSettings = s
		return append([]byte("BR:"), src...), nil
	}}
	opts.DebugProfile = true
	ea, err := NewEmbeddedAssets(EmbeddedAssetsInput{distDir}, &opts, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seenSettings.Quality != 2 {
		t.Errorf("expected debug quality 2, got %d", seenSettings.Quality)
	}
	if string(ea.Assets[0].Data) != "BR:hello" {
		t.Errorf("unexpected compressed bytes: %q", ea.Assets[0].Data)
	}
	if !ea.Compressed {
		t.Errorf("expected Compressed=true")
	}
}

type fakeCompressor struct {
	fn func([]byte, CompressionSettings) ([]byte, error)
}

func (f fakeCompressor) Compress(src []byte, s CompressionSettings) ([]byte, error) {
	return f.fn(src, s)
}

func TestRustExtensionAndWalkSymlinkLoop(t *testing.T) {
	cases := []struct {
		path string
		want string
		ok   bool
	}{
		{"a.js", "js", true},
		{"sub/a.mjs", "mjs", true},
		{".hidden", "", false},
		{"sub/.hidden", "", false},
		{".foo.js", "js", true},
		{"noext", "", false},
		{"trailing.", "", true},
		{".", "", false},
		{"..", "", false},
	}
	for _, tc := range cases {
		got, ok := rustExtension(tc.path)
		if got != tc.want || ok != tc.ok {
			t.Errorf("rustExtension(%q) = (%q, %v), want (%q, %v)", tc.path, got, ok, tc.want, tc.ok)
		}
	}

	if runtime.GOOS != "windows" {
		root := t.TempDir()
		dir := filepath.Join(root, "dist")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(dir, filepath.Join(dir, "loop")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		opts := NewAssetOptions(PatternKind{Use: PatternBrownfield})
		opts.OutDir = filepath.Join(root, "out")
		_, err := NewEmbeddedAssets(EmbeddedAssetsInput{dir}, &opts, nil)
		if err == nil || !strings.Contains(err.Error(), "symlink loop") {
			t.Fatalf("expected symlink loop error, got %v", err)
		}
	}
}

func TestICOEdgeCasesAndErrors(t *testing.T) {
	root := t.TempDir()
	outDir := filepath.Join(root, "out")

	// Empty ICO
	emptyICO := []byte{0, 0, 1, 0, 0, 0}
	emptyPath := filepath.Join(root, "empty.ico")
	if err := os.WriteFile(emptyPath, emptyICO, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewCachedIcon(outDir, emptyPath); err == nil || !strings.Contains(err.Error(), "no entries") {
		t.Errorf("expected empty ICO error, got %v", err)
	}

	// Uppercase .PNG rejected (Rust extension check is case-sensitive).
	upperPath := filepath.Join(root, "icon.PNG")
	if err := os.WriteFile(upperPath, makeRGBA8PNG(1, 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewCachedIcon(outDir, upperPath); err == nil || !strings.Contains(err.Error(), "invalid extension `PNG`") {
		t.Errorf("expected case-sensitive extension error, got %v", err)
	}

	// Upstream image.rs tests: largest entry regardless of order, deepest for equal sizes, no entries.
	if _, ok := largestICOEntry(nil); ok {
		t.Errorf("expected no entry for empty ICO slice")
	}
	orderCases := [][]icoEntry{
		{{width: 32, height: 32, bitsPerPixel: 32}, {width: 16, height: 16, bitsPerPixel: 32}, {width: 256, height: 256, bitsPerPixel: 32}},
		{{width: 64, height: 64, bitsPerPixel: 32}, {width: 48, height: 48, bitsPerPixel: 32}, {width: 16, height: 16, bitsPerPixel: 32}},
		{{width: 16, height: 16, bitsPerPixel: 32}, {width: 64, height: 64, bitsPerPixel: 32}, {width: 48, height: 48, bitsPerPixel: 32}},
		{{width: 64, height: 64, bitsPerPixel: 32}},
	}
	wants := []uint32{256, 64, 64, 64}
	for i, entries := range orderCases {
		best, ok := largestICOEntry(entries)
		if !ok || best.width != wants[i] || best.height != wants[i] {
			t.Errorf("order case %d: got (%+v, %v), want %dx%d", i, best, ok, wants[i], wants[i])
		}
	}
	tie1, _ := largestICOEntry([]icoEntry{{width: 32, height: 32, bitsPerPixel: 8}, {width: 32, height: 32, bitsPerPixel: 32}})
	tie2, _ := largestICOEntry([]icoEntry{{width: 32, height: 32, bitsPerPixel: 32}, {width: 32, height: 32, bitsPerPixel: 8}})
	if tie1.bitsPerPixel != 32 || tie2.bitsPerPixel != 32 {
		t.Errorf("expected deepest entry (32bpp) on ties, got %d and %d", tie1.bitsPerPixel, tie2.bitsPerPixel)
	}
	// Exact tie (equal size AND equal depth): last entry wins matching Rust Iterator::max_by_key.
	exactTie, _ := largestICOEntry([]icoEntry{
		{width: 4, height: 4, bitsPerPixel: 32, data: []byte{14}},
		{width: 4, height: 4, bitsPerPixel: 32, data: []byte{55}},
	})
	if len(exactTie.data) != 1 || exactTie.data[0] != 55 {
		t.Errorf("expected last entry (55) on exact tie, got %v", exactTie.data)
	}

	// 32bpp DIB with non-zero alpha AND mask bit=1 must NOT zero alpha (bpp < 32 guard).
	var dib []byte
	dib = binary.LittleEndian.AppendUint32(dib, 40)
	dib = binary.LittleEndian.AppendUint32(dib, 1)
	dib = binary.LittleEndian.AppendUint32(dib, 2) // 2*h
	dib = binary.LittleEndian.AppendUint16(dib, 1)
	dib = binary.LittleEndian.AppendUint16(dib, 32)
	dib = binary.LittleEndian.AppendUint32(dib, 0)
	dib = binary.LittleEndian.AppendUint32(dib, 8)
	dib = append(dib, make([]byte, 16)...)
	dib = append(dib, 10, 20, 30, 200) // B,G,R,A
	dib = append(dib, 0x80, 0, 0, 0)   // AND mask bit 1
	rgba, w, h, err := decodeICODIB(dib, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if w != 1 || h != 1 || rgba[3] != 200 {
		t.Errorf("expected alpha=200 preserved for 32bpp DIB, got rgba=%v", rgba)
	}
}

func makeRGBA8PNG(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 12, G: 34, B: 56, A: 200})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

type testConfig struct {
	productName   string
	hasProduct    bool
	version       string
	hasVersion    bool
	devURL        string
	hasDevURL     bool
	dist          *FrontendDist
	csp           string
	hasCSP        bool
	devCSP        string
	hasDevCSP     bool
	pattern       PatternKind
	freeze        bool
	disabledCSP   DisabledCSPModificationKind
	globalTauri   bool
	trayIcon      string
	hasTray       bool
	icons         []string
	bundleName    string
	hasBundleName bool
	bundleVer     string
	hasBundleVer  bool
	caps          []acl.CapabilityEntry
}

func (c *testConfig) ProductName() (string, bool)              { return c.productName, c.hasProduct }
func (c *testConfig) Version() (string, bool)                  { return c.version, c.hasVersion }
func (c *testConfig) BuildDevURL() (string, bool)              { return c.devURL, c.hasDevURL }
func (c *testConfig) BuildFrontendDist() (*FrontendDist, bool) { return c.dist, c.dist != nil }
func (c *testConfig) AppCSP() (string, bool)                   { return c.csp, c.hasCSP }
func (c *testConfig) AppDevCSP() (string, bool)                { return c.devCSP, c.hasDevCSP }
func (c *testConfig) AppSecurityPattern() PatternKind          { return c.pattern }
func (c *testConfig) AppFreezePrototype() bool                 { return c.freeze }
func (c *testConfig) AppDangerousDisableAssetCSPModification() DisabledCSPModificationKind {
	return c.disabledCSP
}
func (c *testConfig) AppWithGlobalTauri() bool           { return c.globalTauri }
func (c *testConfig) AppTrayIconPath() (string, bool)    { return c.trayIcon, c.hasTray }
func (c *testConfig) BundleIcons() []string              { return c.icons }
func (c *testConfig) MacOSBundleName() (string, bool)    { return c.bundleName, c.hasBundleName }
func (c *testConfig) MacOSBundleVersion() (string, bool) { return c.bundleVer, c.hasBundleVer }
func (c *testConfig) ConfiguredCapabilities() []acl.CapabilityEntry {
	return c.caps
}

func TestGenerateContextDesktopAndDeterminism(t *testing.T) {
	root := t.TempDir()
	cfgDir := filepath.Join(root, "src-tauri")
	distDir := filepath.Join(cfgDir, "dist")
	isoDir := filepath.Join(cfgDir, "isolation")
	outDir := filepath.Join(root, "out")
	for _, d := range []string{filepath.Join(cfgDir, "icons"), distDir, isoDir, outDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "icons", "icon.png"), makeRGBA8PNG(2, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "icons", "icon.icns"), []byte("fake-icns"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "Info.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>LSMinimumSystemVersion</key><string>10.13</string></dict></plist>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(distDir, "index.html"), []byte("<html><head><style>a{}</style></head><body><script>1</script></body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(isoDir, "index.html"), []byte("<html><head><script src=\"/hook.js\"></script></head><body></body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(isoDir, "hook.js"), []byte("window.__TAURI_ISOLATION_HOOK__ = (p) => p;"), 0o644); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(cfgDir, "global.js")
	if err := os.WriteFile(scriptPath, []byte("window.__GLOBAL__ = 1;"), 0o644); err != nil {
		t.Fatal(err)
	}
	listBytes, _ := json.Marshal([]string{scriptPath})
	if err := os.WriteFile(filepath.Join(outDir, globalAPIScriptFileListPath), listBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	// Minimal ACL manifest + capability
	if err := os.WriteFile(filepath.Join(outDir, acl.ACLManifestsFileName), []byte(`{"core:app":{"default_permission":null,"permissions":{"allow-version":{"identifier":"allow-version","commands":{"allow":["version"],"deny":[]}}},"permission_sets":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, acl.CapabilitiesFileName), []byte(`{"main":{"identifier":"main","windows":["main"],"permissions":["core:app:allow-version"],"local":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &testConfig{
		productName:   "MyApp",
		hasProduct:    true,
		version:       "1.2.3-alpha.1+build.4",
		hasVersion:    true,
		dist:          &FrontendDist{Kind: FrontendDistDirectory, Directory: "dist"},
		csp:           "default-src 'self'",
		hasCSP:        true,
		pattern:       PatternKind{Use: PatternIsolation, Dir: "isolation"},
		globalTauri:   true,
		trayIcon:      "icons/icon.png",
		hasTray:       true,
		icons:         []string{"icons/icon.icns", "icons/icon.png"},
		bundleName:    "My Bundle",
		hasBundleName: true,
		bundleVer:     "99",
		hasBundleVer:  true,
	}

	run := func(target acl.Target, dev, enableIso, testFlag bool) *GeneratedContext {
		ctx, err := GenerateContext(ContextData{
			Dev:                     dev,
			Config:                  cfg,
			ConfigParent:            cfgDir,
			OutDir:                  outDir,
			Package:                 PackageInfo{CrateName: "my-app", Authors: "Test", Description: "Desc"},
			Target:                  target,
			Test:                    testFlag,
			EnableIsolation:         enableIso,
			IsolationSchemaOverride: "isolation-fixed",
			IsolationKeyOverride:    "key-fixed",
		})
		if err != nil {
			t.Fatalf("GenerateContext(%s, dev=%v): %v", target, dev, err)
		}
		return ctx
	}

	macDev1 := run(acl.TargetMacOS, true, true, false)
	macDev2 := run(acl.TargetMacOS, true, true, false)
	if !bytes.Equal(macDev1.GoSource, macDev2.GoSource) {
		t.Fatalf("macOS dev GoSource not deterministic")
	}
	if bytes.Contains(macDev1.GoSource, []byte(root)) {
		t.Fatalf("GoSource leaked absolute path %q", root)
	}
	if macDev1.DefaultWindowIcon == nil || macDev1.AppIcon == nil || macDev1.TrayIcon == nil || macDev1.InfoPlist == nil {
		t.Fatalf("expected macOS dev icons and InfoPlist")
	}
	if macDev1.Pattern != PatternIsolation || macDev1.Isolation == nil || macDev1.Isolation.Schema != "isolation-fixed" {
		t.Fatalf("expected isolation context")
	}
	if !macDev1.HasGlobalScripts || len(macDev1.GlobalAPIScripts) != 1 {
		t.Fatalf("expected global API script loaded")
	}
	if macDev1.ResolvedACL == nil || len(macDev1.ResolvedACL.AllowedCommands["plugin:app|version"]) != 1 {
		t.Fatalf("expected resolved ACL command plugin:app|version, got %+v", macDev1.ResolvedACL)
	}
	plistBytes, err := os.ReadFile(filepath.Join(outDir, macDev1.InfoPlist.RelPath))
	if err != nil {
		t.Fatal(err)
	}
	plistStr := string(plistBytes)
	for _, want := range []string{"<string>My Bundle</string>", "<string>1.2.3-alpha.1+build.4</string>", "<string>99</string>", "<string>10.13</string>"} {
		if !strings.Contains(plistStr, want) {
			t.Errorf("Info.plist missing %s:\n%s", want, plistStr)
		}
	}

	// Test=true skips Info.plist; EnableIsolation=false falls back to Brownfield.
	macTest := run(acl.TargetMacOS, true, false, true)
	if macTest.InfoPlist != nil {
		t.Errorf("expected nil InfoPlist when Test=true")
	}
	if macTest.Pattern != PatternBrownfield {
		t.Errorf("expected Brownfield fallback when EnableIsolation=false")
	}

	// Windows uses app icon resource instead of embedded PNG; mobile skips tray icon.
	win := run(acl.TargetWindows, false, true, false)
	if !win.DefaultWindowIconFromResource || win.DefaultWindowIcon != nil || win.AppIcon != nil || win.TrayIcon == nil {
		t.Errorf("unexpected Windows icon flags: fromRes=%v def=%v app=%v tray=%v",
			win.DefaultWindowIconFromResource, win.DefaultWindowIcon, win.AppIcon, win.TrayIcon)
	}
	ios := run(acl.TargetIOS, false, false, false)
	if ios.TrayIcon != nil {
		t.Errorf("expected no tray icon on iOS")
	}

	// WriteGeneratedContext writes cleanly.
	genFile := filepath.Join(root, "gen", "context_gen.go")
	if err := WriteGeneratedContext(win, genFile); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(genFile); err != nil || !bytes.Equal(b, win.GoSource) {
		t.Fatalf("WriteGeneratedContext mismatch: %v", err)
	}
}

func TestGenerateContextErrorsAndDevURL(t *testing.T) {
	root := t.TempDir()
	cfgDir := filepath.Join(root, "cfg")
	outDir := filepath.Join(root, "out")
	_ = os.MkdirAll(filepath.Join(cfgDir, "icons"), 0o755)
	_ = os.MkdirAll(outDir, 0o755)
	_ = os.WriteFile(filepath.Join(cfgDir, "icons", "icon.png"), makeRGBA8PNG(1, 1), 0o644)

	// Dev + devURL skips frontendDist even when directory does not exist.
	ctx, err := GenerateContext(ContextData{
		Dev: true,
		Config: &testConfig{
			devURL:    "http://localhost:5173",
			hasDevURL: true,
			dist:      &FrontendDist{Kind: FrontendDistDirectory, Directory: "missing"},
		},
		ConfigParent: cfgDir,
		OutDir:       outDir,
		Target:       acl.TargetLinux,
	})
	if err != nil {
		t.Fatalf("dev+devURL should skip assets: %v", err)
	}
	if len(ctx.Assets.Assets) != 0 {
		t.Errorf("expected 0 assets with devURL, got %d", len(ctx.Assets.Assets))
	}

	// Missing frontendDist directory returns error.
	_, err = GenerateContext(ContextData{
		Config: &testConfig{
			dist: &FrontendDist{Kind: FrontendDistDirectory, Directory: "missing"},
		},
		ConfigParent: cfgDir,
		OutDir:       outDir,
		Target:       acl.TargetLinux,
	})
	if err == nil || !strings.Contains(err.Error(), "doesn't exist") {
		t.Errorf("expected missing frontendDist error, got %v", err)
	}

	// Isolation dir without __TAURI_ISOLATION_HOOK__ returns error.
	isoDir := filepath.Join(cfgDir, "iso-bad")
	_ = os.MkdirAll(isoDir, 0o755)
	_ = os.WriteFile(filepath.Join(isoDir, "index.html"), []byte("<html></html>"), 0o644)
	_, err = GenerateContext(ContextData{
		Config: &testConfig{
			pattern: PatternKind{Use: PatternIsolation, Dir: "iso-bad"},
		},
		ConfigParent:    cfgDir,
		OutDir:          outDir,
		Target:          acl.TargetLinux,
		EnableIsolation: true,
	})
	if err == nil || !strings.Contains(err.Error(), "__TAURI_ISOLATION_HOOK__") {
		t.Errorf("expected missing isolation hook error, got %v", err)
	}

	// Invalid semver returns ErrVersion.
	for _, bad := range []string{"", "1.2", "01.2.3", "1.2.3-01", "1.2.3+", "1.2.3-"} {
		_, err := GenerateContext(ContextData{
			Config:       &testConfig{version: bad, hasVersion: true},
			ConfigParent: cfgDir,
			OutDir:       outDir,
			Target:       acl.TargetLinux,
		})
		if err == nil || !strings.Contains(err.Error(), "version error") {
			t.Errorf("expected version error for %q, got %v", bad, err)
		}
	}

	_ = tauriutils.ScriptNonceToken
}

type fakeConfigLoader struct {
	raw     map[string]any
	readErr error
	got     map[string]any
}

func (f *fakeConfigLoader) ReadFrom(acl.Target, string) (map[string]any, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.raw, nil
}

func (f *fakeConfigLoader) DecodeConfig(raw map[string]any) (Config, error) {
	f.got = raw
	name, ok := raw["productName"].(string)
	return &testConfig{productName: name, hasProduct: ok}, nil
}

func TestGetConfigMergePatch(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, "tauri.conf.json")
	if err := os.WriteFile(cfgPath, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TAURI_CONFIG", `{"productName":"Patched","removeMe":null}`)
	loader := &fakeConfigLoader{raw: map[string]any{"productName": "Base", "removeMe": "gone", "keep": 1}}
	cfg, parent, err := GetConfig(cfgPath, loader)
	if err != nil {
		t.Fatal(err)
	}
	if parent != root {
		t.Errorf("parent = %q, want %q", parent, root)
	}
	name, ok := cfg.ProductName()
	if !ok || name != "Patched" {
		t.Errorf("productName = (%q, %v), want Patched", name, ok)
	}
	if _, exists := loader.got["removeMe"]; exists {
		t.Errorf("expected removeMe deleted by merge patch")
	}

	t.Setenv("TAURI_CONFIG", `{bad-json`)
	if _, _, err := GetConfig(cfgPath, loader); err == nil || !strings.Contains(err.Error(), "TAURI_CONFIG") {
		t.Errorf("expected TAURI_CONFIG parse error, got %v", err)
	}
	t.Setenv("TAURI_CONFIG", `{"productName":"Patched"} trailing`)
	if _, _, err := GetConfig(cfgPath, loader); err == nil || !strings.Contains(err.Error(), "trailing characters") {
		t.Errorf("expected serdejson trailing characters error, got %v", err)
	}
}

func TestPR216ReviewFixesCompileAndPaths(t *testing.T) {
	// 1. Absolute frontendDist replaces ConfigParent (PathBuf::join semantics).
	root := t.TempDir()
	cfgDir := filepath.Join(root, "project")
	absDist := filepath.Join(root, "project", "dist")
	outDir := filepath.Join(root, "out")
	for _, d := range []string{filepath.Join(cfgDir, "icons"), absDist, outDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "icons", "icon.png"), makeRGBA8PNG(2, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(absDist, "plain.a b"), []byte("space-ext"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(absDist, "한글.txt"), []byte("korean"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(absDist, "a%20b.txt"), []byte("percent"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(absDist, ".hidden"), []byte("dotfile"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(absDist, "empty.bin"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(absDist, "index.html"), []byte("<!DOCTYPE html><html><head></head><body>ok</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(cfgDir, "outside")
	if err := os.WriteFile(outsideFile, []byte("escaped-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	hasEscapeSymlink := false
	if runtime.GOOS != "windows" {
		if err := os.Symlink("../outside", filepath.Join(absDist, "alias")); err != nil {
			t.Fatal(err)
		}
		hasEscapeSymlink = true
	}

	cfg := &testConfig{
		productName: "CompileTest",
		hasProduct:  true,
		version:     "1.0.0",
		hasVersion:  true,
		dist:        &FrontendDist{Kind: FrontendDistDirectory, Directory: absDist},
		csp:         "default-src 'self'",
		hasCSP:      true,
		trayIcon:    "icons/icon.png",
		hasTray:     true,
		icons:       []string{"icons/icon.png"},
	}
	ctx, err := GenerateContext(ContextData{
		Dev:          false,
		Config:       cfg,
		ConfigParent: cfgDir,
		OutDir:       outDir,
		Target:       acl.TargetMacOS,
		Test:         true,
	})
	if err != nil {
		t.Fatalf("GenerateContext with absolute frontendDist failed: %v", err)
	}
	if hasEscapeSymlink {
		foundAlias := false
		for _, entry := range ctx.Assets.Assets {
			if entry.Key.String() == "/alias" {
				foundAlias = true
				if string(entry.Data) != "escaped-content" {
					t.Errorf("symlink /alias data = %q, want %q", string(entry.Data), "escaped-content")
				}
			}
		}
		if !foundAlias {
			t.Errorf("expected symlink /alias in generated assets")
		}
	}
	// Verify every cache filename uses fixed safe hex alphabet (no spaces, %, Unicode).
	for _, entry := range ctx.Assets.Assets {
		base := strings.TrimPrefix(entry.RelPath, TargetPath+"/")
		if len(base) != 64 {
			t.Errorf("expected 64-char hex cache name, got %q", entry.RelPath)
		}
		for _, ch := range base {
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
				t.Errorf("non-hex char %q in cache filename %q", ch, entry.RelPath)
			}
		}
	}

	// EmitGoChecked rejects invalid Go identifiers and nil decompressor on compressed assets.
	if _, err := ctx.Assets.EmitGoChecked("bad-pkg", "Site", ""); err == nil {
		t.Error("expected error for invalid package identifier")
	}
	if _, err := ctx.Assets.EmitGoChecked("main", "123bad", ""); err == nil {
		t.Error("expected error for invalid var identifier")
	}
	compAssets := &EmbeddedAssets{Compressed: true}
	if _, err := compAssets.EmitGoChecked("main", "Site", ""); err == nil {
		t.Error("expected error for compressed assets without decompressor")
	}

	// 2. Really compile and run generated context package inside the module with a main() stub.
	// Only run go build/run when host has repo root go.mod (not standalone windows test.exe).
	modRoot, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Clean(filepath.Join(modRoot, "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err == nil {
		buildDir, err := os.MkdirTemp(filepath.Join(repoRoot, "internal", "port", "tauricodegen"), ".tmp-genpkg-*")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(buildDir)
		if err := os.WriteFile(filepath.Join(buildDir, "context_gen.go"), ctx.GoSource, 0o644); err != nil {
			t.Fatal(err)
		}
		assetSub := filepath.Join(buildDir, TargetPath)
		if err := os.MkdirAll(assetSub, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, entry := range ctx.Assets.Assets {
			data, err := os.ReadFile(entry.OutPath)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(buildDir, filepath.FromSlash(entry.RelPath)), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, ic := range []*CachedIcon{ctx.DefaultWindowIcon, ctx.TrayIcon} {
			if ic != nil {
				data, err := os.ReadFile(filepath.Join(outDir, ic.Cache.RelPath))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(buildDir, ic.Cache.RelPath), data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		mainStub := `package main

import (
	"fmt"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func main() {
	ea := loadGeneratedAssets()
	checks := map[string]string{
		"/plain.a b": "space-ext",
		"/한글.txt":    "korean",
		"/a%20b.txt": "percent",
		"/.hidden":   "dotfile",
		"/empty.bin": "",
	}
	for k, want := range checks {
		got, err := ea.GetWithError(tauriutils.NewAssetKey(k))
		if err != nil || string(got) != want {
			panic(fmt.Sprintf("%s: got (%q, %v), want %q", k, string(got), err, want))
		}
	}
	if generatedDefaultWindowIcon.Width != 2 || generatedTrayIcon.Height != 2 {
		panic("unexpected icon dims")
	}
}
`
		if err := os.WriteFile(filepath.Join(buildDir, "main.go"), []byte(mainStub), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", "run", ".")
		cmd.Dir = buildDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("generated package failed to build/run: %v\n%s", err, out)
		}
	}
}

type noopCompressor struct{}

func (noopCompressor) Compress(src []byte, _ CompressionSettings) ([]byte, error) {
	return src, nil
}

func TestSurvivingMutations(t *testing.T) {
	root := t.TempDir()
	outDir := filepath.Join(root, "out")
	distDir := filepath.Join(root, "dist")
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Compression refused even when a non-nil Compressor is supplied.
	if err := os.WriteFile(filepath.Join(distDir, "index.html"), []byte("<!DOCTYPE html><html><head></head><body>ok</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := GenerateContext(ContextData{
		Config: &testConfig{
			dist: &FrontendDist{Kind: FrontendDistDirectory, Directory: distDir},
		},
		ConfigParent: root,
		OutDir:       outDir,
		Target:       acl.TargetLinux,
		Compress:     true,
		Compressor:   noopCompressor{},
	})
	if err == nil {
		t.Fatal("expected GenerateContext to reject Compress=true even with a non-nil Compressor")
	}

	// 2. Cache filename is derived from content (BLAKE3), NOT from asset path.
	dupDir := filepath.Join(root, "dup")
	if err := os.MkdirAll(dupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dupDir, "a.txt"), []byte("same-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dupDir, "b.txt"), []byte("same-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := NewAssetOptions(PatternKind{Use: PatternBrownfield})
	opts.OutDir = outDir
	ea1, err := NewEmbeddedAssets(EmbeddedAssetsInput{dupDir}, &opts, mapCoreAssets(&opts))
	if err != nil {
		t.Fatal(err)
	}
	if len(ea1.Assets) != 2 {
		t.Fatalf("expected 2 assets, got %d", len(ea1.Assets))
	}
	if ea1.Assets[0].RelPath != ea1.Assets[1].RelPath {
		t.Errorf("identical content at different paths must share cache file: %q vs %q", ea1.Assets[0].RelPath, ea1.Assets[1].RelPath)
	}
	if err := os.WriteFile(filepath.Join(dupDir, "a.txt"), []byte("changed-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	ea2, err := NewEmbeddedAssets(EmbeddedAssetsInput{dupDir}, &opts, mapCoreAssets(&opts))
	if err != nil {
		t.Fatal(err)
	}
	if ea2.Assets[0].RelPath == ea1.Assets[0].RelPath {
		t.Errorf("changing content at same path must change cache file: %q", ea2.Assets[0].RelPath)
	}

	// 3. Non-lexical frontendDist join across symlink (kills filepath.Join / Clean mutation).
	if runtime.GOOS != "windows" {
		// link -> nested/dir; "link/../sibling" reaches "nested/sibling" via OS,
		// whereas lexical clean turns it into "sibling" (wrong directory!).
		nestedDir := filepath.Join(root, "nested", "dir")
		nestedSib := filepath.Join(root, "nested", "sibling")
		wrongSib := filepath.Join(root, "sibling")
		for _, d := range []string{nestedDir, nestedSib, wrongSib} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(nestedSib, "marker.txt"), []byte("real-os-path"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wrongSib, "marker.txt"), []byte("wrong-lexical"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(nestedDir, filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "icons"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "icons", "icon.png"), makeRGBA8PNG(1, 1), 0o644); err != nil {
			t.Fatal(err)
		}
		ctx, err := GenerateContext(ContextData{
			Config: &testConfig{
				dist: &FrontendDist{Kind: FrontendDistDirectory, Directory: "link/../sibling"},
			},
			ConfigParent: root,
			OutDir:       outDir,
			Target:       acl.TargetLinux,
		})
		if err != nil {
			t.Fatalf("GenerateContext symlink/.. frontendDist failed: %v", err)
		}
		if len(ctx.Assets.Assets) != 1 || string(ctx.Assets.Assets[0].Data) != "real-os-path" {
			t.Fatalf("expected real-os-path from OS symlink/.. resolution, got %+v", ctx.Assets.Assets)
		}
	}

	// 4. Paeth predictor branches and tie-breaks (a, b, c).
	if got := paethPredictor(30, 10, 0); got != 30 {
		t.Errorf("paeth(30,10,0) = %d, want 30", got)
	}
	if got := paethPredictor(10, 30, 0); got != 30 {
		t.Errorf("paeth(10,30,0) = %d, want 30", got)
	}
	if got := paethPredictor(10, 30, 20); got != 20 {
		t.Errorf("paeth(10,30,20) = %d, want 20", got)
	}
	if got := paethPredictor(10, 20, 30); got != 10 {
		t.Errorf("paeth(10,20,30) = %d, want 10", got)
	}
	if got := paethPredictor(12, 34, 56); got != 12 {
		t.Errorf("paeth(12,34,56) = %d, want 12", got)
	}
	if got := paethPredictor(10, 10, 12); got != 10 {
		t.Errorf("paeth(10,10,12) = %d, want 10", got)
	}
	// 5. Also verify SVG <script> text is NOT treated as raw text (HTML5 escapes &).
	doc, err := html2.ParseDoc(`<!DOCTYPE html><html><body><svg><script>a&amp;b</script></svg></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	ser := string(html2.SerializeDoc(doc))
	if !strings.Contains(ser, `<svg><script>a&amp;b</script></svg>`) {
		t.Errorf("SVG script text must remain escaped, got %q", ser)
	}
	// 6. Verify ICO 24bpp AND mask bit=1 zeroes alpha (ico 0.6 applies AND mask for bpp < 32).
	dib24 := make([]byte, 6+16+40+4+4)
	dib24[2], dib24[4] = 1, 1
	dib24[6], dib24[7], dib24[10], dib24[12] = 1, 1, 1, 24
	dib24[14], dib24[18] = 48, 22
	dib24[22], dib24[26], dib24[30], dib24[34], dib24[36] = 40, 1, 2, 1, 24
	dib24[62], dib24[63], dib24[64] = 0x10, 0x20, 0x30
	dib24[66] = 0x80 // AND mask bit=1 -> alpha=0
	icoPath := filepath.Join(root, "andmask.ico")
	if err := os.WriteFile(icoPath, dib24, 0o644); err != nil {
		t.Fatal(err)
	}
	ic, err := NewICOCachedIcon(outDir, icoPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ic.Data, []byte{0x30, 0x20, 0x10, 0x00}) {
		t.Errorf("ICO AND mask ignored: got %x, want 30201000", ic.Data)
	}
}

func TestNewRawAndPNGCachedIconDirect(t *testing.T) {
	dir := t.TempDir()
	outDir := t.TempDir()

	// NewRawCachedIcon stores the exact file bytes verbatim.
	rawBytes := []byte("raw-icon-payload-bytes")
	rawPath := filepath.Join(dir, "app.icns")
	if err := os.WriteFile(rawPath, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	rawIcon, err := NewRawCachedIcon(outDir, rawPath)
	if err != nil {
		t.Fatalf("NewRawCachedIcon failed: %v", err)
	}
	wantRawSum := Checksum(rawBytes)
	if rawIcon.Format != IconFormatRaw || rawIcon.Cache.Checksum != wantRawSum || rawIcon.Cache.RelPath != wantRawSum || !bytes.Equal(rawIcon.Data, rawBytes) {
		t.Fatalf("unexpected raw icon: %+v (want sum=%s)", rawIcon, wantRawSum)
	}
	diskRaw, err := os.ReadFile(filepath.Join(outDir, rawIcon.Cache.RelPath))
	if err != nil || !bytes.Equal(diskRaw, rawBytes) {
		t.Fatalf("raw icon disk mismatch: len=%d err=%v", len(diskRaw), err)
	}

	// NewPNGCachedIcon decodes native 1x1 RGBA PNG bytes and records dimensions.
	pngBytes := makeRGBA8PNG(1, 1)
	pngPath := filepath.Join(dir, "icon.png")
	if err := os.WriteFile(pngPath, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	pngIcon, err := NewPNGCachedIcon(outDir, pngPath)
	if err != nil {
		t.Fatalf("NewPNGCachedIcon failed: %v", err)
	}
	if pngIcon.Format != IconFormatImage || pngIcon.Width != 1 || pngIcon.Height != 1 || len(pngIcon.Data) != 4 {
		t.Fatalf("unexpected png icon: %+v", pngIcon)
	}
	wantPNGSum := Checksum(pngIcon.Data)
	if pngIcon.Cache.Checksum != wantPNGSum || pngIcon.Cache.RelPath != wantPNGSum {
		t.Fatalf("png icon checksum = %q, want %q", pngIcon.Cache.Checksum, wantPNGSum)
	}
	diskPNG, err := os.ReadFile(filepath.Join(outDir, pngIcon.Cache.RelPath))
	if err != nil || !bytes.Equal(diskPNG, pngIcon.Data) {
		t.Fatalf("png icon disk mismatch: got=%x want=%x err=%v", diskPNG, pngIcon.Data, err)
	}
}
