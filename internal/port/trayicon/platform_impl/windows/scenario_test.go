// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windows

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/muda"
	menus "github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// desktop is what a scenario needs besides this package: Windows with a shell of the test in it
// (desktop_windows_test.go), or the fake one (fake_test.go).
type desktop interface {
	// setShell says where the shell shows every icon, and what it refuses: add, modify, delete or rect.
	setShell(rect [4]int16, refuse []string)
	createShell()
	destroyShell()
	// look describes an icon.
	look(icon HICON) []string
	createIcon(width, height int32, and, xor []byte) HICON
	describe(hwnd HWND) string
	setCursor(x, y int32)
	pressMouse(button string)
	restartExplorer()
	setHighContrast(on bool) uintptr
	send(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr
	destroyWindow(hwnd HWND) bool
	taskbarCreated() uint32
	// startKeys calls runner.pressNext from a timer.
	startKeys()
	pump(milliseconds int)
}

// scenarioRunner is upstream/src/main.rs in Go.
type scenarioRunner struct {
	desktop
	out      io.Writer
	dir      string
	explorer bool
	tray     *Backend
	menu     *menus.Backend

	trays map[string]*trayicon.TrayIcon
	menus map[string]muda.ContextMenu
	icons map[string]trayicon.Icon
	// handles has the names of icon handles. They stay after the icon is closed.
	handles []namedHandle
	// on is what to do inside the next event of a kind.
	on []struct {
		kind    string
		command []string
	}
	// keys is what to do in the next menu, one per tick of a timer.
	keys      []string
	eventAt   time.Time
	noShell   bool
	shellRect [4]int16
	refuse    []string
	last      trayicon.Rect
	// base is how many numbers of icons were given before. In a process of its own it is 0.
	base uint32
}

type namedHandle struct {
	handle HICON
	name   string
}

func (r *scenarioRunner) printf(format string, args ...any) { fmt.Fprintf(r.out, format+"\n", args...) }

// scenarioWords splits a line at spaces. "..." is text with \n, \" and \\.
func scenarioWords(line string) (out []string) {
	var word strings.Builder
	some, quoted := false, false
	flush := func() {
		if some {
			out = append(out, word.String())
		}
		word.Reset()
		some = false
	}
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '"':
			some, quoted = true, !quoted
		case c == '\\' && quoted:
			i++
			if line[i] == 'n' {
				word.WriteByte('\n')
			} else {
				word.WriteByte(line[i])
			}
		case c == ' ' && !quoted:
			flush()
		default:
			some = true
			word.WriteByte(c)
		}
	}
	flush()
	return out
}

func quoted(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
}

func (r *scenarioRunner) result(err error) {
	if err != nil {
		r.printf("  error: %s", strings.TrimSpace(err.Error()))
	} else {
		r.printf("  ok")
	}
}

func (r *scenarioRunner) iconName(handle HICON) string {
	if handle == 0 {
		return "0"
	}
	for _, h := range slices.Backward(r.handles) {
		if uint32(h.handle) == uint32(handle) {
			return h.name
		}
	}
	return "unknown"
}

func (r *scenarioRunner) handleOf(name string) HICON {
	for _, h := range slices.Backward(r.handles) {
		if h.name == name {
			return h.handle
		}
	}
	panic("no icon " + name)
}

// shellMessage prints what the shell got and says whether it takes it.
func (r *scenarioRunner) shellMessage(message uint32, class string, uid, flags, callback uint32, icon HICON, tip string, state, mask uint32, guid []byte) bool {
	name := "other"
	if message < 3 {
		name = []string{"add", "modify", "delete"}[message]
	}
	line := fmt.Sprintf("  shell %s %s uid=%d flags=%x", name, class, uid-r.base, flags)
	if flags&NIF_MESSAGE != 0 {
		line += fmt.Sprintf(" callback=%d", callback)
	}
	if flags&NIF_ICON != 0 {
		line += " icon=" + r.iconName(icon)
	}
	if flags&NIF_TIP != 0 {
		line += " tip=" + quoted(tip)
	}
	if flags&NIF_STATE != 0 {
		line += fmt.Sprintf(" state=%x/%x", state, mask)
	}
	if flags&NIF_GUID != 0 {
		line += fmt.Sprintf(" guid=%x", guid)
	}
	refused := slices.Contains(r.refuse, name)
	if refused {
		line += " refused"
	}
	r.printf("%s", line)
	return !refused
}

// pressNext does the next thing in an open menu, and says what key to press or "end".
func (r *scenarioRunner) pressNext(look func() string) string {
	if len(r.keys) == 0 {
		return "end"
	}
	key := r.keys[0]
	r.keys = r.keys[1:]
	switch key {
	case "look":
		r.printf("  %s", look())
	case "wait": // the native desktop has waited
	case "down", "enter", "esc":
		return key
	default:
		r.run(scenarioWords(key))
	}
	return ""
}

func parseInt[T ~int | ~int16 | ~int32 | ~uint32 | ~uintptr](s string) T {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		panic(err)
	}
	return T(n)
}

func parseSize(s string) [2]uint32 {
	w, h, _ := strings.Cut(s, "x")
	return [2]uint32{parseInt[uint32](w), parseInt[uint32](h)}
}

// icon makes an icon from rgba:WxH:seed, short:N (N bytes), path:FILE[:WxH], resource:N[:WxH],
// name:NAME[:WxH] or handle:WxH.
func (r *scenarioRunner) icon(spec string) (trayicon.Icon, trayicon.BadIcon) {
	parts := strings.Split(spec, ":")
	var wanted *[2]uint32
	if len(parts) > 2 && parts[0] != "rgba" {
		size := parseSize(parts[2])
		wanted = &size
	}
	switch parts[0] {
	case "rgba":
		size := parseSize(parts[1])
		return trayicon.IconFromRGBA(r.tray, scenarioPixels(size[0], size[1], parseInt[uint32](parts[2])), size[0], size[1])
	case "short":
		return trayicon.IconFromRGBA(r.tray, make([]byte, parseInt[int](parts[1])), 2, 2)
	case "path":
		return r.tray.IconFromPath(r.dir+string(os.PathSeparator)+parts[1], wanted)
	case "resource":
		return r.tray.IconFromResource(uint16(parseInt[uint32](parts[1])), wanted)
	case "name":
		return r.tray.IconFromResourceName(parts[1], wanted)
	case "handle":
		size := parseSize(parts[1])
		handle := r.createIcon(int32(size[0]), int32(size[1]), make([]byte, size[0]*size[1]*2), scenarioPixels(size[0], size[1], 9))
		return r.tray.IconFromHandle(handle), nil
	}
	panic("icon " + spec)
}

func scenarioPixels(w, h, seed uint32) []byte {
	out := make([]byte, w*h*4)
	for i := range uint32(len(out)) {
		if i%4 == 3 && i%3 != 0 {
			out[i] = 255
		} else {
			out[i] = byte(i*7 + seed*31)
		}
	}
	return out
}

func rectText(rect trayicon.Rect) string {
	return fmt.Sprintf("%v,%v %dx%d", rect.Position.X, rect.Position.Y, rect.Size.Width, rect.Size.Height)
}

func (r *scenarioRunner) event(e trayicon.TrayIconEvent) {
	r.eventAt = time.Now()
	kind := strings.ToLower(string(e.Kind))
	text := kind
	if e.Kind == trayicon.TrayIconEventClick || e.Kind == trayicon.TrayIconEventDoubleClick {
		text += " " + strings.ToLower(e.Button.String())
	}
	if e.Kind == trayicon.TrayIconEventClick {
		text += " " + strings.ToLower(e.ButtonState.String())
	}
	id := e.Id.String()
	if text, ok := strings.CutPrefix(id, fmt.Sprintf("%d-", os.Getpid())); ok {
		n, _ := strconv.ParseUint(text, 10, 32)
		id = fmt.Sprintf("PID-%d", uint32(n)-r.base)
	}
	if r.explorer {
		r.printf("  %s: %s at %v,%v of the icon", id, text, e.Position.X-e.Rect.Position.X, e.Position.Y-e.Rect.Position.Y)
	} else {
		r.printf("  %s: %s at %v,%v of %s", id, text, e.Position.X, e.Position.Y, rectText(e.Rect))
	}
	for i, on := range r.on {
		if on.kind == kind {
			r.on = slices.Delete(r.on, i, i+1)
			r.printf("  inside: %s", strings.Join(on.command, " "))
			r.run(on.command)
			break
		}
	}
}

func (r *scenarioRunner) hwndOf(name string) HWND {
	hwnd, err := WindowHandle(r.trays[name])
	if err != nil {
		panic(err)
	}
	return hwnd
}

func optional(s string) *string {
	if s == "none" {
		return nil
	}
	return &s
}

var mouseMessages = map[string]uintptr{
	"move":     WM_MOUSEMOVE,
	"leftdown": WM_LBUTTONDOWN, "leftup": WM_LBUTTONUP, "leftdouble": WM_LBUTTONDBLCLK,
	"rightdown": WM_RBUTTONDOWN, "rightup": WM_RBUTTONUP, "rightdouble": WM_RBUTTONDBLCLK,
	"middledown": WM_MBUTTONDOWN, "middleup": WM_MBUTTONUP, "middledouble": WM_MBUTTONDBLCLK,
}

func (r *scenarioRunner) run(w []string) {
	switch w[0] {
	case "shell":
		if w[1] == "rect" {
			for i := range r.shellRect {
				r.shellRect[i] = parseInt[int16](w[2+i])
			}
		} else {
			r.refuse = w[2:]
		}
		r.setShell(r.shellRect, r.refuse)
	case "taskbar":
		switch w[1] {
		case "gone":
			r.destroyShell()
			r.noShell = true
		case "new":
			r.createShell()
			r.noShell = false
		default:
			r.printf("  result %d", int(r.send(r.hwndOf(w[1]), r.taskbarCreated(), 0, 0)))
		}
	case "icon":
		icon, err := r.icon(w[2])
		if err != nil {
			r.result(err)
			return
		}
		r.result(nil)
		handle, _ := rawHandle(&icon)
		r.handles = append(r.handles, namedHandle{handle, w[1]})
		r.icons[w[1]].Close()
		r.icons[w[1]] = icon
	case "look":
		for _, line := range r.look(r.handleOf(w[1])) {
			r.printf("  %s", line)
		}
	case "menu", "submenu":
		var menu interface {
			muda.ContextMenu
			Append(muda.IsMenuItem) error
		}
		var err error
		if w[0] == "menu" {
			menu, err = muda.NewMenu(r.menu)
		} else {
			menu, err = muda.NewSubmenu(r.menu, w[1], true)
		}
		if err != nil {
			panic(err)
		}
		for _, id := range w[2:] {
			item := muda.NewMenuItemWithID(r.menu, muda.NewMenuId(id), id, true, nil)
			if err := menu.Append(item); err != nil {
				panic(err)
			}
			item.Close()
		}
		r.menus[w[1]] = menu
	case "tray":
		b := trayicon.NewTrayIconBuilder()
		for _, option := range w[2:] {
			key, value, _ := strings.Cut(option, "=")
			switch key {
			case "id":
				b.WithID(trayicon.NewTrayIconId(value))
			case "icon":
				b.WithIcon(r.icons[value])
			case "tooltip":
				b.WithTooltip(value)
			case "title":
				b.WithTitle(value)
			case "menu":
				b.WithMenu(r.menus[value])
			case "left":
				b.WithMenuOnLeftClick(value == "1")
			case "right":
				b.WithMenuOnRightClick(value == "1")
			case "guid":
				hi, _ := strconv.ParseUint(value[:16], 16, 64)
				lo, _ := strconv.ParseUint(value[16:], 16, 64)
				if r.explorer {
					lo++ // the explorer gives a GUID to one program file for ever
				}
				b.WithGUID(trayicon.Uint128{Hi: hi, Lo: lo})
			default:
				panic("option " + key)
			}
		}
		t, err := b.Build(r.tray)
		r.result(err)
		if err == nil {
			old := r.trays[w[1]]
			r.trays[w[1]] = t
			old.Close()
		}
	case "drop":
		if t := r.trays[w[1]]; t != nil {
			delete(r.trays, w[1])
			t.Close()
		}
		if m := r.menus[w[1]]; m != nil {
			delete(r.menus, w[1])
			m.Close()
		}
		if i, ok := r.icons[w[1]]; ok {
			delete(r.icons, w[1])
			i.Close()
		}
	case "seticon":
		var icon *trayicon.Icon
		if w[2] != "none" {
			i := r.icons[w[2]]
			icon = &i
		}
		r.result(r.trays[w[1]].SetIcon(icon))
	case "setmenu":
		var menu muda.ContextMenu
		if w[2] != "none" {
			menu = r.menus[w[2]]
		}
		_ = r.trays[w[1]].SetMenu(menu)
	case "settooltip":
		r.result(r.trays[w[1]].SetTooltip(optional(w[2])))
	case "settitle":
		_ = r.trays[w[1]].SetTitle(optional(w[2]))
	case "setvisible":
		r.result(r.trays[w[1]].SetVisible(w[2] == "1"))
	case "left":
		_ = r.trays[w[1]].SetShowMenuOnLeftClick(w[2] == "1")
	case "right":
		_ = r.trays[w[1]].SetShowMenuOnRightClick(w[2] == "1")
	case "showmenu":
		_ = r.trays[w[1]].ShowMenu()
	case "rect":
		rect, ok, _ := r.trays[w[1]].Rect()
		switch {
		case !ok:
			r.printf("  none")
		case r.explorer:
			r.printf("  %dx%d", rect.Size.Width, rect.Size.Height)
		default:
			r.printf("  %s", rectText(rect))
		}
		if ok {
			r.last = rect
		}
	case "window":
		r.printf("  %s", r.describe(r.hwndOf(w[1])))
	case "mouse":
		msg, ok := mouseMessages[w[2]]
		if !ok {
			msg = parseInt[uintptr](w[2])
		}
		r.printf("  result %d", int(r.send(r.hwndOf(w[1]), WM_USER_TRAYICON, 1, msg)))
	case "send":
		r.printf("  result %d", int(r.send(r.hwndOf(w[1]), parseInt[uint32](w[2]), parseInt[uintptr](w[3]), parseInt[uintptr](w[4]))))
	case "destroy":
		destroyed := 0
		if r.destroyWindow(r.hwndOf(w[1])) {
			destroyed = 1
		}
		r.printf("  destroyed %d", destroyed)
	case "cursor":
		r.setCursor(parseInt[int32](w[1]), parseInt[int32](w[2]))
	case "hover":
		r.setCursor(int32(r.last.Position.X)+int32(r.last.Size.Width)/2+parseInt[int32](w[1]),
			int32(r.last.Position.Y)+int32(r.last.Size.Height)/2+parseInt[int32](w[2]))
	case "press":
		r.pressMouse(w[1])
	case "restart":
		r.restartExplorer()
	case "contrast":
		r.printf("  result %d", r.setHighContrast(w[1] == "1"))
	case "on":
		r.on = append(r.on, struct {
			kind    string
			command []string
		}{w[1], w[2:]})
	case "keys":
		r.keys = w[1:]
		r.startKeys()
	case "wait":
		r.pump(parseInt[int](w[1]))
	default:
		panic("command " + w[0])
	}
}

// reset closes the trays first, by name.
func (r *scenarioRunner) reset() {
	for _, name := range slices.Sorted(maps.Keys(r.trays)) {
		t := r.trays[name]
		delete(r.trays, name)
		t.Close()
	}
	for _, name := range slices.Sorted(maps.Keys(r.menus)) {
		r.menus[name].Close()
	}
	for _, icon := range r.icons {
		icon.Close()
	}
	r.trays, r.menus, r.icons = map[string]*trayicon.TrayIcon{}, map[string]muda.ContextMenu{}, map[string]trayicon.Icon{}
	r.on, r.keys, r.handles, r.refuse = nil, nil, nil, nil
	r.shellRect = [4]int16{100, 200, 124, 240}
	r.setShell(r.shellRect, nil)
	if r.noShell {
		r.createShell()
		r.noShell = false
	}
	r.setCursor(10, 10)
	r.pump(30)
}

// scenarioFile runs a file. skip leaves out scenarios by their title.
func (r *scenarioRunner) scenarioFile(name string, skip func(title string) bool) {
	text, err := os.ReadFile(r.dir + string(os.PathSeparator) + name)
	if err != nil {
		panic(err)
	}
	skipping := false
	for line := range strings.Lines(string(text)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		title, starts := strings.CutPrefix(line, "scenario ")
		if starts {
			skipping = skip(title)
		}
		if skipping {
			continue
		}
		r.printf("%s", line)
		if starts {
			r.reset()
		} else {
			r.run(scenarioWords(line))
		}
	}
	r.printf("end")
	r.reset()
}

// currentRunner gets the events, as there is one handler for the process.
var currentRunner *scenarioRunner

func (r *scenarioRunner) listen() {
	currentRunner = r
	trayicon.SetTrayIconEventHandler(func(e trayicon.TrayIconEvent) { currentRunner.event(e) })
	muda.SetMenuEventHandler(func(e muda.MenuEvent) { currentRunner.printf("  menu event %s", e.Id) })
}

// withoutRepeatedMoves leaves out each move of an icon at the place of the event before of that icon, in the
// same scenario. The taskbar repeats a move when it draws, more or less often, and the timer lets the next
// one through.
func withoutRepeatedMoves(log string) string {
	var out strings.Builder
	last := map[string]string{} // by icon
	for line := range strings.Lines(log) {
		if strings.HasPrefix(line, "scenario ") {
			clear(last)
		}
		event, place, _ := strings.Cut(line, " at ")
		if icon, kind, ok := strings.Cut(event, ": "); ok && place != "" {
			if kind == "move" && last[icon] == place {
				continue
			}
			last[icon] = place
		}
		out.WriteString(line)
	}
	return out.String()
}

// scenarioSections splits a log at the scenarios. The names are in order.
func scenarioSections(log string) (names []string, sections map[string][]string) {
	sections = map[string][]string{}
	name := ""
	for line := range strings.Lines(strings.ReplaceAll(log, "\r", "")) {
		line = strings.TrimRight(line, "\n")
		if title, ok := strings.CutPrefix(line, "scenario "); ok {
			name = title
			names = append(names, name)
		}
		sections[name] = append(sections[name], line)
	}
	return names, sections
}

// compareLogs fails for every line that differs, for scenarios that one side does not have, and if
// there are not count of them.
func compareLogs(t *testing.T, count int, want, got string, skip func(title string) bool) {
	t.Helper()
	wantNames, wants := scenarioSections(want)
	gotNames, gots := scenarioSections(got)
	wantNames = slices.DeleteFunc(wantNames, skip)
	if !slices.Equal(wantNames, gotNames) {
		t.Errorf("scenarios of upstream %q\nand of go %q", wantNames, gotNames)
	}
	// A file that lost scenarios would still be equal on both sides.
	if len(wantNames) != count {
		t.Errorf("%d scenarios, not %d", len(wantNames), count)
	}
	lines, different := 0, 0
	for _, name := range wantNames {
		w, g := wants[name], gots[name]
		operation := ""
		for i := range max(len(w), len(g)) {
			line := func(lines []string) string {
				return cmp.Or(strings.Join(lines[min(i, len(lines)):min(i+1, len(lines))], ""), "(end)")
			}
			lines++
			if !strings.HasPrefix(line(w), "  ") {
				operation = line(w)
			}
			if line(w) != line(g) {
				if different++; different <= 40 {
					t.Errorf("scenario %q, %q:\nupstream %s\n      go %s", name, operation, line(w), line(g))
				}
			}
		}
	}
	t.Logf("%d scenarios, %d lines, %d different", len(wantNames), lines, different)
}

func (r *scenarioRunner) refusesRect() bool { return slices.Contains(r.refuse, "rect") }

// untilZero reads a text up to the first zero.
func untilZero(units []uint16) string {
	if i := slices.Index(units, 0); i >= 0 {
		units = units[:i]
	}
	return string(utf16.Decode(units))
}

// iconLines describes an icon by its size, the bits of its colors and those of its mask, both as 32 bits
// per pixel. A pixel of the mask is white or black.
func iconLines(width, height, bitsPerPixel int, color, mask []byte) []string {
	h := fnv.New64a()
	h.Write(color)
	lines := []string{fmt.Sprintf("%dx%dx%d %016x", width, height, bitsPerPixel, h.Sum64())}
	if width*height <= 256 {
		var bits strings.Builder
		for i := 0; i < len(mask); i += 4 {
			if mask[i] != 0 {
				bits.WriteByte('1')
			} else {
				bits.WriteByte('0')
			}
		}
		lines = append(lines, "mask "+bits.String())
	}
	return lines
}
