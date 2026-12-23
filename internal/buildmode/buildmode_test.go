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

func TestDevURL(t *testing.T) {
	const configured, env = "http://localhost:1420", "http://localhost:5173"
	for _, tc := range []struct {
		name                       string
		production, devMode, smoke bool
		dev, devURL, want          string
	}{
		{name: "no signal"},
		{name: "DevMode", devMode: true, want: configured},
		{name: "GOURI_DEV", dev: "1", want: configured},
		{name: "GOURI_DEV=0", dev: "0"},
		{name: "GOURI_DEV_URL", devURL: env, want: env},
		{name: "GOURI_DEV_URL before devUrl", dev: "1", devMode: true, devURL: env, want: env},
		{name: "smoke test", smoke: true, dev: "1", devMode: true},
		{name: "production", production: true, dev: "1", devMode: true, devURL: env},
	} {
		t.Setenv("GOURI_DEV", tc.dev)
		t.Setenv("GOURI_DEV_URL", tc.devURL)
		restore := SetProductionForTest(tc.production)
		if got := DevURL(tc.devMode, tc.smoke, configured); got != tc.want {
			t.Errorf("%s: DevURL = %q, want %q", tc.name, got, tc.want)
		}
		if got := len(Ignored(tc.devMode)); (got == 3) != tc.production || (got == 0) == tc.production {
			t.Errorf("%s: %d ignored settings reported", tc.name, got)
		}
		restore()
	}
}
