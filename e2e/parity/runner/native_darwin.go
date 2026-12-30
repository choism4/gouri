//go:build darwin

package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/choism4/gouri/e2e/parity/oracle"
)

// The macOS ruler is probe/probe_darwin.m, inserted into the app under test.
// This file turns its answers into facts and tails its notification log.

type probe struct {
	conn net.Conn
	r    *bufio.Reader
}

func (a *app) probePath(name string) string {
	// sun_path holds 104 bytes, so keep this out of the long trace directory.
	return filepath.Join(a.scratch, name)
}

// prepareLaunch returns the environment that loads the probe into the app.
func (a *app) prepareLaunch() []string {
	return []string{
		"DYLD_INSERT_LIBRARIES=" + a.opts.probe,
		"PARITY_PROBE_SOCKET=" + a.probePath("p.sock"),
		"PARITY_PROBE_LOG=" + a.probePath("native.log"),
	}
}

func (a *app) closeNative() {
	if a.probe.conn != nil {
		_ = a.probe.conn.Close()
	}
}

func (a *app) snapshot() (map[string]any, error) {
	if a.probe.conn == nil {
		conn, err := net.Dial("unix", a.probePath("p.sock"))
		if err != nil {
			return nil, fmt.Errorf("probe not reachable (was the dylib loaded?): %w", err)
		}
		a.probe.conn, a.probe.r = conn, bufio.NewReaderSize(conn, 1<<20)
	}
	_ = a.probe.conn.SetDeadline(time.Now().Add(8 * time.Second))
	if _, err := a.probe.conn.Write([]byte("snapshot\n")); err != nil {
		return nil, err
	}
	line, err := a.probe.r.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	var v any
	if err := oracle.Decode(line, &v); err != nil {
		return nil, err
	}
	out, _ := v.(map[string]any)
	if msg, ok := out["error"].(string); ok {
		return nil, errors.New("probe: " + msg)
	}
	return out, nil
}

func bits(v any, names map[uint]string) map[string]any {
	n := uint64(num(v))
	out := map[string]any{}
	for bit, name := range names {
		out[name] = n&(1<<bit) != 0
		n &^= 1 << bit
	}
	out["other"] = float64(n)
	return out
}

var (
	styleBits = map[uint]string{0: "titled", 1: "closable", 2: "miniaturizable", 3: "resizable", 4: "utility",
		6: "docModal", 7: "nonactivatingPanel", 8: "textured", 12: "unifiedTitleAndToolbar", 13: "hud", 14: "fullScreen", 15: "fullSizeContentView"}
	behaviorBits = map[uint]string{0: "canJoinAllSpaces", 1: "moveToActiveSpace", 2: "managed", 3: "transient", 4: "stationary",
		5: "participatesInCycle", 6: "ignoresCycle", 7: "fullScreenPrimary", 8: "fullScreenAuxiliary", 9: "fullScreenNone",
		11: "allowsTiling", 12: "disallowsTiling", 16: "primary", 17: "auxiliary", 18: "canJoinAllApplications"}
)

func toRect(v any) rect {
	l, _ := v.([]any)
	if len(l) != 4 {
		return rect{}
	}
	return rect{num(l[0]), num(l[1]), num(l[2]), num(l[3])}
}

// menuFacts keys every item by its path of titles, so one missing item is one
// difference and not a shift of everything below it.
func menuFacts(prefix string, items any, out map[string]any) {
	list, _ := items.([]any)
	var titles []string
	for _, it := range list {
		m := it.(map[string]any)
		if m["separator"] == true {
			titles = append(titles, "---")
			continue
		}
		title := fmt.Sprint(m["title"])
		titles = append(titles, title)
		var mods []string
		mask := uint64(num(m["mods"]))
		for _, f := range []struct {
			bit  uint
			name string
		}{{18, "ctrl"}, {19, "alt"}, {17, "shift"}, {20, "cmd"}, {23, "fn"}} {
			if mask&(1<<f.bit) != 0 {
				mods = append(mods, f.name)
			}
		}
		path := prefix + ">" + title
		accel := ""
		if key := fmt.Sprint(m["key"]); key != "" {
			accel = fmt.Sprintf("%s+%q", strings.Join(mods, "+"), key)
		}
		state := []string{fmt.Sprint(m["action"]), accel}
		for _, k := range []string{"enabled", "hidden", "hasImage"} {
			if on := m[k]; on == true || num(on) != 0 {
				state = append(state, k)
			}
		}
		if num(m["state"]) != 0 {
			state = append(state, "checked")
		}
		out[path] = strings.Join(state, " ")
		if m["items"] != nil {
			menuFacts(path, m["items"], out)
		}
	}
	out[prefix+":items"] = strings.Join(titles, " | ")
}

func (a *app) nativeState() (*nativeState, error) {
	snap, err := a.snapshot()
	if err != nil {
		return nil, err
	}
	st := &nativeState{Windows: map[string]*nativeWindow{}, Facts: map[string]any{}}
	appFacts, _ := snap["app"].(map[string]any)
	menu := map[string]any{}
	menuFacts("menu", appFacts["menu"], menu)
	delete(appFacts, "menu")
	st.Facts["app"] = appFacts
	for k, v := range menu {
		st.Facts[k] = v
	}
	st.Facts["cursor"] = snap["cursor"]
	st.Facts["screens"] = snap["screens"]

	byNumber := map[float64]string{}
	var others []string
	windows, _ := snap["windows"].([]any)
	own := 0
	for _, w := range windows {
		f := w.(map[string]any)
		number := num(f["number"])
		delete(f, "number")
		owner := f["owner"]
		delete(f, "owner")
		key := windowKey(fmt.Sprint(f["title"]))
		if key == "" {
			// Keep the identity of even a hidden window for diagnosis. Its number
			// and owner vary between launches and must stay out of the facts.
			st.OtherWindows = append(st.OtherWindows, map[string]any{
				"number": number, "owner": owner, "class": f["class"], "systemClass": f["systemClass"],
				"title": f["title"], "level": f["level"], "frame": f["frame"], "visible": f["visible"],
			})
			class := fmt.Sprint(f["systemClass"])
			byNumber[number] = class
			visible := ""
			if f["visible"] == true {
				visible = " (visible)"
			}
			others = append(others, class+visible)
			if class == "NSStatusBarWindow" {
				key = "status-item"
			} else {
				continue
			}
		} else {
			own++
			byNumber[number] = key
		}
		f["styleMask"] = bits(f["styleMask"], styleBits)
		f["collectionBehavior"] = bits(f["collectionBehavior"], behaviorBits)
		nw := &nativeWindow{Visible: f["visible"] == true, Minimized: f["miniaturized"] == true, Frame: toRect(f["frame"]), Content: toRect(f["content"])}
		buttons, _ := f["buttons"].(map[string]any)
		for name, dst := range map[string]*point{"close": &nw.Close, "minimize": &nw.Minimize, "zoom": &nw.Zoom} {
			if b, ok := buttons[name].(map[string]any); ok {
				*dst = toRect(b["screen"]).center()
				delete(b, "screen") // the frame in the window says the same without the window position
			}
		}
		st.Windows[key] = nw
		if key == "status-item" {
			continue // system-owned window; the tray scenario records what matters
		}
		// The page area in the window, which is where clicks are aimed.
		if views, _ := f["webviews"].([]any); len(views) > 0 {
			for _, view := range views {
				types, _ := view.(map[string]any)["draggedTypes"].([]any)
				view.(map[string]any)["draggedTypes"] = strings.Trim(fmt.Sprintf("%q", types), "[]")
			}
			v := toRect(views[0].(map[string]any)["frameInWindow"])
			nw.Content = rect{nw.Frame.X + v.X, nw.Frame.Y + nw.Frame.H - v.Y - v.H, v.W, v.H}
		}
		if views, _ := f["nativeViews"].([]any); len(views) > 0 {
			nw.Views, f["nativeViews"] = nativeViews(views)
		}
		st.Facts[key] = f
	}
	sort.Strings(others)
	st.Facts["windowCount"] = float64(own)
	st.Facts["otherWindows"] = strings.Join(others, ", ")
	var order []string
	list, _ := snap["order"].([]any)
	for _, o := range list {
		m := o.(map[string]any)
		name := byNumber[num(m["number"])]
		if name == "" {
			name = "?"
		}
		order = append(order, fmt.Sprintf("%s@%v", name, m["layer"]))
	}
	st.Facts["order"] = strings.Join(order, " > ")
	return st, nil
}

// nativeViews keys the native views by their names, and says where to click them.
func nativeViews(list []any) (map[string]rect, map[string]any) {
	places, facts := map[string]rect{}, map[string]any{}
	for _, v := range list {
		m, _ := v.(map[string]any)
		name := fmt.Sprint(m["name"])
		places[name] = toRect(m["screen"])
		delete(m, "name")
		delete(m, "screen") // the place in the window says the same
		facts[name] = m
	}
	return places, facts
}

// watchNative tails the probe's notification log.
func (a *app) watchNative(add func(nativeEvent)) (func(), error) {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var pending []byte
		var offset int64
		// Reuse the read buffer across 20 ms polls. Partial lines are
		// copied into pending before the next read.
		buf := make([]byte, 1<<20)
		read := func() {
			f, err := os.Open(a.probePath("native.log"))
			if err != nil {
				return
			}
			defer f.Close()
			for {
				n, _ := f.ReadAt(buf, offset)
				if n == 0 {
					return
				}
				offset += int64(n)
				pending = append(pending, buf[:n]...)
				for {
					i := strings.IndexByte(string(pending), '\n')
					if i < 0 {
						break
					}
					if ev, ok := parseNote(pending[:i]); ok {
						add(ev)
					}
					pending = pending[i+1:]
				}
			}
		}
		for {
			read()
			select {
			case <-stop:
				read()
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	return func() { close(stop); <-done }, nil
}

func parseNote(line []byte) (nativeEvent, bool) {
	var m map[string]any
	if json.Unmarshal(line, &m) != nil {
		// Not left out: it would be an event nobody misses.
		return nativeEvent{Name: "(unreadable) " + string(line)}, len(line) > 0
	}
	name := strings.TrimSuffix(fmt.Sprint(m["event"]), "Notification")
	if title, ok := m["window"].(string); ok {
		key := windowKey(title)
		if key == "" {
			key = fmt.Sprint(m["systemClass"])
		}
		name += "@" + key
	}
	ev := nativeEvent{Name: name}
	if strings.HasPrefix(name, "NSWindowDidMove@") || strings.HasPrefix(name, "NSWindowDidResize@") {
		ev.Data = map[string]any{"frame": m["frame"]}
	}
	return ev, true
}

func captureScreen(path string) (image.Image, error) {
	if out, err := exec.Command("/usr/sbin/screencapture", "-x", path).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("screencapture: %w: %s", err, strings.TrimSpace(string(out)))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

func (a *app) trayPoint() (point, error) {
	st, err := a.nativeState()
	if err != nil {
		return point{}, err
	}
	w := st.Windows["status-item"]
	if w == nil || w.Frame.W == 0 {
		return point{}, errors.New("the app has no NSStatusBarWindow")
	}
	return w.Frame.center(), nil
}

// prepareMachine keeps macOS from restoring, or asking about, the windows of a
// run that was killed.
func prepareMachine() error {
	out, err := exec.Command("/usr/bin/defaults", "write", "io.github.choism4.gouri.parity", "ApplePersistenceIgnoreState", "-bool", "YES").CombinedOutput()
	if err != nil {
		return fmt.Errorf("defaults write: %w: %s", err, out)
	}
	return nil
}

// readClipboard returns the content of every type on the general pasteboard. A type of which the system makes others is
// there with all of them.
func readClipboard() (map[string][]byte, error) {
	out, err := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", `
ObjC.import("AppKit");
const p = $.NSPasteboard.generalPasteboard, all = {};
for (const t of ObjC.deepUnwrap(p.types) || []) {
	const d = p.dataForType(t);
	all[t] = d.isNil() ? null : d.base64EncodedStringWithOptions(0).js;
}
JSON.stringify(all);`).Output()
	if err != nil {
		return nil, fmt.Errorf("osascript: %w", err)
	}
	all := map[string][]byte{}
	return all, json.Unmarshal(out, &all)
}

// setClipboardImage copies an image as a program does that offers only PNG.
func setClipboardImage() error {
	b, err := foreignPNG()
	if err != nil {
		return err
	}
	out, err := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", `
ObjC.import("AppKit");
const p = $.NSPasteboard.generalPasteboard;
p.clearContents;
p.setDataForType($.NSData.alloc.initWithBase64EncodedStringOptions("`+base64.StdEncoding.EncodeToString(b)+`", 0), "public.png");`).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "true" {
		return fmt.Errorf("osascript: %w: %s", err, out)
	}
	return nil
}

func setClipboard(text string) error {
	set := exec.Command("/usr/bin/pbcopy")
	set.Stdin = strings.NewReader(text)
	if err := set.Run(); err != nil {
		return err
	}
	got, err := exec.Command("/usr/bin/pbpaste").Output()
	if err == nil && string(got) != text {
		err = errors.New("it does not hold the text just put there")
	}
	return err
}
