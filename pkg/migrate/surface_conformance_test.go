package migrate

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestTauriAPISurfaceConformance runs the d.ts-derived runtime surface check
// (js/@gouri-apps/tauri-compat/conformance/surface.test.mjs) against the
// compat modules that TauriCompatAliases maps each upstream module to. It
// fails on any upstream export that is missing or has a different kind,
// unless conformance/unsupported/<slug>.json names it with a reason.
func TestTauriAPISurfaceConformance(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("node is required for the API surface conformance test in CI: %v", err)
		}
		t.Skipf("node not found on PATH: %v", err)
	}
	aliases := make(map[string]string)
	for _, a := range TauriCompatAliases() {
		aliases[a.Module] = a.JSFile
	}
	encoded, err := json.Marshal(aliases)
	if err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "js", "@gouri-apps", "tauri-compat", "conformance", "surface.test.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--test", "--test-reporter=spec", script)
	cmd.Env = append(os.Environ(), "GOURI_COMPAT_ALIASES="+string(encoded))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("API surface conformance failed: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}
