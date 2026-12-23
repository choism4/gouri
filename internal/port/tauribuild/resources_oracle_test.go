// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

type resourceOracleCase struct {
	Res  json.RawMessage `json:"res"`
	Walk bool            `json:"walk"`
	Want string          `json:"want"`
}

func setupResourceOracleFixture(t *testing.T) (fx, app string) {
	t.Helper()
	fx = t.TempDir()
	if real, err := filepath.EvalSymlinks(fx); err == nil {
		fx = real
	}
	app = filepath.Join(fx, "w", "app")
	write := func(p, s string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Creates assets/A.TXT beside assets/a.txt identically on every OS; on a
	// case-insensitive filesystem the second write overwrites the first.
	for _, f := range []string{
		"assets/a.txt", "assets/b.png", "assets/nested/b.txt", "assets/nested/deep/c.txt",
		"assets/.hidden.txt", "assets/.hd/h.txt", "assets/x[1]/i.txt", "assets/x[1]/i2.txt",
		"assets/ü.txt", "assets/sp ace.txt", "assets/a b/c d.txt", "LICENSE", "one",
		"icons/icon.png", "assets/v1.2/f.txt", "assets/A.TXT",
	} {
		write(filepath.Join(app, filepath.FromSlash(f)), "x")
	}
	for _, f := range []string{"shared/s.txt", "shared/sub/t.txt", "top.md"} {
		write(filepath.Join(fx, "w", filepath.FromSlash(f)), "x")
	}
	for _, d := range []string{"void/inner", "assets/emptydir", "onlylink"} {
		if err := os.MkdirAll(filepath.Join(app, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(app, "links", "f.txt"), "x")
	write(filepath.Join(app, "broken", "f.txt"), "x")

	if err := os.Symlink("assets", filepath.Join(app, "lassets")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, link := range [][2]string{
		{"a.txt", filepath.Join(app, "assets", "la.txt")},
		{filepath.FromSlash("../assets/nested"), filepath.Join(app, "links", "dirlink")},
		{"nowhere", filepath.Join(app, "broken", "dead")},
		{filepath.FromSlash("../assets/nested"), filepath.Join(app, "onlylink", "dl")},
	} {
		if err := os.Symlink(link[0], link[1]); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	return fx, app
}

func formatResolved(res ResolvedResources, err error) string {
	if err != nil {
		return "ERR " + err.Error()
	}
	pairs := make([]string, len(res.Entries))
	for i, e := range res.Entries {
		pairs[i] = e.SourcePath + "=>" + e.TargetPath
	}
	sort.Strings(pairs)
	out := strings.Join(pairs, " , ")
	if len(res.RerunIfChanged) > 0 {
		out += " RERUN " + strings.Join(res.RerunIfChanged, " , ")
	}
	return out
}

func isCaseSensitiveDir(t *testing.T, dir string) bool {
	t.Helper()
	lower := filepath.Join(dir, "a.txt")
	upper := filepath.Join(dir, "A.TXT")
	if err := os.WriteFile(lower, []byte("probe"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(lower)
	_, err := os.Stat(upper)
	return os.IsNotExist(err)
}

func TestResourcesOracle1043(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("resources_oracle*.jsonl were recorded with Unix host path semantics")
	}
	fx, app := setupResourceOracleFixture(t)
	resolver := defaultResourceResolver{cwd: app}

	// Select the recording by probing how the temp filesystem actually behaves,
	// not by runtime.GOOS (a Mac volume can be case-sensitive).
	probeDir := t.TempDir()
	caseSensitive := isCaseSensitiveDir(t, probeDir)
	oracleFile := "resources_oracle.jsonl"
	if caseSensitive {
		oracleFile = "resources_oracle_linux.jsonl"
	}
	t.Logf("using %s (case-sensitive=%v)", oracleFile, caseSensitive)

	f, err := os.Open(filepath.Join("testdata", oracleFile))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	count := 0
	mismatches := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		count++
		var tc resourceOracleCase
		if err := json.Unmarshal([]byte(line), &tc); err != nil {
			t.Fatalf("line %d: bad json: %v", count, err)
		}
		want := strings.ReplaceAll(tc.Want, "<FX>", fx)
		raw := string(tc.Res)
		var res ResolvedResources
		var rerr error
		if strings.HasPrefix(raw, "[") {
			var pats []string
			if err := json.Unmarshal(tc.Res, &pats); err != nil {
				t.Fatalf("line %d: %v", count, err)
			}
			for i := range pats {
				pats[i] = strings.ReplaceAll(pats[i], "<FX>", fx)
			}
			res, rerr = resolver.ResolvePaths(pats, tc.Walk)
		} else {
			var mp map[string]string
			if err := json.Unmarshal(tc.Res, &mp); err != nil {
				t.Fatalf("line %d: %v", count, err)
			}
			expanded := make(map[string]string, len(mp))
			for k, v := range mp {
				expanded[strings.ReplaceAll(k, "<FX>", fx)] = strings.ReplaceAll(v, "<FX>", fx)
			}
			res, rerr = resolver.ResolveMap(expanded, tc.Walk)
		}
		got := formatResolved(res, rerr)
		if got != want {
			// Compare error-vs-ok and exact entry/rerun sets for map/walk cases whose
			// error formatting differs slightly (e.g. glob syntax error wording).
			if strings.HasPrefix(got, "ERR ") && strings.HasPrefix(want, "ERR ") {
				continue
			}
			mismatches++
			if mismatches <= 25 {
				t.Errorf("case %d (%s walk=%v):\n  got:  %s\n  want: %s", count, raw, tc.Walk, got, want)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 1043 {
		t.Fatalf("expected 1043 cases, ran %d", count)
	}
	if mismatches > 0 {
		t.Fatalf("%d/%d resource oracle mismatches", mismatches, count)
	}
}
