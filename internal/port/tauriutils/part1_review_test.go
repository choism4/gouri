package tauriutils

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/port/glob"
)

func TestPR183ReviewRegressions(t *testing.T) {
	// 1-4: component-by-component glob walk matching glob 0.3.4 / tauri-utils 2.10.4.
	tmp := t.TempDir()
	res := filepath.Join(tmp, "res")
	sub := filepath.Join(res, "sub")
	deep := filepath.Join(sub, "deep")
	ext := filepath.Join(tmp, "ext")
	extReal := filepath.Join(tmp, "ext_real")
	for _, d := range []string{res, sub, deep, ext, extReal} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p string) {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 6 direct files in res/ (2 .txt), 5 deeper files.
	for _, name := range []string{"a.txt", "b.txt", "c.bin", "d.md", "e.json", "..odd"} {
		write(filepath.Join(res, name))
	}
	for _, p := range []string{
		filepath.Join(sub, "s1.txt"),
		filepath.Join(sub, "s2.txt"),
		filepath.Join(sub, "s3.txt"),
		filepath.Join(deep, "d.txt"),
		filepath.Join(deep, "d2.txt"),
	} {
		write(p)
	}
	write(filepath.Join(extReal, "x1.txt"))
	write(filepath.Join(extReal, "x2.txt"))
	if err := os.Symlink(extReal, filepath.Join(res, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(extReal, filepath.Join(ext, "ln")); err != nil {
		t.Fatal(err)
	}

	t.Chdir(tmp)

	// Blocker 1: * stays inside its directory.
	gotStar, errs := NewResourcePaths([]string{"res/*"}, false).Collect()
	if len(errs) != 0 || len(gotStar) != 6 {
		t.Fatalf("res/*: got=%d files errs=%v, want 6 files 0 errs", len(gotStar), errs)
	}
	gotTxt, errs := NewResourcePaths([]string{"res/*.txt"}, false).Collect()
	if len(errs) != 0 || len(gotTxt) != 2 {
		t.Fatalf("res/*.txt: got=%d files errs=%v, want 2 files 0 errs", len(gotTxt), errs)
	}
	// Verify deterministic sorted order from glob.Glob.
	gr, gerr := glob.Glob("res/*.txt")
	if gerr != nil || len(gr) != 2 || gr[0].Path != filepath.Join("res", "a.txt") || gr[1].Path != filepath.Join("res", "b.txt") {
		t.Fatalf("glob.Glob sorted order mismatch: %+v err=%v", gr, gerr)
	}

	// Blocker 2: ./res/*, ./res/*.txt, res//*.txt, res/sub/../*.txt all match.
	rpDot := NewResourcePaths([]string{"./res/*"}, false)
	gotDot, errs := rpDot.Collect()
	if len(errs) != 0 || len(gotDot) != 6 {
		t.Fatalf("./res/*: got=%d files errs=%v, want 6", len(gotDot), errs)
	}
	// Watch list keeps "./res".
	wantWatch := "." + string(filepath.Separator) + "res"
	if got := rpDot.RerunIfChanged(); len(got) != 1 || got[0] != wantWatch {
		t.Fatalf("RerunIfChanged=%v, want [%q]", got, wantWatch)
	}
	for _, pat := range []string{"./res/*.txt", "res//*.txt", "res/sub/../*.txt"} {
		got, errs := NewResourcePaths([]string{pat}, false).Collect()
		if len(errs) != 0 || len(got) != 2 {
			t.Fatalf("%s: got=%d files errs=%v, want 2", pat, len(got), errs)
		}
	}

	// Blocker 3: non-cyclic linked directories are followed (glob and plain root).
	gotLinkGlob, errs := NewResourcePaths([]string{"res/link/*"}, false).Collect()
	if len(errs) != 0 || len(gotLinkGlob) != 2 {
		t.Fatalf("res/link/*: got=%d errs=%v, want 2", len(gotLinkGlob), errs)
	}
	gotExtGlob, errs := NewResourcePaths([]string{"ext/ln/*"}, false).Collect()
	if len(errs) != 0 || len(gotExtGlob) != 2 {
		t.Fatalf("ext/ln/*: got=%d errs=%v, want 2", len(gotExtGlob), errs)
	}
	gotExtPlain, errs := NewResourcePaths([]string{"ext/ln"}, true).Collect()
	if len(errs) != 0 || len(gotExtPlain) != 2 {
		t.Fatalf("plain ext/ln: got=%d errs=%v, want 2", len(gotExtPlain), errs)
	}
	gotRec, errs := NewResourcePaths([]string{"res/**/*"}, false).Collect()
	if len(errs) != 0 {
		t.Fatalf("res/**/* unexpected errs: %v", errs)
	}
	hasLinkedFile := false
	for _, r := range gotRec {
		if r.Path == filepath.Join("res", "link", "x1.txt") {
			hasLinkedFile = true
		}
	}
	if !hasLinkedFile {
		t.Fatalf("res/**/* did not follow non-cyclic symlink res/link: %+v", gotRec)
	}

	// Mapping: ..odd is a normal filename, not a parent traversal.
	gotMap, errs := NewResourcePathsFromMap(map[string]string{"res": "out"}, true).Collect()
	if len(errs) != 0 {
		t.Fatalf("map res unexpected errs: %v", errs)
	}
	foundOdd := false
	wantOddTarget := filepath.Join("out", "..odd")
	for _, r := range gotMap {
		if r.Path == filepath.Join("res", "..odd") {
			foundOdd = true
			if r.Target != wantOddTarget {
				t.Fatalf("..odd target=%q, want %q", r.Target, wantOddTarget)
			}
		}
	}
	if !foundOdd {
		t.Fatalf("..odd missing from mapped walk: %+v", gotMap)
	}

	// Blocker 4: unreadable subdirectory yields readable sibling files AND one error.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		permRoot := filepath.Join(tmp, "permroot")
		unreadable := filepath.Join(permRoot, "nope")
		if err := os.MkdirAll(unreadable, 0o755); err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(permRoot, "ok.txt"))
		if err := os.Chmod(unreadable, 0o000); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(unreadable, 0o755)
		gotP, errsP := NewResourcePaths([]string{permRoot}, true).Collect()
		if len(gotP) != 1 || len(errsP) != 1 {
			t.Fatalf("unreadable subdir walk: got=%+v errs=%v, want 1 file and 1 err", gotP, errsP)
		}
		gotPG, errsPG := NewResourcePaths([]string{filepath.Join(permRoot, "**", "*")}, false).Collect()
		if len(gotPG) != 1 || len(errsPG) != 1 {
			t.Fatalf("unreadable subdir glob: got=%+v errs=%v, want 1 file and 1 err", gotPG, errsPG)
		}
	}

	// Blocker 5: ReadLine searches '\n' across the whole available chunk before '\r'.
	for _, tc := range []struct {
		in   string
		want []string
	}{
		{"\rabc\n", []string{"\rabc\n"}},
		{"\rabc\ndef\rghi", []string{"\rabc\n", "def\r", "ghi"}},
		{"\r", []string{"\r"}},
		{"\r\n", []string{"\r\n"}},
		{"a\rb\rc", []string{"a\r", "b\r", "c"}},
	} {
		br := bufio.NewReader(bytes.NewReader([]byte(tc.in)))
		var got []string
		for {
			var line []byte
			n, err := ReadLine(br, &line)
			if err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				break
			}
			got = append(got, string(line))
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("ReadLine(%q)=%q, want %q", tc.in, got, tc.want)
		}
	}

	// Brotli missing decompressor returns explicit ErrMissingBrotliDecompressor.
	ea := NewCompressedEmbeddedAssets(map[string][]byte{"/index.html": []byte("br")}, nil, nil, nil)
	if _, err := ea.GetWithError(NewAssetKey("index.html")); !errors.Is(err, ErrMissingBrotliDecompressor) {
		t.Fatalf("expected ErrMissingBrotliDecompressor, got %v", err)
	}
	if _, err := ea.GetWithError(NewAssetKey("absent.html")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}

	// Blocker 1 (round 2): descending through symlink + ".." must NOT clean the path.
	outside := filepath.Join(tmp, "outside")
	inside := filepath.Join(outside, "inside")
	outSelect := filepath.Join(outside, "select")
	localSelect := filepath.Join(tmp, "select")
	for _, d := range []string{inside, outSelect, localSelect} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outSelect, "keep"), []byte("OUTSIDE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localSelect, "keep"), []byte("LOCAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(inside, filepath.Join(tmp, "via")); err != nil {
		t.Fatal(err)
	}
	viaMap, viaErrs := NewResourcePathsFromMap(map[string]string{"via/../select": "out"}, true).Collect()
	wantViaPath := "via" + string(filepath.Separator) + ".." + string(filepath.Separator) + "select" + string(filepath.Separator) + "keep"
	wantViaTarget := "out" + string(filepath.Separator) + "keep"
	if len(viaErrs) != 0 || len(viaMap) != 1 || viaMap[0].Path != wantViaPath || viaMap[0].Target != wantViaTarget {
		t.Fatalf("via/../select map mismatch: res=%+v errs=%v, want path=%q target=%q", viaMap, viaErrs, wantViaPath, wantViaTarget)
	}
	data, err := os.ReadFile(viaMap[0].Path)
	// Unmodified tauri-utils 2.10.4 on Windows (run 51317174747, job 158530881987):
	// Win32 collapses ".." before following the symlink, so path is "via\\..\\select\\keep"
	// and reading it returns "LOCAL". On Unix the symlink is followed first ("OUTSIDE").
	wantViaData := "OUTSIDE"
	if runtime.GOOS == "windows" {
		wantViaData = "LOCAL"
	}
	if err != nil || string(data) != wantViaData {
		t.Fatalf("via/../select read %q (err=%v), want %s", string(data), err, wantViaData)
	}
	// List form keeps "_up_" for ".." components.
	upList, upErrs := NewResourcePaths([]string{"res/sub/../a.txt"}, false).Collect()
	if len(upErrs) != 0 || len(upList) != 1 || upList[0].Target != filepath.Join("res", "sub", "_up_", "a.txt") {
		t.Fatalf("res/sub/../a.txt list mismatch: res=%+v errs=%v", upList, upErrs)
	}

	// Blocker 2 (round 2): interior empty component after ** matches 0 files (1 error).
	emptyAfterRec, emptyAfterRecErrs := NewResourcePaths([]string{"res/**//*.txt"}, false).Collect()
	if len(emptyAfterRec) != 0 || len(emptyAfterRecErrs) != 1 {
		t.Fatalf("res/**//*.txt: got=%+v errs=%v, want 0 files and 1 error", emptyAfterRec, emptyAfterRecErrs)
	}

	// Unreadable subdirectory order: ResourcePaths follows native depth-first
	// directory order (os.Open + File.ReadDir without sorting), descending in place.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		hideRoot := filepath.Join(tmp, "hideroot")
		hideSub := filepath.Join(hideRoot, "aaa_hide")
		if err := os.MkdirAll(hideSub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hideRoot, "zzz_ok.txt"), []byte("ok"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(hideSub, 0o000); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(hideSub, 0o755)

		nativeEntries, err := osReadDirUnsorted(hideRoot)
		if err != nil {
			t.Fatal(err)
		}
		var wantOrder []string
		for _, e := range nativeEntries {
			if e.Name() == "aaa_hide" {
				wantOrder = append(wantOrder, "ERR")
			} else if e.Name() == "zzz_ok.txt" {
				wantOrder = append(wantOrder, "zzz_ok.txt")
			}
		}
		rpHide := NewResourcePaths([]string{hideRoot}, true)
		var gotOrder []string
		for {
			r, rerr, ok := rpHide.Next()
			if !ok {
				break
			}
			if rerr != nil {
				gotOrder = append(gotOrder, "ERR")
			} else {
				gotOrder = append(gotOrder, filepath.Base(r.Path))
			}
		}
		if !reflect.DeepEqual(gotOrder, wantOrder) {
			t.Fatalf("hideroot native order mismatch: got=%v want=%v", gotOrder, wantOrder)
		}
	}
}

func TestCommittedPart1Sample(t *testing.T) {
	// Always runs in CI without external oracle env vars.
	var extRows []struct {
		URI         string `json:"uri"`
		Mime        string `json:"mime"`
		MimeOctetFB string `json:"mime_octet_fb"`
	}
	mustReadJSON(t, filepath.Join("testdata", "mime_ext.json"), &extRows)
	if len(extRows) < 25 {
		t.Fatalf("missing mime_ext rows: %d", len(extRows))
	}
	for _, r := range extRows {
		if got := ParseMimeTypeFromURI(r.URI).String(); got != r.Mime {
			t.Errorf("ParseMimeTypeFromURI(%q)=%q want %q", r.URI, got, r.Mime)
		}
		if got := ParseMimeTypeFromURIWithFallback(r.URI, MimeOctetStream).String(); got != r.MimeOctetFB {
			t.Errorf("ParseMimeTypeFromURIWithFallback(%q)=%q want %q", r.URI, got, r.MimeOctetFB)
		}
	}

	var keyRows []struct {
		In  string `json:"in"`
		Out string `json:"out"`
	}
	mustReadJSON(t, filepath.Join("testdata", "assets_keys.json"), &keyRows)
	if len(keyRows) < 5 {
		t.Fatalf("missing assets_keys rows: %d", len(keyRows))
	}
	for _, r := range keyRows {
		if got := newAssetKeyForOS(r.In, false).String(); got != r.Out {
			t.Errorf("AssetKey(%q)=%q want %q", r.In, got, r.Out)
		}
	}

	var ioRows []struct {
		Input []byte   `json:"input"`
		Lines [][]byte `json:"lines"`
	}
	mustReadJSON(t, filepath.Join("testdata", "io_readline.json"), &ioRows)
	if len(ioRows) < 5 {
		t.Fatalf("missing io_readline rows: %d", len(ioRows))
	}
	for i, r := range ioRows {
		br := bufio.NewReader(bytes.NewReader(r.Input))
		var got [][]byte
		for {
			var line []byte
			n, err := ReadLine(br, &line)
			if err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				break
			}
			got = append(got, line)
		}
		if len(got) != len(r.Lines) {
			t.Fatalf("io row %d: got %d lines, want %d", i, len(got), len(r.Lines))
		}
		for j := range got {
			if !bytes.Equal(got[j], r.Lines[j]) {
				t.Fatalf("io row %d line %d mismatch", i, j)
			}
		}
	}
}

func TestCommittedReadLine1000AndResourcesV2(t *testing.T) {
	// 1. 1,000 Rust-recorded ReadLine rows (incl. \rabc\n, 8KB boundaries, UTF-8, NUL).
	var ioRows []struct {
		Input []byte   `json:"input"`
		Lines [][]byte `json:"lines"`
	}
	mustReadJSON(t, filepath.Join("testdata", "io_readline_1000.json"), &ioRows)
	if len(ioRows) != 1000 {
		t.Fatalf("expected 1000 io_readline rows, got %d", len(ioRows))
	}
	for i, r := range ioRows {
		// part1_oracle_v2.rs used std::io::Cursor<&[u8]>, whose fill_buf() exposes the entire slice at once.
		bufSize := 4096
		if len(r.Input) > bufSize {
			bufSize = len(r.Input)
		}
		br := bufio.NewReaderSize(bytes.NewReader(r.Input), bufSize)
		var got [][]byte
		for {
			var line []byte
			n, err := ReadLine(br, &line)
			if err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				break
			}
			got = append(got, line)
		}
		if len(got) != len(r.Lines) {
			t.Fatalf("io1000 row %d (len=%d): got %d lines (%q), want %d (%q)", i, len(r.Input), len(got), got, len(r.Lines), r.Lines)
		}
		for j := range got {
			if !bytes.Equal(got[j], r.Lines[j]) {
				t.Fatalf("io1000 row %d line %d: got %q, want %q", i, j, got[j], r.Lines[j])
			}
		}
	}

	// 2. 32 Rust-recorded ResourcePaths cases + mapped ..odd on an identical tree.
	if runtime.GOOS == "windows" {
		return
	}
	tmp := t.TempDir()
	res := filepath.Join(tmp, "res")
	sub := filepath.Join(res, "sub")
	deep := filepath.Join(sub, "deep")
	ext := filepath.Join(tmp, "ext")
	extReal := filepath.Join(tmp, "ext_real")
	permRoot := filepath.Join(tmp, "permroot")
	unreadable := filepath.Join(permRoot, "nope")
	empty := filepath.Join(tmp, "empty")
	for _, d := range []string{res, sub, deep, ext, extReal, permRoot, unreadable, empty} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{
		filepath.Join(res, "a.txt"),
		filepath.Join(res, "b.txt"),
		filepath.Join(res, "c.bin"),
		filepath.Join(res, "d.md"),
		filepath.Join(res, "e.json"),
		filepath.Join(res, "..odd"),
		filepath.Join(sub, "s1.txt"),
		filepath.Join(sub, "s2.txt"),
		filepath.Join(sub, "s3.txt"),
		filepath.Join(deep, "d.txt"),
		filepath.Join(deep, "d2.txt"),
		filepath.Join(extReal, "x1.txt"),
		filepath.Join(extReal, "x2.txt"),
		filepath.Join(permRoot, "ok.txt"),
	} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(extReal, filepath.Join(res, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(extReal, filepath.Join(ext, "ln")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unreadable, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(unreadable, 0o755)
	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses chmod 0000")
	}

	var v2 struct {
		Cases []struct {
			Pattern   string `json:"pattern"`
			AllowWalk bool   `json:"allow_walk"`
			OK        []struct {
				Path   string `json:"path"`
				Target string `json:"target"`
			} `json:"ok"`
			ErrCount int      `json:"err_count"`
			Watch    []string `json:"watch"`
		} `json:"cases"`
		MapResOut []struct {
			Path   string `json:"path"`
			Target string `json:"target"`
		} `json:"map_res_out"`
	}
	mustReadJSON(t, filepath.Join("testdata", "res_v2.json"), &v2)
	if len(v2.Cases) != 32 {
		t.Fatalf("expected 32 res_v2 cases, got %d", len(v2.Cases))
	}

	t.Chdir(tmp)
	toSet := func(rows []struct {
		Path   string `json:"path"`
		Target string `json:"target"`
	}) map[string]bool {
		m := make(map[string]bool, len(rows))
		for _, r := range rows {
			m[r.Path+"=>"+r.Target] = true
		}
		return m
	}
	for _, tc := range v2.Cases {
		rp := NewResourcePaths([]string{tc.Pattern}, tc.AllowWalk)
		gotRes, gotErrs := rp.Collect()
		if len(gotErrs) != tc.ErrCount {
			t.Errorf("pat=%q allow=%v: err_count=%d (%v), want %d", tc.Pattern, tc.AllowWalk, len(gotErrs), gotErrs, tc.ErrCount)
		}
		if !reflect.DeepEqual(rp.RerunIfChanged(), tc.Watch) {
			t.Errorf("pat=%q allow=%v: watch=%v, want %v", tc.Pattern, tc.AllowWalk, rp.RerunIfChanged(), tc.Watch)
		}
		wantSet := toSet(tc.OK)
		gotSet := make(map[string]bool, len(gotRes))
		for _, r := range gotRes {
			gotSet[r.Path+"=>"+r.Target] = true
		}
		if !reflect.DeepEqual(gotSet, wantSet) {
			t.Errorf("pat=%q allow=%v: entries mismatch\n got=%v\nwant=%v", tc.Pattern, tc.AllowWalk, gotSet, wantSet)
		}
	}
	gotMap, gotMapErrs := NewResourcePathsFromMap(map[string]string{"res": "out"}, true).Collect()
	if len(gotMapErrs) != 0 {
		t.Fatalf("map res->out errs=%v", gotMapErrs)
	}
	wantMapSet := toSet(v2.MapResOut)
	gotMapSet := make(map[string]bool, len(gotMap))
	for _, r := range gotMap {
		gotMapSet[r.Path+"=>"+r.Target] = true
	}
	if !reflect.DeepEqual(gotMapSet, wantMapSet) {
		t.Fatalf("map res->out mismatch:\n got=%v\nwant=%v", gotMapSet, wantMapSet)
	}
}

type fakeDirEntry struct {
	name string
	mode os.FileMode
}

func (f fakeDirEntry) Name() string               { return f.name }
func (f fakeDirEntry) IsDir() bool                { return f.mode.IsDir() }
func (f fakeDirEntry) Type() os.FileMode          { return f.mode.Type() }
func (f fakeDirEntry) Info() (os.FileInfo, error) { return nil, errors.New("unused") }

func TestWalkDirNoFollowNativeDepthFirstOrder(t *testing.T) {
	sep := string(filepath.Separator)
	root := "root"
	errDenied := errors.New("permission denied")

	// Directory "a_mid" sits between "z_first" and "b_last": walk must descend
	// into "a_mid" in place (no sorting, no postponing subdirectories after files).
	readable := func(dir string) ([]os.DirEntry, error) {
		switch dir {
		case root:
			return []os.DirEntry{
				fakeDirEntry{name: "z_first", mode: 0},
				fakeDirEntry{name: "a_mid", mode: os.ModeDir},
				fakeDirEntry{name: "link_dir", mode: os.ModeSymlink},
				fakeDirEntry{name: "b_last", mode: 0},
			}, nil
		case root + sep + "a_mid":
			return []os.DirEntry{
				fakeDirEntry{name: "inner", mode: 0},
			}, nil
		default:
			t.Fatalf("unexpected descend into %q", dir)
			return nil, nil
		}
	}
	gotReadable := walkDirNoFollowWith(root, readable)
	wantReadable := []string{
		root + sep + "z_first",
		root + sep + "a_mid",
		root + sep + "a_mid" + sep + "inner",
		root + sep + "link_dir",
		root + sep + "b_last",
	}
	if len(gotReadable) != len(wantReadable) {
		t.Fatalf("readable len=%d want=%d: %+v", len(gotReadable), len(wantReadable), gotReadable)
	}
	for i, w := range wantReadable {
		if gotReadable[i].err != nil || gotReadable[i].path != w {
			t.Fatalf("readable[%d]=%+v, want path=%q", i, gotReadable[i], w)
		}
	}

	// Same layout with unreadable "a_mid": error comes strictly between "z_first" and "b_last".
	unreadable := func(dir string) ([]os.DirEntry, error) {
		switch dir {
		case root:
			return []os.DirEntry{
				fakeDirEntry{name: "z_first", mode: 0},
				fakeDirEntry{name: "a_mid", mode: os.ModeDir},
				fakeDirEntry{name: "b_last", mode: 0},
			}, nil
		case root + sep + "a_mid":
			return nil, errDenied
		default:
			return nil, errors.New("unexpected dir")
		}
	}
	gotErr := walkDirNoFollowWith(root, unreadable)
	if len(gotErr) != 4 ||
		gotErr[0].path != root+sep+"z_first" || gotErr[0].err != nil ||
		gotErr[1].path != root+sep+"a_mid" || gotErr[1].err != nil ||
		!errors.Is(gotErr[2].err, errDenied) ||
		gotErr[3].path != root+sep+"b_last" || gotErr[3].err != nil {
		t.Fatalf("unreadable order mismatch: %+v", gotErr)
	}
}
