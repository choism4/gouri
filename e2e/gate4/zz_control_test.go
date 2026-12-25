//go:build gate4 && darwin

package gate4

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

// tauriOnce starts the original crate, waits for a steady place as createTray does, waits, clicks.
func tauriOnce(t *testing.T, wait time.Duration, tooltip bool) (first, second bool, story string) {
	in := requireInput(t)
	var errs lockedBuffer
	cmd := exec.Command(controlBin)
	cmd.Env = append(os.Environ(), "TOOLTIP=1", "WEB="+controlWeb)
	late := strings.Contains(controlEnv, "AFTER=")
	cmd.Stderr = &errs
	if tooltip {
		cmd.Env = append(cmd.Env, "AFTER=200")
	} else {
		cmd.Env = append(cmd.Env, "AFTER=600")
	}
	cmd.Env = append(cmd.Env, strings.Fields(controlEnv)...)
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
	alone := strings.HasPrefix(controlEnv, "NORECT") // nobody asks where the icon is: it is where the last one was
	if alone {
		time.Sleep(1600 * time.Millisecond)
		if late {
			time.Sleep(time.Second)
		}
		r = Rect{X: lastIcon.X, Y: lastIcon.Y}
	}
	for range 150 {
		if alone {
			break
		}
		r = read()
		if r.W > 0 && r.H > 0 && r.Y < 100 && r == prev {
			break
		}
		prev = r
		time.Sleep(100 * time.Millisecond)
	}
	lastIcon = Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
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
	return first, second, strings.Join(lines, "\n") + "\n" + errs.String()
}

// sampled only runs f here: the profile is not needed for the question of this experiment.
func sampled(_ *testing.T, _ int, f func()) string { f(); return "" }

func gouriOnce(t *testing.T, wait time.Duration, awake bool) (first, second bool, story string) {
	a := Launch(t)
	if awake {
		time.Sleep(2 * time.Second)
	}
	var p Point
	if noPoll {
		a.MustCall("main", "tray-create", map[string]any{"showMenuOnLeftClick": true})
		p = lastIcon
	} else {
		p = createTray(t, a, true)
	}
	lastIcon = p
	time.Sleep(wait)
	told := ""
	click := func() bool {
		since := a.Mark()
		told += fmt.Sprintf("click from %d", time.Now().UnixMilli())
		if hover > 0 {
			if err := a.In.Move(p.X, p.Y); err != nil {
				t.Fatal(err)
			}
			time.Sleep(hover)
		}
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

var controlBin, controlWeb, controlEnv string

// noPoll: nobody asks where the icon is.
var noPoll bool

// lastIcon is where the icon was the last time.
var lastIcon = Point{X: 786, Y: 15}

// TestXXLayers asks when the first click is lost: with the pointer already where the icon appears, or coming from
// elsewhere, and in which layer.
func TestXXLayers(t *testing.T) {
	type arm struct {
		name, bin, web, env string
		there               bool
	}
	tauri, small := os.Getenv("TRAYCONTROL"), os.Getenv("SMALLAPP")
	arms := []arm{
		{"large", "", "", "", true}, {"large-without-menu", "", "", "WITHOUT=menu", true}, {"large-without-plugins", "", "", "WITHOUT=plugins", true}, {"large-without-both", "", "", "WITHOUT=menu,plugins", true},
		{"small-with-menu", small, "1", "NORECT=1 AFTER=1600 WITH=menu", true}, {"small-with-page", small, "1", "NORECT=1 AFTER=1600 WITH=page", true}, {"small-with-all", small, "1", "NORECT=1 AFTER=1600 WITH=menu,page,config", true},
		{"tauri", tauri, "1", "NORECT=1 AFTER=1600", true}, {"tauri-with-page", tauri, "1", "NORECT=1 AFTER=1600 PAGE=" + os.Getenv("PAGEFILE"), true}, {"large-later", "", "", "", true},
	}
	rounds := 20
	if n, err := strconv.Atoi(os.Getenv("ROUNDS")); err == nil {
		rounds = n
	}
	arms = slices.DeleteFunc(arms, func(a arm) bool {
		return os.Getenv("ARMS") != "" && !slices.Contains(strings.Fields(os.Getenv("ARMS")), a.name)
	})
	lost, again, ran := map[string]int{}, map[string]int{}, map[string]int{}
	in := requireInput(t)
	for i := range rounds {
		for j := range arms {
			arm := arms[(i+j)%len(arms)] // nobody is always first
			t.Run("", func(t *testing.T) {
				start := Point{X: 500, Y: 500}
				if arm.there {
					start = lastIcon
				}
				if err := in.Move(start.X, start.Y); err != nil {
					t.Fatal(err)
				}
				time.Sleep(300 * time.Millisecond)
				var first, second bool
				var story string
				if arm.bin == "" {
					hover = 0
					if arm.name == "gouri-slow" {
						hover = 400 * time.Millisecond
					}
					noPoll = true
					t.Setenv("WITHOUT", strings.TrimPrefix(arm.env, "WITHOUT="))
					if arm.name == "large-later" { // the icon comes two seconds later
						first, second, story = gouriOnce(t, 3*time.Second, true)
					} else {
						first, second, story = gouriOnce(t, 3*time.Second, false)
					}
				} else {
					controlBin, controlWeb, controlEnv = arm.bin, arm.web, arm.env
					if strings.HasSuffix(arm.name, "-load") {
						for range runtime.NumCPU() { // the machine has other work, as with a larger application
							busy := exec.Command("yes")
							if err := busy.Start(); err != nil {
								t.Fatal(err)
							}
							defer func() { _ = busy.Process.Kill(); _ = busy.Wait() }()
						}
					}
					first, second, story = tauriOnce(t, 3*time.Second, false)
				}
				if !strings.HasPrefix(arm.name, "tauri") && !strings.Contains(story, "MADE ") {
					t.Fatalf("XX %s made no icon\n%s", arm.name, story)
				}
				ran[arm.name]++
				if first && i > 3 {
					return
				}
				if first {
					t.Logf("XX good %s\n%s", arm.name, story)
					return
				}
				lost[arm.name]++
				if second {
					again[arm.name]++
				}
				t.Logf("XX round %d %s lost the click at %v, the second arrived: %v\n%s", i, arm.name, lastIcon, second, story)
			})
		}
	}
	for _, arm := range arms {
		t.Logf("XX total %s: %d of %d lost, %d arrived the second time", arm.name, lost[arm.name], ran[arm.name], again[arm.name])
	}
}

// hover is how long the pointer rests on the icon before the click.
var hover time.Duration
