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

// tauriOnce starts the original crate, waits for a steady place as createTray does, waits, clicks.
func tauriOnce(t *testing.T, wait time.Duration, tooltip bool) (first, second bool, story string) {
	in := requireInput(t)
	cmd := exec.Command(controlBin)
	cmd.Env = append(os.Environ(), "TOOLTIP=1", "WEB=1")
	if tooltip {
		cmd.Env = append(cmd.Env, "AFTER=200")
	} else {
		cmd.Env = append(cmd.Env, "AFTER=600")
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var lines []string
	start := time.Now()
	go func() {
		for sc := bufio.NewScanner(out); sc.Scan(); {
			mu.Lock()
			lines = append(lines, fmt.Sprintf("%5d ms %s", time.Since(start).Milliseconds(), sc.Text()))
			mu.Unlock()
		}
	}()
	read := func() (r Rect) {
		mu.Lock()
		defer mu.Unlock()
		for _, l := range lines {
			if _, rest, ok := strings.Cut(l, "RECT "); ok {
				fmt.Sscanf(rest, "%g %g %g %g", &r.X, &r.Y, &r.W, &r.H)
			}
		}
		return
	}
	var r, prev Rect
	for range 150 {
		r = read()
		if r.W > 0 && r.H > 0 && r.Y < 100 && r == prev {
			break
		}
		prev = r
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(wait)
	click := func() bool {
		mu.Lock()
		n := len(lines)
		lines = append(lines, fmt.Sprintf("%5d ms -- click at %v,%v", time.Since(start).Milliseconds(), r.X+r.W/2, r.Y+r.H/2))
		mu.Unlock()
		if err := in.Click(osinput.Left, r.X+r.W/2, r.Y+r.H/2, 1); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			mu.Lock()
			s := strings.Join(lines[n:], "\n")
			mu.Unlock()
			if strings.Contains(s, "Click {") {
				return true
			}
		}
		return false
	}
	graph := sampled(t, cmd.Process.Pid, func() { first = click() })
	defer func() { story += "\n" + graph }()
	if !first {
		second = click()
	}
	_ = in.Press(osinput.KeyEscape, 0)
	time.Sleep(300 * time.Millisecond)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	mu.Lock()
	defer mu.Unlock()
	return first, second, strings.Join(lines, "\n")
}

// sampled only runs f here: the profile is not needed for the question of this experiment.
func sampled(_ *testing.T, _ int, f func()) string { f(); return "" }

func gouriOnce(t *testing.T, wait time.Duration, awake bool) (first, second bool, story string) {
	a := Launch(t)
	if awake {
		time.Sleep(2 * time.Second)
	}
	p := createTray(t, a, true)
	time.Sleep(wait)
	told := ""
	click := func() bool {
		since := a.Mark()
		told += fmt.Sprintf("click from %d", time.Now().UnixMilli())
		if err := a.In.Click(osinput.Left, p.X, p.Y, 1); err != nil {
			t.Fatal(err)
		}
		_, ok := a.waitMsg(since, func(m Msg) bool {
			return m.Kind == "native" && m.Event == "tray" && strField(m, "type") == "Click"
		}, 3*time.Second)
		return ok
	}
	graph := sampled(t, a.cmd.Process.Pid, func() { first = click() })
	defer func() { story += "\n" + graph }()
	if !first {
		second = click()
	}
	_ = a.In.Press(osinput.KeyEscape, 0)
	time.Sleep(300 * time.Millisecond)
	return first, second, told + "\n" + a.stderr.String()
}

var controlBin string

// TestXXSDK asks whether the macOS SDK that a program says it was linked with decides about the first click:
// the same Gouri app and the same original crate, each marked with SDK 12 (what Go 1.26 writes) and with SDK 26.
func TestXXSDK(t *testing.T) {
	arms := []struct{ name, bin string }{
		{"gouri-sdk12", os.Getenv("APP12")}, {"gouri-sdk26", os.Getenv("APP26")},
		{"tauri-sdk26", os.Getenv("CONTROL26")}, {"tauri-sdk12", os.Getenv("CONTROL12")},
	}
	const rounds = 50
	lost, again, ran := map[string]int{}, map[string]int{}, map[string]int{}
	for i := range rounds {
		for j := range arms {
			arm := arms[(i+j)%len(arms)] // nobody is always first
			t.Run("", func(t *testing.T) {
				var first, second bool
				var story string
				if strings.HasPrefix(arm.name, "gouri") {
					appBin = arm.bin
					first, second, story = gouriOnce(t, 3*time.Second, false)
				} else {
					controlBin = arm.bin
					first, second, story = tauriOnce(t, 3*time.Second, false)
				}
				ran[arm.name]++
				if first {
					return
				}
				lost[arm.name]++
				if second {
					again[arm.name]++
				}
				t.Logf("XX round %d %s lost the click, the second arrived: %v (%d letters of story)", i, arm.name, second, len(story))
			})
		}
	}
	for _, arm := range arms {
		t.Logf("XX total %s: %d of %d lost, %d arrived the second time", arm.name, lost[arm.name], ran[arm.name], again[arm.name])
	}
}
