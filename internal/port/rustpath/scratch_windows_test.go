package rustpath

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

func TestScratchToasts(t *testing.T) {
	c := exec.Command("go", "test", "-count=2", "-v", "./internal/port/notifyrust/...", "./internal/port/tauripluginnotification/...")
	c.Dir, c.Env = "../../..", append(os.Environ(), "GOURI_GUI_TESTS=1")
	out, err := c.CombinedOutput()
	fmt.Printf("== %v\n%s\n", err, out)
	if err != nil {
		t.Error(err)
	}
}
