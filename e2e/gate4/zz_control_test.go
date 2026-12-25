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
	cmd := exec.Command(os.Getenv("TRAYCONTROL"))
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
	first = click()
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
	first = click()
	if !first {
		second = click()
	}
	_ = a.In.Press(osinput.KeyEscape, 0)
	time.Sleep(300 * time.Millisecond)
	return first, second, told + "\n" + a.stderr.String()
}

func TestXXBoth(t *testing.T) {
	waits := []time.Duration{3 * time.Second}
	type key struct {
		app  string
		wait time.Duration
	}
	lost, again := map[key]int{}, map[key]int{}
	const rounds = 50
	for i := range rounds {
		for _, w := range waits {
			for _, app := range []string{"tauri-200", "tauri-600", "gouri", "gouri-late"} {
				t.Run("", func(t *testing.T) {
					once := func(t *testing.T, w time.Duration) (bool, bool, string) { return tauriOnce(t, w, app == "tauri-200") }
					if strings.HasPrefix(app, "gouri") {
						once = func(t *testing.T, w time.Duration) (bool, bool, string) { return gouriOnce(t, w, app == "gouri-late") }
					}
					first, second, story := once(t, w)
					if first {
						if i < 2 {
							t.Logf("XX good %s\n%s", app, story)
						}
						return
					}
					k := key{app, w}
					lost[k]++
					if second {
						again[k]++
					}
					t.Logf("XX round %d %s wait %v lost the click, the second arrived: %v\n%s", i, app, w, second, story)
				})
			}
		}
	}
	for _, w := range waits {
		for _, app := range []string{"tauri-200", "tauri-600", "gouri", "gouri-late"} {
			t.Logf("XX total %s wait %v: %d of %d lost, %d arrived the second time", app, w, lost[key{app, w}], rounds, again[key{app, w}])
		}
	}
}
