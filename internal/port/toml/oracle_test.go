// Copyright (c) Individual contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package toml

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type oracleRec struct {
	File       string          `json:"file"`
	Ok         bool            `json:"ok"`
	Value      json.RawMessage `json:"value"`
	Serialized string          `json:"serialized"`
	Msg        string          `json:"msg"`
	Span       []int           `json:"span"`
	Display    string          `json:"display"`
}

func marshalNoEscape(v string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

func writeOrderedTaggedJSON(b *strings.Builder, v Value) {
	switch x := v.(type) {
	case StringValue:
		b.WriteString(`{"type":"string","value":`)
		b.WriteString(marshalNoEscape(string(x)))
		b.WriteByte('}')
	case IntegerValue:
		b.WriteString(`{"type":"integer","value":"`)
		b.WriteString(strconv.FormatInt(int64(x), 10))
		b.WriteString(`"}`)
	case FloatValue:
		f := float64(x)
		var s string
		switch {
		case math.IsNaN(f):
			s = "nan"
		case math.IsInf(f, 1):
			s = "inf"
		case math.IsInf(f, -1):
			s = "-inf"
		case f == 0 && math.Signbit(f):
			s = "-0"
		default:
			s = strconv.FormatFloat(f, 'f', -1, 64)
		}
		b.WriteString(`{"type":"float","value":"`)
		b.WriteString(s)
		b.WriteString(`"}`)
	case BooleanValue:
		b.WriteString(`{"type":"bool","value":"`)
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
		b.WriteString(`"}`)
	case DatetimeValue:
		dt := Datetime(x)
		b.WriteString(`{"type":"`)
		b.WriteString(dt.Kind())
		b.WriteString(`","value":"`)
		b.WriteString(dt.String())
		b.WriteString(`"}`)
	case *ArrayValue:
		b.WriteByte('[')
		for i, it := range x.Items {
			if i > 0 {
				b.WriteByte(',')
			}
			writeOrderedTaggedJSON(b, it)
		}
		b.WriteByte(']')
	case *Table:
		b.WriteByte('{')
		for i, e := range x.Entries() {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(marshalNoEscape(e.Key))
			b.WriteByte(':')
			writeOrderedTaggedJSON(b, e.Value)
		}
		b.WriteByte('}')
	}
}

func TestOracleSuiteIfSet(t *testing.T) {
	oraclePath := os.Getenv("TOML_ORACLE_JSONL")
	suiteDir := os.Getenv("TOML_TEST_DIR")
	if oraclePath == "" || suiteDir == "" {
		t.Skip("TOML_ORACLE_JSONL / TOML_TEST_DIR not set; committed fixture tests run normally")
	}
	f, err := os.Open(oraclePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 8<<20)
	total, match, mismatch, serExact, serDiff, lineMatch, lineTot := 0, 0, 0, 0, 0, 0, 0
	for sc.Scan() {
		var r oracleRec
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		total++
		data, err := os.ReadFile(filepath.Join(suiteDir, r.File))
		if err != nil {
			t.Fatal(err)
		}
		tbl, gerr := Parse(string(data))
		gok := gerr == nil
		if gok != r.Ok {
			mismatch++
			t.Errorf("OK MISMATCH %s: rust=%v (%s) go=%v (%v)", r.File, r.Ok, r.Msg, gok, gerr)
			continue
		}
		if r.Ok {
			var gb strings.Builder
			writeOrderedTaggedJSON(&gb, tbl)
			gt := gb.String()
			rt := string(r.Value)
			if gt != rt {
				mismatch++
				t.Errorf("VAL/ORDER MISMATCH %s:\n  go:   %s\n  rust: %s", r.File, gt, rt)
				continue
			}
			ser, serr := MarshalTable(tbl)
			if serr != nil {
				mismatch++
				t.Errorf("SER ERR %s: %v", r.File, serr)
				continue
			}
			if ser == r.Serialized {
				serExact++
			} else {
				serDiff++
				if serDiff <= 15 {
					t.Logf("SER DIFF %s:\n  go:   %q\n  rust: %q", r.File, ser, r.Serialized)
				}
			}
			tbl2, perr := Parse(ser)
			if perr != nil {
				mismatch++
				t.Errorf("ROUNDTRIP PARSE ERR %s: %v\n  ser: %q", r.File, perr, ser)
				continue
			}
			var gb2 strings.Builder
			writeOrderedTaggedJSON(&gb2, tbl2)
			var u1, u2 any
			_ = json.Unmarshal([]byte(gb2.String()), &u1)
			_ = json.Unmarshal([]byte(rt), &u2)
			b1, _ := json.Marshal(u1)
			b2, _ := json.Marshal(u2)
			if string(b1) != string(b2) {
				mismatch++
				t.Errorf("ROUNDTRIP VAL MISMATCH %s:\n  go2:  %s\n  rust: %s\n  ser: %q", r.File, gb2.String(), rt, ser)
				continue
			}
		} else if len(r.Span) == 2 {
			lineTot++
			if te, ok := gerr.(*Error); ok {
				gl, _ := te.LineCol()
				rl, _ := translatePosition(data, r.Span[0])
				if gl == rl+1 {
					lineMatch++
				} else {
					t.Logf("ERR LINE DIFF %s: go=%d rust=%d (%s | %s)", r.File, gl, rl+1, te.Message, r.Msg)
				}
			}
		}
		match++
	}
	t.Log(fmt.Sprintf("TOTAL=%d MATCH=%d MISMATCH=%d SER_EXACT=%d SER_DIFF=%d ERR_LINE_MATCH=%d/%d", total, match, mismatch, serExact, serDiff, lineMatch, lineTot))
}
