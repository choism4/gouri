package autostart

import (
	"strings"
	"testing"
)

// See the Desktop Entry spec: quoted arguments are string-escaped once more
// (`\` doubled) and a literal `%` must be written `%%`.
func TestXDGDesktopEntryExecEscaping(t *testing.T) {
	got := RenderXDGDesktopEntry(Config{
		Identifier:     "x",
		ExecutablePath: `/opt/a$b/bin`,
		Args:           []string{"--rate=100%", `--msg=say "hi"`, `back\slash`},
	})
	want := `Exec="/opt/a\\$b/bin" --rate=100%% "--msg=say \\"hi\\"" "back\\\\slash"` + "\n"
	if !strings.Contains(got, want) {
		t.Fatalf("want %q in\n%s", want, got)
	}
}
