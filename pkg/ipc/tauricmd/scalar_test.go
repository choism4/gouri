package tauricmd

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func scalarArgs(input string) Args {
	return NewArgs("read", json.RawMessage(`{"input":`+input+"}"))
}

func TestScalarVisitors(t *testing.T) {
	const id = "67e55044-10b1-426f-9247-bb680e5fe0c8"
	for _, tt := range []struct{ hint, input, want string }{
		{"Url", "http://EXAMPLE.ORG:80/hi a/../x ?a=b c#가", "http://example.org/x%20?a=b%20c#%EA%B0%80"},
		{"PathBuf", "./a/../b", "./a/../b"},
		{"Uuid", "URN:UUID:" + strings.ToUpper(id), id},
		{"Uuid1232", "{" + id + "}", id},
		{"UuidBefore120", strings.ReplaceAll(id, "-", ""), id},
		{"IpAddr", "2001:0DB8:0:0:0:0:0:1", "2001:db8::1"},
		{"Ipv6Addr", "::FFFF:127.0.0.1", "::ffff:127.0.0.1"},
		{"SocketAddrV6", "[fe80::1%000009]:00080", "[fe80::1%9]:80"},
		{"SocketAddr", "[::1%0]:443", "[::1]:443"},
		{"SocketAddrV4", "10.2.1.1:0000", "10.2.1.1:0"},
	} {
		b, _ := json.Marshal(tt.input)
		args := scalarArgs(string(b))
		var s string
		if err := args.Decode("input", tt.hint, &s); err != nil || s != tt.want {
			t.Errorf("%s(%q): %q %v", tt.hint, tt.input, s, err)
		}
		args = scalarArgs("{" + string(b) + ":[null," + string(b) + "]}")
		var m map[string][]*string
		if err := args.Decode("input", tt.hint+":"+tt.hint, &m); err != nil || len(m[tt.want]) != 2 || m[tt.want][0] != nil || m[tt.want][1] == nil || *m[tt.want][1] != tt.want {
			t.Errorf("map %s: %v %v", tt.hint, m, err)
		}
	}
}

func TestScalarDiagnostics(t *testing.T) {
	for _, tt := range []struct{ hint, input, want string }{
		{"PathBuf", "null", "invalid type: null, expected path string"},
		{"Url", `"/file"`, `relative URL without a base: "/file"`},
		{"Url", "[]", "invalid type: sequence, expected a string representing an URL"},
		{"UuidBefore120", "null", "invalid type: null, expected a UUID string"},
		{"Uuid120", "null", "invalid type: null, expected a formatted UUID string"},
		{"Uuid120", `"x"`, "UUID parsing failed: invalid character: expected an optional prefix of \u0060urn:uuid:\u0060 followed by [0-9a-fA-F-], found \u0060x\u0060 at 1"},
		{"Uuid1230", `"x"`, "UUID parsing failed: invalid character: found \u0060x\u0060 at 1"},
		{"Uuid1232", `"x"`, "UUID parsing failed: invalid character: found \u0060x\u0060 at 0"},
		{"Uuid", `"abc"`, "UUID parsing failed: invalid length: found 3"},
		{"Uuid", `"abc-1-1-1-1"`, "UUID parsing failed: invalid group length in group 0: expected 8, found 3"},
		{"Ipv4Addr", `"::1"`, "invalid IPv4 address syntax"},
		{"Ipv6Addr", `"fe80::1%1"`, "invalid IPv6 address syntax"},
		{"IpAddr", `"01.2.3.4"`, "invalid IP address syntax"},
		{"SocketAddrV4", `"[::1]:80"`, "invalid IPv4 socket address syntax"},
		{"SocketAddrV6", `"[::1%en0]:80"`, "invalid IPv6 socket address syntax"},
		{"SocketAddr", `"[::1%4294967296]:80"`, "invalid socket address syntax"},
		{"SocketAddr", `"127.0.0.1:65536"`, "invalid socket address syntax"},
	} {
		var s string
		args := scalarArgs(tt.input)
		if err := args.Decode("input", tt.hint, &s); err == nil || err.Error() != "invalid args \u0060input\u0060 for command \u0060read\u0060: "+tt.want {
			t.Errorf("%s(%s): %v", tt.hint, tt.input, err)
		}
	}
}

func TestIPSetAndSocketSet(t *testing.T) {
	var ips IPSet
	args := scalarArgs(`["::1","10.2.1.1","2.1.1.1","::01","::10","::2"]`)
	if err := args.Decode("input", "IpAddr", &ips); err != nil || len(ips) != 5 || ips[0].String() != "2.1.1.1" {
		t.Fatal(ips, err)
	}
	if b, err := json.Marshal(ips); err != nil || string(b) != `["2.1.1.1","10.2.1.1","::1","::2","::10"]` {
		t.Fatal(string(b), err)
	}
	var v6 IPSet
	if err := args.Decode("input", "Ipv6Addr", &v6); err == nil {
		t.Fatal("accepted IPv4 as IPv6")
	}
	var ports SocketSet
	args = scalarArgs(`["[::1%2]:11","[::1%02]:11","[::1%10]:11","[::1%10]:2"]`)
	if err := args.Decode("input", "SocketAddrV6", &ports); err != nil || len(ports) != 3 || ports[0].Port() != 2 {
		t.Fatal(ports, err)
	}
	ports = append(ports, netip.MustParseAddrPort("127.0.0.1:80"), ports[2])
	if b, err := json.Marshal(ports); err != nil || string(b) != `["127.0.0.1:80","[::1%10]:2","[::1%2]:11","[::1%10]:11"]` || ports[0].Port() != 2 {
		t.Fatal(string(b), err)
	}
}

func TestScalarJSONNumber(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		exact     bool
	}{
		{"1.0", "1.0", false}, {"-3", "-3", false}, {"18446744073709551615", "18446744073709551615", false},
		{"123456789012345678901234567890", "123456789012345678901234567890", true},
		{"0.001234567890123456789", "0.001234567890123456789", true},
	} {
		args := NewRequest(t.Context(), "read", []byte(`{"input":`+tc.raw+"}")).WithArbitraryPrecision(tc.exact, "1.0.157").Args("read")
		var n json.Number
		if err := args.Decode("input", "", &n); err != nil || string(n) != tc.want {
			t.Errorf("%v: %s %v", tc, n, err)
		}
	}
	for _, exact := range []bool{true, false} {
		args := NewRequest(t.Context(), "read", []byte(`{"input":{"1":2}}`)).WithArbitraryPrecision(exact, "1.0.157").Args("read")
		var n json.Number
		want := "invalid type: map, expected a JSON number"
		if exact {
			want = "expected field with custom name"
		}
		if err := args.Decode("input", "", &n); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Fatal(err)
		}
		var m map[json.Number]int
		if err := args.Decode("input", "", &m); err == nil || !strings.HasSuffix(err.Error(), `invalid type: string "1", expected a JSON number`) {
			t.Fatal(err)
		}
	}
}

func TestCStringAndOSString(t *testing.T) {
	var c CString
	if err := json.Unmarshal([]byte(`"가"`), &c); err != nil || string(c) != "가" {
		t.Fatal(c, err)
	}
	for _, tc := range []struct{ raw, want string }{
		{`"가\u0000!"`, "nul byte found in provided data at position: 3"},
		{`[0,256]`, "expected u8"},
		{`false`, "expected byte array"},
	} {
		args := scalarArgs(tc.raw)
		if err := args.Decode("input", "", &c); err == nil || !strings.HasSuffix(err.Error(), tc.want) || string(c) != "가" {
			t.Error(tc, err, c)
		}
	}
	var os OSString
	raw := `{"` + osFamily + `":[0,255,1]}`
	if err := json.Unmarshal([]byte(raw), &os); err != nil || !slices.Equal(os, OSString{0, 255, 1}) {
		t.Fatal(os, err)
	}
	if b, err := json.Marshal(os); err != nil || string(b) != raw {
		t.Fatal(string(b), err)
	}
	for _, family := range []string{"Unix", "Windows"} {
		raw := `{"Unix":[255]}`
		if family == "Windows" {
			raw = `{"Windows":[55296,65535]}`
		}
		var val Value
		args := scalarArgs(raw)
		if err := args.Decode("input", "", &val); err != nil {
			t.Fatal(err)
		}
		var wide []uint16
		var narrow []byte
		errW := decodeOSString(val, "Windows", &wide)
		errU := decodeOSString(val, "Unix", &narrow)
		if family == "Windows" {
			if errW != nil || !slices.Equal(wide, []uint16{55296, 65535}) || errU == nil || errU.Error() != "cannot deserialize Windows OS string on Unix" {
				t.Fatal(wide, errW, errU)
			}
		} else if errU != nil || !slices.Equal(narrow, []byte{255}) || errW == nil || errW.Error() != "cannot deserialize Unix OS string on Windows" {
			t.Fatal(narrow, errU, errW)
		}
	}
}

func TestByteStringCollections(t *testing.T) {
	var set ByteStringSet[CString]
	args := scalarArgs(`["zyx",[255],"aaa",[97,97,97],[]]`)
	if err := args.Decode("input", "", &set); err != nil || len(set) != 4 || len(set[0]) != 0 {
		t.Fatal(set, err)
	}
	if b, err := json.Marshal(set); err != nil || string(b) != `[[],[97,97,97],[122,121,120],[255]]` {
		t.Fatal(string(b), err)
	}
	raw := `{"` + osFamily + `":[1]}`
	var native ByteStringSet[OSString]
	if err := json.Unmarshal([]byte("["+raw+","+raw+"]"), &native); err != nil || len(native) != 1 {
		t.Fatal(native, err)
	}
	var keys ByteStringMap[CString, byte]
	args = scalarArgs(`{"a\u0000b":1}`)
	if err := args.Decode("input", "u8", &keys); err == nil || !strings.HasSuffix(err.Error(), "position: 1") {
		t.Fatal(err)
	}
	args = scalarArgs(`{"abc":1}`)
	var os ByteStringMap[OSString, byte]
	if err := args.Decode("input", "u8", &os); err == nil || !strings.Contains(err.Error(), "unknown variant") {
		t.Fatal(err)
	}
	if err := args.Decode("input", "u8", &keys); err != nil || keys["abc"] != 1 {
		t.Fatal(keys, err)
	}
	if _, err := ipc.EncodeTauriResponseEntry(core.InvokeResponse{OK: true, Data: keys}); err == nil || err.Error() != "JSON error: key must be a string" {
		t.Fatal(err)
	}
	if entry, err := ipc.EncodeTauriResponseEntry(core.InvokeResponse{OK: true, Data: os}); err != nil || string(entry.Data) != "{}" {
		t.Fatal(entry, err)
	}
}
