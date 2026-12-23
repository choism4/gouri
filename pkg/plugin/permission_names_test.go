package plugin

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/ipc"
)

// Every command of the bundled plugins can be named in a deny permission; a
// name the policy does not know stops the start.
func TestPluginCommandsHaveKnownNames(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`"plugin:([a-z-]+)\|([A-Za-z_]+)"`)
	seen := map[string]bool{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		src, err := os.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range pattern.FindAllStringSubmatch(string(src), -1) {
			seen[m[1]+":deny-"+strings.ReplaceAll(m[2], "_", "-")] = true
		}
	}
	if len(seen) < 100 {
		t.Fatalf("found only %d commands", len(seen))
	}
	for id := range seen {
		if _, err := ipc.ParseTauriCapabilitiesFS(fstest.MapFS{"c.json": {Data: []byte(`{"identifier":"c","windows":["main"],"permissions":["` + id + `"]}`)}}, "."); err != nil {
			t.Error(err)
		}
	}
}
