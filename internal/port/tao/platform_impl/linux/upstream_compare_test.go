// Replays real Linux XKB/GDK recordings captured by
// port/reference/linux-keyboard/probe (compiled against unedited tao 0.37.3
// under xvfb-run) and fails on any difference, skip, duplicate, malformed row,
// missing or extra expected key, wrong layout/variant header, or missing
// committed fixture.
//
// Note: EV replay injects the recorded Unicode and group-0 values into the fake
// system interface, so it tests Go translation logic over recorded XKB inputs
// rather than 9,695 live native ABI calls.

package linux

import (
	"bufio"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
)

var expectedLinuxLayouts = []string{"us", "de", "fr", "kr", "es", "us_intl"}
var expectedLinuxLayoutSpec = map[string][2]string{
	"us":      {"us", ""},
	"de":      {"de", ""},
	"fr":      {"fr", ""},
	"kr":      {"kr", ""},
	"es":      {"es", ""},
	"us_intl": {"us", "intl"},
}
var expectedLinuxMods = []string{"none", "shift", "lock", "ctrl", "altgr", "shift_altgr"}
var expectedLinuxEdges = []string{"repeat", "release", "override"}
var expectedLinuxIcons = [][2]int32{{1, 1}, {2, 1}, {3, 3}, {16, 16}, {32, 32}}
var expectedLinuxKeysyms = []RawKey{
	0xff1b, 0xff08, 0xff09, 0xfe20, 0xff0d, 0xffe3, 0xffe4, 0xffe9,
	0xffea, 0xffe1, 0xffe2, 0xffeb, 0xffec, 0xffe7, 0xffe8, 0xffe5,
	0xffbe, 0xffbf, 0xffc0, 0xffc1, 0xffc2, 0xffc3, 0xffc4, 0xffc5,
	0xffc6, 0xffc7, 0xffc8, 0xffc9, 0xffca, 0xffcb, 0xffcc, 0xffcd,
	0xffce, 0xffcf, 0xffd0, 0xffd1, 0xffd2, 0xffd3, 0xffd4, 0xffd5,
	0xff61, 0xff14, 0xff13, 0xff63, 0xffff, 0xff50, 0xff57, 0xff55,
	0xff56, 0xff7f, 0xff52, 0xff54, 0xff51, 0xff53, 0xff0b, 0xff67,
	0x1008ff2b, 0x1008ff40, 0x1008ff41, 0xfe03, 0xffb0, 0xffb1, 0xffb2, 0xffb3,
	0xffb4, 0xffb5, 0xffb6, 0xffb7, 0xffb8, 0xffb9, 0xffab, 0xff9d,
	0xffae, 0xff9f, 0xffaf, 0xff99, 0xff9c, 0xff8d, 0xffbd, 0xff91,
	0xff92, 0xff93, 0xff94, 0xff95, 0xff9e, 0xff96, 0xffaa, 0xff9b,
	0xff9a, 0xff98, 0xffac, 0xff80, 0xffad, 0xff89, 0xff97, 0xff2a,
	0xff27, 0xff23, 0xff22, 0x0, 0x1, 0x1f, 0x20, 0x41,
	0x61, 0x7e, 0x7f, 0xe9, 0xfc, 0x20ac, 0xfe52, 0xff31,
	0x1100, 0xffffffff,
}

func openLinuxMaybeGzip(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		return struct {
			io.Reader
			io.Closer
		}{gz, linuxMultiCloser{gz, f}}, nil
	}
	return f, nil
}

type linuxMultiCloser []io.Closer

func (m linuxMultiCloser) Close() error {
	var first error
	for _, c := range m {
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func linuxEsc(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20 || r == 0x7F:
			fmt.Fprintf(&b, `\u{%x}`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func fmtLinuxGoKeyCode(k tao.KeyCode) string {
	if k.Kind() == tao.KeyCodeKindUnidentified {
		switch n := k.Native().(type) {
		case tao.NativeKeyCodeGtk:
			return fmt.Sprintf("Unidentified:Gtk(%d)", n.Code)
		case tao.NativeKeyCodeWindows:
			return fmt.Sprintf("Unidentified:Windows(%d)", n.Code)
		default:
			return "Unidentified:Unidentified"
		}
	}
	return k.String()
}

func fmtLinuxGoKey(k tao.Key) string {
	switch v := k.(type) {
	case tao.KeyCharacter:
		return "Char(" + linuxEsc(v.Text) + ")"
	case tao.KeyDead:
		if v.Char == nil {
			return "Dead(NONE)"
		}
		return "Dead(" + linuxEsc(string(*v.Char)) + ")"
	case tao.KeyUnidentified:
		if n, ok := v.Native.(tao.NativeKeyCodeGtk); ok {
			return fmt.Sprintf("Unidentified:Gtk(%d)", n.Code)
		}
		return "Unidentified:Unidentified"
	case tao.KeyNamed:
		return "Named:" + v.String()
	default:
		return fmt.Sprintf("Unknown(%T)", k)
	}
}

func fmtLinuxGoLocation(loc tao.KeyLocation) string {
	switch loc {
	case tao.KeyLocationStandard:
		return "Standard"
	case tao.KeyLocationLeft:
		return "Left"
	case tao.KeyLocationRight:
		return "Right"
	case tao.KeyLocationNumpad:
		return "Numpad"
	default:
		return "Unknown"
	}
}

func parseOptHexRune(s string) (rune, error) {
	if s == "" {
		return 0, nil
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, err
	}
	return rune(v), nil
}

func findLinuxCompareFile(dir string) string {
	if p := filepath.Join(dir, "linux_keyboard.tsv"); fileExistsLinux(p) {
		return p
	}
	if p := filepath.Join(dir, "linux_keyboard.tsv.gz"); fileExistsLinux(p) {
		return p
	}
	return ""
}

func fileExistsLinux(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

type linuxCompareCounts struct {
	from, to, rawkey, loc, mod, icon, layouts, ev, edge int
}

func compareLinuxRecording(path string) (linuxCompareCounts, error) {
	var counts linuxCompareCounts
	rc, err := openLinuxMaybeGzip(path)
	if err != nil {
		return counts, fmt.Errorf("open %s: %w", path, err)
	}
	defer rc.Close()

	byName := make(map[string]tao.KeyCode, 200)
	for kind := tao.KeyCodeKind(1); kind < tao.KeyCodeKind(250); kind++ {
		kc := tao.NewKeyCode(kind)
		name := kc.String()
		if strings.HasPrefix(name, "KeyCode(") {
			break
		}
		byName[name] = kc
	}
	byName["Unidentified:Gtk(38)"] = tao.NewKeyCodeUnidentified(tao.NativeKeyCodeGtk{Code: 0x26})
	byName["Unidentified:Windows(30)"] = tao.NewKeyCodeUnidentified(tao.NativeKeyCodeWindows{Code: 0x1E})
	byName["Unidentified:Unidentified"] = tao.NewKeyCodeUnidentified(tao.NativeKeyCodeUnidentified{})

	sys := &fakeLinuxSys{
		unicode: make(map[RawKey]rune),
		keymap:  0x1,
		entries: make(map[uint32]struct {
			keys []KeymapKey
			vals []RawKey
			ok   bool
		}),
	}
	old := gdkKeySys
	gdkKeySys = sys
	ClearKeyStrings()
	defer func() {
		gdkKeySys = old
		ClearKeyStrings()
	}()

	var backend ScancodeBackend
	fromSeen := make(map[uint32]bool, 260)
	toSeen := make(map[string]bool, 180)
	rawSeen := make(map[RawKey]bool, 128)
	locSeen := make(map[RawKey]bool, 128)
	modSeen := make(map[RawKey]bool, 128)
	iconSeen := make(map[[2]int32]bool, 8)
	layoutSeen := make(map[string]bool, 8)
	evSeen := make(map[string]map[string]bool)
	evKeyval := make(map[string]map[string]uint32)
	edgeSeen := make(map[string]bool, 4)
	expModSet := make(map[string]bool, len(expectedLinuxMods))
	for _, m := range expectedLinuxMods {
		expModSet[m] = true
	}
	var diffMsgs []string
	addDiff := func(msg string) { diffMsgs = append(diffMsgs, msg) }

	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for lineNo := 1; sc.Scan(); lineNo++ {
		line := sc.Text()
		if line == "" {
			continue
		}
		p := strings.Split(line, "\t")
		switch p[0] {
		case "FROM":
			if len(p) != 3 {
				return counts, fmt.Errorf("line %d: malformed FROM (%d fields)", lineNo, len(p))
			}
			val, err := strconv.ParseUint(p[1], 0, 32)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad FROM sc %q: %w", lineNo, p[1], err)
			}
			if fromSeen[uint32(val)] {
				return counts, fmt.Errorf("line %d: duplicate FROM %#x", lineNo, val)
			}
			fromSeen[uint32(val)] = true
			got := fmtLinuxGoKeyCode(tao.KeyCodeFromScancode(backend, uint32(val)))
			counts.from++
			if got != p[2] {
				addDiff(fmt.Sprintf("FROM %s: got %s, want %s", p[1], got, p[2]))
			}
		case "TO":
			if len(p) != 3 {
				return counts, fmt.Errorf("line %d: malformed TO (%d fields)", lineNo, len(p))
			}
			if toSeen[p[1]] {
				return counts, fmt.Errorf("line %d: duplicate TO %s", lineNo, p[1])
			}
			toSeen[p[1]] = true
			kc, ok := byName[p[1]]
			if !ok {
				return counts, fmt.Errorf("line %d: unknown TO keycode %q", lineNo, p[1])
			}
			gotSc, gotOK := kc.ToScancode(backend)
			got := "NONE"
			if gotOK {
				got = fmt.Sprintf("0x%02x", gotSc)
			}
			counts.to++
			if got != p[2] {
				addDiff(fmt.Sprintf("TO %s: got %s, want %s", p[1], got, p[2]))
			}
		case "RAWKEY":
			if len(p) != 3 {
				return counts, fmt.Errorf("line %d: malformed RAWKEY (%d fields)", lineNo, len(p))
			}
			kv, err := strconv.ParseUint(p[1], 0, 32)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad RAWKEY %q: %w", lineNo, p[1], err)
			}
			if rawSeen[RawKey(kv)] {
				return counts, fmt.Errorf("line %d: duplicate RAWKEY %#x", lineNo, kv)
			}
			rawSeen[RawKey(kv)] = true
			k, ok := RawKeyToKey(RawKey(kv))
			got := "NONE"
			if ok {
				got = fmtLinuxGoKey(k)
			}
			counts.rawkey++
			if got != p[2] {
				addDiff(fmt.Sprintf("RAWKEY %s: got %s, want %s", p[1], got, p[2]))
			}
		case "LOC":
			if len(p) != 3 {
				return counts, fmt.Errorf("line %d: malformed LOC (%d fields)", lineNo, len(p))
			}
			kv, err := strconv.ParseUint(p[1], 0, 32)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad LOC %q: %w", lineNo, p[1], err)
			}
			if locSeen[RawKey(kv)] {
				return counts, fmt.Errorf("line %d: duplicate LOC %#x", lineNo, kv)
			}
			locSeen[RawKey(kv)] = true
			got := fmtLinuxGoLocation(RawKeyToLocation(RawKey(kv)))
			counts.loc++
			if got != p[2] {
				addDiff(fmt.Sprintf("LOC %s: got %s, want %s", p[1], got, p[2]))
			}
		case "MOD":
			if len(p) != 4 {
				return counts, fmt.Errorf("line %d: malformed MOD (%d fields)", lineNo, len(p))
			}
			hw, err := strconv.ParseUint(p[1], 10, 16)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad MOD hw %q: %w", lineNo, p[1], err)
			}
			kv, err := strconv.ParseUint(p[2], 0, 32)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad MOD kv %q: %w", lineNo, p[2], err)
			}
			wantBits, err := strconv.ParseUint(p[3], 10, 32)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad MOD bits %q: %w", lineNo, p[3], err)
			}
			if modSeen[RawKey(kv)] {
				return counts, fmt.Errorf("line %d: duplicate MOD %#x", lineNo, kv)
			}
			modSeen[RawKey(kv)] = true
			got := GetModifiers(fakeEventKey{hw: uint16(hw), val: RawKey(kv)})
			counts.mod++
			if uint32(got) != uint32(wantBits) {
				addDiff(fmt.Sprintf("MOD %s: got %d, want %d", p[2], got, wantBits))
			}
		case "ICON":
			if len(p) != 4 {
				return counts, fmt.Errorf("line %d: malformed ICON (%d fields)", lineNo, len(p))
			}
			iw, err := strconv.ParseInt(p[1], 10, 32)
			if err != nil || iw <= 0 {
				return counts, fmt.Errorf("line %d: bad ICON w %q", lineNo, p[1])
			}
			ih, err := strconv.ParseInt(p[2], 10, 32)
			if err != nil || ih <= 0 {
				return counts, fmt.Errorf("line %d: bad ICON h %q", lineNo, p[2])
			}
			wantStride, err := strconv.ParseInt(p[3], 10, 32)
			if err != nil || wantStride <= 0 {
				return counts, fmt.Errorf("line %d: bad ICON stride %q", lineNo, p[3])
			}
			ikey := [2]int32{int32(iw), int32(ih)}
			if iconSeen[ikey] {
				return counts, fmt.Errorf("line %d: duplicate ICON %dx%d", lineNo, iw, ih)
			}
			iconSeen[ikey] = true
			rgba := make([]byte, int(iw)*int(ih)*4)
			icon, err := FromRGBA(rgba, uint32(iw), uint32(ih))
			if err != nil {
				return counts, fmt.Errorf("line %d: FromRGBA failed: %v", lineNo, err)
			}
			counts.icon++
			if icon.RowStride() != int32(wantStride) {
				addDiff(fmt.Sprintf("ICON %dx%d stride: got %d, want %d", iw, ih, icon.RowStride(), wantStride))
			}
		case "LAYOUT":
			if len(p) != 4 {
				return counts, fmt.Errorf("line %d: malformed LAYOUT (%d fields)", lineNo, len(p))
			}
			spec, ok := expectedLinuxLayoutSpec[p[1]]
			if !ok {
				return counts, fmt.Errorf("line %d: unexpected LAYOUT tag %q", lineNo, p[1])
			}
			if p[2] != spec[0] || p[3] != spec[1] {
				return counts, fmt.Errorf("line %d: LAYOUT %s has layout=%q variant=%q, want layout=%q variant=%q", lineNo, p[1], p[2], p[3], spec[0], spec[1])
			}
			if layoutSeen[p[1]] {
				return counts, fmt.Errorf("line %d: duplicate LAYOUT %s", lineNo, p[1])
			}
			layoutSeen[p[1]] = true
			evSeen[p[1]] = make(map[string]bool, 248*len(expectedLinuxMods))
			evKeyval[p[1]] = make(map[string]uint32, 248*len(expectedLinuxMods))
			counts.layouts++
		case "EV":
			if len(p) != 17 {
				return counts, fmt.Errorf("line %d: malformed EV (%d fields)", lineNo, len(p))
			}
			tag := p[1]
			if !layoutSeen[tag] {
				return counts, fmt.Errorf("line %d: EV for unknown layout %s", lineNo, tag)
			}
			hw, err := strconv.ParseUint(p[2], 10, 16)
			if err != nil || hw < 8 || hw > 255 {
				return counts, fmt.Errorf("line %d: bad EV hw %q", lineNo, p[2])
			}
			mtag := p[3]
			if !expModSet[mtag] {
				return counts, fmt.Errorf("line %d: unknown EV modifier tag %q", lineNo, mtag)
			}
			ekey := fmt.Sprintf("%d:%s", hw, mtag)
			if evSeen[tag][ekey] {
				return counts, fmt.Errorf("line %d: duplicate EV %s %s", lineNo, tag, ekey)
			}
			evSeen[tag][ekey] = true

			evKV, err := strconv.ParseUint(p[4], 0, 32)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad EV keyval %q: %w", lineNo, p[4], err)
			}
			evKeyval[tag][ekey] = uint32(evKV)
			evU, err := parseOptHexRune(p[6])
			if err != nil {
				return counts, fmt.Errorf("line %d: bad EV ev_u %q: %w", lineNo, p[6], err)
			}
			g0U, err := parseOptHexRune(p[7])
			if err != nil {
				return counts, fmt.Errorf("line %d: bad EV g0l0_u %q: %w", lineNo, p[7], err)
			}
			sys.unicode[RawKey(evKV)] = evU
			if p[5] == "NONE" {
				delete(sys.entries, uint32(hw))
			} else {
				g0KV, err := strconv.ParseUint(p[5], 0, 32)
				if err != nil {
					return counts, fmt.Errorf("line %d: bad EV g0l0 %q: %w", lineNo, p[5], err)
				}
				sys.unicode[RawKey(g0KV)] = g0U
				sys.entries[uint32(hw)] = struct {
					keys []KeymapKey
					vals []RawKey
					ok   bool
				}{
					keys: []KeymapKey{{Keycode: uint32(hw), Group: 0, Level: 0}},
					vals: []RawKey{RawKey(g0KV)},
					ok:   true,
				}
			}

			ev, ok := MakeKeyEvent(fakeEventKey{hw: uint16(hw), val: RawKey(evKV)}, false, nil, tao.ElementStatePressed)
			counts.ev++
			if p[8] == "NONE" {
				if ok {
					addDiff(fmt.Sprintf("EV %s %s: got SOME(%+v), want NONE", tag, ekey, ev))
				}
				continue
			}
			if p[8] != "SOME" {
				return counts, fmt.Errorf("line %d: bad EV kind %q", lineNo, p[8])
			}
			if !ok {
				addDiff(fmt.Sprintf("EV %s %s: got NONE, want SOME phys=%s lk=%s", tag, ekey, p[9], p[10]))
				continue
			}
			gotPhys := fmtLinuxGoKeyCode(ev.PhysicalKey)
			gotLK := fmtLinuxGoKey(ev.LogicalKey)
			gotLoc := fmtLinuxGoLocation(ev.Location)
			gotSt := "Released"
			if ev.State == tao.ElementStatePressed {
				gotSt = "Pressed"
			}
			gotTxt := "NONE"
			if ev.Text != nil {
				gotTxt = linuxEsc(*ev.Text)
			}
			gotAll := "NONE"
			if s, ok := ev.TextWithAllModifiers(); ok {
				gotAll = linuxEsc(s)
			}
			gotKWM := fmtLinuxGoKey(ev.KeyWithoutModifiers())
			if gotPhys != p[9] || gotLK != p[10] || gotLoc != p[11] || gotSt != p[12] ||
				fmt.Sprint(ev.Repeat) != p[13] || gotTxt != p[14] || gotAll != p[15] || gotKWM != p[16] {
				addDiff(fmt.Sprintf("EV %s %s: got phys=%s lk=%s loc=%s st=%s rep=%v txt=%s all=%s kwm=%s want %s",
					tag, ekey, gotPhys, gotLK, gotLoc, gotSt, ev.Repeat, gotTxt, gotAll, gotKWM, strings.Join(p[9:], " ")))
			}
		case "EDGE":
			if len(p) != 11 {
				return counts, fmt.Errorf("line %d: malformed EDGE (%d fields)", lineNo, len(p))
			}
			ename := p[1]
			if edgeSeen[ename] {
				return counts, fmt.Errorf("line %d: duplicate EDGE %s", lineNo, ename)
			}
			edgeSeen[ename] = true
			sys.unicode['A'] = 'A'
			sys.unicode['a'] = 'a'
			sys.entries[38] = struct {
				keys []KeymapKey
				vals []RawKey
				ok   bool
			}{
				keys: []KeymapKey{{Keycode: 38, Group: 0, Level: 0}},
				vals: []RawKey{'a'},
				ok:   true,
			}
			var isRep bool
			var ovr *tao.KeyCode
			st := tao.ElementStatePressed
			switch ename {
			case "repeat":
				isRep = true
			case "release":
				st = tao.ElementStateReleased
			case "override":
				ent := tao.NewKeyCode(tao.KeyCodeKindEnter)
				ovr = &ent
			default:
				return counts, fmt.Errorf("line %d: unknown EDGE %q", lineNo, ename)
			}
			ev, ok := MakeKeyEvent(fakeEventKey{hw: 38, val: 'A'}, isRep, ovr, st)
			counts.edge++
			if !ok {
				addDiff(fmt.Sprintf("EDGE %s: got NONE", ename))
				continue
			}
			gotPhys := fmtLinuxGoKeyCode(ev.PhysicalKey)
			gotLK := fmtLinuxGoKey(ev.LogicalKey)
			gotLoc := fmtLinuxGoLocation(ev.Location)
			gotSt := "Released"
			if ev.State == tao.ElementStatePressed {
				gotSt = "Pressed"
			}
			gotTxt := "NONE"
			if ev.Text != nil {
				gotTxt = linuxEsc(*ev.Text)
			}
			gotAll := "NONE"
			if s, ok := ev.TextWithAllModifiers(); ok {
				gotAll = linuxEsc(s)
			}
			gotKWM := fmtLinuxGoKey(ev.KeyWithoutModifiers())
			if gotPhys != p[3] || gotLK != p[4] || gotLoc != p[5] || gotSt != p[6] ||
				fmt.Sprint(ev.Repeat) != p[7] || gotTxt != p[8] || gotAll != p[9] || gotKWM != p[10] {
				addDiff(fmt.Sprintf("EDGE %s: got phys=%s lk=%s loc=%s st=%s rep=%v txt=%s all=%s kwm=%s want %s",
					ename, gotPhys, gotLK, gotLoc, gotSt, ev.Repeat, gotTxt, gotAll, gotKWM, strings.Join(p[3:], " ")))
			}
		default:
			return counts, fmt.Errorf("line %d: unknown record kind %q", lineNo, p[0])
		}
	}
	if err := sc.Err(); err != nil {
		return counts, fmt.Errorf("scan %s: %w", path, err)
	}

	// Independent expected coverage checks: exact key sets per section.
	if len(fromSeen) != 258 {
		return counts, fmt.Errorf("expected 258 unique FROM rows (0x00..0xFF + 2 out-of-range), got %d", len(fromSeen))
	}
	for scv := uint32(0); scv <= 0xFF; scv++ {
		if !fromSeen[scv] {
			return counts, fmt.Errorf("missing FROM %#04x", scv)
		}
	}
	for _, scv := range []uint32{0x10026, 0xFFFFFFFF} {
		if !fromSeen[scv] {
			return counts, fmt.Errorf("missing out-of-range FROM %#x", scv)
		}
	}

	expTo := make(map[string]bool, 160)
	for scv := uint32(0); scv <= 0xFF; scv++ {
		kc := tao.KeyCodeFromScancode(backend, scv)
		if kc.Kind() == tao.KeyCodeKindUnidentified {
			continue
		}
		expTo[fmtLinuxGoKeyCode(kc)] = true
	}
	expTo["Unidentified:Gtk(38)"] = true
	expTo["Unidentified:Windows(30)"] = true
	expTo["Unidentified:Unidentified"] = true
	if len(toSeen) != len(expTo) {
		return counts, fmt.Errorf("TO key count mismatch: got %d, want %d", len(toSeen), len(expTo))
	}
	for name := range expTo {
		if !toSeen[name] {
			return counts, fmt.Errorf("missing TO %s", name)
		}
	}
	for name := range toSeen {
		if !expTo[name] {
			return counts, fmt.Errorf("unexpected TO %s", name)
		}
	}

	expKeysyms := make(map[RawKey]bool, len(expectedLinuxKeysyms))
	for _, kv := range expectedLinuxKeysyms {
		expKeysyms[kv] = true
		if !rawSeen[kv] {
			return counts, fmt.Errorf("missing RAWKEY %#x", kv)
		}
		if !locSeen[kv] {
			return counts, fmt.Errorf("missing LOC %#x", kv)
		}
		if !modSeen[kv] {
			return counts, fmt.Errorf("missing MOD %#x", kv)
		}
	}
	for kv := range rawSeen {
		if !expKeysyms[kv] {
			return counts, fmt.Errorf("unexpected RAWKEY %#x", kv)
		}
	}
	for kv := range locSeen {
		if !expKeysyms[kv] {
			return counts, fmt.Errorf("unexpected LOC %#x", kv)
		}
	}
	for kv := range modSeen {
		if !expKeysyms[kv] {
			return counts, fmt.Errorf("unexpected MOD %#x", kv)
		}
	}

	if len(iconSeen) != len(expectedLinuxIcons) {
		return counts, fmt.Errorf("ICON count mismatch: got %d, want %d", len(iconSeen), len(expectedLinuxIcons))
	}
	for _, dim := range expectedLinuxIcons {
		if !iconSeen[dim] {
			return counts, fmt.Errorf("missing ICON %dx%d", dim[0], dim[1])
		}
	}
	if len(edgeSeen) != len(expectedLinuxEdges) {
		return counts, fmt.Errorf("EDGE count mismatch: got %d, want %d", len(edgeSeen), len(expectedLinuxEdges))
	}
	for _, ename := range expectedLinuxEdges {
		if !edgeSeen[ename] {
			return counts, fmt.Errorf("missing EDGE %s", ename)
		}
	}
	expLayouts := make(map[string]bool, len(expectedLinuxLayouts))
	for _, tag := range expectedLinuxLayouts {
		expLayouts[tag] = true
		if !layoutSeen[tag] {
			return counts, fmt.Errorf("missing required layout %s", tag)
		}
		for hw := 8; hw <= 255; hw++ {
			for _, mtag := range expectedLinuxMods {
				ekey := fmt.Sprintf("%d:%s", hw, mtag)
				if !evSeen[tag][ekey] {
					return counts, fmt.Errorf("layout %s missing EV %s", tag, ekey)
				}
			}
		}
		wantEV := (255 - 8 + 1) * len(expectedLinuxMods)
		if len(evSeen[tag]) != wantEV {
			return counts, fmt.Errorf("layout %s has %d EV rows, expected %d", tag, len(evSeen[tag]), wantEV)
		}
	}
	for tag := range layoutSeen {
		if !expLayouts[tag] {
			return counts, fmt.Errorf("unexpected layout %s", tag)
		}
	}
	// Sanity-check distinct XKB layout signatures so mislabelled US data fails.
	layoutSigs := []struct {
		tag  string
		ekey string
		want uint32
	}{
		{"us", "29:none", 'y'},
		{"us", "52:none", 'z'},
		{"de", "29:none", 'z'},
		{"de", "52:none", 'y'},
		{"fr", "24:none", 'a'},
		{"fr", "38:none", 'q'},
		{"es", "47:none", 0xf1},        // ñ
		{"us_intl", "48:none", 0xfe51}, // dead_acute
	}
	for _, sig := range layoutSigs {
		if got := evKeyval[sig.tag][sig.ekey]; got != sig.want {
			return counts, fmt.Errorf("layout %s signature %s got keyval %#x, want %#x", sig.tag, sig.ekey, got, sig.want)
		}
	}
	if len(diffMsgs) > 0 {
		limit := len(diffMsgs)
		if limit > 25 {
			limit = 25
		}
		return counts, fmt.Errorf("found %d total differences:\n%s", len(diffMsgs), strings.Join(diffMsgs[:limit], "\n"))
	}
	return counts, nil
}

func TestUpstreamLinuxKeyboardCompare(t *testing.T) {
	dir := os.Getenv("L_COMPARE_DIR")
	if dir == "" {
		dir = "testdata"
	}
	path := findLinuxCompareFile(dir)
	if path == "" {
		t.Fatalf("missing linux_keyboard.tsv(.gz) in %s", dir)
	}
	counts, err := compareLinuxRecording(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("matched from=%d to=%d rawkey=%d loc=%d mod=%d icon=%d ev=%d edge=%d (total=%d) across %d layouts with 0 differences",
		counts.from, counts.to, counts.rawkey, counts.loc, counts.mod, counts.icon, counts.ev, counts.edge,
		counts.from+counts.to+counts.rawkey+counts.loc+counts.mod+counts.icon+counts.ev+counts.edge, counts.layouts)
}

func TestUpstreamLinuxCompareRejectsIncompleteAndCorrupted(t *testing.T) {
	path := findLinuxCompareFile("testdata")
	if path == "" {
		t.Fatalf("missing committed fixture linux_keyboard.tsv(.gz) in testdata")
	}
	rc, err := openLinuxMaybeGzip(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	orig := string(raw)
	lines := strings.Split(strings.TrimSuffix(orig, "\n"), "\n")

	runCase := func(name, content string) {
		t.Run(name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "linux_keyboard.tsv")
			if err := os.WriteFile(f, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := compareLinuxRecording(f)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", name)
			}
			if errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected missing file error: %v", err)
			}
		})
	}

	runCase("empty_file", "")
	runCase("malformed_row", orig+"BAD_ROW\t1\n")

	var noUSIntl []string
	for _, ln := range lines {
		if strings.Contains(ln, "\tus_intl\t") {
			continue
		}
		noUSIntl = append(noUSIntl, ln)
	}
	runCase("missing_layout_us_intl", strings.Join(noUSIntl, "\n")+"\n")

	lastEV := append([]string(nil), lines...)
	for i := len(lastEV) - 1; i >= 0; i-- {
		if strings.HasPrefix(lastEV[i], "EV\t") {
			lastEV = append(lastEV[:i], lastEV[i+1:]...)
			break
		}
	}
	runCase("last_ev_deleted", strings.Join(lastEV, "\n")+"\n")

	var midEV []string
	evIdx := 0
	for _, ln := range lines {
		if strings.HasPrefix(ln, "EV\t") {
			evIdx++
			if evIdx == 500 {
				continue
			}
		}
		midEV = append(midEV, ln)
	}
	runCase("middle_ev_deleted", strings.Join(midEV, "\n")+"\n")

	var doubled []string
	did := false
	for _, ln := range lines {
		doubled = append(doubled, ln)
		if !did && strings.HasPrefix(ln, "EV\t") {
			doubled = append(doubled, ln)
			did = true
		}
	}
	runCase("doubled_ev_row", strings.Join(doubled, "\n")+"\n")

	mut := append([]string(nil), lines...)
	for i, ln := range mut {
		if strings.HasPrefix(ln, "FROM\t0x26\t") {
			mut[i] = "FROM\t0x26\tKeyZ"
			break
		}
	}
	runCase("mutated_from_row", strings.Join(mut, "\n")+"\n")

	// Additional regressions from review: single removed TO, single removed RAWKEY/LOC/MOD,
	// changed modifier tag, and US data relabelled as de.
	removeFirst := func(prefix string) string {
		out := make([]string, 0, len(lines))
		removed := false
		for _, ln := range lines {
			if !removed && strings.HasPrefix(ln, prefix) {
				removed = true
				continue
			}
			out = append(out, ln)
		}
		return strings.Join(out, "\n") + "\n"
	}
	runCase("single_to_removed", removeFirst("TO\t"))
	runCase("single_rawkey_removed", removeFirst("RAWKEY\t"))
	runCase("single_loc_removed", removeFirst("LOC\t"))
	runCase("single_mod_removed", removeFirst("MOD\t"))
	runCase("one_each_rawkey_loc_mod_removed", func() string {
		skip := map[string]bool{"RAWKEY\t": false, "LOC\t": false, "MOD\t": false}
		out := make([]string, 0, len(lines))
		for _, ln := range lines {
			dropped := false
			for p, done := range skip {
				if !done && strings.HasPrefix(ln, p) {
					skip[p] = true
					dropped = true
					break
				}
			}
			if !dropped {
				out = append(out, ln)
			}
		}
		return strings.Join(out, "\n") + "\n"
	}())

	badMod := append([]string(nil), lines...)
	for i, ln := range badMod {
		if strings.HasPrefix(ln, "EV\tus\t38\tnone\t") {
			badMod[i] = strings.Replace(ln, "\tnone\t", "\tmissing\t", 1)
			break
		}
	}
	runCase("changed_mod_tag_to_missing", strings.Join(badMod, "\n")+"\n")

	// Replace German data with US data labelled de (with LAYOUT de us header).
	var deAsUSHeader []string
	var usEvs []string
	for _, ln := range lines {
		if strings.HasPrefix(ln, "EV\tus\t") {
			usEvs = append(usEvs, "EV\tde\t"+strings.TrimPrefix(ln, "EV\tus\t"))
		}
	}
	for _, ln := range lines {
		if ln == "LAYOUT\tde\tde\t" {
			deAsUSHeader = append(deAsUSHeader, "LAYOUT\tde\tus\t")
			continue
		}
		if strings.HasPrefix(ln, "EV\tde\t") {
			continue
		}
		deAsUSHeader = append(deAsUSHeader, ln)
	}
	deAsUSHeader = append(deAsUSHeader, usEvs...)
	runCase("de_relabelled_us_with_bad_header", strings.Join(deAsUSHeader, "\n")+"\n")

	// Replace German data with US data keeping LAYOUT de de header.
	var deAsUSData []string
	for _, ln := range lines {
		if strings.HasPrefix(ln, "EV\tde\t") {
			continue
		}
		deAsUSData = append(deAsUSData, ln)
	}
	deAsUSData = append(deAsUSData, usEvs...)
	runCase("de_relabelled_us_good_header", strings.Join(deAsUSData, "\n")+"\n")
	runCase("surplus_icon_row", orig+"ICON\t4\t4\t16\n")
}
