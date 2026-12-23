package buildmode

import (
	"os"
	"os/exec"
	"testing"
)

// The linker ignores -X for a name that does not exist, so a renamed variable
// or a moved package would turn the mark off without an error.
func TestLinkerFlagMarksTheProgram(t *testing.T) {
	for _, tc := range []struct {
		flags, want string
	}{
		{"", "false true http://localhost:5173"},
		{"-s -w " + LinkerFlag, "true false "},
	} {
		cmd := exec.Command("go", "run", "-ldflags", tc.flags, "./testdata/print")
		cmd.Env = append(os.Environ(), "GOURI_DEV=1", "GOURI_DEV_URL=http://localhost:5173")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if string(out) != tc.want {
			t.Errorf("ldflags %q: got %q, want %q", tc.flags, out, tc.want)
		}
	}
}
