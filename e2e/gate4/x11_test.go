//go:build gate4

package gate4

import (
	"os/exec"
	"regexp"
	"testing"
)

// x11WindowByTitle returns the id of the client X window titled title (the
// window the toolkit created, not the window manager's frame).
func x11WindowByTitle(t *testing.T, title string) string {
	t.Helper()
	for _, tool := range []string{"xwininfo", "xprop"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("%s (x11-utils) is required to read X window properties: %v", tool, err)
		}
	}
	tree, err := exec.Command("xwininfo", "-root", "-tree").Output()
	if err != nil {
		t.Fatalf("xwininfo -root -tree: %v", err)
	}
	m := regexp.MustCompile(`(0x[0-9a-f]+) "` + regexp.QuoteMeta(title) + `"`).FindSubmatch(tree)
	if m == nil {
		t.Fatalf("no X window titled %q in:\n%s", title, tree)
	}
	return string(m[1])
}

// x11Prop returns xprop's output for one property of window id.
func x11Prop(t *testing.T, id, prop string, format ...string) string {
	t.Helper()
	args := []string{"-id", id}
	if len(format) > 0 {
		args = append(args, "-f", prop)
		args = append(args, format...)
	}
	out, err := exec.Command("xprop", append(args, prop)...).Output()
	if err != nil {
		t.Fatalf("xprop %s of %s: %v", prop, id, err)
	}
	return string(out)
}
