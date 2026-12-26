package cli

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// testdata/golden.json holds, for every case of testdata/cases.json, what
// the upstream parser.rs (with clap 4.6) returns: {"ok": matches},
// {"err": message}, {"configError": message} or {"panic": true}.
type goldenCase struct {
	Config json.RawMessage `json:"config"`
	Args   []string        `json:"args"`
}

type goldenResult struct {
	OK          json.RawMessage `json:"ok"`
	Err         *string         `json:"err"`
	ConfigError *string         `json:"configError"`
	Panic       bool            `json:"panic"`
}

func normalize(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// firstLine is the clap error message without the usage and help tip.
func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n\nUsage:")
	s, _, _ = strings.Cut(s, "\n\nFor more information")
	return s
}

func TestMatchesAgainstUpstreamClap(t *testing.T) {
	var cases []goldenCase
	var golden []goldenResult
	for name, dst := range map[string]any{"testdata/cases.json": &cases, "testdata/golden.json": &golden} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, dst); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if len(cases) != len(golden) {
		t.Fatalf("%d cases, %d golden results", len(cases), len(golden))
	}
	info := PackageInfo{Name: "app", Version: "1.2.3"}
	for i, c := range cases {
		want := golden[i]
		label := strings.Join(c.Args[1:], " ")
		cfg, err := ParseConfig(c.Config)
		if want.ConfigError != nil {
			if err == nil {
				t.Errorf("case %d: config accepted, upstream rejects it: %s", i, *want.ConfigError)
			}
			continue
		}
		if err != nil {
			t.Errorf("case %d: config rejected: %v", i, err)
			continue
		}
		if want.Panic {
			continue
		}
		got, err := GetMatches(cfg, info, c.Args)
		switch {
		case want.Err != nil:
			if err == nil {
				t.Errorf("case %d [%s]: got %s, want error %q", i, label, mustJSON(got), *want.Err)
			} else if firstLine(err.Error()) != firstLine(*want.Err) {
				t.Errorf("case %d [%s]: error\n got: %q\nwant: %q", i, label, firstLine(err.Error()), firstLine(*want.Err))
			}
		default:
			if err != nil {
				t.Errorf("case %d [%s]: unexpected error %v", i, label, err)
				continue
			}
			var w any
			_ = json.Unmarshal(want.OK, &w)
			w = sortCommands(w)
			if g := normalize(t, got); !reflect.DeepEqual(g, w) {
				t.Errorf("case %d [%s]:\n got: %s\nwant: %s", i, label, mustJSON(g), mustJSON(w))
			}
		}
	}
}

// sortCommands orders the Commands section of help text by name: upstream
// adds subcommands from a HashMap, so its order is unspecified, and Gouri
// sorts them.
func sortCommands(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	args, _ := m["args"].(map[string]any)
	h, _ := args["help"].(map[string]any)
	text, ok := h["value"].(string)
	if !ok {
		return v
	}
	start := strings.Index(text, "Commands:\n")
	if start < 0 {
		return v
	}
	start += len("Commands:\n")
	end := strings.Index(text[start:], "\n\n")
	if end < 0 {
		end = len(text) - start
	}
	lines := strings.Split(text[start:start+end], "\n")
	n := len(lines) - 1 // the generated help command stays last
	sort.Slice(lines[:n], func(i, j int) bool { return strings.TrimSpace(lines[i]) < strings.TrimSpace(lines[j]) })
	h["value"] = text[:start] + strings.Join(lines, "\n") + text[start+end:]
	return v
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
