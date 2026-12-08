package deep_link

import (
	"strings"
	"testing"
)

// Exec= follows the Desktop Entry spec: reserved characters force quoting,
// `"`, "`", `$` and `\` are backslash-escaped inside quotes, the value is then
// string-escaped (`\` doubled), and a literal `%` is written `%%`.
func TestDesktopHandlerExecQuoting(t *testing.T) {
	cases := []struct{ path, want string }{
		{"/opt/app/bin", `Exec=/opt/app/bin %u`},
		{"/opt/my app/bin", `Exec="/opt/my app/bin" %u`},
		{`/opt/a$b/bin`, `Exec="/opt/a\\$b/bin" %u`},
		{`/opt/q"x/bin`, `Exec="/opt/q\\"x/bin" %u`},
		{`/opt/100%/bin`, `Exec=/opt/100%%/bin %u`},
		{`/opt/semi;colon/bin`, `Exec="/opt/semi;colon/bin" %u`},
	}
	for _, c := range cases {
		got := RenderLinuxDesktopHandler("myapp", RegistrationConfig{Identifier: "x", ExecutablePath: c.path})
		if !strings.Contains(got, c.want+"\n") {
			t.Errorf("path %q: want line %q in\n%s", c.path, c.want, got)
		}
	}
}
