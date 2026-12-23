// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Differential test comparing internal/port/http against outputs generated
// from the compiled Rust http 1.5.0 crate (testdata/rust_http_1_5_0_fixtures.json).

package http

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// decodeRLE expands the compact byte array format emitted by gen_fixtures:
// integers are literal bytes; [byte, count] pairs repeat byte count times.
func decodeRLE(raw []json.RawMessage) ([]byte, error) {
	var out []byte
	for _, item := range raw {
		if len(item) > 0 && item[0] == '[' {
			var pair [2]int
			if err := json.Unmarshal(item, &pair); err != nil {
				return nil, err
			}
			for i := 0; i < pair[1]; i++ {
				out = append(out, byte(pair[0]))
			}
		} else {
			var b byte
			if err := json.Unmarshal(item, &b); err != nil {
				return nil, err
			}
			out = append(out, b)
		}
	}
	return out, nil
}

type fixtureFile struct {
	Methods []struct {
		Bytes      []json.RawMessage `json:"bytes"`
		Ok         bool              `json:"ok"`
		Str        string            `json:"str"`
		Safe       bool              `json:"safe"`
		Idempotent bool              `json:"idempotent"`
		Err        string            `json:"err"`
	} `json:"methods"`
	StatusU16 []struct {
		Code      uint16  `json:"code"`
		Ok        bool    `json:"ok"`
		Str       string  `json:"str"`
		Display   string  `json:"display"`
		Reason    *string `json:"reason"`
		Info      bool    `json:"info"`
		Success   bool    `json:"success"`
		Redir     bool    `json:"redir"`
		ClientErr bool    `json:"client_err"`
		ServerErr bool    `json:"server_err"`
		Err       string  `json:"err"`
	} `json:"status_u16"`
	StatusStr []struct {
		Input string `json:"input"`
		Ok    bool   `json:"ok"`
		Code  uint16 `json:"code"`
		Err   string `json:"err"`
	} `json:"status_str"`
	HeaderNames []struct {
		Bytes []json.RawMessage `json:"bytes"`
		Ok    bool              `json:"ok"`
		Str   string            `json:"str"`
		Err   string            `json:"err"`
	} `json:"header_names"`
	HeaderValues []struct {
		Bytes    []json.RawMessage `json:"bytes"`
		Ok       bool              `json:"ok"`
		ToStrOk  bool              `json:"to_str_ok"`
		Str      string            `json:"str"`
		ToStrErr string            `json:"to_str_err"`
		Err      string            `json:"err"`
	} `json:"header_values"`
	Schemes []struct {
		Bytes []json.RawMessage `json:"bytes"`
		Ok    bool              `json:"ok"`
		Str   string            `json:"str"`
		Err   string            `json:"err"`
	} `json:"schemes"`
	Authorities []struct {
		Bytes []json.RawMessage `json:"bytes"`
		Ok    bool              `json:"ok"`
		Str   string            `json:"str"`
		Host  string            `json:"host"`
		Port  *uint16           `json:"port"`
		Err   string            `json:"err"`
	} `json:"authorities"`
	PathAndQuery []struct {
		Bytes   []json.RawMessage `json:"bytes"`
		Ok      bool              `json:"ok"`
		Path    string            `json:"path"`
		Query   *string           `json:"query"`
		AsStr   string            `json:"as_str"`
		Display string            `json:"display"`
		Err     string            `json:"err"`
	} `json:"path_and_query"`
	URIs []struct {
		Bytes        []json.RawMessage `json:"bytes"`
		Ok           bool              `json:"ok"`
		Scheme       *string           `json:"scheme"`
		Authority    *string           `json:"authority"`
		Host         *string           `json:"host"`
		Port         *uint16           `json:"port"`
		Path         string            `json:"path"`
		Query        *string           `json:"query"`
		PathAndQuery *string           `json:"path_and_query"`
		Display      string            `json:"display"`
		Err          string            `json:"err"`
	} `json:"uris"`
	HeaderMapOrder struct {
		AfterAppend       [][2]string `json:"after_append"`
		AfterSetFirst     [][2]string `json:"after_set_first"`
		AfterRemoveMiddle [][2]string `json:"after_remove_middle"`
		AfterRemoveFirst  [][2]string `json:"after_remove_first"`
		AfterRemoveLast   [][2]string `json:"after_remove_last"`
	} `json:"header_map_order"`
	Defaults struct {
		ReqMethod  string `json:"req_method"`
		ReqURI     string `json:"req_uri"`
		ReqVersion string `json:"req_version"`
		ResStatus  uint16 `json:"res_status"`
		ResVersion string `json:"res_version"`
	} `json:"defaults"`
}

func checkOptStr(t *testing.T, label string, got string, gotOk bool, want *string) {
	t.Helper()
	if want == nil {
		if gotOk {
			t.Fatalf("%s: got %q (ok=true), want None", label, got)
		}
		return
	}
	if !gotOk || got != *want {
		t.Fatalf("%s: got %q (ok=%v), want %q", label, got, gotOk, *want)
	}
}

func checkOptU16(t *testing.T, label string, got uint16, gotOk bool, want *uint16) {
	t.Helper()
	if want == nil {
		if gotOk {
			t.Fatalf("%s: got %d (ok=true), want None", label, got)
		}
		return
	}
	if !gotOk || got != *want {
		t.Fatalf("%s: got %d (ok=%v), want %d", label, got, gotOk, *want)
	}
}

func TestDifferentialAgainstRustHTTP150(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "rust_http_1_5_0_fixtures.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fx fixtureFile
	if err := json.Unmarshal(data, &fx); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}

	total := len(fx.Methods) + len(fx.StatusU16) + len(fx.StatusStr) +
		len(fx.HeaderNames) + len(fx.HeaderValues) + len(fx.Schemes) +
		len(fx.Authorities) + len(fx.PathAndQuery) + len(fx.URIs)
	if total < 200 {
		t.Fatalf("fixture has only %d inputs, want >= 200", total)
	}

	for i, tc := range fx.Methods {
		raw, err := decodeRLE(tc.Bytes)
		if err != nil {
			t.Fatalf("method[%d] decode: %v", i, err)
		}
		got, err := ParseMethodBytes(raw)
		if tc.Ok {
			if err != nil || got.String() != tc.Str || got.IsSafe() != tc.Safe || got.IsIdempotent() != tc.Idempotent {
				t.Fatalf("method[%d] (%q): got=%q safe=%v idem=%v err=%v; want=%q safe=%v idem=%v",
					i, raw, got.String(), got.IsSafe(), got.IsIdempotent(), err, tc.Str, tc.Safe, tc.Idempotent)
			}
		} else if err == nil || err.Error() != tc.Err {
			t.Fatalf("method[%d] (%q): got err=%v, want %q", i, raw, err, tc.Err)
		}
	}

	for i, tc := range fx.StatusU16 {
		got, err := StatusCodeFromUint16(tc.Code)
		if tc.Ok {
			reason, reasonOk := got.CanonicalReason()
			if err != nil || got.CodeString() != tc.Str || got.String() != tc.Display ||
				got.IsInformational() != tc.Info || got.IsSuccess() != tc.Success ||
				got.IsRedirection() != tc.Redir || got.IsClientError() != tc.ClientErr ||
				got.IsServerError() != tc.ServerErr {
				t.Fatalf("status_u16[%d] (%d): mismatch got=%s err=%v", i, tc.Code, got.String(), err)
			}
			checkOptStr(t, "status_u16.reason", reason, reasonOk, tc.Reason)
		} else if err == nil || err.Error() != tc.Err {
			t.Fatalf("status_u16[%d] (%d): got err=%v, want %q", i, tc.Code, err, tc.Err)
		}
	}

	for i, tc := range fx.StatusStr {
		got, err := ParseStatusCode(tc.Input)
		if tc.Ok {
			if err != nil || got.Uint16() != tc.Code {
				t.Fatalf("status_str[%d] (%q): got=%d err=%v, want=%d", i, tc.Input, got.Uint16(), err, tc.Code)
			}
		} else if err == nil || err.Error() != tc.Err {
			t.Fatalf("status_str[%d] (%q): got err=%v, want %q", i, tc.Input, err, tc.Err)
		}
	}

	for i, tc := range fx.HeaderNames {
		raw, err := decodeRLE(tc.Bytes)
		if err != nil {
			t.Fatalf("header_name[%d] decode: %v", i, err)
		}
		got, err := ParseHeaderNameBytes(raw)
		if tc.Ok {
			if err != nil || got.String() != tc.Str {
				t.Fatalf("header_name[%d]: got=%q err=%v, want=%q", i, got.String(), err, tc.Str)
			}
		} else if err == nil || err.Error() != tc.Err {
			t.Fatalf("header_name[%d]: got err=%v, want %q", i, err, tc.Err)
		}
	}

	for i, tc := range fx.HeaderValues {
		raw, err := decodeRLE(tc.Bytes)
		if err != nil {
			t.Fatalf("header_value[%d] decode: %v", i, err)
		}
		got, err := ParseHeaderValueBytes(raw)
		if tc.Ok {
			if err != nil {
				t.Fatalf("header_value[%d]: unexpected err=%v", i, err)
			}
			s, serr := got.ToStr()
			if tc.ToStrOk {
				if serr != nil || s != tc.Str {
					t.Fatalf("header_value[%d] ToStr: got=%q err=%v, want=%q", i, s, serr, tc.Str)
				}
			} else if serr == nil || serr.Error() != tc.ToStrErr {
				t.Fatalf("header_value[%d] ToStr: got err=%v, want %q", i, serr, tc.ToStrErr)
			}
		} else if err == nil || err.Error() != tc.Err {
			t.Fatalf("header_value[%d]: got err=%v, want %q", i, err, tc.Err)
		}
	}

	for i, tc := range fx.Schemes {
		raw, err := decodeRLE(tc.Bytes)
		if err != nil {
			t.Fatalf("scheme[%d] decode: %v", i, err)
		}
		got, err := ParseSchemeBytes(raw)
		if tc.Ok {
			if err != nil || got.String() != tc.Str {
				t.Fatalf("scheme[%d] (%q): got=%q err=%v, want=%q", i, raw, got.String(), err, tc.Str)
			}
		} else if err == nil || err.Error() != tc.Err {
			t.Fatalf("scheme[%d] (%q): got err=%v, want %q", i, raw, err, tc.Err)
		}
	}

	for i, tc := range fx.Authorities {
		raw, err := decodeRLE(tc.Bytes)
		if err != nil {
			t.Fatalf("authority[%d] decode: %v", i, err)
		}
		got, err := ParseAuthorityBytes(raw)
		if tc.Ok {
			if err != nil || got.String() != tc.Str || got.Host() != tc.Host {
				t.Fatalf("authority[%d] (%q): got str=%q host=%q err=%v", i, raw, got.String(), got.Host(), err)
			}
			p, pok := got.PortUint16()
			checkOptU16(t, "authority.port", p, pok, tc.Port)
		} else if err == nil || err.Error() != tc.Err {
			t.Fatalf("authority[%d] (%q): got err=%v, want %q", i, raw, err, tc.Err)
		}
	}

	for i, tc := range fx.PathAndQuery {
		raw, err := decodeRLE(tc.Bytes)
		if err != nil {
			t.Fatalf("pq[%d] decode: %v", i, err)
		}
		got, err := ParsePathAndQueryBytes(raw)
		if tc.Ok {
			if err != nil || got.Path() != tc.Path || got.AsStr() != tc.AsStr || got.String() != tc.Display {
				t.Fatalf("pq[%d]: got path=%q as_str=%q display=%q err=%v", i, got.Path(), got.AsStr(), got.String(), err)
			}
			q, qok := got.Query()
			checkOptStr(t, "pq.query", q, qok, tc.Query)
		} else if err == nil || err.Error() != tc.Err {
			t.Fatalf("pq[%d]: got err=%v, want %q", i, err, tc.Err)
		}
	}

	for i, tc := range fx.URIs {
		raw, err := decodeRLE(tc.Bytes)
		if err != nil {
			t.Fatalf("uri[%d] decode: %v", i, err)
		}
		got, err := ParseURIBytes(raw)
		if tc.Ok {
			if err != nil {
				t.Fatalf("uri[%d] (%q): unexpected err=%v", i, previewBytes(raw), err)
			}
			sc, scok := got.SchemeStr()
			checkOptStr(t, "uri.scheme", sc, scok, tc.Scheme)
			a, aok := got.Authority()
			checkOptStr(t, "uri.authority", a.String(), aok, tc.Authority)
			h, hok := got.Host()
			checkOptStr(t, "uri.host", h, hok, tc.Host)
			p, pok := got.PortUint16()
			checkOptU16(t, "uri.port", p, pok, tc.Port)
			if got.Path() != tc.Path {
				t.Fatalf("uri[%d] (%q) path: got=%q want=%q", i, previewBytes(raw), got.Path(), tc.Path)
			}
			q, qok := got.Query()
			checkOptStr(t, "uri.query", q, qok, tc.Query)
			pq, pqok := got.PathAndQuery()
			checkOptStr(t, "uri.path_and_query", pq.String(), pqok, tc.PathAndQuery)
			if got.String() != tc.Display {
				t.Fatalf("uri[%d] (%q) display: got=%q want=%q", i, previewBytes(raw), got.String(), tc.Display)
			}
		} else if err == nil || err.Error() != tc.Err {
			t.Fatalf("uri[%d] (%q): got err=%v, want %q", i, previewBytes(raw), err, tc.Err)
		}
	}

	checkEntries := func(label string, m *HeaderMap, want [][2]string) {
		t.Helper()
		entries := m.Iter()
		got := make([][2]string, len(entries))
		for i, e := range entries {
			s, err := e.Value.ToStr()
			if err != nil {
				t.Fatalf("%s: entry[%d].ToStr err = %v", label, i, err)
			}
			got[i] = [2]string{e.Name.String(), s}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: order mismatch\ngot:  %v\nwant: %v", label, got, want)
		}
	}

	hm := NewHeaderMap()
	hm.Insert(MustParseHeaderName("z"), MustHeaderValue("1"))
	hm.Insert(MustParseHeaderName("b"), MustHeaderValue("2"))
	hm.Insert(MustParseHeaderName("aa"), MustHeaderValue("3"))
	hm.Append(MustParseHeaderName("z"), MustHeaderValue("4"))
	checkEntries("after_append", hm, fx.HeaderMapOrder.AfterAppend)
	checkEntries("after_append_clone", hm.Clone(), fx.HeaderMapOrder.AfterAppend)

	if prev, ok := hm.SetFirstStr("Z", MustHeaderValue("1-replaced")); !ok || !prev.Equal(MustHeaderValue("1")) {
		t.Fatalf("SetFirstStr(Z) = %q, %v; want '1', true", prev.Bytes(), ok)
	}
	checkEntries("after_set_first", hm, fx.HeaderMapOrder.AfterSetFirst)

	hm.Insert(MustParseHeaderName("m"), MustHeaderValue("5"))
	hm.RemoveStr("b")
	checkEntries("after_remove_middle", hm, fx.HeaderMapOrder.AfterRemoveMiddle)
	checkEntries("after_remove_middle_clone", hm.Clone(), fx.HeaderMapOrder.AfterRemoveMiddle)

	hm.RemoveStr("z")
	checkEntries("after_remove_first", hm, fx.HeaderMapOrder.AfterRemoveFirst)
	if v, ok := hm.GetStr("aa"); !ok || !v.Equal(MustHeaderValue("3")) {
		t.Fatalf("after swap-remove of z, GetStr(aa) = %q, %v; want '3', true", v.Bytes(), ok)
	}

	hm.RemoveStr("m")
	if _, ok := hm.GetStr("m"); ok {
		t.Fatal("after removing last bucket m, GetStr(m) must return false")
	}
	if hm.Len() != 1 || hm.KeysLen() != 1 {
		t.Fatalf("after removing last bucket m, Len=%d KeysLen=%d, want 1, 1", hm.Len(), hm.KeysLen())
	}
	checkEntries("after_remove_last", hm, fx.HeaderMapOrder.AfterRemoveLast)

	req := NewRequest(struct{}{})
	res := NewResponse(struct{}{})
	if req.Method.String() != fx.Defaults.ReqMethod ||
		req.URI.String() != fx.Defaults.ReqURI ||
		req.Version.String() != fx.Defaults.ReqVersion ||
		res.Status.Uint16() != fx.Defaults.ResStatus ||
		res.Version.String() != fx.Defaults.ResVersion {
		t.Fatalf("defaults mismatch: req=%s %s %s res=%d %s vs %+v",
			req.Method, req.URI, req.Version, res.Status.Uint16(), res.Version, fx.Defaults)
	}
}

func previewBytes(b []byte) string {
	if len(b) > 80 {
		return string(b[:80]) + "..."
	}
	return string(b)
}
