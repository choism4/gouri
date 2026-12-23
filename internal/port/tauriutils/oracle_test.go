// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Differential oracle test comparing internal/port/tauriutils against the
// unmodified Rust crates (tauri-utils 2.10.4, json5 0.4.1, json-patch 4.2.0).
//
// Always runs offline against internal/port/tauriutils/testdata/oracle_sample.jsonl.
// Run the full ~25,000-case sweep when the compiled Rust oracle binary is present:
//   GOURI_ORACLE_CONFIG=/path/to/oracle-config go test -v -run TestOracleSweep ./internal/port/tauriutils

package tauriutils

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

type oracleResp struct {
	OK          bool                `json:"ok"`
	Error       string              `json:"error"`
	JSON        string              `json:"json"`
	ValueJSON   string              `json:"value_json"`
	ConfigOK    bool                `json:"config_ok"`
	ConfigJSON  string              `json:"config_json"`
	ConfigError string              `json:"config_error"`
	Paths       []string            `json:"paths"`
	Path        string              `json:"path"`
	Features    []string            `json:"features"`
	Display     string              `json:"display"`
	Map         map[string][]string `json:"map"`
	CanModify   bool                `json:"can_modify"`
	RGBA        []uint8             `json:"rgba"`
	UTIs        []string            `json:"utis"`
	Target      string              `json:"target"`
	IsMobile    bool                `json:"is_mobile"`
	IsDesktop   bool                `json:"is_desktop"`
}

func runOracleBatch(t *testing.T, bin string, reqs []map[string]any) []oracleResp {
	t.Helper()
	tmpDir := t.TempDir()
	inPath := filepath.Join(tmpDir, "reqs.jsonl")
	inFile, err := os.Create(inPath)
	if err != nil {
		t.Fatal(err)
	}
	bw := bufio.NewWriterSize(inFile, 256*1024)
	for _, r := range reqs {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := bw.Write(b); err != nil {
			t.Fatal(err)
		}
		if err := bw.WriteByte('\n'); err != nil {
			t.Fatal(err)
		}
	}
	if err := bw.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := inFile.Close(); err != nil {
		t.Fatal(err)
	}

	outPath := filepath.Join(tmpDir, "resps.jsonl")
	inRead, err := os.Open(inPath)
	if err != nil {
		t.Fatal(err)
	}
	defer inRead.Close()
	outWrite, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	cmd.Stdin = inRead
	cmd.Stdout = outWrite
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		_ = outWrite.Close()
		t.Fatalf("oracle-config failed: %v", err)
	}
	if err := outWrite.Close(); err != nil {
		t.Fatal(err)
	}

	outRead, err := os.Open(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer outRead.Close()
	resps := make([]oracleResp, 0, len(reqs))
	sc := bufio.NewScanner(outRead)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var resp oracleResp
		if err := json.Unmarshal(line, &resp); err != nil {
			t.Fatalf("bad oracle json %q: %v", string(line), err)
		}
		resps = append(resps, resp)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(resps) != len(reqs) {
		t.Fatalf("oracle returned %d responses for %d requests", len(resps), len(reqs))
	}
	return resps
}

func jsonEqual(a, b string) bool {
	if a == b {
		return true
	}
	va, ea := decodeStrictJSONValue([]byte(a))
	vb, eb := decodeStrictJSONValue([]byte(b))
	if ea != nil || eb != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

type sweepItem struct {
	kind string
	req  map[string]any
	meta string
	doc  any
	pat  any
	dir  string
	tgt  Target
}

func TestOracleSweep(t *testing.T) {
	bin := os.Getenv("GOURI_ORACLE_CONFIG")
	if bin == "" {
		t.Skip("GOURI_ORACLE_CONFIG not set")
	}

	rng := rand.New(rand.NewSource(42))
	var items []sweepItem
	add := func(it sweepItem) { items = append(items, it) }

	// 1. WindowConfig::default()
	add(sweepItem{kind: "window_default", req: map[string]any{"mode": "window_default"}, meta: "{}"})

	// 2. Target::from_triple
	for _, tr := range []string{
		"x86_64-apple-darwin", "aarch64-apple-darwin", "x86_64-pc-windows-msvc",
		"i686-pc-windows-gnu", "x86_64-unknown-linux-gnu", "aarch64-unknown-linux-musl",
		"aarch64-linux-android", "armv7-linux-androideabi", "aarch64-apple-ios",
		"aarch64-apple-ios-sim", "x86_64-apple-ios", "wasm32-unknown-unknown",
		"custom-darwin-ios", "windows-android", "android-ios", "unknown", "",
		"freebsd", "riscv64gc-unknown-linux-gnu", "iOS", "macOS",
	} {
		add(sweepItem{kind: "target_from_triple", req: map[string]any{"mode": "target_from_triple", "triple": tr}, meta: tr})
	}

	// 3. Color::from_str
	colorCases := []string{
		"fff", "#fff", "#FFF", "#000000", "#000000ff", "#00ff00ff", "#12345678",
		" fff ", "\t#abc\n", "", "#", "#1", "#12", "#1234", "#12345", "#1234567",
		"#123456789", "#ggg", "#€€", "#€", "#+f+f+f", "0xfff", "#fff ", "##fff",
		"123", "abcdef", "ABCDEF01", "aBc",
	}
	for i := 0; i < 400; i++ {
		ln := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}[rng.Intn(10)]
		alphabet := "0123456789abcdefABCDEFghz# +-_"
		var b strings.Builder
		if rng.Intn(2) == 0 {
			b.WriteByte('#')
		}
		for j := 0; j < ln; j++ {
			b.WriteByte(alphabet[rng.Intn(len(alphabet))])
		}
		colorCases = append(colorCases, b.String())
	}
	for _, cs := range colorCases {
		add(sweepItem{kind: "color_str", req: map[string]any{"mode": "color_str", "raw": cs}, meta: cs})
	}

	// 4. CSP, DisabledCspModificationKind, HeaderSource
	cspCases := []string{
		`"default-src 'self'"`,
		`"default-src 'self'; script-src 'self' 'unsafe-inline'"`,
		`{"default-src":"'self'"}`,
		`{"script-src":["'self'","https://example.com"]}`,
		`{"b":["2"],"a":"1"}`,
		`{"a":[],"b":""}`,
		`""`, `{}`, `123`, `true`, `null`, `{"a":123}`, `{"a":[1,2]}`,
		`"  default-src   'self' ;  img-src data:  "`,
		`"default-src 'self';"`,
	}
	for i := 0; i < 600; i++ {
		var raw string
		switch rng.Intn(5) {
		case 0:
			raw = fmt.Sprintf(`"default-src '%s'; script-src %s"`, randWord(rng), randWord(rng))
		case 1:
			raw = fmt.Sprintf(`{"%s":"%s"}`, randWord(rng), randWord(rng))
		case 2:
			raw = fmt.Sprintf(`{"%s":["%s","%s"],"%s":"%s"}`, randWord(rng), randWord(rng), randWord(rng), randWord(rng), randWord(rng))
		case 3:
			raw = randBadVal(rng)
		case 4:
			raw = fmt.Sprintf(`{"k":%s}`, randBadVal(rng))
		}
		cspCases = append(cspCases, raw)
	}
	for _, raw := range cspCases {
		add(sweepItem{kind: "csp", req: map[string]any{"mode": "csp", "raw": raw}, meta: raw})
	}
	for _, raw := range []string{`true`, `false`, `[]`, `["script-src"]`, `["style-src","img-src"]`, `"true"`, `1`, `{}`} {
		for _, dir := range []string{"script-src", "style-src", "default-src"} {
			add(sweepItem{kind: "disabled_csp", req: map[string]any{"mode": "disabled_csp", "raw": raw, "directive": dir}, meta: raw + "|" + dir})
		}
	}
	hsCases := []string{
		`"same-origin"`, `""`, `[]`, `["a","b","c"]`, `{}`,
		`{"key3":"'value3'","key1":"'value1' 'value2'","key2":"'value4'"}`,
		`{"z":"1","a":"2","m":"3"}`, `123`, `true`, `null`, `{"a":1}`, `[1]`,
	}
	for i := 0; i < 600; i++ {
		var raw string
		switch rng.Intn(4) {
		case 0:
			raw = fmt.Sprintf(`"%s"`, randWord(rng))
		case 1:
			raw = fmt.Sprintf(`["%s","%s"]`, randWord(rng), randWord(rng))
		case 2:
			raw = fmt.Sprintf(`{"%s":"%s","%s":"%s"}`, randWord(rng), randWord(rng), randWord(rng), randWord(rng))
		case 3:
			raw = randBadVal(rng)
		}
		hsCases = append(hsCases, raw)
	}
	for _, raw := range hsCases {
		add(sweepItem{kind: "header_source", req: map[string]any{"mode": "header_source", "raw": raw}, meta: raw})
	}

	// 5. FileAssociation
	faCases := []string{
		`{"ext":["png"]}`,
		`{"ext":[".png",".JPG","custom"]}`,
		`{"ext":["txt"],"mimeType":"image/png","contentTypes":["com.example.foo"]}`,
		`{"ext":["foo"],"exportedType":{"identifier":"com.example.foo","conformsTo":["public.data"]},"mimeType":"video/webm"}`,
		`{"ext":["bar"],"mime-type":"audio/ogg","role":"Viewer","rank":"Owner","android-intent-action-filters":["send","sendMultiple","view"]}`,
		`{"ext":["x"],"role":"Invalid"}`,
		`{"ext":["x"],"rank":"Invalid"}`,
		`{"ext":["x"],"unknown":1}`,
		`{}`,
	}
	for _, ext := range []string{"png", "jpg", "jpeg", "gif", "bmp", "tiff", "tif", "ico", "heic", "heif", "webp", "svg", "mp4", "mov", "avi", "mkv", "mp3", "wav", "aac", "m4a", "pdf", "txt", "rtf", "html", "htm", "json", "xml", "bin", "PNG", ".PDF"} {
		faCases = append(faCases, fmt.Sprintf(`{"ext":[%q]}`, ext))
	}
	for _, mt := range []string{"image/png", "image/jpeg", "image/jpg", "image/gif", "image/bmp", "image/tiff", "image/heic", "image/heif", "image/webp", "image/svg+xml", "image/avif", "video/mp4", "video/quicktime", "video/x-msvideo", "video/webm", "audio/mpeg", "audio/mp3", "audio/wav", "audio/wave", "audio/aac", "audio/mp4", "audio/flac", "application/pdf", "text/plain", "text/rtf", "text/html", "application/json", "application/xml", "text/xml", "application/octet-stream"} {
		faCases = append(faCases, fmt.Sprintf(`{"ext":["x"],"mimeType":%q}`, mt))
	}
	for _, raw := range faCases {
		add(sweepItem{kind: "file_assoc", req: map[string]any{"mode": "file_assoc", "raw": raw}, meta: raw})
	}

	// 6. JSON5
	json5Cases := []string{
		`{}`, `[]`, `null`, `true`, `false`, `0`, `-0`, `+0`, `1`, `-1`, `+1`,
		`42.`, `.42`, `-.42`, `+.42`, `4.2e1`, `4.2E+1`, `4.2e-1`, `0x2A`, `0Xff`, `0x00002a`,
		`-0x10`, `+0x10`, `0xFFFFFFFF`, `0x100000000`, `Infinity`, `-Infinity`, `+Infinity`, `NaN`, `-NaN`, `+NaN`,
		`1e309`, `-1e309`, `1e-400`, `99999999999999999999999`, `9223372036854775807`, `-9223372036854775808`,
		`'hello'`, `"hello"`, `'\''`, `"\""`, `'a\nb\rc\td\be\fv\0'`, `'\x41\u0042'`, `'\uD83D\uDE00'`,
		`'\uD800'`, `'\uDC00'`, `'\uD800\u0041'`, `'\u00ZZ'`, `'\1'`, `"line\\\ncont"`, `"line\\\r\ncont"`,
		`"line\\\u2028cont"`, `"line\nraw"`, `"\uFEFF"`, `{a:1,b:2,}`, `[1,2,3,]`,
		`{ $foo: 1, _bar: 2, \u0061: 3, café: 4, 'k': 5, "q": 6 }`,
		`// comment\n{ /* block */ a: 1 // tail\n}`,
		"\uFEFF\u00A0{ a: 1 }",
		`/* unclosed`, `{a:1} trailing`, `{a}`, `[1,,2]`, `{,}`, `[,]`,
		`123a`, `01`, `00`, `truee`, `fals`, `nul`, `""`, `''`,
		`{a: "unterminated}`, `{a: 'unterminated}`, `"\z"`, `"\x4"`, `"\u123"`,
		`{"identifier":"com.example.app","app":{"windows":[{"width":800.123456789012345}]}}`,
	}
	for i := 0; i < 3000; i++ {
		json5Cases = append(json5Cases, genJSON5(rng))
	}
	for _, raw := range json5Cases {
		add(sweepItem{kind: "json5", req: map[string]any{"mode": "json5", "raw": raw}, meta: raw})
	}

	// 7. RFC 7396 Merge
	for i := 0; i < 2000; i++ {
		doc := genAnyJSON(rng, 3)
		pat := genAnyJSON(rng, 3)
		docRaw := MarshalJSONValue(doc)
		patRaw := MarshalJSONValue(pat)
		docNorm, _ := decodeStrictJSONValue([]byte(docRaw))
		patNorm, _ := decodeStrictJSONValue([]byte(patRaw))
		add(sweepItem{kind: "merge", req: map[string]any{"mode": "merge", "doc": json.RawMessage(docRaw), "patch": json.RawMessage(patRaw)}, doc: docNorm, pat: patNorm, meta: docRaw + " + " + patRaw})
	}

	// 8. Config JSON (16,500+ cases)
	cfgCases := staticConfigCases()
	for i := 0; i < 16500; i++ {
		cfgCases = append(cfgCases, genConfigJSON(rng))
	}
	for _, raw := range cfgCases {
		add(sweepItem{kind: "config_from_json", req: map[string]any{"mode": "config_from_json", "raw": raw}, meta: raw})
	}

	// 9. read_from over tempdirs (1,500 cases)
	tmpRoot := t.TempDir()
	targets := []Target{TargetMacOS, TargetWindows, TargetLinux, TargetAndroid, TargetIos}
	for i := 0; i < 1500; i++ {
		dir := filepath.Join(tmpRoot, fmt.Sprintf("c%d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		target := targets[i%len(targets)]
		switch rng.Intn(5) {
		case 0:
			_ = os.WriteFile(filepath.Join(dir, "tauri.conf.json"), []byte(genConfigJSON(rng)), 0o644)
		case 1:
			_ = os.WriteFile(filepath.Join(dir, "tauri.conf.json"), []byte(genJSON5Config(rng)), 0o644)
		case 2:
			_ = os.WriteFile(filepath.Join(dir, "tauri.conf.json5"), []byte(genJSON5Config(rng)), 0o644)
		case 3:
			_ = os.WriteFile(filepath.Join(dir, "Tauri.toml"), []byte(genTOMLConfig(rng)), 0o644)
		}
		if rng.Intn(2) == 0 {
			switch rng.Intn(3) {
			case 0:
				_ = os.WriteFile(filepath.Join(dir, ConfigFormatJSON.intoPlatformFileName(target)), []byte(genPlatformOverlayJSON(rng)), 0o644)
			case 1:
				_ = os.WriteFile(filepath.Join(dir, ConfigFormatJSON5.intoPlatformFileName(target)), []byte("{app:{withGlobalTauri:true,}}"), 0o644)
			case 2:
				_ = os.WriteFile(filepath.Join(dir, ConfigFormatTOML.intoPlatformFileName(target)), []byte("[app]\nwithGlobalTauri = true\n"), 0o644)
			}
		}
		add(sweepItem{kind: "read_from", req: map[string]any{"mode": "read_from", "dir": dir, "target": target.String()}, dir: dir, tgt: target, meta: fmt.Sprintf("dir=%s target=%s", dir, target)})
	}

	reqs := make([]map[string]any, len(items))
	for i, it := range items {
		reqs[i] = it.req
	}
	resps := runOracleBatch(t, bin, reqs)

	var (
		mismatch int
		byKind   = map[string]int{}
	)
	recordDiff := func(kind, input, got, want string) {
		mismatch++
		byKind[kind]++
		if byKind[kind] <= 8 {
			t.Errorf("[%s] input=%s\n  got : %s\n  want: %s", kind, input, got, want)
		}
	}

	for i, it := range items {
		resp := resps[i]
		switch it.kind {
		case "window_default":
			gotBytes, _ := DefaultWindowConfig().MarshalJSON()
			if string(gotBytes) != resp.JSON {
				recordDiff(it.kind, it.meta, string(gotBytes), resp.JSON)
			}
		case "target_from_triple":
			gt := TargetFromTriple(it.meta)
			if gt.String() != resp.Target || gt.IsMobile() != resp.IsMobile || gt.IsDesktop() != resp.IsDesktop {
				recordDiff(it.kind, it.meta,
					fmt.Sprintf("%s mobile=%v desktop=%v", gt, gt.IsMobile(), gt.IsDesktop()),
					fmt.Sprintf("%s mobile=%v desktop=%v", resp.Target, resp.IsMobile, resp.IsDesktop))
			}
		case "color_str":
			gc, gerr := ParseColor(it.meta)
			if resp.OK != (gerr == nil) {
				recordDiff(it.kind, it.meta, fmt.Sprintf("ok=%v err=%v", gerr == nil, gerr), fmt.Sprintf("ok=%v err=%s", resp.OK, resp.Error))
			} else if resp.OK {
				got := []uint8{gc.R, gc.G, gc.B, gc.A}
				if !reflect.DeepEqual(got, resp.RGBA) {
					recordDiff(it.kind, it.meta, fmt.Sprintf("%v", got), fmt.Sprintf("%v", resp.RGBA))
				}
			}
		case "csp":
			val, jerr := decodeStrictJSONValue([]byte(it.meta))
			if jerr != nil {
				continue
			}
			gc, gerr := decodeCsp(val)
			if resp.OK != (gerr == nil) {
				recordDiff(it.kind, it.meta, fmt.Sprintf("ok=%v err=%v", gerr == nil, gerr), fmt.Sprintf("ok=%v err=%s", resp.OK, resp.Error))
			} else if resp.OK {
				var jb jsonBuf
				gc.writeJSON(&jb)
				if jb.b.String() != resp.JSON {
					recordDiff("csp_json", it.meta, jb.b.String(), resp.JSON)
				}
				if resp.Display != "__NON_DETERMINISTIC__" && gc.String() != resp.Display {
					recordDiff("csp_display", it.meta, gc.String(), resp.Display)
				}
				gm := gc.ToDirectiveMap()
				gotMap := map[string][]string{}
				for k, v := range gm {
					gotMap[k] = v.ToSlice()
				}
				if !reflect.DeepEqual(gotMap, resp.Map) {
					recordDiff("csp_map", it.meta, fmt.Sprintf("%#v", gotMap), fmt.Sprintf("%#v", resp.Map))
				}
			}
		case "disabled_csp":
			parts := strings.SplitN(it.meta, "|", 2)
			val, _ := decodeStrictJSONValue([]byte(parts[0]))
			gd, gerr := decodeDisabledCspModificationKind(val)
			if resp.OK != (gerr == nil) {
				recordDiff(it.kind, it.meta, fmt.Sprintf("ok=%v", gerr == nil), fmt.Sprintf("ok=%v", resp.OK))
			} else if resp.OK && gd.CanModify(parts[1]) != resp.CanModify {
				recordDiff("disabled_csp_mod", it.meta, fmt.Sprintf("%v", gd.CanModify(parts[1])), fmt.Sprintf("%v", resp.CanModify))
			}
		case "header_source":
			val, jerr := decodeStrictJSONValue([]byte(it.meta))
			if jerr != nil {
				continue
			}
			gh, gerr := decodeHeaderSource(val)
			if resp.OK != (gerr == nil) {
				recordDiff(it.kind, it.meta, fmt.Sprintf("ok=%v err=%v", gerr == nil, gerr), fmt.Sprintf("ok=%v err=%s", resp.OK, resp.Error))
			} else if resp.OK {
				var jb jsonBuf
				gh.writeJSON(&jb)
				if jb.b.String() != resp.JSON {
					recordDiff("header_source_json", it.meta, jb.b.String(), resp.JSON)
				}
				if gh.String() != resp.Display {
					recordDiff("header_source_display", it.meta, gh.String(), resp.Display)
				}
			}
		case "file_assoc":
			val, _ := decodeStrictJSONValue([]byte(it.meta))
			gfa, gerr := decodeFileAssociation(val)
			if resp.OK != (gerr == nil) {
				recordDiff(it.kind, it.meta, fmt.Sprintf("ok=%v err=%v", gerr == nil, gerr), fmt.Sprintf("ok=%v err=%s", resp.OK, resp.Error))
			} else if resp.OK {
				var jb jsonBuf
				gfa.writeJSON(&jb)
				if jb.b.String() != resp.JSON {
					recordDiff("file_assoc_json", it.meta, jb.b.String(), resp.JSON)
				}
				var gotUTIs []string
				for u := range gfa.InferContentTypes() {
					gotUTIs = append(gotUTIs, u)
				}
				sort.Strings(gotUTIs)
				if !((len(gotUTIs) == 0 && len(resp.UTIs) == 0) || reflect.DeepEqual(gotUTIs, resp.UTIs)) {
					recordDiff("file_assoc_utis", it.meta, fmt.Sprintf("%v", gotUTIs), fmt.Sprintf("%v", resp.UTIs))
				}
			}
		case "json5":
			gv, gerr := ParseJSON5Any(it.meta)
			if resp.OK != (gerr == nil) {
				recordDiff(it.kind, it.meta, fmt.Sprintf("ok=%v err=%v", gerr == nil, gerr), fmt.Sprintf("ok=%v err=%s", resp.OK, resp.Error))
			} else if resp.OK {
				got := MarshalJSONValue(gv)
				if !jsonEqual(got, resp.JSON) {
					recordDiff("json5_val", it.meta, got, resp.JSON)
				}
			}
		case "merge":
			docCopy := cloneJSONValue(it.doc)
			Merge(&docCopy, it.pat)
			got := MarshalJSONValue(docCopy)
			if !jsonEqual(got, resp.JSON) {
				recordDiff("merge", it.meta, got, resp.JSON)
			}
		case "config_from_json":
			gcfg, gerr := UnmarshalConfigJSON(it.meta)
			if resp.OK != (gerr == nil) {
				recordDiff("config_json", it.meta, fmt.Sprintf("ok=%v err=%v", gerr == nil, gerr), fmt.Sprintf("ok=%v err=%s", resp.OK, resp.Error))
			} else if resp.OK {
				got := MarshalConfigJSON(gcfg)
				if got != resp.JSON {
					recordDiff("config_ser", it.meta, got, resp.JSON)
				}
				gotFeat := gcfg.App.Features()
				if !((len(gotFeat) == 0 && len(resp.Features) == 0) || reflect.DeepEqual(gotFeat, resp.Features)) {
					recordDiff("config_features", it.meta, fmt.Sprintf("%v", gotFeat), fmt.Sprintf("%v", resp.Features))
				}
			}
		case "read_from":
			gval, gpaths, gerr := ReadFrom(it.tgt, it.dir)
			if resp.OK != (gerr == nil) {
				recordDiff("read_from", it.meta, fmt.Sprintf("ok=%v err=%v", gerr == nil, gerr), fmt.Sprintf("ok=%v err=%s", resp.OK, resp.Error))
			} else if resp.OK {
				if !reflect.DeepEqual(gpaths, resp.Paths) {
					recordDiff("read_from_paths", it.meta, fmt.Sprintf("%v", gpaths), fmt.Sprintf("%v", resp.Paths))
				}
				gotVal := MarshalJSONValue(gval)
				if !jsonEqual(gotVal, resp.ValueJSON) {
					recordDiff("read_from_val", it.meta, gotVal, resp.ValueJSON)
				}
				gcfg, cerr := DecodeConfigValue(gval)
				if resp.ConfigOK != (cerr == nil) {
					recordDiff("read_from_cfg_ok", it.meta, fmt.Sprintf("ok=%v err=%v", cerr == nil, cerr), fmt.Sprintf("ok=%v err=%s", resp.ConfigOK, resp.ConfigError))
				} else if resp.ConfigOK {
					gotCfg := MarshalConfigJSON(gcfg)
					if gotCfg != resp.ConfigJSON {
						recordDiff("read_from_cfg_json", it.meta, gotCfg, resp.ConfigJSON)
					}
				}
			}
		}
	}

	if os.Getenv("GOURI_WRITE_SAMPLE") == "1" {
		writeSampleFixture(t, items, resps)
	}

	t.Logf("Oracle sweep complete: total=%d mismatches=%d byKind=%v", len(items), mismatch, byKind)
	if mismatch > 0 {
		t.Fatalf("found %d mismatches out of %d cases", mismatch, len(items))
	}
}

type sampleRow struct {
	Kind     string   `json:"kind"`
	Input    string   `json:"input"`
	OK       bool     `json:"ok"`
	JSON     string   `json:"json,omitempty"`
	Features []string `json:"features,omitempty"`
	Display  string   `json:"display,omitempty"`
	RGBA     []uint8  `json:"rgba,omitempty"`
}

func writeSampleFixture(t *testing.T, items []sweepItem, resps []oracleResp) {
	t.Helper()
	if err := os.MkdirAll("testdata", 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create("testdata/oracle_sample.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	counts := map[string]int{}
	for i, it := range items {
		limit := 0
		switch it.kind {
		case "config_from_json":
			limit = 33
		case "json5":
			limit = 30
		case "csp", "header_source", "color_str":
			limit = 12
		}
		if limit == 0 || counts[it.kind] >= limit {
			continue
		}
		counts[it.kind]++
		r := resps[i]
		row := sampleRow{Kind: it.kind, Input: it.meta, OK: r.OK, JSON: r.JSON, Features: r.Features, Display: r.Display, RGBA: r.RGBA}
		if err := enc.Encode(row); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCommittedOracleSample(t *testing.T) {
	data, err := os.ReadFile("testdata/oracle_sample.jsonl")
	if err != nil {
		t.Skip("testdata/oracle_sample.jsonl not generated yet")
	}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	n := 0
	for sc.Scan() {
		var row sampleRow
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		n++
		switch row.Kind {
		case "config_from_json":
			cfg, err := UnmarshalConfigJSON(row.Input)
			if (err == nil) != row.OK {
				t.Fatalf("config ok mismatch for %s: got=%v want=%v (%v)", row.Input, err == nil, row.OK, err)
			}
			if row.OK && MarshalConfigJSON(cfg) != row.JSON {
				t.Fatalf("config json mismatch for %s:\n  got : %s\n  want: %s", row.Input, MarshalConfigJSON(cfg), row.JSON)
			}
		case "json5":
			v, err := ParseJSON5Any(row.Input)
			if (err == nil) != row.OK {
				t.Fatalf("json5 ok mismatch for %s: got=%v want=%v (%v)", row.Input, err == nil, row.OK, err)
			}
			if row.OK && !jsonEqual(MarshalJSONValue(v), row.JSON) {
				t.Fatalf("json5 val mismatch for %s: got=%s want=%s", row.Input, MarshalJSONValue(v), row.JSON)
			}
		case "color_str":
			c, err := ParseColor(row.Input)
			if (err == nil) != row.OK {
				t.Fatalf("color ok mismatch for %q", row.Input)
			}
			if row.OK && !reflect.DeepEqual([]uint8{c.R, c.G, c.B, c.A}, row.RGBA) {
				t.Fatalf("color rgba mismatch for %q", row.Input)
			}
		case "csp":
			val, jerr := decodeStrictJSONValue([]byte(row.Input))
			if jerr != nil {
				continue
			}
			c, err := decodeCsp(val)
			if (err == nil) != row.OK {
				t.Fatalf("csp ok mismatch for %s", row.Input)
			}
			if row.OK {
				var jb jsonBuf
				c.writeJSON(&jb)
				if jb.b.String() != row.JSON {
					t.Fatalf("csp json mismatch for %s", row.Input)
				}
			}
		case "header_source":
			val, jerr := decodeStrictJSONValue([]byte(row.Input))
			if jerr != nil {
				continue
			}
			h, err := decodeHeaderSource(val)
			if (err == nil) != row.OK {
				t.Fatalf("header_source ok mismatch for %s", row.Input)
			}
			if row.OK && h.String() != row.Display {
				t.Fatalf("header_source display mismatch for %s", row.Input)
			}
		}
	}
	if n < 50 {
		t.Fatalf("expected >=50 sample rows, got %d", n)
	}
}

func randWord(rng *rand.Rand) string {
	words := []string{"alpha", "beta", "gamma", "delta", "self", "none", "https://example.com", "foo-bar", "a b"}
	return words[rng.Intn(len(words))]
}

func randBadVal(rng *rand.Rand) string {
	vals := []string{`123`, `-1`, `1.5`, `true`, `false`, `null`, `[]`, `{}`, `[1]`, `{"a":1}`, `"str"`}
	return vals[rng.Intn(len(vals))]
}

func genJSON5(rng *rand.Rand) string {
	switch rng.Intn(14) {
	case 0:
		return fmt.Sprintf("{ %s: %s, }", randIdent(rng), genJSON5Simple(rng))
	case 1:
		return fmt.Sprintf("{ '%s': %s, \"%s\": %s }", randWord(rng), genJSON5Simple(rng), randWord(rng), genJSON5Simple(rng))
	case 2:
		return fmt.Sprintf("[%s, %s,]", genJSON5Simple(rng), genJSON5Simple(rng))
	case 3:
		return fmt.Sprintf("// cmt\n%s", genJSON5Simple(rng))
	case 4:
		return fmt.Sprintf("/* cmt */ %s /* end */", genJSON5Simple(rng))
	case 5:
		hexes := []string{"0x0", "0x1", "0xFF", "0Xabcd", "0x12345678", "-0x1", "+0x1", "0x", "0x100000000"}
		return hexes[rng.Intn(len(hexes))]
	case 6:
		nums := []string{"+1", "-1", ".5", "5.", "-.5", "+.5", "1e2", "1E-2", "1e+2", "1.", "0.", "00", "01", "1e", "1.e2", ".e2", "Infinity", "-Infinity", "+Infinity", "NaN", "-NaN", "+NaN", "1e400", "-1e400", "1e-400"}
		return nums[rng.Intn(len(nums))]
	case 7:
		strs := []string{`'\n'`, `'\t'`, `'\0'`, `'\v'`, `'\b'`, `'\f'`, `'\x41'`, `'\x00'`, `'\xff'`, `'\u0041'`, `'\uD83D\uDE00'`, `'\uD800'`, `'\uDC00'`, `'\uD800\u0041'`, `'\a'`, `'\1'`, `'a\\\nb'`, `'a\\\r\nb'`, `"raw\n"`, `'\u2028'`, `"a\\\u2029b"`}
		return strs[rng.Intn(len(strs))]
	case 8:
		return fmt.Sprintf("{ %s: 1 }", []string{"$a", "_b", "a1", "1a", "a-b", "café", `\u0061b`, `\u0031`, "αβ", "a$b_c"}[rng.Intn(10)])
	case 9:
		return fmt.Sprintf("{a:%s,b:%s}", genJSON5Simple(rng), genJSON5Simple(rng))
	case 10:
		return fmt.Sprintf("  \t\v\f\u00A0\uFEFF %s \u2028 ", genJSON5Simple(rng))
	case 11:
		return fmt.Sprintf("{a:%s", genJSON5Simple(rng))
	case 12:
		return fmt.Sprintf("[%s,,]", genJSON5Simple(rng))
	default:
		return genJSON5Simple(rng)
	}
}

func genJSON5Simple(rng *rand.Rand) string {
	xs := []string{"null", "true", "false", "0", "1", "-2", "+3", "1.5", ".5", "5.", "0x1a", "Infinity", "-Infinity", "NaN", "'hi'", `"yo"`, "[]", "{}"}
	return xs[rng.Intn(len(xs))]
}

func randIdent(rng *rand.Rand) string {
	ids := []string{"a", "foo", "_x", "$y", "k1", "café", "α", `\u0061`}
	return ids[rng.Intn(len(ids))]
}

func genAnyJSON(rng *rand.Rand, depth int) any {
	if depth <= 0 {
		switch rng.Intn(5) {
		case 0:
			return nil
		case 1:
			return rng.Intn(2) == 0
		case 2:
			return int64(rng.Intn(100) - 50)
		case 3:
			return float64(rng.Intn(1000)) / 8.0
		default:
			return randWord(rng)
		}
	}
	switch rng.Intn(7) {
	case 0, 1, 2:
		m := map[string]any{}
		n := rng.Intn(4)
		keys := []string{"a", "b", "c", "d", "e"}
		for i := 0; i < n; i++ {
			m[keys[rng.Intn(len(keys))]] = genAnyJSON(rng, depth-1)
		}
		return m
	case 3:
		arr := make([]any, rng.Intn(3))
		for i := range arr {
			arr[i] = genAnyJSON(rng, depth-1)
		}
		return arr
	default:
		return genAnyJSON(rng, 0)
	}
}

func staticConfigCases() []string {
	return []string{
		`{"identifier":"com.example.app"}`,
		`{}`,
		`{"identifier":"com.example.app","unknown":true}`,
		`{"identifier":123}`,
		`{"productName":"tauri-app","version":"0.1.0","identifier":"com.tauri.dev","build":{"beforeBuildCommand":"","beforeDevCommand":"","devUrl":"http://localhost:3000","frontendDist":"../dist"},"app":{"security":{"csp":null},"windows":[{"fullscreen":false,"height":600,"resizable":true,"title":"Tauri App","width":800}]},"bundle":{},"plugins":{}}`,
		`{"identifier":"com.example.app","version":"1.2.3-alpha.1+build.42"}`,
		`{"identifier":"com.example.app","version":"not-semver"}`,
		`{"identifier":"com.example.app","version":"01.2.3"}`,
		`{"identifier":"com.example.app","version":null}`,
		`{"identifier":"com.example.app","app":{"windows":[{}]}}`,
		`{"identifier":"com.example.app","app":{"windows":[{"width":800,"height":600,"title-bar-style":"OVERLAY","theme":"DARK","backgroundColor":"#abc","preventOverflow":{"width":10,"height":20},"dataStoreIdentifier":[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15]}]}}`,
		`{"identifier":"com.example.app","app":{"windows":[{"width":123.45678901234567,"height":0.00001,"x":1e20,"y":-0.0}]}}`,
		`{"identifier":"com.example.app","app":{"windows":[{"dataStoreIdentifier":[1,2,3]}]}}`,
		`{"identifier":"com.example.app","app":{"windows":[{"proxyUrl":"socks5://127.0.0.1:1080"}]}}`,
		`{"identifier":"com.example.app","app":{"windows":[{"proxyUrl":"not a url"}]}}`,
		`{"identifier":"com.example.app","app":{"windows":[{"url":"https://tauri.app"},{"url":"custom://index.html"},{"url":"pages/home.html"}]}}`,
		`{"identifier":"com.example.app","app":{"windows":[{"windowEffects":{"effects":["mica","blur","liquidGlassClear"],"state":"followsWindowActiveState","radius":12.5,"color":[1,2,3],"interactive":true}}]}}`,
		`{"identifier":"com.example.app","app":{"security":{"headers":{"Cross-Origin-Opener-Policy":"same-origin","Timing-Allow-Origin":["https://a.example","https://b.example"],"Tauri-Custom-Header":{"z":"3","a":"1"}}}}}`,
		`{"identifier":"com.example.app","app":{"security":{"pattern":{"use":"isolation","options":{"dir":"../isolation"}}}}}`,
		`{"identifier":"com.example.app","app":{"security":{"capabilities":["main-window",{"identifier":"inline-cap","permissions":["core:default",{"identifier":"fs:allow-read","allow":[{"path":"$HOME/*"}]}],"platforms":["macOS","windows"]}]}}}`,
		`{"identifier":"com.example.app","app":{"security":{"assetProtocol":{"enable":true,"scope":{"allow":["$APPDATA/**"],"deny":["$APPDATA/secret"],"require-literal-leading-dot":false}}}}}`,
		`{"identifier":"com.example.app","app":{"appDirectoriesOverride":"$DATA/my-app"}}`,
		`{"identifier":"com.example.app","app":{"appDirectoriesOverride":{"local_data":"ld","log":"$LOCALDATA/logs"}}}`,
		`{"identifier":"com.example.app","app":{"appDirectoriesOverride":"$RESOURCE/bad"}}`,
		`{"identifier":"com.example.app","app":{"tray-icon":{"icon-path":"icons/icon.png","icon-as-template":true,"menu-on-left-click":false,"show-menu-on-left-click":false}}}`,
		`{"identifier":"com.example.app","bundle":{"active":true,"targets":["DEB","AppImage","nsis"],"createUpdaterArtifacts":"v1Compatible","resources":{"src/":"dst/"},"macOS":{"minimum-system-version":"","hardened-runtime":false,"dmg":{"window-size":{"width":500,"height":300}}},"windows":{"bundleVcRuntime":true,"webview-install-mode":{"type":"fixedRuntime","path":"./wv2"},"sign-command":{"cmd":"signtool","args":["sign","%1"]},"wix":{"upgrade-code":"67E55044-10B1-426F-9247-BB680E5FE0C8","language":{"en-US":{"locale-path":"en.wxl"}}},"nsis":{"install-mode":"perMachine","compression":"zlib"}},"linux":{"rpm":{"compression":{"type":"zstd","level":-3},"release":"2","epoch":1}},"iOS":{"minimum-system-version":"16.0"},"android":{"min-sdk-version":26,"version-code":100,"auto-increment-version-code":true}}}`,
		`{"identifier":"com.example.app","bundle":{"macOS":{"minimumSystemVersion":null}}}`,
		`{"identifier":"com.example.app","bundle":{"targets":"ALL"}}`,
		`{"identifier":"com.example.app","bundle":{"targets":"bogus"}}`,
		`{"identifier":"com.example.app","bundle":{"windows":{"wix":{"upgradeCode":"not-a-uuid"}}}}`,
		`{"identifier":"com.example.app","build":{"runner":{"cmd":"cross","cwd":"/tmp","args":["--release"]},"frontend-dist":"https://example.com","before-dev-command":{"script":"npm dev","wait":true},"before-build-command":{"script":"npm build"},"before-bundle-command":"echo hi","windows":{"staticVcRuntime":false}}}`,
		`{"identifier":"com.example.app","plugins":{"z":{"b":2,"a":1},"a":[true,null,1.5,"x"]}}`,
		`{"identifier":"com.example.app","productName":"App","product-name":"Dup"}`,
	}
}

func genConfigJSON(rng *rand.Rand) string {
	m := map[string]any{}
	if rng.Intn(20) != 0 {
		m["identifier"] = "com.example.t"
	} else if rng.Intn(2) == 0 {
		m["identifier"] = 42
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "productName", "product-name")] = pickAny(rng, "MyApp", "", nil, 123)
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "mainBinaryName", "main-binary-name")] = pickAny(rng, "mybin", nil)
	}
	if rng.Intn(3) == 0 {
		m["version"] = pickAny(rng, "1.0.0", "0.2.3-rc.1+sha", "bad", "1.2", nil, 123, "01.0.0")
	}
	if rng.Intn(50) == 0 {
		m["unknownTop"] = true
	}
	if rng.Intn(2) == 0 {
		m["app"] = genAppMap(rng)
	}
	if rng.Intn(2) == 0 {
		m["build"] = genBuildMap(rng)
	}
	if rng.Intn(2) == 0 {
		m["bundle"] = genBundleMap(rng)
	}
	if rng.Intn(3) == 0 {
		m["plugins"] = map[string]any{
			pick(rng, "z", "alpha", "fs"): map[string]any{"b": int64(2), "a": "x", "f": 1.25},
		}
	}
	return MarshalJSONValue(m)
}

func genAppMap(rng *rand.Rand) any {
	m := map[string]any{}
	if rng.Intn(2) == 0 {
		m["windows"] = []any{genWindowMap(rng)}
	}
	if rng.Intn(2) == 0 {
		m["security"] = genSecurityMap(rng)
	}
	if rng.Intn(4) == 0 {
		m[pick(rng, "trayIcon", "tray-icon")] = pickAny(rng, nil, map[string]any{
			pick(rng, "iconPath", "icon-path"):                          "icon.png",
			pick(rng, "iconAsTemplate", "icon-as-template"):             rng.Intn(2) == 0,
			pick(rng, "menuOnLeftClick", "menu-on-left-click"):          rng.Intn(2) == 0,
			pick(rng, "showMenuOnLeftClick", "show-menu-on-left-click"): rng.Intn(2) == 0,
		})
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "macOSPrivateApi", "macos-private-api")] = rng.Intn(2) == 0
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "withGlobalTauri", "with-global-tauri")] = rng.Intn(2) == 0
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "enableGTKAppId", "enable-gtk-app-id")] = rng.Intn(2) == 0
	}
	if rng.Intn(5) == 0 {
		m[pick(rng, "appDirectoriesOverride", "app-directories-override")] = pickAny(rng,
			"$DATA/app", "./local", "$RESOURCE/x", "$APPCONFIG/x",
			map[string]any{pick(rng, "localData", "local-data", "local_data"): "$LOCALDATA/a"},
			map[string]any{"logs": "bad"},
		)
	}
	return m
}

func genWindowMap(rng *rand.Rand) any {
	m := map[string]any{}
	if rng.Intn(2) == 0 {
		m["width"] = pickAny(rng, float64(800), float64(1024.5), float64(0.00001), int64(640), "bad")
	}
	if rng.Intn(2) == 0 {
		m["height"] = pickAny(rng, float64(600), 3.141592653589793, int64(480))
	}
	if rng.Intn(3) == 0 {
		m["url"] = pickAny(rng, "index.html", "https://example.com", "http://LOCALHOST:8080", "app://foo", "sub/page.html")
	}
	if rng.Intn(4) == 0 {
		m[pick(rng, "titleBarStyle", "title-bar-style")] = pick(rng, "Visible", "transparent", "OVERLAY", "other")
	}
	if rng.Intn(4) == 0 {
		m["theme"] = pickAny(rng, "dark", "DARK", "Light", "bogus", nil)
	}
	if rng.Intn(4) == 0 {
		m[pick(rng, "backgroundColor", "background-color")] = pickAny(rng, "#fff", "#112233", "#11223344", []any{int64(1), int64(2), int64(3)}, []any{int64(1), int64(2), int64(3), int64(4)}, map[string]any{"red": int64(10), "green": int64(20), "blue": int64(30)}, "#bad", nil)
	}
	if rng.Intn(5) == 0 {
		m[pick(rng, "preventOverflow", "prevent-overflow")] = pickAny(rng, true, false, map[string]any{"width": int64(10), "height": int64(20)}, nil)
	}
	if rng.Intn(5) == 0 {
		m[pick(rng, "scrollBarStyle", "scroll-bar-style")] = pick(rng, "default", "fluentOverlay", "invalid")
	}
	if rng.Intn(5) == 0 {
		m[pick(rng, "backgroundThrottling", "background-throttling")] = pickAny(rng, "disabled", "suspend", "throttle", "other", nil)
	}
	if rng.Intn(5) == 0 {
		m[pick(rng, "disableInputAccessoryView", "disable-input-accessory-view", "disable_input_accessory_view")] = rng.Intn(2) == 0
	}
	if rng.Intn(5) == 0 {
		m[pick(rng, "generalAutofillEnabled", "general-autofill-enabled")] = rng.Intn(2) == 0
	}
	if rng.Intn(5) == 0 {
		m["devtools"] = pickAny(rng, true, false, nil)
	}
	if rng.Intn(6) == 0 {
		m[pick(rng, "proxyUrl", "proxy-url")] = pickAny(rng, "http://127.0.0.1:8080", "socks5://127.0.0.1:1080", "bad-url", nil)
	}
	if rng.Intn(6) == 0 {
		m[pick(rng, "windowEffects", "window-effects")] = map[string]any{
			"effects": []any{pick(rng, "mica", "blur", "acrylic", "liquidGlassRegular", "appearanceBased", "bad")},
			"state":   pickAny(rng, "active", "inactive", "followsWindowActiveState", nil),
			"radius":  pickAny(rng, 8.5, nil),
			"color":   pickAny(rng, "#fff", nil),
		}
	}
	if rng.Intn(8) == 0 {
		arr := make([]any, 16)
		for i := range arr {
			arr[i] = int64(i * 10)
		}
		m[pick(rng, "dataStoreIdentifier", "data-store-identifier")] = pickAny(rng, arr, []any{int64(1)}, nil)
	}
	if rng.Intn(40) == 0 {
		m["unknownWin"] = 1
	}
	return m
}

func genSecurityMap(rng *rand.Rand) any {
	m := map[string]any{}
	if rng.Intn(2) == 0 {
		m["csp"] = pickAny(rng, nil, "default-src 'self'", map[string]any{"b": []any{"'self'"}, "a": "'none'"})
	}
	if rng.Intn(4) == 0 {
		m[pick(rng, "devCsp", "dev-csp")] = pickAny(rng, nil, "default-src *")
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "freezePrototype", "freeze-prototype")] = rng.Intn(2) == 0
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "dangerousDisableAssetCspModification", "dangerous-disable-asset-csp-modification")] = pickAny(rng, true, false, []any{"script-src"})
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "assetProtocol", "asset-protocol")] = map[string]any{
			"enable": rng.Intn(2) == 0,
			"scope":  pickAny(rng, []any{"$APPDATA/*"}, map[string]any{"allow": []any{"a"}, "deny": []any{"b"}, "require-literal-leading-dot": false, "extra": true}),
		}
	}
	if rng.Intn(3) == 0 {
		m["pattern"] = pickAny(rng, map[string]any{"use": "brownfield"}, map[string]any{"use": "isolation", "options": map[string]any{"dir": "../iso"}}, map[string]any{"use": "bad"})
	}
	if rng.Intn(4) == 0 {
		m["headers"] = map[string]any{
			"Cross-Origin-Opener-Policy": pickAny(rng, "same-origin", nil),
			"Timing-Allow-Origin":        pickAny(rng, []any{"https://a.test", "https://b.test"}, nil),
			"Tauri-Custom-Header":        pickAny(rng, map[string]any{"z": "2", "a": "1"}, nil),
		}
	}
	if rng.Intn(5) == 0 {
		m["capabilities"] = []any{
			"cap-ref",
			map[string]any{"identifier": "inline", "permissions": []any{"core:default", "fs:read", map[string]any{"identifier": "fs:write", "allow": []any{map[string]any{"path": "$HOME"}}}}},
		}
	}
	return m
}

func genBuildMap(rng *rand.Rand) any {
	m := map[string]any{}
	if rng.Intn(3) == 0 {
		m["runner"] = pickAny(rng, "cargo", map[string]any{"cmd": "cross", "cwd": "/tmp", "args": []any{"-q"}}, nil)
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "devUrl", "dev-url")] = pickAny(rng, "http://localhost:1420", "https://127.0.0.1:443/app", "bad", nil)
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "frontendDist", "frontend-dist")] = pickAny(rng, "../dist", "https://example.com", []any{"a.html", "b.js"}, nil)
	}
	if rng.Intn(4) == 0 {
		m[pick(rng, "beforeDevCommand", "before-dev-command")] = pickAny(rng, "npm dev", map[string]any{"script": "npm dev", "wait": true, "cwd": "."}, nil)
	}
	if rng.Intn(4) == 0 {
		m[pick(rng, "beforeBuildCommand", "before-build-command")] = pickAny(rng, "npm build", map[string]any{"script": "npm build", "cwd": "web"}, nil)
	}
	if rng.Intn(4) == 0 {
		m[pick(rng, "additionalWatchFolders", "additional-watch-folders", "additional-watch-directories", "additionalWatchDirectories")] = []any{"src", "assets"}
	}
	if rng.Intn(3) == 0 {
		m["windows"] = map[string]any{pick(rng, "staticVCRuntime", "static-vc-runtime", "staticVcRuntime"): rng.Intn(2) == 0}
	}
	return m
}

func genBundleMap(rng *rand.Rand) any {
	m := map[string]any{}
	if rng.Intn(2) == 0 {
		m["active"] = rng.Intn(2) == 0
	}
	if rng.Intn(2) == 0 {
		m["targets"] = pickAny(rng, "all", "ALL", "dmg", "MSI", []any{"deb", "rpm", "appimage"}, "invalid")
	}
	if rng.Intn(3) == 0 {
		m["createUpdaterArtifacts"] = pickAny(rng, true, false, "v1Compatible", "bad")
	}
	if rng.Intn(4) == 0 {
		m["resources"] = pickAny(rng, []any{"a.txt"}, map[string]any{"src": "dst"}, nil)
	}
	if rng.Intn(3) == 0 {
		m[pick(rng, "macOS", "macos")] = map[string]any{
			pick(rng, "minimumSystemVersion", "minimum-system-version"): pickAny(rng, "", "11.0", nil),
			pick(rng, "hardenedRuntime", "hardened-runtime"):            rng.Intn(2) == 0,
			"dmg": map[string]any{pick(rng, "windowSize", "window-size"): map[string]any{"width": int64(700), "height": int64(500)}},
		}
	}
	if rng.Intn(3) == 0 {
		m["windows"] = map[string]any{
			pick(rng, "allowDowngrades", "allow-downgrades"):                     rng.Intn(2) == 0,
			pick(rng, "bundleVCRuntime", "bundle-vc-runtime", "bundleVcRuntime"): rng.Intn(2) == 0,
			pick(rng, "webviewInstallMode", "webview-install-mode"): pickAny(rng,
				map[string]any{"type": "skip"},
				map[string]any{"type": "downloadBootstrapper", "silent": false},
				map[string]any{"type": "embedBootstrapper"},
				map[string]any{"type": "offlineInstaller", "silent": true},
				map[string]any{"type": "fixedRuntime", "path": "rt"},
				map[string]any{"type": "unknown"},
			),
			pick(rng, "signCommand", "sign-command"): pickAny(rng, "signtool %1", map[string]any{"cmd": "st", "args": []any{"%1"}}, nil),
			"wix": map[string]any{
				pick(rng, "upgradeCode", "upgrade-code"): pickAny(rng, "67E55044-10B1-426F-9247-BB680E5FE0C8", "67e5504410b1426f9247bb680e5fe0c8", "bad-uuid", nil),
				"language":                               pickAny(rng, "fr-FR", []any{"en-US", "ko-KR"}, map[string]any{"en-US": map[string]any{"locale-path": "a.wxl"}}),
			},
			"nsis": map[string]any{
				pick(rng, "installMode", "install-mode"): pick(rng, "currentUser", "perMachine", "both"),
				"compression":                            pick(rng, "zlib", "bzip2", "lzma", "none"),
			},
		}
	}
	if rng.Intn(3) == 0 {
		m["linux"] = map[string]any{
			"rpm": map[string]any{
				"release":     "3",
				"epoch":       int64(2),
				"compression": pickAny(rng, map[string]any{"type": "gzip", "level": int64(6)}, map[string]any{"type": "zstd", "level": int64(-2)}, map[string]any{"type": "none"}, nil),
			},
			"appimage": map[string]any{pick(rng, "bundleMediaFramework", "bundle-media-framework"): rng.Intn(2) == 0},
		}
	}
	if rng.Intn(4) == 0 {
		m[pick(rng, "iOS", "ios")] = map[string]any{pick(rng, "minimumSystemVersion", "minimum-system-version"): "16.0"}
	}
	if rng.Intn(4) == 0 {
		m["android"] = map[string]any{pick(rng, "minSdkVersion", "min-sdk-version"): int64(26), pick(rng, "autoIncrementVersionCode", "auto-increment-version-code"): rng.Intn(2) == 0}
	}
	return m
}

func genJSON5Config(rng *rand.Rand) string {
	return fmt.Sprintf(`// generated json5
{
  identifier: 'com.example.j5',
  productName: "App",
  app: {
    withGlobalTauri: %v,
    windows: [{ width: 800, height: 600, },],
  },
}`, rng.Intn(2) == 0)
}

func genTOMLConfig(rng *rand.Rand) string {
	return fmt.Sprintf(`identifier = "com.example.toml"
productName = "TomlApp"
version = "1.2.3"

[app]
withGlobalTauri = %v

[[app.windows]]
title = "Main"
width = 1024
height = 768
`, rng.Intn(2) == 0)
}

func genPlatformOverlayJSON(rng *rand.Rand) string {
	overlays := []string{
		`{"productName":"Overridden"}`,
		`{"productName":null,"app":{"withGlobalTauri":true}}`,
		`{"bundle":{"active":true}}`,
		`{"app":{"windows":[{"width":500,"height":400}]}}`,
		`null`,
		`invalid json`,
	}
	return overlays[rng.Intn(len(overlays))]
}

func pick(rng *rand.Rand, xs ...string) string { return xs[rng.Intn(len(xs))] }
func pickAny(rng *rand.Rand, xs ...any) any    { return xs[rng.Intn(len(xs))] }
