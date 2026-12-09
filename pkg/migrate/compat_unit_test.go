package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestTauriCompatUnitTests runs the compat modules' own unit tests
// (js/@gouri-apps/tauri-compat/tests/*.test.mjs) with node, so they run with
// go test and in CI rather than only through npm test.
func TestTauriCompatUnitTests(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("node is required for the tauri-compat unit tests in CI: %v", err)
		}
		t.Skipf("node not found on PATH: %v", err)
	}
	dir, err := filepath.Abs(filepath.Join("..", "..", "js", "@gouri-apps", "tauri-compat"))
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "tests", "*.test.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no tests/*.test.mjs under %s", dir)
	}
	cmd := exec.Command(node, append([]string{"--test", "--test-reporter=spec"}, files...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("tauri-compat unit tests failed: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}
