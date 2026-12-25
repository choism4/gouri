//go:build gate4 && darwin

package gate4

import (
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

func stress(t *testing.T, rebuild bool, wait time.Duration) {
	bad, again := 0, 0
	for i := range 20 {
		t.Run("", func(t *testing.T) {
			a := Launch(t)
			p := createTray(t, a, true)
			if rebuild {
				a.MustCall("main", "tray-prepend", map[string]any{"id": "tray-new", "text": "Gate4 New"})
			}
			time.Sleep(wait)
			click := func() bool {
				since := a.Mark()
				if err := a.In.Click(osinput.Left, p.X, p.Y, 1); err != nil {
					t.Fatal(err)
				}
				_, ok := a.waitMsg(since, func(m Msg) bool {
					return m.Kind == "native" && m.Event == "tray" && strField(m, "type") == "Click"
				}, 4*time.Second)
				return ok
			}
			if click() {
				_ = a.In.Press(osinput.KeyEscape, 0)
				return
			}
			bad++
			ok := click()
			if ok {
				again++
			}
			t.Logf("XX run %d lost the click, the second arrived: %v", i, ok)
			_ = a.In.Press(osinput.KeyEscape, 0)
		})
	}
	t.Logf("XX rebuild %v wait %v: %d of 20 lost, %d arrived the second time", rebuild, wait, bad, again)
}

func TestXXPlain(t *testing.T)       { stress(t, false, 0) }
func TestXXRebuild(t *testing.T)     { stress(t, true, 0) }
func TestXXRebuildWait(t *testing.T) { stress(t, true, time.Second) }
func TestXXPlainWait(t *testing.T)   { stress(t, false, time.Second) }
