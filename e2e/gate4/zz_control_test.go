//go:build gate4 && darwin

package gate4

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

func TestXXTauri(t *testing.T) {
	in, bad, again := requireInput(t), 0, 0
	for i := range 20 {
		cmd := exec.Command(os.Getenv("TRAYCONTROL"))
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		var lines []string
		go func() {
			for sc := bufio.NewScanner(out); sc.Scan(); {
				mu.Lock()
				lines = append(lines, sc.Text())
				mu.Unlock()
			}
		}()
		time.Sleep(3 * time.Second)
		var x, y, w, h float64
		mu.Lock()
		for _, l := range lines {
			if strings.HasPrefix(l, "RECT") {
				fmt.Sscanf(l, "RECT %g %g %g %g", &x, &y, &w, &h)
			}
		}
		mu.Unlock()
		click := func() bool {
			mu.Lock()
			n := len(lines)
			mu.Unlock()
			if err := in.Click(osinput.Left, x+w/2, y+h/2, 1); err != nil {
				t.Fatal(err)
			}
			for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
				mu.Lock()
				s := strings.Join(lines[n:], "\n")
				mu.Unlock()
				if strings.Contains(s, "Click {") {
					return true
				}
			}
			return false
		}
		if !click() {
			bad++
			ok := click()
			if ok {
				again++
			}
			mu.Lock()
			t.Logf("XX run %d lost the click at %v,%v %vx%v, the second arrived: %v\n%s", i, x, y, w, h, ok, strings.Join(lines, "\n"))
			mu.Unlock()
		}
		_ = in.Press(osinput.KeyEscape, 0)
		time.Sleep(300 * time.Millisecond)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		time.Sleep(300 * time.Millisecond)
	}
	t.Logf("XX Tauri: %d of 20 lost, %d arrived the second time", bad, again)
}
