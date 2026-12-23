// Replays real macOS NSEvent and Carbon layout recordings captured by
// port/reference/macos-keyboard/probe (compiled against unedited tao 0.37.3)
// and fails on any difference, skip, duplicate, malformed row, missing expected
// coverage, retain-count mismatch, or missing committed fixture.

package macos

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
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/tao"
)

var expectedMacLayoutTags = []string{
	"abc", "uk", "de", "fr", "es", "pl", "trq", "ru", "el",
	"ar", "he", "ko", "de_ch", "abc_ext", "ca_csa", "dvorak",
}

// ja is an IME input source on macOS 26 runners rather than a static
// UnicodeKeyLayoutData layout resource, so the probe records LAYOUT_SKIP ja.
const expectedMacSkippedLayoutTag = "ja"
const expectedMacSkippedLayoutCandidates = "com.apple.keylayout.Kotoeri.Japanese|com.apple.inputmethod.Kotoeri.RomajiTyping.Japanese|com.apple.keylayout.JIS"

var expectedMacExtraTags = []string{"f21", "f22", "f23", "f24", "other", "empty"}

func openMacMaybeGzip(path string) (io.ReadCloser, error) {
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
		}{gz, macMultiCloser{gz, f}}, nil
	}
	return f, nil
}

type macMultiCloser []io.Closer

func (m macMultiCloser) Close() error {
	var first error
	for _, c := range m {
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func macEsc(s string) string {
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

func parseHexU16List(s string) []uint16 {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]uint16, 0, len(parts))
	for _, p := range parts {
		v, err := strconv.ParseUint(p, 16, 16)
		if err != nil {
			continue
		}
		out = append(out, uint16(v))
	}
	return out
}

func decodeUTF16Hex(s string) string {
	units := parseHexU16List(s)
	if len(units) == 0 {
		return ""
	}
	return string(utf16.Decode(units))
}

func fmtMacGoKeyCode(k tao.KeyCode) string {
	if k.Kind() == tao.KeyCodeKindUnidentified {
		if n, ok := k.Native().(tao.NativeKeyCodeMacOS); ok {
			return fmt.Sprintf("Unidentified:MacOS(%d)", n.Code)
		}
		return "Unidentified:Unidentified"
	}
	return k.String()
}

func fmtMacGoKey(k tao.Key) (logical, text string) {
	if s, ok := k.ToText(); ok {
		text = macEsc(s)
	} else {
		text = "NONE"
	}
	switch v := k.(type) {
	case tao.KeyCharacter:
		return "Char(" + macEsc(v.Text) + ")", text
	case tao.KeyDead:
		if v.Char == nil {
			return "Dead(NONE)", text
		}
		return "Dead(" + macEsc(string(*v.Char)) + ")", text
	case tao.KeyUnidentified:
		if n, ok := v.Native.(tao.NativeKeyCodeMacOS); ok {
			return fmt.Sprintf("Unidentified:MacOS(%d)", n.Code), text
		}
		return "Unidentified:Unidentified", text
	case tao.KeyNamed:
		return "Named:" + v.String(), text
	default:
		return fmt.Sprintf("Unknown(%T)", k), text
	}
}

func fmtMacGoLocation(loc tao.KeyLocation) string {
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

type recordedDisp struct {
	rc    int32
	units []uint16
}

type replayMacKeySys struct {
	kbdType  uint8
	disp     map[string]map[uint16]recordedDisp
	curTag   string
	releases int
}

func (r *replayMacKeySys) TISCopyCurrentKeyboardLayoutInputSource() uintptr { return 0x101 }
func (r *replayMacKeySys) TISGetInputSourcePropertyUnicodeKeyLayoutData(uintptr) uintptr {
	return 0x202
}
func (r *replayMacKeySys) CFDataGetBytePtr(p uintptr) uintptr { return p }
func (r *replayMacKeySys) CFRelease(p uintptr) {
	if p != 0 {
		r.releases++
	}
}
func (r *replayMacKeySys) LMGetKbdType() uint8 { return r.kbdType }
func (r *replayMacKeySys) UCKeyTranslate(_ uintptr, vk uint16, action uint16, mods uint32, kbdType uint32, opts uint32, dead *uint32, out []uint16) (int, int32) {
	if action != 3 || mods != 0 || opts != 1 || uint8(kbdType) != r.kbdType || dead == nil || *dead != 0 {
		return 0, -999
	}
	m := r.disp[r.curTag]
	if m == nil {
		return 0, -50
	}
	d, ok := m[vk]
	if !ok {
		return 0, -50
	}
	if d.rc != 0 {
		return 0, d.rc
	}
	n := copy(out, d.units)
	return n, 0
}

func findMacCompareFile(dir string) string {
	if p := filepath.Join(dir, "macos_keyboard.tsv"); fileExistsMac(p) {
		return p
	}
	if p := filepath.Join(dir, "macos_keyboard.tsv.gz"); fileExistsMac(p) {
		return p
	}
	return ""
}

func fileExistsMac(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

type macCompareCounts struct {
	from, to, codekey, extra, layouts, ev, edge, retainOK int
	currentInfo                                           string
}

func compareMacOSRecording(path string) (macCompareCounts, error) {
	var counts macCompareCounts
	rc, err := openMacMaybeGzip(path)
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
	byName["Unidentified:MacOS(94)"] = tao.NewKeyCodeUnidentified(tao.NativeKeyCodeMacOS{Code: 0x5E})

	extraInputs := map[string]string{
		"f21":   "\uf718",
		"f22":   "\uf719",
		"f23":   "\uf71a",
		"f24":   "\uf71b",
		"other": "a",
		"empty": "",
	}

	sys := &replayMacKeySys{
		disp: make(map[string]map[uint16]recordedDisp),
	}
	old := macKeySys
	macKeySys = sys
	ClearKeyStrings()
	defer func() {
		macKeySys = old
		ClearKeyStrings()
	}()

	var backend ScancodeBackend
	var expToSeq []string
	for scv := uint32(0); scv <= 0xFF; scv++ {
		kc := tao.KeyCodeFromScancode(backend, scv)
		if kc.Kind() == tao.KeyCodeKindUnidentified {
			continue
		}
		expToSeq = append(expToSeq, fmtMacGoKeyCode(kc))
	}
	// The probe also emits one Unidentified(MacOS(0x5E)) fallback row at the end.
	expToSeq = append(expToSeq, "Unidentified:MacOS(94)")
	fromSeen := make(map[uint32]bool, 256)
	var toSeq []string
	var ckSeq []string
	extraSeen := make(map[string]bool, 8)
	layoutSeen := make(map[string]bool, len(expectedMacLayoutTags))
	sawExpectedSkipJA := false
	dispSeen := make(map[string]map[uint16]bool)
	evSeen := make(map[string]map[[2]uint16]bool)
	edgeSeen := make(map[string]bool, 8)
	retainSeen := make(map[string]bool, len(expectedMacLayoutTags))
	curDispSeen := make(map[uint16]bool, 128)
	hasCurLayout := false
	curDispExpected := 0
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
		case "LAYOUT_SKIP":
			if len(p) != 3 || p[1] != expectedMacSkippedLayoutTag || p[2] != expectedMacSkippedLayoutCandidates || sawExpectedSkipJA {
				return counts, fmt.Errorf("line %d: skipped layout recorded: %s", lineNo, line)
			}
			sawExpectedSkipJA = true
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
			got := fmtMacGoKeyCode(tao.KeyCodeFromScancode(backend, uint32(val)))
			counts.from++
			if got != p[2] {
				addDiff(fmt.Sprintf("FROM %s: got %s, want %s", p[1], got, p[2]))
			}
		case "TO":
			if len(p) != 3 {
				return counts, fmt.Errorf("line %d: malformed TO (%d fields)", lineNo, len(p))
			}
			// Keep every TO row in order: tao maps both 0x0a and 0x32 to Backquote.
			toSeq = append(toSeq, p[1])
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
		case "CODEKEY":
			if len(p) != 3 {
				return counts, fmt.Errorf("line %d: malformed CODEKEY (%d fields)", lineNo, len(p))
			}
			// Keep every CODEKEY row in order alongside TO (both 0x0a and 0x32 emit Backquote).
			ckSeq = append(ckSeq, p[1])
			kc, ok := byName[p[1]]
			if !ok {
				return counts, fmt.Errorf("line %d: unknown CODEKEY keycode %q", lineNo, p[1])
			}
			got, _ := fmtMacGoKey(CodeToKey(kc, 0x7F))
			counts.codekey++
			if got != p[2] {
				addDiff(fmt.Sprintf("CODEKEY %s: got %s, want %s", p[1], got, p[2]))
			}
		case "EXTRA":
			if len(p) != 3 {
				return counts, fmt.Errorf("line %d: malformed EXTRA (%d fields)", lineNo, len(p))
			}
			if extraSeen[p[1]] {
				return counts, fmt.Errorf("line %d: duplicate EXTRA %s", lineNo, p[1])
			}
			in, ok := extraInputs[p[1]]
			if !ok {
				return counts, fmt.Errorf("line %d: unknown EXTRA tag %q", lineNo, p[1])
			}
			extraSeen[p[1]] = true
			got := fmtMacGoKeyCode(ExtraFunctionKeyToCode(0x42, in))
			counts.extra++
			if got != p[2] {
				addDiff(fmt.Sprintf("EXTRA %s: got %s, want %s", p[1], got, p[2]))
			}
		case "CURRENT_DISP":
			if len(p) != 4 {
				return counts, fmt.Errorf("line %d: malformed CURRENT_DISP (%d fields)", lineNo, len(p))
			}
			scv, err := strconv.ParseUint(p[1], 10, 16)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad CURRENT_DISP sc %q: %w", lineNo, p[1], err)
			}
			if curDispSeen[uint16(scv)] {
				return counts, fmt.Errorf("line %d: duplicate CURRENT_DISP sc=%d", lineNo, scv)
			}
			curDispSeen[uint16(scv)] = true
		case "CURRENT_LAYOUT":
			if len(p) != 7 {
				return counts, fmt.Errorf("line %d: malformed CURRENT_LAYOUT (%d fields)", lineNo, len(p))
			}
			if hasCurLayout {
				return counts, fmt.Errorf("line %d: duplicate CURRENT_LAYOUT", lineNo)
			}
			hasCurLayout = true
			if p[4] != p[5] {
				return counts, fmt.Errorf("CURRENT_LAYOUT %s retain leak: %s -> %s", p[1], p[4], p[5])
			}
			n, err := strconv.Atoi(p[6])
			if err != nil || n < 0 {
				return counts, fmt.Errorf("line %d: bad CURRENT_LAYOUT dispRows %q", lineNo, p[6])
			}
			curDispExpected = n
			counts.currentInfo = fmt.Sprintf("runner current layout: %s (%s) kbdType=%s retain=%s->%s dispRows=%s", p[1], p[2], p[3], p[4], p[5], p[6])
		case "LAYOUT":
			if len(p) != 5 {
				return counts, fmt.Errorf("line %d: malformed LAYOUT (%d fields)", lineNo, len(p))
			}
			if layoutSeen[p[1]] {
				return counts, fmt.Errorf("line %d: duplicate LAYOUT %s", lineNo, p[1])
			}
			kt, err := strconv.ParseUint(p[4], 10, 8)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad LAYOUT kbdType %q: %w", lineNo, p[4], err)
			}
			layoutSeen[p[1]] = true
			sys.kbdType = uint8(kt)
			sys.disp[p[1]] = make(map[uint16]recordedDisp, 128)
			dispSeen[p[1]] = make(map[uint16]bool, 128)
			evSeen[p[1]] = make(map[[2]uint16]bool, 2048)
			counts.layouts++
		case "DISP":
			if len(p) != 5 {
				return counts, fmt.Errorf("line %d: malformed DISP (%d fields)", lineNo, len(p))
			}
			if !layoutSeen[p[1]] {
				return counts, fmt.Errorf("line %d: DISP for unknown/unseen layout %s", lineNo, p[1])
			}
			scv, err := strconv.ParseUint(p[2], 10, 16)
			if err != nil || scv > 0x7F {
				return counts, fmt.Errorf("line %d: bad DISP sc %q", lineNo, p[2])
			}
			rcv, err := strconv.ParseInt(p[3], 10, 32)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad DISP rc %q: %w", lineNo, p[3], err)
			}
			if dispSeen[p[1]][uint16(scv)] {
				return counts, fmt.Errorf("line %d: duplicate DISP %s sc=%d", lineNo, p[1], scv)
			}
			dispSeen[p[1]][uint16(scv)] = true
			sys.disp[p[1]][uint16(scv)] = recordedDisp{rc: int32(rcv), units: parseHexU16List(p[4])}
		case "RETAIN_OK":
			if len(p) != 4 {
				return counts, fmt.Errorf("line %d: malformed RETAIN_OK (%d fields)", lineNo, len(p))
			}
			if !layoutSeen[p[1]] {
				return counts, fmt.Errorf("line %d: RETAIN_OK for unknown layout %s", lineNo, p[1])
			}
			if retainSeen[p[1]] {
				return counts, fmt.Errorf("line %d: duplicate RETAIN_OK %s", lineNo, p[1])
			}
			if p[2] != p[3] {
				return counts, fmt.Errorf("RETAIN_OK %s retain leak: %s -> %s", p[1], p[2], p[3])
			}
			retainSeen[p[1]] = true
			counts.retainOK++
		case "EV", "EDGE":
			if len(p) != 16 {
				return counts, fmt.Errorf("line %d: malformed %s (%d fields)", lineNo, p[0], len(p))
			}
			tag := p[1]
			if !layoutSeen[tag] {
				return counts, fmt.Errorf("line %d: %s for unknown/unseen layout %s", lineNo, p[0], tag)
			}
			scv, err := strconv.ParseUint(p[2], 10, 16)
			if err != nil || scv > 0x7F {
				return counts, fmt.Errorf("line %d: bad %s sc %q", lineNo, p[0], p[2])
			}
			modBits, err := strconv.ParseUint(p[3], 10, 32)
			if err != nil || modBits >= 16 {
				return counts, fmt.Errorf("line %d: bad %s modBits %q", lineNo, p[0], p[3])
			}
			flBits, err := strconv.ParseUint(p[6], 10, 8)
			if err != nil || flBits > 7 {
				return counts, fmt.Errorf("line %d: bad %s flags %q", lineNo, p[0], p[6])
			}
			wantMods, err := strconv.ParseUint(p[15], 10, 32)
			if err != nil {
				return counts, fmt.Errorf("line %d: bad %s mods %q: %w", lineNo, p[0], p[15], err)
			}
			if p[0] == "EV" {
				ekey := [2]uint16{uint16(scv), uint16(modBits)}
				if evSeen[tag][ekey] {
					return counts, fmt.Errorf("line %d: duplicate EV %s sc=%d mod=%d", lineNo, tag, scv, modBits)
				}
				evSeen[tag][ekey] = true
			} else {
				ek := fmt.Sprintf("%d:%d:%d:%s", scv, modBits, flBits, p[7])
				if edgeSeen[ek] {
					return counts, fmt.Errorf("line %d: duplicate EDGE %s", lineNo, ek)
				}
				edgeSeen[ek] = true
			}

			chars := decodeUTF16Hex(p[4])
			charsIg := decodeUTF16Hex(p[5])
			isPress := flBits&4 != 0
			isRepeat := flBits&2 != 0
			inIME := flBits&1 != 0
			var override *tao.KeyCode
			if p[0] == "EDGE" && p[7] == "Enter" && scv == 0 {
				ent := tao.NewKeyCode(tao.KeyCodeKindEnter)
				override = &ent
			}
			sys.curTag = tag
			ns := fakeNSEvent{
				keyCode: uint16(scv),
				chars:   chars,
				charsIg: charsIg,
				flags:   rustFlagsToNS(uint32(modBits)),
			}
			ev := CreateKeyEvent(ns, isPress, isRepeat, inIME, override)
			gotMods := uint32(EventMods(ns))
			gotPhys := fmtMacGoKeyCode(ev.PhysicalKey)
			gotLK, _ := fmtMacGoKey(ev.LogicalKey)
			gotLoc := fmtMacGoLocation(ev.Location)
			gotState := "Released"
			if ev.State == tao.ElementStatePressed {
				gotState = "Pressed"
			}
			gotTxt := "NONE"
			if ev.Text != nil {
				gotTxt = macEsc(*ev.Text)
			}
			gotTxtAll := "NONE"
			if s, ok := ev.TextWithAllModifiers(); ok {
				gotTxtAll = macEsc(s)
			}
			gotKWM, _ := fmtMacGoKey(ev.KeyWithoutModifiers())

			if p[0] == "EV" {
				counts.ev++
			} else {
				counts.edge++
			}
			if gotPhys != p[7] || gotLK != p[8] || gotLoc != p[9] || gotState != p[10] ||
				fmt.Sprint(ev.Repeat) != p[11] || gotTxt != p[12] || gotTxtAll != p[13] ||
				gotKWM != p[14] || gotMods != uint32(wantMods) {
				addDiff(fmt.Sprintf("%s %s sc=%d mod=%d: got phys=%s lk=%s loc=%s st=%s rep=%v txt=%s all=%s kwm=%s mods=%d want phys=%s lk=%s loc=%s st=%s rep=%s txt=%s all=%s kwm=%s mods=%d",
					p[0], tag, scv, modBits,
					gotPhys, gotLK, gotLoc, gotState, ev.Repeat, gotTxt, gotTxtAll, gotKWM, gotMods,
					p[7], p[8], p[9], p[10], p[11], p[12], p[13], p[14], wantMods))
			}
		default:
			return counts, fmt.Errorf("line %d: unknown record kind %q", lineNo, p[0])
		}
	}
	if err := sc.Err(); err != nil {
		return counts, fmt.Errorf("scan %s: %w", path, err)
	}

	// Independent expected coverage checks.
	if len(fromSeen) != 256 {
		return counts, fmt.Errorf("expected 256 unique FROM rows, got %d", len(fromSeen))
	}
	for scv := uint32(0); scv <= 0xFF; scv++ {
		if !fromSeen[scv] {
			return counts, fmt.Errorf("missing FROM %#04x", scv)
		}
	}
	for _, et := range expectedMacExtraTags {
		if !extraSeen[et] {
			return counts, fmt.Errorf("missing EXTRA %s", et)
		}
	}
	if !hasCurLayout {
		return counts, fmt.Errorf("missing CURRENT_LAYOUT row")
	}
	if len(curDispSeen) != curDispExpected {
		return counts, fmt.Errorf("CURRENT_DISP count %d != CURRENT_LAYOUT dispRows %d", len(curDispSeen), curDispExpected)
	}
	if len(toSeq) != len(expToSeq) || len(ckSeq) != len(expToSeq) {
		return counts, fmt.Errorf("TO/CODEKEY sequence length mismatch: to=%d codekey=%d want=%d", len(toSeq), len(ckSeq), len(expToSeq))
	}
	for i := range expToSeq {
		if toSeq[i] != expToSeq[i] {
			return counts, fmt.Errorf("TO[%d] mismatch: got %s, want %s", i, toSeq[i], expToSeq[i])
		}
		if ckSeq[i] != expToSeq[i] {
			return counts, fmt.Errorf("CODEKEY[%d] mismatch: got %s, want %s", i, ckSeq[i], expToSeq[i])
		}
	}
	if !sawExpectedSkipJA && !layoutSeen[expectedMacSkippedLayoutTag] {
		return counts, fmt.Errorf("layout %s neither loaded nor explicitly recorded as expected LAYOUT_SKIP", expectedMacSkippedLayoutTag)
	}
	if counts.edge != 8 {
		return counts, fmt.Errorf("expected 8 EDGE rows, got %d", counts.edge)
	}
	expLayoutSet := make(map[string]bool, len(expectedMacLayoutTags))
	for _, tag := range expectedMacLayoutTags {
		expLayoutSet[tag] = true
		if !layoutSeen[tag] {
			return counts, fmt.Errorf("missing required layout %s", tag)
		}
		if !retainSeen[tag] {
			return counts, fmt.Errorf("missing RETAIN_OK for layout %s", tag)
		}
		if len(dispSeen[tag]) != 128 {
			return counts, fmt.Errorf("layout %s has %d DISP rows, expected 128", tag, len(dispSeen[tag]))
		}
		if len(evSeen[tag]) != 128*16 {
			return counts, fmt.Errorf("layout %s has %d EV rows, expected %d", tag, len(evSeen[tag]), 128*16)
		}
	}
	for tag := range layoutSeen {
		if !expLayoutSet[tag] {
			return counts, fmt.Errorf("unexpected layout %s in recording", tag)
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

func TestUpstreamMacOSKeyboardCompare(t *testing.T) {
	dir := os.Getenv("M5_COMPARE_DIR")
	if dir == "" {
		dir = "testdata"
	}
	path := findMacCompareFile(dir)
	if path == "" {
		t.Fatalf("missing macos_keyboard.tsv(.gz) in %s", dir)
	}
	counts, err := compareMacOSRecording(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(counts.currentInfo)
	t.Logf("matched from=%d to=%d codekey=%d extra=%d ev=%d edge=%d (total=%d) across %d layouts (retainOK=%d) with 0 differences",
		counts.from, counts.to, counts.codekey, counts.extra, counts.ev, counts.edge,
		counts.from+counts.to+counts.codekey+counts.extra+counts.ev+counts.edge, counts.layouts, counts.retainOK)
}

func TestUpstreamMacOSCompareRejectsIncompleteAndCorrupted(t *testing.T) {
	path := findMacCompareFile("testdata")
	if path == "" {
		t.Skip("committed fixture not added yet; will be enforced once runner recording is checked in")
	}
	rc, err := openMacMaybeGzip(path)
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
			f := filepath.Join(t.TempDir(), "macos_keyboard.tsv")
			if err := os.WriteFile(f, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := compareMacOSRecording(f)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", name)
			}
			if errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected missing file error: %v", err)
			}
		})
	}

	runCase("empty_file", "")
	runCase("layout_skip_row", "LAYOUT_SKIP\tabc\tcom.apple.keylayout.ABC\n"+orig)
	runCase("malformed_row", orig+"BAD_ROW\t1\n")

	// Altered last EV physical key.
	c1 := append([]string(nil), lines...)
	for i := len(c1) - 1; i >= 0; i-- {
		if strings.HasPrefix(c1[i], "EV\t") {
			p := strings.Split(c1[i], "\t")
			if p[7] == "KeyA" {
				p[7] = "KeyZ"
			} else {
				p[7] = "KeyA"
			}
			c1[i] = strings.Join(p, "\t")
			break
		}
	}
	runCase("last_ev_physical_changed", strings.Join(c1, "\n")+"\n")

	// Deleted last EV row.
	c2 := append([]string(nil), lines...)
	for i := len(c2) - 1; i >= 0; i-- {
		if strings.HasPrefix(c2[i], "EV\t") {
			c2 = append(c2[:i], c2[i+1:]...)
			break
		}
	}
	runCase("last_ev_deleted", strings.Join(c2, "\n")+"\n")

	// Deleted middle EV row.
	var c3 []string
	evIdx := 0
	for _, ln := range lines {
		if strings.HasPrefix(ln, "EV\t") {
			evIdx++
			if evIdx == 500 {
				continue
			}
		}
		c3 = append(c3, ln)
	}
	runCase("middle_ev_deleted", strings.Join(c3, "\n")+"\n")

	// Removed entire layout (dvorak).
	var c4 []string
	for _, ln := range lines {
		if strings.Contains(ln, "\tdvorak\t") {
			continue
		}
		c4 = append(c4, ln)
	}
	runCase("missing_layout_dvorak", strings.Join(c4, "\n")+"\n")

	// Doubled EV row.
	var c5 []string
	doubled := false
	for _, ln := range lines {
		c5 = append(c5, ln)
		if !doubled && strings.HasPrefix(ln, "EV\t") {
			c5 = append(c5, ln)
			doubled = true
		}
	}
	runCase("doubled_ev_row", strings.Join(c5, "\n")+"\n")

	// Swapped EV outputs (change row 0's physical/logical fields with row 1's).
	c6 := append([]string(nil), lines...)
	i0, i1 := -1, -1
	for i, ln := range c6 {
		if strings.HasPrefix(ln, "EV\t") {
			if i0 < 0 {
				i0 = i
			} else {
				i1 = i
				break
			}
		}
	}
	if i0 >= 0 && i1 >= 0 {
		p0 := strings.Split(c6[i0], "\t")
		p1 := strings.Split(c6[i1], "\t")
		for k := 7; k < 16; k++ {
			p0[k], p1[k] = p1[k], p0[k]
		}
		c6[i0] = strings.Join(p0, "\t")
		c6[i1] = strings.Join(p1, "\t")
	}
	runCase("swapped_ev_outputs", strings.Join(c6, "\n")+"\n")

	// Retain count leak.
	c7 := append([]string(nil), lines...)
	for i, ln := range c7 {
		if strings.HasPrefix(ln, "RETAIN_OK\t") {
			p := strings.Split(ln, "\t")
			p[3] = "999"
			c7[i] = strings.Join(p, "\t")
			break
		}
	}
	runCase("retain_count_mismatch", strings.Join(c7, "\n")+"\n")

	// Dropped duplicate Backquote TO row must fail.
	var dropBackquote []string
	droppedBQ := false
	for _, ln := range lines {
		if !droppedBQ && ln == "TO\tBackquote\t0x32" {
			droppedBQ = true
			continue
		}
		dropBackquote = append(dropBackquote, ln)
	}
	runCase("dropped_backquote_to_row", strings.Join(dropBackquote, "\n")+"\n")

	// Bogus duplicate TO KeyA row must fail.
	var dupKeyA []string
	dupedA := false
	for _, ln := range lines {
		dupKeyA = append(dupKeyA, ln)
		if !dupedA && strings.HasPrefix(ln, "TO\tKeyA\t") {
			dupKeyA = append(dupKeyA, ln)
			dupedA = true
		}
	}
	runCase("bogus_duplicate_to_keya", strings.Join(dupKeyA, "\n")+"\n")
}
