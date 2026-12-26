// SPDX-License-Identifier: MIT OR Apache-2.0

package cookiestore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/url"
)

func parse(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// The answers in testdata are those of cookie 0.18.4 and cookie_store 0.22.0.
func TestLikeTheCrates(t *testing.T) {
	var cases struct {
		Cookies [][2]string
		Stores  []struct {
			Set   [][2]string
			Get   map[string][2]string
			Saved []any
		}
	}
	data, err := os.ReadFile(filepath.Join("testdata", "recorded.json"))
	if err == nil {
		err = json.Unmarshal(data, &cases)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases.Cookies {
		got, err := Parse(c[0])
		text := got.String()
		if err != nil {
			text = "error " + err.Error()
		}
		if text != c[1] {
			t.Errorf("%q: %q, want %q", c[0], text, c[1])
		}
	}
	for i, c := range cases.Stores {
		s := &Store{}
		for _, set := range c.Set {
			_ = s.Set(set[1], parse(t, set[0]))
		}
		data, err := s.Save()
		if err != nil {
			t.Fatal(err)
		}
		if got, want := sorted(t, data), sorted(t, marshal(t, c.Saved)); !slices.Equal(got, want) {
			t.Errorf("%d: %q\nsaves %v\nwant %v", i, c.Set, got, want)
		}
		loaded, err := Load(data)
		if err != nil {
			t.Fatal(err)
		}
		for address, want := range c.Get {
			u := parse(t, address)
			for j, s := range []*Store{s, loaded} {
				cookies := strings.Split(s.Header(u), "; ")
				slices.Sort(cookies)
				if got := strings.Join(cookies, "; "); got != want[j] {
					t.Errorf("%d: %q\n%s gets %q, want %q", i, c.Set, address, got, want[j])
				}
			}
		}
	}
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func sorted(t *testing.T, data []byte) []string {
	t.Helper()
	var list []any
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, v := range list {
		out = append(out, string(marshal(t, v)))
	}
	slices.Sort(out)
	return out
}
