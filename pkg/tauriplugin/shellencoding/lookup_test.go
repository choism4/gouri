// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package shellencoding

import (
	"strings"
	"testing"
)

// Encoding::for_label and decode_with_bom_removal, encoding_rs 0.8.44.
func TestDecodeRecords(t *testing.T) {
	for _, tc := range []struct{ label, bytes, want string }{
		{" UTF8\t", "\xef\xbb\xbfa\xe1\x80b", "a�b"},
		{"utf-16", "\xff\xfeA\x00", "A"},
		{"utf-16le", "\x00\xd8\x00", "�"},
		{"UTF-16BE", "\xfe\xff\xd8\x00\xdc\x00\x00A\xff", "\U00010000A�"},
		{"UTF-16BE", "\xdc\x00\xdc\x00\xd8\x00\x00B", "���B"},
		{"ISO-8859-8-i", "\x80\xe0", "\u0080א"},
		{"windows-1252", "\x80\x81", "€\u0081"},
		{"windows-1252", "\xef\xbb\xbf", "ï»¿"},
		{"ascii", "\x80", "€"},
		{"windows-949", "\xc7\xd1", "한"},
		{"EUC-KR", "\xc7\xd1\xb1\xdb", "한글"},
		{"x-user-defined", "\x80", "\uf780"},
		{"replacement", "", ""},
		{"ISO-2022-KR", "hello", "�"},
		{"gbk", "\x81\x30\x81\x30", "\u0080"},
		{"gb18030", "\x81\x35\xf4\x37", "\ue7c7"},
		{"gb18030", "\x90\x30\x81\x30", "\U00010000"},
		{"gb18030", "\xfe\x39\xfe\x39", "�"},
		{"gb18030", "\x81\x31\xfe", "�"},
		{"gb18030", "\x81\x31!", "�1!"},
		{"gb18030", "\x81\x31\x81!", "�1�!"},
		{"gb18030", "\xa6\xd9", "\ufe10"},
		{"gbk", "\xfe\xfe", "\ue4c5"},
		{"gbk", "\xd6\xd0", "中"},
		{"Big5", "\x81A\xa4\xa4", "�A中"},
		{"Big5", "\x88\x62", "Ê\u0304"},
		{"shift_jis", "\x82\xa0\xf0\x40\x82@", "あ\ue000�@"},
		{"euc-jp", "\xa4\xa2\x8e\x80\x8f\xa1x", "あ��x"},
		{"iso-2022-jp", "\x1b$B\x24\x22\x1b(B!", "あ!"},
		{"iso-2022-jp", "\x1b(J\\~\x1b(I!\x1b(B\x0e", "¥‾｡�"},
		{"iso-2022-jp", "\x1b(B\x1b(BA\x1b.X", "�A�.X"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			fn := Lookup(tc.label)
			if fn == nil {
				t.Fatal("label rejected")
			}
			got, err := fn([]byte(tc.bytes))
			if err != nil || got != tc.want {
				t.Errorf("%x => %q, %v, want %q", tc.bytes, got, err, tc.want)
			}
		})
	}
}

func TestLabels(t *testing.T) {
	for _, name := range strings.Fields("utf-8 ibm866 iso-8859-2 iso-8859-3 iso-8859-4 iso-8859-5 iso-8859-6 iso-8859-7 iso-8859-8 iso-8859-8-i iso-8859-10 iso-8859-13 iso-8859-14 iso-8859-15 iso-8859-16 koi8-r koi8-u macintosh windows-874 windows-1250 windows-1251 windows-1252 windows-1253 windows-1254 windows-1255 windows-1256 windows-1257 windows-1258 x-mac-cyrillic gbk gb18030 big5 euc-jp iso-2022-jp shift_jis euc-kr replacement utf-16be utf-16le x-user-defined") {
		if Lookup(name) == nil {
			t.Errorf("missing encoding %s", name)
		}
	}
	for _, label := range []string{"raw", "RAW", "utf-8\v", "\u00a0utf-8", "utf_8", "x", ""} {
		if Lookup(label) != nil {
			t.Errorf("unexpected label %q", label)
		}
	}
}

func TestGBExtensionRanges(t *testing.T) {
	end := -1
	count := 0
	for _, r := range gbExtensions {
		if r.first <= end || r.last < r.first || r.last >= 126*190 {
			t.Fatalf("invalid GB range after %d: %+v", end, r)
		}
		count += r.last - r.first + 1
		end = r.last
	}
	if count != 2067 {
		t.Errorf("expected 2067 extensions, got %d", count)
	}
}
