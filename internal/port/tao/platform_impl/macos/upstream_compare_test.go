// Replays real macOS NSEvent and Carbon layout recordings captured by
// port/reference/macos-keyboard/probe (compiled against unedited tao 0.37.3)
// and fails on any difference or if any section produced zero rows.

package macos

import (
	"bufio"
	"compress/gzip"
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

func TestUpstreamMacOSKeyboardCompare(t *testing.T) {
	dir := os.Getenv("M5_COMPARE_DIR")
	if dir == "" {
		dir = "testdata"
	}
	path := findMacCompareFile(dir)
	if path == "" {
		if os.Getenv("M5_COMPARE_DIR") != "" {
			t.Fatalf("M5_COMPARE_DIR=%s missing macos_keyboard.tsv(.gz)", dir)
		}
		t.Skip("no real macOS runner recording present yet")
	}

	rc, err := openMacMaybeGzip(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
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
	t.Cleanup(func() {
		macKeySys = old
		ClearKeyStrings()
	})

	var backend ScancodeBackend
	var fromRows, toRows, ckRows, extraRows, layoutRows, evRows, edgeRows, retainOK, diffs int

	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		p := strings.Split(line, "\t")
		switch p[0] {
		case "FROM":
			val, _ := strconv.ParseUint(p[1], 0, 32)
			got := fmtMacGoKeyCode(tao.KeyCodeFromScancode(backend, uint32(val)))
			fromRows++
			if got != p[2] {
				diffs++
				if diffs <= 25 {
					t.Errorf("FROM %s: got %s, want %s", p[1], got, p[2])
				}
			}
		case "TO":
			kc, ok := byName[p[1]]
			if !ok {
				t.Fatalf("unknown TO keycode %q", p[1])
			}
			gotSc, gotOK := kc.ToScancode(backend)
			got := "NONE"
			if gotOK {
				got = fmt.Sprintf("0x%02x", gotSc)
			}
			toRows++
			if got != p[2] {
				diffs++
				if diffs <= 25 {
					t.Errorf("TO %s: got %s, want %s", p[1], got, p[2])
				}
			}
		case "CODEKEY":
			kc, ok := byName[p[1]]
			if !ok {
				t.Fatalf("unknown CODEKEY keycode %q", p[1])
			}
			got, _ := fmtMacGoKey(CodeToKey(kc, 0x7F))
			ckRows++
			if got != p[2] {
				diffs++
				if diffs <= 25 {
					t.Errorf("CODEKEY %s: got %s, want %s", p[1], got, p[2])
				}
			}
		case "EXTRA":
			got := fmtMacGoKeyCode(ExtraFunctionKeyToCode(0x42, extraInputs[p[1]]))
			extraRows++
			if got != p[2] {
				diffs++
				if diffs <= 25 {
					t.Errorf("EXTRA %s: got %s, want %s", p[1], got, p[2])
				}
			}
		case "LAYOUT":
			kt, _ := strconv.ParseUint(p[4], 10, 8)
			sys.kbdType = uint8(kt)
			sys.disp[p[1]] = make(map[uint16]recordedDisp, 128)
			layoutRows++
		case "DISP":
			scv, _ := strconv.ParseUint(p[2], 10, 16)
			rcv, _ := strconv.ParseInt(p[3], 10, 32)
			if sys.disp[p[1]] == nil {
				sys.disp[p[1]] = make(map[uint16]recordedDisp, 128)
			}
			sys.disp[p[1]][uint16(scv)] = recordedDisp{rc: int32(rcv), units: parseHexU16List(p[4])}
		case "RETAIN_OK":
			retainOK++
			if p[2] != p[3] {
				diffs++
				t.Errorf("RETAIN_OK %s: %s != %s", p[1], p[2], p[3])
			}
		case "CURRENT_LAYOUT":
			if p[4] != p[5] {
				diffs++
				t.Errorf("CURRENT_LAYOUT %s retain leak: %s != %s", p[1], p[4], p[5])
			}
			t.Logf("runner current layout: %s (%s) kbdType=%s retain=%s->%s dispRows=%s", p[1], p[2], p[3], p[4], p[5], p[6])
		case "EV", "EDGE":
			tag := p[1]
			scv, _ := strconv.ParseUint(p[2], 10, 16)
			modBits, _ := strconv.ParseUint(p[3], 10, 32)
			chars := decodeUTF16Hex(p[4])
			charsIg := decodeUTF16Hex(p[5])
			flBits, _ := strconv.ParseUint(p[6], 10, 8)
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
			wantMods, _ := strconv.ParseUint(p[15], 10, 32)

			if p[0] == "EV" {
				evRows++
			} else {
				edgeRows++
			}
			if gotPhys != p[7] || gotLK != p[8] || gotLoc != p[9] || gotState != p[10] ||
				fmt.Sprint(ev.Repeat) != p[11] || gotTxt != p[12] || gotTxtAll != p[13] ||
				gotKWM != p[14] || gotMods != uint32(wantMods) {
				diffs++
				if diffs <= 25 {
					t.Errorf("%s %s sc=%d mod=%d:\n got  phys=%s lk=%s loc=%s st=%s rep=%v txt=%s all=%s kwm=%s mods=%d\n want phys=%s lk=%s loc=%s st=%s rep=%s txt=%s all=%s kwm=%s mods=%d",
						p[0], tag, scv, modBits,
						gotPhys, gotLK, gotLoc, gotState, ev.Repeat, gotTxt, gotTxtAll, gotKWM, gotMods,
						p[7], p[8], p[9], p[10], p[11], p[12], p[13], p[14], wantMods)
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	if fromRows == 0 || toRows == 0 || ckRows == 0 || extraRows == 0 || layoutRows == 0 || evRows == 0 || edgeRows == 0 {
		t.Fatalf("empty comparison section: from=%d to=%d codekey=%d extra=%d layouts=%d ev=%d edge=%d",
			fromRows, toRows, ckRows, extraRows, layoutRows, evRows, edgeRows)
	}
	if diffs != 0 {
		t.Fatalf("found %d total differences across from=%d to=%d codekey=%d extra=%d ev=%d edge=%d (%d layouts)",
			diffs, fromRows, toRows, ckRows, extraRows, evRows, edgeRows, layoutRows)
	}
	t.Logf("matched from=%d to=%d codekey=%d extra=%d ev=%d edge=%d (total=%d) across %d layouts (retainOK=%d) with 0 differences",
		fromRows, toRows, ckRows, extraRows, evRows, edgeRows,
		fromRows+toRows+ckRows+extraRows+evRows+edgeRows, layoutRows, retainOK)
}
