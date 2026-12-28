// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauripluginshell

import (
	"encoding/json"
	"testing"
)

func TestShellCommandVersions(t *testing.T) {
	p := Init()
	if p.InitializationScriptForVersion("2.3.5") != earlyInitIIFE || p.InitializationScriptForVersion("2.3.6") != initIIFE || p.InitializationScriptForVersion("") != initIIFE {
		t.Fatal("unexpected shell link listener")
	}
	var s Shell
	for _, x := range []struct {
		v                  string
		syncOpen, before25 bool
	}{
		{"2.0.1", true, true}, {"2.0.2", false, true}, {"2.4.1", false, true}, {"2.5.0", false, false}, {"2.0.0", true, true}, {"", false, false},
	} {
		s.setVersion(x.v)
		if s.syncOpen != x.syncOpen || s.before25 != x.before25 {
			t.Errorf("shell %q: syncOpen=%t before25=%t", x.v, s.syncOpen, s.before25)
		}
	}
}

func TestCommandOptionFields(t *testing.T) {
	for _, tc := range []struct{ data, want, old string }{
		{`null`, "invalid type: null, expected struct CommandOptions", ""},
		{`{"env":{"X":null}}`, "invalid type: null, expected a string", ""},
		{`{"sidecar":null}`, "invalid type: null, expected a boolean", ""},
		{`{"cwd":14}`, "invalid type: integer `14`, expected path string", ""},
		{`{"env":[]}`, "invalid type: sequence, expected a map", ""},
		{`{"encoding":false}`, "invalid type: boolean `false`, expected a string", ""},
		{`[false,null]`, "invalid length 3, expected struct CommandOptions with 5 elements", "invalid length 3, expected struct CommandOptions with 4 elements"},
		{`[false,null,null,"raw",false]`, "", "invalid length 5, expected fewer elements in array"},
	} {
		for _, legacy := range []bool{true, false} {
			var opts CommandOptions
			var dst any = &opts
			want := tc.want
			if legacy {
				dst = (*optionsBefore25)(&opts)
				if tc.old != "" {
					want = tc.old
				}
			}
			err := json.Unmarshal([]byte(tc.data), dst)
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != want {
				t.Errorf("legacy=%t %s: %q, want %q", legacy, tc.data, got, want)
			}
		}
	}
	for _, v := range []string{`{"processGroup":"yes"}`, `{"processGroup":null}`} {
		var opts CommandOptions
		if err := json.Unmarshal([]byte(v), (*optionsBefore25)(&opts)); err != nil || opts.ProcessGroup {
			t.Errorf("legacy option %v: %+v, %v", v, opts, err)
		}
		if err := json.Unmarshal([]byte(v), &opts); err == nil {
			t.Errorf("accepted %s", v)
		}
	}
	for _, v := range []string{`{"cwd":null,"env":null,"encoding":"raw","processGroup":true}`, `[false,null,null,"raw",true]`} {
		var opts CommandOptions
		if err := json.Unmarshal([]byte(v), &opts); err != nil || !opts.ProcessGroup || !opts.hasEnv || !opts.envIsNull || opts.Encoding == nil || *opts.Encoding != "raw" {
			t.Errorf("%s: %+v, %v", v, opts, err)
		}
	}
}

func TestUntaggedShellArguments(t *testing.T) {
	for _, tc := range []struct {
		v    string
		dst  any
		name string
	}{
		{`32`, &ExecuteArgs{}, "ExecuteArgs"}, {`["ok",null]`, &ExecuteArgs{}, "ExecuteArgs"}, {`null`, &Buffer{}, "Buffer"}, {`[null]`, &Buffer{}, "Buffer"}, {`[256]`, &Buffer{}, "Buffer"},
	} {
		if err := json.Unmarshal([]byte(tc.v), tc.dst); err == nil || err.Error() != "data did not match any variant of untagged enum "+tc.name {
			t.Errorf("%s -> %s: %v", tc.v, tc.name, err)
		}
	}
	var raw Buffer
	if err := json.Unmarshal([]byte("[0,255]"), &raw); err != nil || !raw.IsRaw || string(raw.Raw) != "\000\377" {
		t.Errorf("Buffer: %+v %v", raw, err)
	}
	var args ExecuteArgs
	if err := json.Unmarshal([]byte("null"), &args); err != nil || args.Kind != ArgsNone {
		t.Errorf("ExecuteArgs: %+v %v", args, err)
	}
}

func TestShellOutputEncoding(t *testing.T) {
	for _, tc := range []struct{ raw, want, problem string }{
		{"\xef\xbb\xbfhello", "hello", ""},
		{"a\xe2\x82!", "a�!", "invalid utf-8 sequence of 2 bytes from index 1"},
		{"\xff\xfe", "��", "invalid utf-8 sequence of 1 bytes from index 0"},
		{"\xf0\x90\x80", "�", "incomplete utf-8 byte sequence from index 0"},
	} {
		data := []byte(tc.raw)
		got, err := decodeEventBuffer(data, encodingWrapper{decode: decodeUTF8})
		if err != nil || got.IsRaw || got.Text != tc.want {
			t.Errorf("labeled %x -> %+v, %v", data, got, err)
		}
		got, err = decodeEventBuffer(data, encodingWrapper{})
		if tc.problem == "" {
			if err != nil || got.Text != tc.raw {
				t.Errorf("strict %x: %+v %v", data, got, err)
			}
		} else if err == nil || err.Error() != tc.problem {
			t.Errorf("strict %x: %v", data, err)
		}
		got, err = decodeEventBuffer(data, encodingWrapper{raw: true})
		if err != nil || !got.IsRaw || string(got.Raw) != tc.raw {
			t.Errorf("raw %x: %+v %v", data, got, err)
		}
	}
}
