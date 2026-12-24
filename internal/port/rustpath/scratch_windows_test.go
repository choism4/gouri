package rustpath

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

func TestScratchWindows(t *testing.T) {
	c := exec.Command("go", "test", "-count=20", "-v", "-run", "TestRestoreState|TestFSWatchOpensNoFilesOnAShare", "./internal/port/tauripluginwindowstate", "./pkg/plugin")
	c.Dir, c.Env = "../../..", append(os.Environ(), "GOURI_GUI_TESTS=1")
	out, err := c.CombinedOutput()
	fmt.Printf("== %v\n%s\n", err, out)
	if err != nil {
		t.Error(err)
	}
}
