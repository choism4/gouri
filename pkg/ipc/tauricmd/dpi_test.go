package tauricmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/ipc"
)

func TestCommandWindowRoundTrip(t *testing.T) {
	for _, tt := range []struct {
		body, hint string
		dst        any
		want       string
	}{
		{`{"Logical":[2.25,-3]}`, "", new(Position), `{"Logical":{"x":2.25,"y":-3}}`},
		{`{"Physical":{"x":-2147483648,"y":2147483647}}`, "", new(Position), `{"Physical":{"x":-2147483648,"y":2147483647}}`},
		{`{"Physical":[0,4294967295]}`, "", new(Size), `{"Physical":{"width":0,"height":4294967295}}`},
		{`{"Logical":[0.5,17.75]}`, "", new(Size), `{"Logical":{"width":0.5,"height":17.75}}`},
		{`{"Physical":0}`, "", new(PixelUnit), `{"Physical":0}`},
		{`[255,1]`, "", new(PhysicalSize[uint8]), `{"width":255,"height":1}`},
		{`{"width":-8,"height":14,"extra":false}`, "", new(LogicalSize[int8]), `{"width":-8,"height":14}`},
		{`{"minWidth":{"Physical":1},"maxHeight":{"Logical":0.5}}`, "", new(WindowSizeConstraints), `{"minWidth":{"Physical":1},"minHeight":null,"maxWidth":null,"maxHeight":{"Logical":0.5}}`},
		{`["WebviewWindow","inbox"]`, "", new(EventTarget), `{"kind":"WebviewWindow","label":"inbox"}`},
		{`{"kind":"Any","label":"unused"}`, "", new(EventTarget), `{"kind":"Any"}`},
		{`"DaRK"`, "Theme", new(string), `"dark"`},
		{`"system"`, "Theme", new(string), `"light"`},
		{`"oVeRlay"`, "TitleBarStyle", new(string), `"Overlay"`},
		{`"other"`, "TitleBarStyle", new(string), `"Visible"`},
		{`"followsWindowActiveState"`, "WindowEffectState", new(string), `"followsWindowActiveState"`},
		{`{"mica":null}`, "ClassicWindowEffect", new(string), `"mica"`},
		{`"liquidGlassRegular"`, "WindowEffect", new(string), `"liquidGlassRegular"`},
		{`"notallowed"`, "CursorIcon", new(string), `"NotAllowed"`},
		{`"not-allowed"`, "CursorIcon", new(string), `"Default"`},
		{`{"type":"Critical","extra":1}`, "UserAttentionType", new(string), `"Critical"`},
		{`["Informational"]`, "UserAttentionType", new(string), `"Informational"`},
		{`"https://EXAMPLE.ORG:443/a b"`, "WebviewUrl", new(string), `"https://example.org/a%20b"`},
		{`"/local/page.html"`, "WebviewUrl", new(string), `"/local/page.html"`},
		{`"dir/./foo"`, "SafePathBuf", new(string), `"dir/./foo"`},
		{`21`, "", new(BaseDirectory), `21`},
		{`"#abc"`, "", new(Color), `[170,187,204,255]`},
		{`[0,1,2]`, "ColorRadix", new(Color), `[0,1,2,255]`},
		{`[0,1,2,3]`, "ColorTuple", new(Color), `[0,1,2,3]`},
	} {
		args := scalarArgs(tt.body)
		if err := args.Decode("input", tt.hint, tt.dst); err != nil {
			t.Errorf("%s %s: %v", tt.hint, tt.body, err)
			continue
		}
		if got, err := ipc.MarshalTauriJSON(tt.dst); err != nil || string(got) != tt.want {
			t.Errorf("%s %s: got %s, %v, want %s", tt.hint, tt.body, got, err, tt.want)
		}
	}
}

func TestCommandWindowTypeErrors(t *testing.T) {
	for _, tt := range []struct {
		body, hint string
		dst        any
		want       string
	}{
		{`{"Physical":[-1,10]}`, "", new(Size), "expected u32"},
		{`{"Physical":[0,2147483648]}`, "", new(Position), "expected i32"},
		{`{"Physical":null}`, "", new(Size), "expected struct PhysicalSize"},
		{`{"Logical":{"x":5}}`, "", new(Position), "missing field \u0060y\u0060"},
		{`{"Logical":1,"Physical":2}`, "", new(PixelUnit), "expected map with a single key"},
		{`"Physical"`, "", new(PixelUnit), "expected newtype variant"},
		{`{"Physical":[2,3,4]}`, "", new(Position), "expected fewer elements in array"},
		{`{"minWidth":5}`, "", new(WindowSizeConstraints), "expected string or map"},
		{`{"kind":"Window"}`, "", new(EventTarget), "missing field \u0060label\u0060"},
		{`[0,1,2]`, "ColorTuple", new(Color), "expected tuple struct Color with 4 elements"},
		{`[256,1,2,3]`, "ColorTuple", new(Color), "expected u8"},
		{`{"light":{}}`, "WindowEffect", new(string), "expected unit"},
		{`"liquidGlassRegular"`, "ClassicWindowEffect", new(string), "unknown variant \u0060liquidGlassRegular\u0060"},
		{`{"type":"No"}`, "UserAttentionType", new(string), "expected \u0060Critical\u0060 or \u0060Informational\u0060"},
		{`["Critical",true]`, "UserAttentionType", new(string), "expected 0 elements in sequence"},
		{`false`, "WebviewUrl", new(string), "WebviewUrlDeserializer"},
		{`"dir/../file"`, "SafePathBuf", new(string), "cannot traverse directory"},
		{`false`, "SafePathBuf", new(string), "expected path string"},
		{`0`, "", new(BaseDirectory), "invalid value: 0, expected one of:"},
		{`65536`, "", new(BaseDirectory), "expected u16"},
	} {
		args := scalarArgs(tt.body)
		if err := args.Decode("input", tt.hint, tt.dst); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s %s: %v, want %q", tt.hint, tt.body, err, tt.want)
		}
	}
}

func TestDPIResultTag(t *testing.T) {
	n := int32(0)
	width := float64(0)
	for _, v := range []any{Position{}, Size{}, PixelUnit{}, PixelUnit{Physical: &n, Logical: &width}} {
		if _, err := json.Marshal(v); err == nil {
			t.Errorf("accepted ambiguous result %#v", v)
		}
	}
	unit := PixelUnit{Physical: &n}
	if got, err := json.Marshal(unit); err != nil || string(got) != `{"Physical":0}` {
		t.Fatal(string(got), err)
	}
	if err := json.Unmarshal([]byte(`{"Logical":1.5}`), &unit); err != nil || unit.Physical != nil || unit.Logical == nil || *unit.Logical != 1.5 {
		t.Fatal(unit, err)
	}
	if err := json.Unmarshal([]byte(`{"Physical":false}`), &unit); err == nil || unit.Logical == nil || *unit.Logical != 1.5 {
		t.Fatal(unit, err)
	}
}

func TestCommandWindowNumberVisitors(t *testing.T) {
	for _, tt := range []struct {
		body, hint string
		dst        any
		want       string
	}{
		{`100000000000000000000`, "", new(EventTarget), "as u128, expected internally tagged enum EventTarget"},
		{`{"kind":"Window","label":1}`, "", new(EventTarget), "integer \u00601\u0060, expected a string"},
		{`{"kind":1}`, "", new(EventTarget), "invalid type: number, expected variant identifier"},
		{`1`, "UserAttentionType", new(string), "integer \u00601\u0060, expected internally tagged enum UserAttentionType"},
		{`100000000000000000000`, "WebviewUrl", new(string), "as u128, expected any value"},
		{`65536`, "", new(BaseDirectory), "invalid number"},
	} {
		args := NewRequest(t.Context(), "read", []byte(`{"input":`+tt.body+"}")).WithArbitraryPrecision(true, "1.0.157").Args("read")
		if err := args.Decode("input", tt.hint, tt.dst); err == nil || !strings.HasSuffix(err.Error(), tt.want) {
			t.Errorf("%s %s: %v", tt.hint, tt.body, err)
		}
	}
	for _, old := range []bool{false, true} {
		req := NewRequest(t.Context(), "read", []byte(`{"input":{"1e+21":2}}`))
		text := "1e+21"
		if old {
			req = req.WithRyu()
			text = "1e21"
		}
		args := req.Args("read")
		var m map[uint]uint
		if err := args.Decode("input", "u32:u32", &m); err == nil || !strings.HasSuffix(err.Error(), "floating point \u0060"+text+"\u0060, expected u32 at line 1 column 5") {
			t.Error(old, err)
		}
	}
}
