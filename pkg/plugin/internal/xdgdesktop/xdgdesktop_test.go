//go:build linux

package xdgdesktop

import (
	"strings"
	"testing"
)

// parseExecArg reverses QuoteExecArg following the spec's reading order:
// string unescape, field-code `%%`, then quote removal.
func parseExecArg(t *testing.T, s string) string {
	t.Helper()
	var u strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				u.WriteByte('\n')
			case 't':
				u.WriteByte('\t')
			case 'r':
				u.WriteByte('\r')
			case 's':
				u.WriteByte(' ')
			default:
				u.WriteByte(s[i])
			}
			continue
		}
		if c == '%' {
			if i+1 >= len(s) || s[i+1] != '%' {
				t.Fatalf("unescaped field code in %q", s)
			}
			i++
		}
		u.WriteByte(c)
	}
	v := u.String()
	if !strings.HasPrefix(v, `"`) {
		if strings.ContainsAny(v, reserved) {
			t.Fatalf("unquoted argument holds a reserved character: %q", v)
		}
		return v
	}
	if len(v) < 2 || !strings.HasSuffix(v, `"`) {
		t.Fatalf("bad quoting: %q", v)
	}
	var out strings.Builder
	inner := v[1 : len(v)-1]
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' {
			i++
			if i >= len(inner) || !strings.ContainsRune("\"`$\\", rune(inner[i])) {
				t.Fatalf("invalid escape in %q", v)
			}
		} else if strings.ContainsRune("\"`$", rune(inner[i])) {
			t.Fatalf("unescaped %q in %q", inner[i], v)
		}
		out.WriteByte(inner[i])
	}
	return out.String()
}

func TestQuoteExecArgRoundTrip(t *testing.T) {
	for _, in := range []string{
		"", "/usr/bin/app", "/opt/my app/bin", `a$b`, `q"x`, "back`tick", `c:\dir`,
		"100%", "%u", "semi;colon", "tab\there", "new\nline", "mix $\"\\` %",
	} {
		got := parseExecArg(t, QuoteExecArg(in))
		if got != in {
			t.Errorf("QuoteExecArg(%q) = %q parses back to %q", in, QuoteExecArg(in), got)
		}
	}
}

func TestLaunchPathPrefersAppImage(t *testing.T) {
	t.Setenv("APPIMAGE", "")
	if got := LaunchPath("/tmp/.mount_x/usr/bin/app"); got != "/tmp/.mount_x/usr/bin/app" {
		t.Fatalf("without APPIMAGE: %q", got)
	}
	t.Setenv("APPIMAGE", "/home/u/Apps/App.AppImage")
	if got := LaunchPath("/tmp/.mount_x/usr/bin/app"); got != "/home/u/Apps/App.AppImage" {
		t.Fatalf("with APPIMAGE: %q", got)
	}
	t.Setenv("APPIMAGE", "relative.AppImage")
	if got := LaunchPath("/x/app"); got != "/x/app" {
		t.Fatalf("relative APPIMAGE must be ignored: %q", got)
	}
}
