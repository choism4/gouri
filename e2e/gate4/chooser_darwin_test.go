//go:build gate4 && darwin

package gate4

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/ebitengine/purego"
)

const chooserCFUTF8 = 0x08000100

// NSOpenPanel opens in ~/Documents on macOS runners, which starts empty.
// Ensure at least two entries exist so ArrowDown can visibly move selection
// in the file list before Escape is sent.
func prepareFileChooserForCancel(t *testing.T, _ *App) {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("resolve user home dir for file chooser probe: %v", err)
	}
	docs := filepath.Join(home, "Documents")
	var created []string
	t.Cleanup(func() {
		for _, p := range created {
			_ = os.Remove(p)
		}
	})
	stamp := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	for i := 1; i <= 2; i++ {
		p := filepath.Join(docs, fmt.Sprintf("gate4-chooser-%s-%d.txt", stamp, i))
		if err := os.WriteFile(p, []byte("gate4"), 0o644); err != nil {
			t.Fatalf("create temporary chooser entry %s: %v", p, err)
		}
		created = append(created, p)
	}
}

type chooserAX struct {
	createApp func(int32) uintptr
	copyAttr  func(uintptr, uintptr, *uintptr) int32
	arrCount  func(uintptr) int
	arrAt     func(uintptr, int) uintptr
	getTypeID func(uintptr) uintptr
	strTypeID func() uintptr
	arrTypeID func() uintptr
	newStr    func(uintptr, string, uint32) uintptr
	getCStr   func(uintptr, *byte, int, uint32) bool
	copyDesc  func(uintptr) uintptr
	release   func(uintptr)
}

func openChooserAX() (*chooserAX, error) {
	lib := func(name string) (uintptr, error) {
		return purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_GLOBAL|purego.RTLD_NOW)
	}
	cf, err := lib("CoreFoundation")
	if err != nil {
		return nil, err
	}
	ax, err := lib("ApplicationServices")
	if err != nil {
		return nil, err
	}
	c := &chooserAX{}
	purego.RegisterLibFunc(&c.createApp, ax, "AXUIElementCreateApplication")
	purego.RegisterLibFunc(&c.copyAttr, ax, "AXUIElementCopyAttributeValue")
	purego.RegisterLibFunc(&c.arrCount, cf, "CFArrayGetCount")
	purego.RegisterLibFunc(&c.arrAt, cf, "CFArrayGetValueAtIndex")
	purego.RegisterLibFunc(&c.getTypeID, cf, "CFGetTypeID")
	purego.RegisterLibFunc(&c.strTypeID, cf, "CFStringGetTypeID")
	purego.RegisterLibFunc(&c.arrTypeID, cf, "CFArrayGetTypeID")
	purego.RegisterLibFunc(&c.newStr, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&c.getCStr, cf, "CFStringGetCString")
	purego.RegisterLibFunc(&c.copyDesc, cf, "CFCopyDescription")
	purego.RegisterLibFunc(&c.release, cf, "CFRelease")
	return c, nil
}

func (c *chooserAX) attr(el uintptr, key string) (uintptr, int32) {
	if el == 0 {
		return 0, -1
	}
	k := c.newStr(0, key, chooserCFUTF8)
	defer c.release(k)
	var out uintptr
	err := c.copyAttr(el, k, &out)
	if err != 0 {
		return 0, err
	}
	return out, 0
}

func (c *chooserAX) str(v uintptr) string {
	if v == 0 {
		return ""
	}
	var b [256]byte
	if c.getTypeID(v) == c.strTypeID() {
		if c.getCStr(v, &b[0], len(b), chooserCFUTF8) {
			if i := bytes.IndexByte(b[:], 0); i >= 0 {
				return string(b[:i])
			}
			return string(b[:])
		}
		return ""
	}
	d := c.copyDesc(v)
	if d == 0 {
		return ""
	}
	defer c.release(d)
	if c.getCStr(d, &b[0], len(b), chooserCFUTF8) {
		s := string(b[:])
		if i := bytes.IndexByte(b[:], 0); i >= 0 {
			s = string(b[:i])
		}
		return strings.ReplaceAll(s, "\n", " ")
	}
	return ""
}

func (c *chooserAX) readListSelection(axApp uintptr) (role string, children, selected int, firstPos string, axErr int32) {
	focus, err := c.attr(axApp, "AXFocusedUIElement")
	if err != 0 || focus == 0 {
		return "", -1, -1, "", err
	}
	defer c.release(focus)

	if r, err := c.attr(focus, "AXRole"); err == 0 && r != 0 {
		role = c.str(r)
		c.release(r)
	}
	if role != "AXList" {
		return role, -1, -1, "", 0
	}
	if ch, err := c.attr(focus, "AXChildren"); err == 0 && ch != 0 {
		if c.getTypeID(ch) == c.arrTypeID() {
			children = c.arrCount(ch)
		}
		c.release(ch)
	}
	if sel, err := c.attr(focus, "AXSelectedChildren"); err == 0 && sel != 0 {
		if c.getTypeID(sel) == c.arrTypeID() {
			selected = c.arrCount(sel)
			if selected > 0 {
				// Borrowed element valid until c.release(sel).
				item := c.arrAt(sel, 0)
				if pos, perr := c.attr(item, "AXPosition"); perr == 0 && pos != 0 {
					firstPos = c.str(pos)
					c.release(pos)
				}
			}
		}
		c.release(sel)
	}
	return role, children, selected, firstPos, 0
}

// macOS drops an Escape that reaches an open panel too soon after the panel came
// on the screen, in a Tauri app too (#428): of 312 panels, no Escape was lost later than
// 0.215 s after that moment. Nothing that AppKit, Accessibility or the window server
// shows changes when this time ends, so the age of the panel on the screen is what
// the test can observe. Its age as key window says less: a panel becomes key 0.1 to
// 0.5 s before it is on the screen.
const chooserSettledAge = 500 * time.Millisecond

// NSOpenPanel runs in a separate XPC service. Prove that the service acts on
// keyboard input by sending ArrowDown until the file list's selection visibly
// changes in Accessibility. That says nothing about Escape yet, so also wait
// until the panel has been on the screen for chooserSettledAge. Then let the
// caller send exactly one Escape.
func waitFileChooserAcceptsKeys(t *testing.T, a *App) {
	t.Helper()
	ax, err := openChooserAX()
	if err != nil {
		t.Fatalf("load Accessibility APIs: %v", err)
	}
	axApp := ax.createApp(int32(a.cmd.Process.Pid))
	if axApp == 0 {
		t.Fatalf("AXUIElementCreateApplication(%d) returned 0", a.cmd.Process.Pid)
	}
	defer ax.release(axApp)

	onScreen := func() bool {
		var on bool
		if err := jsonInto(a.MustCall("main", "file-chooser-on-screen", nil), &on); err != nil {
			t.Fatal(err)
		}
		return on
	}
	Eventually(t, 10*time.Second, "file chooser on the screen", onScreen)
	shown := time.Now()

	start := time.Now()
	deadline := start.Add(10 * time.Second)
	var (
		hasBaseline  bool
		initSel      int
		initFirstPos string
		presses      int
		lastRole     string
		lastChildren int
		lastSel      int
		lastAXErr    int32
	)
	for {
		if a.Geometry("main").Focused {
			t.Fatalf("main window regained focus before Escape was sent (presses=%d)", presses)
		}
		role, children, selected, firstPos, axErr := ax.readListSelection(axApp)
		lastRole, lastChildren, lastSel, lastAXErr = role, children, selected, axErr
		if role == "AXList" && children > 0 {
			if !hasBaseline {
				hasBaseline = true
				initSel = selected
				initFirstPos = firstPos
			} else if presses > 0 && ((initSel == 0 && selected > 0) || (initSel > 0 && firstPos != "" && firstPos != initFirstPos)) {
				time.Sleep(time.Until(shown.Add(chooserSettledAge)))
				if !onScreen() {
					t.Fatal("the file chooser left the screen before Escape was sent")
				}
				t.Logf("Escape follows %s after the chooser came on the screen", time.Since(shown).Round(time.Millisecond))
				t.Logf("chooser reacted to ArrowDown: presses=%d elapsed=%s sel=%d->%d children=%d lastAXErr=%d",
					presses, time.Since(start).Round(time.Millisecond), initSel, selected, children, lastAXErr)
				return
			}
			if err := a.In.Press(osinput.KeyDown, 0); err != nil {
				t.Fatalf("send ArrowDown to file chooser: %v", err)
			}
			presses++
		}
		if time.Now().After(deadline) {
			t.Fatalf("native file chooser did not react to ArrowDown within 10s (presses=%d role=%q children=%d sel=%d initSel=%d lastAXErr=%d)",
				presses, lastRole, lastChildren, lastSel, initSel, lastAXErr)
		}
		time.Sleep(150 * time.Millisecond)
	}
}
