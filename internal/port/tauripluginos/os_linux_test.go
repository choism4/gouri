//go:build !android

package tauripluginos

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseVersion(t *testing.T) {
	for _, c := range []struct {
		files map[string]string
		want  string
	}{
		{nil, "Unknown"},
		{map[string]string{"os-release": "ID=ubuntu\nVERSION_ID=\"24.04\"\n"}, "24.4.0"},
		{map[string]string{"os-release": "ID=arch\n"}, "Unknown"},
		{map[string]string{"os-release": "ID=unheard-of\nVERSION_ID=9\n"}, "Unknown"},
		{map[string]string{"os-release": "ID=unheard-of\nVERSION_ID=9\n", "redhat-release": "Red Hat Enterprise Linux release 8.10 (Ootpa)"}, "8.10.0"},
		{map[string]string{"alpine-release": "A.B.C\n"}, "A.B.C"},
		{map[string]string{"centos-release": "CentOS Linux release 7.9.2009 (Core)"}, "7.9.2009"},
	} {
		root := t.TempDir()
		_ = os.Mkdir(filepath.Join(root, "etc"), 0o755)
		for name, text := range c.files {
			if err := os.WriteFile(filepath.Join(root, "etc", name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := releaseVersion(root); got != c.want {
			t.Errorf("%v: %q, want %q", c.files, got, c.want)
		}
	}
	for out, want := range map[string]string{
		"Distributor ID:\tUbuntu\nDescription:\tU\nRelease:\t24.04\nCodename:\tnoble\n": "24.4.0 true",
		"Distributor ID:\tArch\nRelease:\trolling\n":                                    "Rolling Release true",
		"Distributor ID:\tDebian\nRelease:\t.\n":                                        "Unknown true",
		"Distributor ID:\tUnheard\nRelease:\t9\n":                                       " false",
		"": " false",
	} {
		v, ok := lsbVersion(out)
		if got := fmt.Sprintf("%s %v", v, ok); got != want {
			t.Errorf("%q: %q, want %q", out, got, want)
		}
	}
}

func TestLocale(t *testing.T) {
	names := []string{"LANGUAGE", "LC_ALL", "LC_MESSAGES", "LANG"}
	for _, c := range []struct {
		values [4]string
		want   string
	}{
		{[4]string{"", "", "", "ko_KR.UTF-8"}, "ko-KR"},
		{[4]string{"de_DE.UTF-8@euro:en_US", "fr_FR", "", ""}, "de-DE"},
		{[4]string{"", "C", "", "en_US"}, "C"},
		{[4]string{"\xff_XX", "C.UTF-8", "", "en_US"}, "C"},
		{[4]string{"en_US.UTF-8:\xff", "fr_FR", "", ""}, "fr-FR"},
		{[4]string{"", "zh_CN\xff", "ja_JP", "en_US"}, "ja-JP"},
		{[4]string{"", "", "", "\xff"}, ""},
		{[4]string{"", "", "fr_FR@dict", "en_US"}, "fr-FR"},
		{[4]string{}, ""},
	} {
		for i, name := range names {
			t.Setenv(name, c.values[i])
		}
		got := ""
		if l := locale(); l != nil {
			got = *l
		}
		if got != c.want {
			t.Errorf("%q: %q, want %q", c.values, got, c.want)
		}
	}
}
