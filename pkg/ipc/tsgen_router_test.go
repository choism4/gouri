package ipc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/ipc"
	pkga "github.com/choism4/gouri/pkg/ipc/testdata/tsgenpkg/a"
	pkgb "github.com/choism4/gouri/pkg/ipc/testdata/tsgenpkg/b"
)

type tsJSONMarshaler struct{ V int }

func (m tsJSONMarshaler) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]int{"v": m.V})
}

type tsPtrJSONMarshaler struct{ V int }

func (m *tsPtrJSONMarshaler) MarshalJSON() ([]byte, error) {
	return json.Marshal(m.V)
}

type tsTextMarshaler struct{ S string }

func (m tsTextMarshaler) MarshalText() ([]byte, error) {
	return []byte(m.S), nil
}

type tsPtrTextMarshaler struct{ S string }

func (m *tsPtrTextMarshaler) MarshalText() ([]byte, error) {
	return []byte(m.S), nil
}

type tsJSONAndText struct{}

func (tsJSONAndText) MarshalJSON() ([]byte, error) { return []byte("42"), nil }
func (tsJSONAndText) MarshalText() ([]byte, error) { return []byte("ignored"), nil }

type tsTextKey string

func (k tsTextKey) MarshalText() ([]byte, error) { return []byte(k), nil }

type tsIntKeyText int

func (k tsIntKeyText) MarshalText() ([]byte, error) { return []byte("k"), nil }

type tsCustomByte byte

func (b tsCustomByte) MarshalText() ([]byte, error) { return []byte("x"), nil }

type tsPage[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

type tsBaseShadow struct {
	Same   string
	Winner string `json:"winner"`
	Amb    string
}

type tsSiblingShadow struct {
	Same   int
	Winner string // untagged, same depth as tsBaseShadow.Winner (tagged) -> tagged wins
	Amb    int
}

type tsEmbedOuter struct {
	tsBaseShadow
	tsSiblingShadow
	Deep int `json:"deep"`
}

type tsDiamondBase struct {
	DiamondVal int `json:"diamondVal"`
	Shadowed   int `json:"shadowed"`
}

type tsDiamondLeft struct {
	tsDiamondBase
	Shadowed string `json:"shadowed"`
}

type tsDiamondRight struct {
	tsDiamondBase
}

type tsDiamondOuter struct {
	tsDiamondLeft
	tsDiamondRight
}

type tsPtrEmbed struct {
	FromPtr string `json:"fromPtr"`
}

type tsWithPtrEmbed struct {
	*tsPtrEmbed
	Own string `json:"own"`
}

type tsNamedEmbed struct {
	Nested int `json:"nested"`
}

type tsEdgePayload struct {
	tsWithPtrEmbed
	Named     tsNamedEmbed         `json:"named"`
	OptEmpty  string               `json:"optEmpty,omitempty"`
	OptZero   int                  `json:"optZero,omitzero"`
	QuotedNum int64                `json:"quotedNum,string"`
	QuotedB   bool                 `json:"quotedB,string"`
	QuotedPtr *int                 `json:"quotedPtr,string"`
	RawID     int64                `json:"rawId"`
	Bytes     []byte               `json:"bytes"`
	ByteArr   [3]byte              `json:"byteArr"`
	CustomBs  []tsCustomByte       `json:"customBs"`
	When      time.Time            `json:"when"`
	WhenPtr   *time.Time           `json:"whenPtr"`
	Raw       json.RawMessage      `json:"raw"`
	Num       json.Number          `json:"num"`
	NumQ      json.Number          `json:"numQ,string"`
	JM        tsJSONMarshaler      `json:"jm"`
	JMPtr     *tsPtrJSONMarshaler  `json:"jmPtr"`
	JMVal     tsPtrJSONMarshaler   `json:"jmVal"`
	TM        tsTextMarshaler      `json:"tm"`
	TMPtr     *tsTextMarshaler     `json:"tmPtr"`
	PTM       *tsPtrTextMarshaler  `json:"ptm"`
	PTMVal    tsPtrTextMarshaler   `json:"ptmVal"`
	Both      tsJSONAndText        `json:"both"`
	IntMap    map[int]string       `json:"intMap"`
	TextMap   map[tsTextKey]int    `json:"textMap"`
	IntTxtMap map[tsIntKeyText]int `json:"intTxtMap"`
	BadMap    map[bool]string      `json:"badMap"`
	NilSlice  []string             `json:"nilSlice"`
	PtrSlice  []*pkga.Item         `json:"ptrSlice"`
	Anon      struct {
		Flag bool `json:"flag"`
	} `json:"anon"`
	BadFunc func()   `json:"badFunc"`
	BadChan chan int `json:"badChan"`
}

type tsRecNode struct {
	Value int         `json:"value"`
	Next  *tsRecNode  `json:"next,omitempty"`
	Kids  []tsRecNode `json:"kids"`
}

type tsRecSlice []tsRecSlice

type tsCollidingReq struct {
	A pkga.Item `json:"a"`
	B pkgb.Item `json:"b"`
}

type tsPingArgs struct {
	Msg string `json:"msg"`
}

func TestGenerateRouterDTSAllHandlersAndFiltering(t *testing.T) {
	r := ipc.NewRouter()
	ipc.Handle(r, "echo", func(_ context.Context, a tsPingArgs) (tsPingArgs, error) {
		return a, nil
	})
	ipc.HandleValue(r, "ping", func(_ context.Context, a tsPingArgs) string {
		return "pong: " + a.Msg
	})
	ipc.HandleVoid(r, "logMsg", func(_ context.Context, _ tsPingArgs) error {
		return nil
	})
	ipc.HandleNoArgs(r, "version", func(_ context.Context) (string, error) {
		return "1.0.0", nil
	})
	ipc.HandleNoArgsValue(r, "ready", func(_ context.Context) bool {
		return true
	})
	ipc.HandleAction(r, "reset", func(_ context.Context) error {
		return nil
	})

	// Plain Bind emits unknown/unknown.
	r.Bind("rawCmd", func(_ context.Context, _ json.RawMessage) (any, error) {
		return nil, nil
	})
	// Overriding a typed handler with plain Bind drops its type metadata.
	ipc.HandleValue(r, "overridden", func(_ context.Context, a tsPingArgs) int {
		return len(a.Msg)
	})
	r.Bind("overridden", func(_ context.Context, _ json.RawMessage) (any, error) {
		return "now untyped", nil
	})
	// Alias copies typed metadata from target and untyped metadata from plain Bind.
	if !r.Alias("pingAlias", "ping") {
		t.Fatal("expected Alias pingAlias -> ping to succeed")
	}
	if !r.Alias("rawAlias", "rawCmd") {
		t.Fatal("expected Alias rawAlias -> rawCmd to succeed")
	}
	// Unbind removes handler and metadata.
	ipc.HandleValue(r, "removed", func(_ context.Context, a tsPingArgs) string { return a.Msg })
	r.Unbind("removed")

	// Plugin and internal commands must be omitted.
	r.SetPolicy(ipc.AllowAll())
	r.Bind("plugin:fs|read", func(_ context.Context, _ json.RawMessage) (any, error) { return nil, nil })
	r.Bind("__gouri_internal", func(_ context.Context, _ json.RawMessage) (any, error) { return nil, nil })

	out1, err := ipc.GenerateRouterDTS(r)
	if err != nil {
		t.Fatalf("GenerateRouterDTS failed: %v", err)
	}
	out2, err := ipc.GenerateRouterDTS(r)
	if err != nil {
		t.Fatalf("GenerateRouterDTS second call failed: %v", err)
	}
	if out1 != out2 {
		t.Fatalf("GenerateRouterDTS not deterministic:\n---1---\n%s\n---2---\n%s", out1, out2)
	}

	wants := []string{
		"export interface tsPingArgs {",
		"declare global {\n  interface GouriCommands {",
		"echo: {\n      args: tsPingArgs;\n      result: tsPingArgs;\n    };",
		"ping: {\n      args: tsPingArgs;\n      result: string;\n    };",
		"pingAlias: {\n      args: tsPingArgs;\n      result: string;\n    };",
		"logMsg: {\n      args: tsPingArgs;\n      result: void;\n    };",
		"version: {\n      args: void;\n      result: string;\n    };",
		"ready: {\n      args: void;\n      result: boolean;\n    };",
		"reset: {\n      args: void;\n      result: void;\n    };",
		"rawCmd: {\n      args: unknown;\n      result: unknown;\n    };",
		"rawAlias: {\n      args: unknown;\n      result: unknown;\n    };",
		"overridden: {\n      args: unknown;\n      result: unknown;\n    };",
		"interface GouriInvokeOptions {",
		"interface GouriInvoke {",
		"interface GouriGlobal {",
		"__GOURI__: GouriGlobal;",
		`declare module "@tauri-apps/api/core"`,
	}
	for _, want := range wants {
		if !strings.Contains(out1, want) {
			t.Errorf("missing %q in output:\n%s", want, out1)
		}
	}

	for _, forbidden := range []string{"removed:", `"plugin:fs|read"`, "__gouri_internal"} {
		if strings.Contains(out1, forbidden) {
			t.Errorf("unexpected %q in output:\n%s", forbidden, out1)
		}
	}
}

func TestGenerateRouterDTSAliasOverTypedTargetDropsOldMeta(t *testing.T) {
	r := ipc.NewRouter()
	ipc.HandleValue(r, "cmd", func(_ context.Context, a tsPingArgs) string { return a.Msg })
	r.Bind("untyped", func(_ context.Context, _ json.RawMessage) (any, error) { return nil, nil })
	if !r.Alias("cmd", "untyped") {
		t.Fatal("Alias failed")
	}
	out, err := ipc.GenerateRouterDTS(r)
	if err != nil {
		t.Fatalf("GenerateRouterDTS failed: %v", err)
	}
	if !strings.Contains(out, "cmd: {\n      args: unknown;\n      result: unknown;\n    };") {
		t.Fatalf("expected aliased command to drop stale typed metadata:\n%s", out)
	}
}

func TestGenerateRouterDTSJSONEdgeCasesAndDisambiguation(t *testing.T) {
	r := ipc.NewRouter()
	ipc.Handle(r, "edge", func(_ context.Context, _ tsCollidingReq) (tsEdgePayload, error) {
		return tsEdgePayload{}, nil
	})
	ipc.HandleValue(r, "pageA", func(_ context.Context, _ tsPingArgs) tsPage[pkga.Item] {
		return tsPage[pkga.Item]{}
	})
	ipc.HandleValue(r, "pageB", func(_ context.Context, _ tsPingArgs) tsPage[pkgb.Item] {
		return tsPage[pkgb.Item]{}
	})
	ipc.HandleValue(r, "embed", func(_ context.Context, _ tsPingArgs) tsEmbedOuter {
		return tsEmbedOuter{}
	})
	ipc.HandleValue(r, "diamond", func(_ context.Context, _ tsPingArgs) tsDiamondOuter {
		return tsDiamondOuter{}
	})
	ipc.HandleValue(r, "rec", func(_ context.Context, _ tsRecNode) tsRecSlice {
		return nil
	})

	out, err := ipc.GenerateRouterDTS(r)
	if err != nil {
		t.Fatalf("GenerateRouterDTS failed: %v", err)
	}

	wants := []string{
		"64-bit integers map to JS number",
		"fromPtr?: string;",
		"own: string;",
		"optEmpty?: string;",
		"optZero?: number;",
		"quotedNum: string;",
		"quotedB: string;",
		"quotedPtr: string | null;",
		"rawId: number;",
		"bytes: string | null;",
		"byteArr: number[];",
		"customBs: string[];",
		"when: string;",
		"whenPtr: string | null;",
		"raw: unknown;",
		"num: number;",
		"numQ: string;",
		"jm: unknown;",
		"jmPtr: unknown;",
		"jmVal: unknown;",
		"tm: string;",
		"tmPtr: string | null;",
		"ptm: string | null;",
		"ptmVal: unknown;",
		"both: unknown;",
		"intMap: Record<number, string> | null;",
		"textMap: Record<string, number> | null;",
		"intTxtMap: Record<string, number> | null;",
		"badMap: unknown;",
		"nilSlice: string[];",
		"anon: { flag: boolean };",
		"badFunc: unknown;",
		"badChan: unknown;",
		"export interface a_Item {",
		"export interface b_Item {",
		"export interface tsPage_a_Item {",
		"export interface tsPage_b_Item {",
		"winner: string;",
		"deep: number;",
		"shadowed: string;",
		"next?: tsRecNode | null;",
		"kids: tsRecNode[];",
		"result: unknown[];",
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}

	// Ambiguous fields must be omitted.
	for _, forbidden := range []string{"Same:", "Amb:", "diamondVal:", "Uint8Array"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("unexpected %q in output:\n%s", forbidden, out)
		}
	}
	// Verify real encoding/json + NormalizeNilSlices matches our TS claims.
	type marshalableEdge struct {
		tsWithPtrEmbed
		OptEmpty  string              `json:"optEmpty,omitempty"`
		OptZero   int                 `json:"optZero,omitzero"`
		QuotedNum int64               `json:"quotedNum,string"`
		QuotedB   bool                `json:"quotedB,string"`
		QuotedPtr *int                `json:"quotedPtr,string"`
		Bytes     []byte              `json:"bytes"`
		ByteArr   [3]byte             `json:"byteArr"`
		CustomBs  []tsCustomByte      `json:"customBs"`
		WhenPtr   *time.Time          `json:"whenPtr"`
		TM        tsTextMarshaler     `json:"tm"`
		JMPtr     *tsPtrJSONMarshaler `json:"jmPtr"`
		IntMap    map[int]string      `json:"intMap"`
		NilSlice  []string            `json:"nilSlice"`
	}
	p := marshalableEdge{
		ByteArr:   [3]byte{1, 2, 3},
		CustomBs:  nil,
		NilSlice:  nil,
		IntMap:    nil,
		Bytes:     nil,
		WhenPtr:   nil,
		TM:        tsTextMarshaler{S: "ok"},
		JMPtr:     &tsPtrJSONMarshaler{V: 7},
		QuotedB:   true,
		QuotedNum: 9007199254740993,
	}
	norm := ipc.NormalizeNilSlices(p)
	raw, err := json.Marshal(norm)
	if err != nil {
		t.Fatalf("json.Marshal(normalized payload) failed: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if _, ok := decoded["whenPtr"]; !ok || decoded["whenPtr"] != nil {
		t.Fatalf("expected nil *time.Time to encode as null, got %#v", decoded["whenPtr"])
	}
	if _, ok := decoded["bytes"]; !ok || decoded["bytes"] != nil {
		t.Fatalf("expected nil []byte to encode as null, got %#v", decoded["bytes"])
	}
	if arr, ok := decoded["byteArr"].([]any); !ok || len(arr) != 3 {
		t.Fatalf("expected [3]byte to encode as JSON array of numbers, got %#v", decoded["byteArr"])
	}
	if sl, ok := decoded["nilSlice"].([]any); !ok || len(sl) != 0 {
		t.Fatalf("expected nil []string to normalize to [], got %#v", decoded["nilSlice"])
	}
	if cbs, ok := decoded["customBs"].([]any); !ok || len(cbs) != 0 {
		t.Fatalf("expected nil []tsCustomByte to normalize to [], got %#v", decoded["customBs"])
	}
	if _, ok := decoded["intMap"]; !ok || decoded["intMap"] != nil {
		t.Fatalf("expected nil map to encode as null, got %#v", decoded["intMap"])
	}
	if qb, ok := decoded["quotedB"].(string); !ok || qb != "true" {
		t.Fatalf("expected quoted bool to encode as string \"true\", got %#v", decoded["quotedB"])
	}
	if qn, ok := decoded["quotedNum"].(string); !ok || qn != "9007199254740993" {
		t.Fatalf("expected quoted int64 to encode as string, got %#v", decoded["quotedNum"])
	}
	if _, ok := decoded["fromPtr"]; ok {
		t.Fatalf("expected nil *tsPtrEmbed field to be omitted, got %#v", decoded["fromPtr"])
	}
	// Embedded struct dominance check against real encoding/json.
	embRaw, err := json.Marshal(tsEmbedOuter{
		tsBaseShadow:    tsBaseShadow{Same: "a", Winner: "tag", Amb: "x"},
		tsSiblingShadow: tsSiblingShadow{Same: 1, Winner: "untag", Amb: 2},
		Deep:            3,
	})
	if err != nil {
		t.Fatalf("marshal tsEmbedOuter: %v", err)
	}
	var embMap map[string]any
	if err := json.Unmarshal(embRaw, &embMap); err != nil {
		t.Fatalf("unmarshal tsEmbedOuter: %v", err)
	}
	if _, ok := embMap["Same"]; ok {
		t.Fatalf("expected ambiguous Same to be omitted by encoding/json, got %#v", embMap)
	}
	if embMap["winner"] != "tag" {
		t.Fatalf("expected tagged winner to win, got %#v", embMap)
	}
	if embMap["Winner"] != "untag" {
		t.Fatalf("expected case-distinct untagged Winner to remain, got %#v", embMap)
	}
	// Diamond ambiguity check against real encoding/json.
	dRaw, err := json.Marshal(tsDiamondOuter{
		tsDiamondLeft:  tsDiamondLeft{tsDiamondBase: tsDiamondBase{DiamondVal: 1, Shadowed: 2}, Shadowed: "left"},
		tsDiamondRight: tsDiamondRight{tsDiamondBase: tsDiamondBase{DiamondVal: 3, Shadowed: 4}},
	})
	if err != nil {
		t.Fatalf("marshal tsDiamondOuter: %v", err)
	}
	var dMap map[string]any
	if err := json.Unmarshal(dRaw, &dMap); err != nil {
		t.Fatalf("unmarshal tsDiamondOuter: %v", err)
	}
	if _, ok := dMap["diamondVal"]; ok {
		t.Fatalf("expected diamond-ambiguous diamondVal to be omitted, got %#v", dMap)
	}
	if dMap["shadowed"] != "left" {
		t.Fatalf("expected shadowed string from tsDiamondLeft to win, got %#v", dMap)
	}
	// Bad map key fails encoding/json.
	if _, err := json.Marshal(map[bool]string{true: "x"}); err == nil {
		t.Fatal("expected encoding/json to reject map[bool]string")
	}
}

func TestGenerateRouterDTSConcurrentAndErrors(t *testing.T) {
	if _, err := ipc.GenerateRouterDTS(nil); err == nil {
		t.Fatal("expected error for nil router")
	}
	if err := ipc.WriteRouterDTS("  ", ipc.NewRouter()); err == nil {
		t.Fatal("expected error for empty path")
	}

	r := ipc.NewRouter()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if id%2 == 0 {
					ipc.HandleValue(r, "ping", func(_ context.Context, a tsPingArgs) string { return a.Msg })
				} else {
					_, _ = ipc.GenerateRouterDTS(r)
				}
			}
		}(i)
	}
	wg.Wait()

	outPath := filepath.Join(t.TempDir(), "types", "gouri-commands.d.ts")
	if err := ipc.WriteRouterDTS(outPath, r); err != nil {
		t.Fatalf("WriteRouterDTS failed: %v", err)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if !bytes.Contains(data, []byte("interface GouriCommands {")) {
		t.Fatalf("unexpected written content:\n%s", data)
	}
}

func TestGenerateRouterDTSMatchesBridgeMembers(t *testing.T) {
	bridgeSrc, err := os.ReadFile("bridge.js")
	if err != nil {
		t.Fatalf("read bridge.js: %v", err)
	}
	members := parseBridgeGlobalMembers(t, string(bridgeSrc))
	if len(members) == 0 {
		t.Fatal("parsed zero members from global.__GOURI__ in bridge.js")
	}

	r := ipc.NewRouter()
	ipc.HandleValue(r, "ping", func(_ context.Context, a tsPingArgs) string { return a.Msg })
	dts, err := ipc.GenerateRouterDTS(r)
	if err != nil {
		t.Fatalf("GenerateRouterDTS failed: %v", err)
	}
	genBlock := extractInterfaceBlock(t, dts, "interface GouriGlobal {")
	for _, m := range members {
		if !containsMemberDecl(genBlock, m) {
			t.Errorf("bridge.js member window.__GOURI__.%s missing from generated GouriGlobal:\n%s", m, genBlock)
		}
	}

	apiPath := filepath.Join("..", "..", "js", "@gouri-apps", "api", "index.d.ts")
	apiSrc, err := os.ReadFile(apiPath)
	if err != nil {
		t.Fatalf("read %s: %v", apiPath, err)
	}
	apiBlock := extractInterfaceBlock(t, string(apiSrc), "interface GouriGlobal {")
	for _, m := range members {
		if !containsMemberDecl(apiBlock, m) {
			t.Errorf("bridge.js member window.__GOURI__.%s missing from %s GouriGlobal:\n%s", m, apiPath, apiBlock)
		}
	}

	genInvoke := strings.TrimSpace(extractInterfaceBlock(t, dts, "interface GouriInvoke {"))
	apiInvoke := strings.TrimSpace(extractInterfaceBlock(t, string(apiSrc), "interface GouriInvoke {"))
	if genInvoke != apiInvoke {
		t.Fatalf("interface GouriInvoke drifted between GenerateRouterDTS and %s:\n--- generated ---\n%s\n--- %s ---\n%s", apiPath, genInvoke, apiPath, apiInvoke)
	}
}

func parseBridgeGlobalMembers(t *testing.T, src string) []string {
	t.Helper()
	marker := "global.__GOURI__ = {"
	idx := strings.Index(src, marker)
	if idx < 0 {
		t.Fatalf("could not find %q in bridge.js", marker)
	}
	start := idx + len(marker)
	depth := 1
	end := -1
	for i := start; i < len(src); i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		t.Fatal("unterminated global.__GOURI__ object literal in bridge.js")
	}

	body := src[start:end]
	depth = 0
	var members []string
	for _, line := range strings.Split(body, "\n") {
		if depth == 0 {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && !strings.HasPrefix(trimmed, "//") {
				if colon := strings.IndexByte(trimmed, ':'); colon > 0 {
					key := strings.TrimSpace(trimmed[:colon])
					if isIdent(key) {
						members = append(members, key)
					}
				}
			}
		}
		for i := 0; i < len(line); i++ {
			switch line[i] {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
	}
	return members
}

func extractInterfaceBlock(t *testing.T, src, header string) string {
	t.Helper()
	idx := strings.Index(src, header)
	if idx < 0 {
		t.Fatalf("could not find %q in .d.ts", header)
	}
	start := idx + len(header)
	depth := 1
	for i := start; i < len(src); i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return src[start:i]
			}
		}
	}
	t.Fatalf("unterminated %q block", header)
	return ""
}

func containsMemberDecl(block, name string) bool {
	for _, line := range strings.Split(block, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, name+":") || strings.HasPrefix(trimmed, name+"(") || strings.HasPrefix(trimmed, name+"<") {
			return true
		}
	}
	return false
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$' || (i > 0 && c >= '0' && c <= '9')
		if !ok {
			return false
		}
	}
	return true
}

func TestGenerateRouterDTSReservedTSKeywords(t *testing.T) {
	type class struct {
		Name string `json:"name"`
	}
	type enum struct {
		Val int `json:"val"`
	}
	type function struct {
		Sig string `json:"sig"`
	}
	type new struct {
		OK bool `json:"ok"`
	}
	type delete struct {
		ID int `json:"id"`
	}
	type in struct {
		Key string `json:"key"`
	}
	type GouriGlobal struct {
		Extra string `json:"extra"`
	}
	type GouriInvokeOptions struct {
		Flag bool `json:"flag"`
	}

	r := ipc.NewRouter()
	ipc.Handle(r, "c", func(_ context.Context, _ class) (enum, error) { return enum{}, nil })
	ipc.Handle(r, "f", func(_ context.Context, _ function) (new, error) { return new{}, nil })
	ipc.Handle(r, "d", func(_ context.Context, _ delete) (in, error) { return in{}, nil })
	ipc.Handle(r, "g", func(_ context.Context, _ GouriGlobal) (GouriInvokeOptions, error) {
		return GouriInvokeOptions{}, nil
	})

	out, err := ipc.GenerateRouterDTS(r)
	if err != nil {
		t.Fatalf("GenerateRouterDTS failed: %v", err)
	}
	for _, bad := range []string{
		"export interface class {",
		"export interface enum {",
		"export interface function {",
		"export interface new {",
		"export interface delete {",
		"export interface in {",
		"export interface GouriGlobal {",
		"export interface GouriInvokeOptions {",
	} {
		if strings.Contains(out, bad) {
			t.Errorf("generated invalid/colliding declaration %q:\n%s", bad, out)
		}
	}
	for _, want := range []string{
		"export interface ipc_test_class {",
		"export interface ipc_test_enum {",
		"export interface ipc_test_function {",
		"export interface ipc_test_new {",
		"export interface ipc_test_delete {",
		"export interface ipc_test_in {",
		"export interface ipc_test_GouriGlobal {",
		"export interface ipc_test_GouriInvokeOptions {",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing disambiguated declaration %q:\n%s", want, out)
		}
	}
}

func TestWriteRouterDTSPreservesLinkerDCE(t *testing.T) {
	dir := t.TempDir()
	mainSrc := `package main

import (
	"context"
	"os"

	"github.com/choism4/gouri/pkg/ipc"
)

type PingArgs struct {
	Msg string ` + "`json:\"msg\"`" + `
}

func main() {
	r := ipc.NewRouter()
	ipc.HandleValue(r, "ping", func(_ context.Context, a PingArgs) string {
		return "pong: " + a.Msg
	})
	ipc.HandleNoArgsValue(r, "version", func(_ context.Context) string {
		return "1.0.0"
	})
	if err := ipc.WriteRouterDTS(os.Args[1], r); err != nil {
		panic(err)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "probe")
	cmd := exec.Command("go", "build", "-o", bin, filepath.Join(dir, "main.go"))
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}
	nmOut, err := exec.Command("go", "tool", "nm", bin).Output()
	if err != nil {
		t.Fatalf("go tool nm failed: %v", err)
	}
	for _, line := range strings.Split(string(nmOut), "\n") {
		if strings.Contains(line, "reflect.(*rtype).Method") ||
			strings.Contains(line, "reflect.Value.Method") ||
			strings.Contains(line, "MethodByName") {
			t.Fatalf("WriteRouterDTS linked forbidden reflection symbol: %s", line)
		}
	}
}
