package tauripluginos

import (
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// The cases of the tests in os_info, src/version.rs and src/matcher.rs.
func TestVersionText(t *testing.T) {
	for in, want := range map[string]string{
		"": "Unknown", "version": "version", "1": "1.0.0", "1.": "1.0.0", "1.2": "1.2.0", "1.2.": "1.2.0", "1.2.3": "1.2.3", "1.2.3.": "1.2.3",
		"1.2.3.  ": "1.2.3", "   1.2.3.": "1.2.3", "1.2.3.4": "1.2.3.4", "1.2.3.4.5.6.7.8.9": "1.2.3.4.5.6.7.8.9", "24.04": "24.4.0", "A.B.C": "A.B.C",
		"15.7.3": "15.7.3", "1..2": "1..2", ".": ".",
	} {
		if got := versionText(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	for _, c := range [][3]string{{"Release:\t24.04\nCodename:", "Release:", "24.04"}, {"Release: .1", "Release:", ""}, {"Release: 1.", "Release:", ""}, {"nothing", "Release:", ""}, {"Release:", "Release:", ""}} {
		if got, ok := findPrefixedVersion(c[0], c[1]); ok && got != c[2] || !ok && c[2] != "" {
			t.Errorf("%q: %q %v", c[0], got, ok)
		}
	}
	if got, ok := findByKey("NAME=\"x\"\nVERSION_ID=\"8.1\"\n", "VERSION_ID"); got != "8.1" || !ok {
		t.Error(got, ok)
	}
	if got, ok := findByKey("MY_ID=a\n", "ID"); ok {
		t.Error(got)
	}
}

func TestInitScript(t *testing.T) {
	script := initScript()
	if strings.Contains(script, "__TEMPLATE_") {
		t.Fatal(script)
	}
	value := func(name string) (v string) {
		t.Helper()
		m := regexp.MustCompile(`(?m)^    ` + name + `: (".*?"),?$`).FindStringSubmatch(script)
		if m == nil || json.Unmarshal([]byte(m[1]), &v) != nil {
			t.Fatalf("no %s in %s", name, script)
		}
		return v
	}
	want := map[string][5]string{"darwin": {"\n", "macos", "macos", "unix", ""}, "linux": {"\n", "linux", "linux", "unix", ""}, "windows": {"\r\n", "windows", "windows", "windows", "exe"}}[runtime.GOOS]
	if got := [5]string{value("eol"), value("os_type"), value("platform"), value("family"), value("exe_extension")}; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if a := value("arch"); runtime.GOARCH == "arm64" && a != "aarch64" || runtime.GOARCH == "amd64" && a != "x86_64" {
		t.Error(a)
	}
	if v := value("version"); v == "" || v == "Unknown" && runtime.GOOS != "linux" {
		t.Errorf("version %q", v)
	}
}

func TestSystem(t *testing.T) {
	want, err := os.Hostname()
	if err != nil {
		t.Skip(err)
	}
	if got := hostname(); !strings.EqualFold(got, want) && !strings.HasPrefix(strings.ToLower(want), strings.ToLower(got)) {
		t.Errorf("host %q, want %q", got, want)
	}
	if l := locale(); l == nil && runtime.GOOS != "linux" {
		t.Error("no locale")
	} else if l != nil && !regexp.MustCompile(`^[A-Za-z]{1,8}(-[A-Za-z0-9]+)*$`).MatchString(*l) {
		t.Errorf("locale %q", *l)
	}
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("sw_vers", "-productVersion").Output()
		if err == nil && version() != versionText(strings.TrimSpace(string(out))) {
			t.Errorf("version %s, want %s", version(), out)
		}
	}
	if Init().Name != "os" {
		t.Error("name")
	}
}
