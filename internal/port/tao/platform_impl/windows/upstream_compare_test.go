// Replays real Windows layout and message-only window recordings captured by
// port/reference/windows-keyboard/probe (compiled against unedited tao 0.37.3)
// and fails on any difference, skip, duplicate, malformed row, missing expected
// coverage, or missing committed fixture.

package windows

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/hex"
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

var expectedWinKLIDs = []string{
	"00000409", // US
	"00000809", // UK
	"00000407", // German
	"0000040C", // French
	"0000040A", // Spanish
	"00000415", // Polish programmers
	"0000041F", // Turkish Q
	"00000419", // Russian
	"00000408", // Greek
	"00000401", // Arabic
	"0000040D", // Hebrew
	"00000412", // Korean
	"00000411", // Japanese
	"00000807", // Swiss German
	"00020409", // US International
	"00011009", // Canadian Multilingual
}

var numpadProbeVKeys = []uint16{
	VK_NUMPAD0, VK_NUMPAD1, VK_NUMPAD2, VK_NUMPAD3, VK_NUMPAD4, VK_NUMPAD5,
	VK_NUMPAD6, VK_NUMPAD7, VK_NUMPAD8, VK_NUMPAD9, VK_MULTIPLY, VK_ADD,
	VK_SEPARATOR, VK_SUBTRACT, VK_DECIMAL, VK_DIVIDE,
}

type expectedMsgStep struct {
	msg    uint32
	wparam uintptr
}

type expectedSeq struct {
	id    string
	klid  string
	steps []expectedMsgStep
}

var expectedWinSequences = []expectedSeq{
	{id: "us_press_repeat_release", klid: "00000409", steps: []expectedMsgStep{
		{WM_KEYDOWN, 'A'}, {WM_CHAR, 'a'}, {WM_KEYDOWN, 'A'}, {WM_CHAR, 'a'}, {WM_KEYUP, 'A'},
	}},
	{id: "de_dead_combine", klid: "00000407", steps: []expectedMsgStep{
		{WM_KEYDOWN, uintptr(VK_OEM_3)}, {WM_DEADCHAR, '^'}, {WM_KEYDOWN, 'E'}, {WM_CHAR, 'ê'}, {WM_KEYUP, 'E'},
	}},
	{id: "fr_dead_uncombined", klid: "0000040C", steps: []expectedMsgStep{
		{WM_KEYDOWN, uintptr(VK_OEM_4)}, {WM_DEADCHAR, '^'}, {WM_KEYDOWN, 'X'}, {WM_CHAR, '^'}, {WM_CHAR, 'x'}, {WM_KEYUP, 'X'},
	}},
	{id: "de_altgr_q", klid: "00000407", steps: []expectedMsgStep{
		{WM_KEYDOWN, uintptr(VK_CONTROL)}, {WM_KEYDOWN, uintptr(VK_RMENU)}, {WM_KEYDOWN, 'Q'}, {WM_CHAR, '@'}, {WM_KEYUP, uintptr(VK_CONTROL)}, {WM_KEYUP, uintptr(VK_RMENU)},
	}},
	{id: "us_numpad_on", klid: "00000409", steps: []expectedMsgStep{
		{WM_KEYDOWN, uintptr(VK_NUMPAD1)}, {WM_CHAR, '1'}, {WM_KEYDOWN, uintptr(VK_DECIMAL)}, {WM_CHAR, '.'}, {WM_KEYDOWN, uintptr(VK_DIVIDE)}, {WM_CHAR, '/'}, {WM_KEYDOWN, uintptr(VK_RETURN)},
	}},
	{id: "de_numpad_decimal_off", klid: "00000407", steps: []expectedMsgStep{
		{WM_KEYDOWN, uintptr(VK_DECIMAL)}, {WM_KEYUP, uintptr(VK_DECIMAL)},
	}},
	{id: "us_alt_code_65", klid: "00000409", steps: []expectedMsgStep{
		{WM_SYSKEYDOWN, uintptr(VK_MENU)}, {WM_SYSKEYDOWN, uintptr(VK_NUMPAD6)}, {WM_SYSKEYDOWN, uintptr(VK_NUMPAD5)}, {WM_KEYUP, uintptr(VK_MENU)}, {WM_CHAR, 'A'},
	}},
	{id: "us_surrogate_and_stray", klid: "00000409", steps: []expectedMsgStep{
		// PostMessageW truncates WM_CHAR WPARAM to 16 bits in the Windows queue (0x1F680 -> 0xF680).
		{WM_CHAR, 'z'}, {WM_KEYDOWN, 'A'}, {WM_CHAR, 0xD83D}, {WM_CHAR, 0xDE00}, {WM_KEYDOWN, 'A'}, {WM_CHAR, 0xF680},
	}},
	{id: "us_ctrl_combos", klid: "00000409", steps: []expectedMsgStep{
		{WM_KEYDOWN, 'A'}, {WM_CHAR, 0x01}, {WM_KEYDOWN, uintptr(VK_PAUSE)}, {WM_KEYDOWN, uintptr(VK_PAUSE)}, {WM_SYSKEYDOWN, uintptr(VK_F4)},
	}},
	{id: "us_focus_held_keys", klid: "00000409", steps: []expectedMsgStep{
		{WM_KILLFOCUS, 0}, {WM_SETFOCUS, 0},
	}},
	{id: "ko_hangul_hanja", klid: "00000412", steps: []expectedMsgStep{
		{WM_KEYDOWN, 0x15}, {WM_KEYDOWN, 0x19},
	}},
	{id: "ja_kana_kanji", klid: "00000411", steps: []expectedMsgStep{
		{WM_KEYDOWN, 0x15}, {WM_KEYDOWN, 0x19},
	}},
	{id: "us_grapheme_emoji_and_zwj", klid: "00000409", steps: []expectedMsgStep{
		{WM_KEYDOWN, 'A'}, {WM_CHAR, 0xD83D}, {WM_CHAR, 0xDC4D}, {WM_CHAR, 0xD83C}, {WM_CHAR, 0xDFFD}, {WM_KEYDOWN, 'A'}, {WM_CHAR, 'a'}, {WM_CHAR, 0x200D}, {WM_CHAR, 'b'},
	}},
	{id: "de_syskey_sequence", klid: "00000407", steps: []expectedMsgStep{
		{WM_SYSKEYDOWN, 'A'}, {WM_SYSCHAR, 'a'}, {WM_SYSKEYUP, 'A'}, {WM_SYSKEYDOWN, uintptr(VK_OEM_3)}, {WM_SYSDEADCHAR, '^'},
	}},
}

type recordedUni struct {
	len1 int32
	len2 int32
	hex  string
}

type recordedLayout struct {
	klid    string
	hasMeta bool
	hkl     HKL
	hasAltG bool
	vkToSC  map[uint16]uint32
	scToVK  map[uint32]uint16
	uni     map[[3]uint32]recordedUni
	keys    []layoutKeyRow
	keySeen map[[5]uint32]bool
	kcts    map[string]string
}

type layoutKeyRow struct {
	vk      uint16
	sc      uint16
	ext     int
	mod     uint8
	numlock bool
	keycode string
	logical string
	dead    string
	text    string
}

type recordedMsgStep struct {
	seqID     string
	stepIdx   int
	klid      string
	msg       uint32
	wparam    uintptr
	lparam    uintptr
	kbdState  [256]byte
	async     [256]byte
	hasPeek   bool
	peekMsg   uint32
	peekLP    uintptr
	hasRes    bool
	procRes   string
	wantCount int
	wantOuts  map[int]msgOutRow
	outOrder  []int
}

type msgOutRow struct {
	evIdx     int
	physical  string
	logical   string
	location  string
	state     string
	repeat    bool
	text      string
	textAll   string
	keyNoMod  string
	synthetic bool
}

func openMaybeGzip(path string) (io.ReadCloser, error) {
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
		}{gz, multiCloser{gz, f}}, nil
	}
	return f, nil
}

type multiCloser []io.Closer

func (m multiCloser) Close() error {
	var first error
	for _, c := range m {
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func escCompare(s string) string {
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

func fmtGoKeyCode(k tao.KeyCode) string {
	if k.Kind() == tao.KeyCodeKindUnidentified {
		switch n := k.Native().(type) {
		case tao.NativeKeyCodeWindows:
			return fmt.Sprintf("Unidentified:Windows(%d)", n.Code)
		case tao.NativeKeyCodeMacOS:
			return fmt.Sprintf("Unidentified:MacOS(%d)", n.Code)
		case tao.NativeKeyCodeGtk:
			return fmt.Sprintf("Unidentified:Gtk(%d)", n.Code)
		case tao.NativeKeyCodeAndroid:
			return fmt.Sprintf("Unidentified:Android(%d)", n.Code)
		default:
			return "Unidentified:Unidentified"
		}
	}
	return k.String()
}

func fmtGoKey(k tao.Key) (logical, dead, text string) {
	if s, ok := k.ToText(); ok {
		text = escCompare(s)
	} else {
		text = "NONE"
	}
	switch v := k.(type) {
	case tao.KeyCharacter:
		return "Char(" + escCompare(v.Text) + ")", "NONE", text
	case tao.KeyDead:
		if v.Char == nil {
			return "Dead(NONE)", "EMPTY", text
		}
		cs := escCompare(string(*v.Char))
		return "Dead(" + cs + ")", cs, text
	case tao.KeyUnidentified:
		switch n := v.Native.(type) {
		case tao.NativeKeyCodeWindows:
			return fmt.Sprintf("Unidentified:Windows(%d)", n.Code), "NONE", text
		default:
			return "Unidentified:Unidentified", "NONE", text
		}
	case tao.KeyNamed:
		return "Named:" + v.String(), "NONE", text
	default:
		return fmt.Sprintf("Unknown(%T)", k), "NONE", text
	}
}

func fmtGoLocation(loc tao.KeyLocation) string {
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

func parseUTF16Hex(s string) []uint16 {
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

func parseHex256(s string) ([256]byte, error) {
	var out [256]byte
	raw, err := hex.DecodeString(s)
	if err != nil {
		return out, err
	}
	if len(raw) != 256 {
		return out, fmt.Errorf("expected 256 bytes, got %d", len(raw))
	}
	copy(out[:], raw)
	return out, nil
}

func loadRecordedLayouts(path string) (scRows [][2]string, layouts map[string]*recordedLayout, order []string, err error) {
	rc, err := openMaybeGzip(path)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rc.Close()

	scSeen := make(map[uint32]bool, 512)
	layouts = make(map[string]*recordedLayout)
	ensure := func(klid string) *recordedLayout {
		if l, ok := layouts[klid]; ok {
			return l
		}
		l := &recordedLayout{
			klid:    klid,
			vkToSC:  make(map[uint16]uint32),
			scToVK:  make(map[uint32]uint16),
			uni:     make(map[[3]uint32]recordedUni),
			keySeen: make(map[[5]uint32]bool),
			kcts:    make(map[string]string),
		}
		layouts[klid] = l
		order = append(order, klid)
		return l
	}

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
			return nil, nil, nil, fmt.Errorf("layouts line %d: skipped layout recorded: %s", lineNo, line)
		case "SC":
			if len(p) != 3 {
				return nil, nil, nil, fmt.Errorf("layouts line %d: malformed SC row (%d fields)", lineNo, len(p))
			}
			scVal, err := strconv.ParseUint(p[1], 0, 32)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad SC %q: %w", lineNo, p[1], err)
			}
			if scSeen[uint32(scVal)] {
				return nil, nil, nil, fmt.Errorf("layouts line %d: duplicate SC %#x", lineNo, scVal)
			}
			scSeen[uint32(scVal)] = true
			scRows = append(scRows, [2]string{p[1], p[2]})
		case "MAP":
			if len(p) != 4 {
				return nil, nil, nil, fmt.Errorf("layouts line %d: malformed MAP row (%d fields)", lineNo, len(p))
			}
			l := ensure(p[1])
			vk, err := strconv.ParseUint(p[2], 10, 16)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad MAP vk %q: %w", lineNo, p[2], err)
			}
			sv, err := strconv.ParseUint(p[3], 0, 32)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad MAP sc %q: %w", lineNo, p[3], err)
			}
			if _, dup := l.vkToSC[uint16(vk)]; dup {
				return nil, nil, nil, fmt.Errorf("layouts line %d: duplicate MAP klid=%s vk=%d", lineNo, p[1], vk)
			}
			l.vkToSC[uint16(vk)] = uint32(sv)
		case "SMAP":
			if len(p) != 4 {
				return nil, nil, nil, fmt.Errorf("layouts line %d: malformed SMAP row (%d fields)", lineNo, len(p))
			}
			l := ensure(p[1])
			sv, err := strconv.ParseUint(p[2], 0, 32)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad SMAP sc %q: %w", lineNo, p[2], err)
			}
			vk, err := strconv.ParseUint(p[3], 10, 16)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad SMAP vk %q: %w", lineNo, p[3], err)
			}
			if _, dup := l.scToVK[uint32(sv)]; dup {
				return nil, nil, nil, fmt.Errorf("layouts line %d: duplicate SMAP klid=%s sc=%#x", lineNo, p[1], sv)
			}
			l.scToVK[uint32(sv)] = uint16(vk)
		case "UNI":
			if len(p) != 8 {
				return nil, nil, nil, fmt.Errorf("layouts line %d: malformed UNI row (%d fields)", lineNo, len(p))
			}
			l := ensure(p[1])
			mod, err := strconv.ParseUint(p[2], 10, 32)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad UNI mod %q: %w", lineNo, p[2], err)
			}
			vk, err := strconv.ParseUint(p[3], 10, 32)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad UNI vk %q: %w", lineNo, p[3], err)
			}
			sv, err := strconv.ParseUint(p[4], 0, 32)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad UNI sc %q: %w", lineNo, p[4], err)
			}
			l1, err := strconv.ParseInt(p[5], 10, 32)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad UNI len1 %q: %w", lineNo, p[5], err)
			}
			l2, err := strconv.ParseInt(p[6], 10, 32)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad UNI len2 %q: %w", lineNo, p[6], err)
			}
			ukey := [3]uint32{uint32(mod), uint32(vk), uint32(sv)}
			if _, dup := l.uni[ukey]; dup {
				return nil, nil, nil, fmt.Errorf("layouts line %d: duplicate UNI klid=%s mod=%d vk=%d sc=%#x", lineNo, p[1], mod, vk, sv)
			}
			l.uni[ukey] = recordedUni{len1: int32(l1), len2: int32(l2), hex: p[7]}
		case "LAYOUT_STATS":
			if len(p) != 4 {
				return nil, nil, nil, fmt.Errorf("layouts line %d: malformed LAYOUT_STATS row (%d fields)", lineNo, len(p))
			}
			ensure(p[1])
		case "LAYOUT_META":
			if len(p) != 5 {
				return nil, nil, nil, fmt.Errorf("layouts line %d: malformed LAYOUT_META row (%d fields)", lineNo, len(p))
			}
			l := ensure(p[2])
			if l.hasMeta {
				return nil, nil, nil, fmt.Errorf("layouts line %d: duplicate LAYOUT_META klid=%s", lineNo, p[2])
			}
			hv, err := strconv.ParseUint(p[3], 0, 64)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad LAYOUT_META hkl %q: %w", lineNo, p[3], err)
			}
			if hv == 0 {
				return nil, nil, nil, fmt.Errorf("layouts line %d: zero HKL for klid=%s", lineNo, p[2])
			}
			if p[4] != "true" && p[4] != "false" {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad LAYOUT_META hasAltGraph %q", lineNo, p[4])
			}
			l.hasMeta = true
			l.hkl = HKL(hv)
			l.hasAltG = p[4] == "true"
		case "KCTS":
			if len(p) != 4 {
				return nil, nil, nil, fmt.Errorf("layouts line %d: malformed KCTS row (%d fields)", lineNo, len(p))
			}
			l := ensure(p[1])
			if _, dup := l.kcts[p[2]]; dup {
				return nil, nil, nil, fmt.Errorf("layouts line %d: duplicate KCTS klid=%s key=%s", lineNo, p[1], p[2])
			}
			l.kcts[p[2]] = p[3]
		case "KEY":
			if len(p) != 11 {
				return nil, nil, nil, fmt.Errorf("layouts line %d: malformed KEY row (%d fields)", lineNo, len(p))
			}
			l := ensure(p[1])
			vk, err := strconv.ParseUint(p[2], 10, 16)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad KEY vk %q: %w", lineNo, p[2], err)
			}
			sv, err := strconv.ParseUint(p[3], 0, 16)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad KEY sc %q: %w", lineNo, p[3], err)
			}
			ext, err := strconv.Atoi(p[4])
			if err != nil || (ext != 0 && ext != 1) {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad KEY ext %q", lineNo, p[4])
			}
			mod, err := strconv.ParseUint(p[5], 10, 8)
			if err != nil || mod >= 16 {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad KEY mod %q", lineNo, p[5])
			}
			if p[6] != "0" && p[6] != "1" {
				return nil, nil, nil, fmt.Errorf("layouts line %d: bad KEY numlock %q", lineNo, p[6])
			}
			nl := p[6] == "1"
			var nlBit uint32
			if nl {
				nlBit = 1
			}
			kkey := [5]uint32{uint32(vk), uint32(sv), uint32(ext), uint32(mod), nlBit}
			if l.keySeen[kkey] {
				return nil, nil, nil, fmt.Errorf("layouts line %d: duplicate KEY klid=%s vk=%d sc=%#x ext=%d mod=%d nl=%d", lineNo, p[1], vk, sv, ext, mod, nlBit)
			}
			l.keySeen[kkey] = true
			l.keys = append(l.keys, layoutKeyRow{
				vk: uint16(vk), sc: uint16(sv), ext: ext, mod: uint8(mod), numlock: nl,
				keycode: p[7], logical: p[8], dead: p[9], text: p[10],
			})
		default:
			return nil, nil, nil, fmt.Errorf("layouts line %d: unknown record kind %q", lineNo, p[0])
		}
	}
	if err := sc.Err(); err != nil {
		return nil, nil, nil, err
	}
	return scRows, layouts, order, nil
}

func makeReplayStub(layouts map[string]*recordedLayout) (*stubKbdSys, map[HKL]*recordedLayout) {
	byHKL := make(map[HKL]*recordedLayout, len(layouts))
	s := &stubKbdSys{
		asyncState:   make(map[uint16]int16),
		keyState:     make(map[uint16]int16),
		vkToScancode: make(map[HKL]map[uint16]uint32, len(layouts)),
		scancodeToVK: make(map[HKL]map[uint32]uint16, len(layouts)),
	}
	for _, l := range layouts {
		byHKL[l.hkl] = l
		s.vkToScancode[l.hkl] = l.vkToSC
		s.scancodeToVK[l.hkl] = l.scToVK
	}
	var deadPending *recordedUni
	s.toUnicode = func(vkey, scancode uint32, state *[256]byte, buf []uint16, _ uint32, hkl HKL) int32 {
		l := byHKL[hkl]
		if l == nil {
			return 0
		}
		if deadPending != nil {
			dp := *deadPending
			deadPending = nil
			if dp.len2 > 0 {
				copy(buf, parseUTF16Hex(dp.hex))
			}
			return dp.len2
		}
		mod := uint32(ActiveModifiers(state))
		u, ok := l.uni[[3]uint32{mod, vkey, scancode}]
		if !ok {
			return 0
		}
		if u.len1 < 0 {
			cp := u
			deadPending = &cp
			return u.len1
		}
		if u.len1 > 0 {
			copy(buf, parseUTF16Hex(u.hex))
		}
		return u.len1
	}
	return s, byHKL
}

func compareLayoutsAndMessages(layoutPath, msgPath string) (layoutRows, msgRows int, err error) {
	scRows, layouts, order, err := loadRecordedLayouts(layoutPath)
	if err != nil {
		return 0, 0, fmt.Errorf("load layouts %s: %w", layoutPath, err)
	}
	if len(scRows) != 512 {
		return 0, 0, fmt.Errorf("expected 512 unique SC rows (0x0000..0x00FF and 0xE000..0xE0FF), got %d", len(scRows))
	}
	// Verify every expected scancode is present.
	scPresent := make(map[uint32]bool, 512)
	for _, r := range scRows {
		v, _ := strconv.ParseUint(r[0], 0, 32)
		scPresent[uint32(v)] = true
	}
	for _, base := range []uint32{0x0000, 0xE000} {
		for lo := uint32(0); lo <= 0xFF; lo++ {
			if !scPresent[base|lo] {
				return 0, 0, fmt.Errorf("missing SC row %#06x", base|lo)
			}
		}
	}

	// Verify exact set of required KLIDs.
	expectedKLIDSet := make(map[string]bool, len(expectedWinKLIDs))
	for _, id := range expectedWinKLIDs {
		expectedKLIDSet[id] = true
		if layouts[id] == nil {
			return 0, 0, fmt.Errorf("missing required layout %s", id)
		}
	}
	for _, id := range order {
		if !expectedKLIDSet[id] {
			return 0, 0, fmt.Errorf("unexpected layout %s in recording", id)
		}
	}

	numpadSet := make(map[uint16]bool, len(numpadProbeVKeys))
	for _, vk := range numpadProbeVKeys {
		numpadSet[vk] = true
	}

	stub, _ := makeReplayStub(layouts)
	oldSys := kbdSys
	kbdSys = stub
	globalLayoutCacheMu.Lock()
	globalLayoutCache.Clear()
	globalLayoutCacheMu.Unlock()
	defer func() {
		kbdSys = oldSys
		globalLayoutCacheMu.Lock()
		globalLayoutCache.Clear()
		globalLayoutCacheMu.Unlock()
	}()

	var backend ScancodeBackend
	var diffMsgs []string
	addDiff := func(msg string) {
		diffMsgs = append(diffMsgs, msg)
	}

	// 1. Scancode table check.
	for _, r := range scRows {
		scVal, _ := strconv.ParseUint(r[0], 0, 32)
		got := fmtGoKeyCode(tao.KeyCodeFromScancode(backend, uint32(scVal)))
		layoutRows++
		if got != r[1] {
			addDiff(fmt.Sprintf("SC %s: got %s, want %s", r[0], got, r[1]))
		}
	}

	// 2. Real layout tables check (exact independently derived coverage).
	for _, klid := range expectedWinKLIDs {
		l := layouts[klid]
		if !l.hasMeta || l.hkl == 0 {
			return 0, 0, fmt.Errorf("layout %s missing LAYOUT_META or nonzero HKL", klid)
		}
		// Verify exact expected KEY coverage from vkToSC + numpadSet x mod(0..15) x numlock(0..1).
		expectedKeyCount := 0
		for vk := uint16(0); vk < 256; vk++ {
			scRaw := l.vkToSC[vk]
			if scRaw == 0 && !numpadSet[vk] {
				continue
			}
			sc := uint16(scRaw)
			var ext uint32
			if (sc & 0xE000) == 0xE000 {
				ext = 1
			}
			for mod := uint32(0); mod < 16; mod++ {
				for nl := uint32(0); nl < 2; nl++ {
					expectedKeyCount++
					kkey := [5]uint32{uint32(vk), uint32(sc), ext, mod, nl}
					if !l.keySeen[kkey] {
						return 0, 0, fmt.Errorf("layout %s missing KEY row vk=%d sc=%#x ext=%d mod=%d nl=%d", klid, vk, sc, ext, mod, nl)
					}
				}
			}
		}
		if len(l.keys) != expectedKeyCount {
			return 0, 0, fmt.Errorf("layout %s has %d KEY rows, expected %d", klid, len(l.keys), expectedKeyCount)
		}

		stub.hkl = l.hkl
		cache := NewLayoutCache()
		_, goLayout := cache.GetCurrentLayout()
		_, goLayoutReuse := cache.GetCurrentLayout()
		if goLayoutReuse != goLayout {
			addDiff(fmt.Sprintf("LAYOUT_REUSE %s: expected same cached pointer on second GetCurrentLayout", klid))
		}
		layoutRows++
		if goLayout.HasAltGraph != l.hasAltG {
			addDiff(fmt.Sprintf("LAYOUT_META %s: hasAltGraph got %v, want %v", klid, goLayout.HasAltGraph, l.hasAltG))
		}
		if len(l.kcts) != 2 {
			return 0, 0, fmt.Errorf("layout %s expected 2 KCTS rows (Lang1, Lang2), got %d", klid, len(l.kcts))
		}
		for _, kname := range []string{"Lang1", "Lang2"} {
			wantSc, ok := l.kcts[kname]
			if !ok {
				return 0, 0, fmt.Errorf("layout %s missing KCTS %s", klid, kname)
			}
			var kc tao.KeyCode
			if kname == "Lang1" {
				kc = tao.NewKeyCode(tao.KeyCodeKindLang1)
			} else {
				kc = tao.NewKeyCode(tao.KeyCodeKindLang2)
			}
			gotSc, gotOK := kc.ToScancode(backend)
			got := "NONE"
			if gotOK {
				got = fmt.Sprintf("0x%04x", gotSc)
			}
			layoutRows++
			if got != wantSc {
				addDiff(fmt.Sprintf("KCTS %s %s: got %s, want %s", klid, kname, got, wantSc))
			}
		}
		for _, row := range l.keys {
			kc := KeyCodeFromScancode(uint32(row.sc))
			gotKC := fmtGoKeyCode(kc)
			gotKey := goLayout.GetKey(WindowsModifiers(row.mod), row.numlock, row.vk, row.sc, kc)
			gotLK, gotDK, gotTxt := fmtGoKey(gotKey)
			layoutRows++
			if gotKC != row.keycode || gotLK != row.logical || gotDK != row.dead || gotTxt != row.text {
				addDiff(fmt.Sprintf("KEY klid=%s vk=%d sc=%#x mod=%d nl=%v: got kc=%s lk=%s dk=%s txt=%s want kc=%s lk=%s dk=%s txt=%s",
					klid, row.vk, row.sc, row.mod, row.numlock,
					gotKC, gotLK, gotDK, gotTxt,
					row.keycode, row.logical, row.dead, row.text))
			}
		}
	}

	// 3. Message-only window sequence replay with strict coverage checks.
	rc, err := openMaybeGzip(msgPath)
	if err != nil {
		return 0, 0, fmt.Errorf("open messages %s: %w", msgPath, err)
	}
	defer rc.Close()

	var steps []*recordedMsgStep
	stepByKey := make(map[string]*recordedMsgStep)
	seqSteps := make(map[string][]*recordedMsgStep)
	scanner := bufio.NewScanner(rc)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := scanner.Text()
		if line == "" {
			continue
		}
		p := strings.Split(line, "\t")
		switch p[0] {
		case "SEQ_SKIP":
			return 0, 0, fmt.Errorf("messages line %d: skipped sequence recorded: %s", lineNo, line)
		case "MSG_IN":
			if len(p) != 12 {
				return 0, 0, fmt.Errorf("messages line %d: malformed MSG_IN (%d fields)", lineNo, len(p))
			}
			idx, err := strconv.Atoi(p[2])
			if err != nil || idx < 0 {
				return 0, 0, fmt.Errorf("messages line %d: bad stepIdx %q", lineNo, p[2])
			}
			msgID, err := strconv.ParseUint(p[4], 10, 32)
			if err != nil {
				return 0, 0, fmt.Errorf("messages line %d: bad msgID %q: %w", lineNo, p[4], err)
			}
			wp, err := strconv.ParseUint(p[5], 10, 64)
			if err != nil {
				return 0, 0, fmt.Errorf("messages line %d: bad wparam %q: %w", lineNo, p[5], err)
			}
			lp, err := strconv.ParseInt(p[6], 10, 64)
			if err != nil {
				return 0, 0, fmt.Errorf("messages line %d: bad lparam %q: %w", lineNo, p[6], err)
			}
			ks, err := parseHex256(p[7])
			if err != nil {
				return 0, 0, fmt.Errorf("messages line %d: bad kbd_state: %w", lineNo, err)
			}
			as, err := parseHex256(p[8])
			if err != nil {
				return 0, 0, fmt.Errorf("messages line %d: bad async_state: %w", lineNo, err)
			}
			if p[9] != "0" && p[9] != "1" {
				return 0, 0, fmt.Errorf("messages line %d: bad hasPeek %q", lineNo, p[9])
			}
			peekMsg, err := strconv.ParseUint(p[10], 10, 32)
			if err != nil {
				return 0, 0, fmt.Errorf("messages line %d: bad peekMsg %q: %w", lineNo, p[10], err)
			}
			peekLP, err := strconv.ParseInt(p[11], 10, 64)
			if err != nil {
				return 0, 0, fmt.Errorf("messages line %d: bad peekLP %q: %w", lineNo, p[11], err)
			}
			key := fmt.Sprintf("%s#%d", p[1], idx)
			if _, dup := stepByKey[key]; dup {
				return 0, 0, fmt.Errorf("messages line %d: duplicate MSG_IN %s", lineNo, key)
			}
			st := &recordedMsgStep{
				seqID: p[1], stepIdx: idx, klid: p[3],
				msg: uint32(msgID), wparam: uintptr(wp), lparam: uintptr(lp),
				kbdState: ks, async: as,
				hasPeek: p[9] == "1", peekMsg: uint32(peekMsg), peekLP: uintptr(peekLP),
				wantOuts: make(map[int]msgOutRow),
			}
			steps = append(steps, st)
			stepByKey[key] = st
			seqSteps[st.seqID] = append(seqSteps[st.seqID], st)
		case "MSG_RES":
			if len(p) != 5 {
				return 0, 0, fmt.Errorf("messages line %d: malformed MSG_RES (%d fields)", lineNo, len(p))
			}
			key := fmt.Sprintf("%s#%s", p[1], p[2])
			st := stepByKey[key]
			if st == nil {
				return 0, 0, fmt.Errorf("messages line %d: MSG_RES for unknown step %s", lineNo, key)
			}
			if st.hasRes {
				return 0, 0, fmt.Errorf("messages line %d: duplicate MSG_RES for %s", lineNo, key)
			}
			cnt, err := strconv.Atoi(p[4])
			if err != nil || cnt < 0 {
				return 0, 0, fmt.Errorf("messages line %d: bad MSG_RES count %q", lineNo, p[4])
			}
			st.hasRes = true
			st.procRes = p[3]
			st.wantCount = cnt
		case "MSG_OUT":
			if len(p) != 13 {
				return 0, 0, fmt.Errorf("messages line %d: malformed MSG_OUT (%d fields)", lineNo, len(p))
			}
			key := fmt.Sprintf("%s#%s", p[1], p[2])
			st := stepByKey[key]
			if st == nil {
				return 0, 0, fmt.Errorf("messages line %d: MSG_OUT for unknown step %s", lineNo, key)
			}
			ei, err := strconv.Atoi(p[3])
			if err != nil || ei < 0 {
				return 0, 0, fmt.Errorf("messages line %d: bad MSG_OUT index %q", lineNo, p[3])
			}
			if _, dup := st.wantOuts[ei]; dup {
				return 0, 0, fmt.Errorf("messages line %d: duplicate MSG_OUT %s[%d]", lineNo, key, ei)
			}
			if p[8] != "true" && p[8] != "false" {
				return 0, 0, fmt.Errorf("messages line %d: bad MSG_OUT repeat %q", lineNo, p[8])
			}
			if p[12] != "true" && p[12] != "false" {
				return 0, 0, fmt.Errorf("messages line %d: bad MSG_OUT synthetic %q", lineNo, p[12])
			}
			st.wantOuts[ei] = msgOutRow{
				evIdx: ei, physical: p[4], logical: p[5], location: p[6], state: p[7],
				repeat: p[8] == "true", text: p[9], textAll: p[10], keyNoMod: p[11],
				synthetic: p[12] == "true",
			}
			st.outOrder = append(st.outOrder, ei)
		default:
			return 0, 0, fmt.Errorf("messages line %d: unknown record kind %q", lineNo, p[0])
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, 0, fmt.Errorf("scan messages: %w", err)
	}

	// Verify exact set of expected sequences, ordered steps, unique results, and contiguous outputs.
	expSeqMap := make(map[string]expectedSeq, len(expectedWinSequences))
	for _, es := range expectedWinSequences {
		expSeqMap[es.id] = es
		gotSteps := seqSteps[es.id]
		if len(gotSteps) != len(es.steps) {
			return 0, 0, fmt.Errorf("sequence %s has %d steps, expected %d", es.id, len(gotSteps), len(es.steps))
		}
		for i, wantStep := range es.steps {
			st := gotSteps[i]
			if st.stepIdx != i {
				return 0, 0, fmt.Errorf("sequence %s step %d out of order: got stepIdx=%d", es.id, i, st.stepIdx)
			}
			if st.klid != es.klid {
				return 0, 0, fmt.Errorf("sequence %s step %d klid got %s, want %s", es.id, i, st.klid, es.klid)
			}
			if st.msg != wantStep.msg || st.wparam != wantStep.wparam {
				return 0, 0, fmt.Errorf("sequence %s step %d got (msg=%d,wparam=%#x), want (msg=%d,wparam=%#x)",
					es.id, i, st.msg, st.wparam, wantStep.msg, wantStep.wparam)
			}
			if !st.hasRes {
				return 0, 0, fmt.Errorf("sequence %s step %d missing MSG_RES", es.id, i)
			}
			if len(st.wantOuts) != st.wantCount {
				return 0, 0, fmt.Errorf("sequence %s step %d has %d MSG_OUT rows, MSG_RES expects %d", es.id, i, len(st.wantOuts), st.wantCount)
			}
			for oi := 0; oi < st.wantCount; oi++ {
				if _, ok := st.wantOuts[oi]; !ok {
					return 0, 0, fmt.Errorf("sequence %s step %d missing contiguous MSG_OUT[%d]", es.id, i, oi)
				}
				if st.outOrder[oi] != oi {
					return 0, 0, fmt.Errorf("sequence %s step %d MSG_OUT order[%d] = %d, want %d", es.id, i, oi, st.outOrder[oi], oi)
				}
			}
		}
	}
	for id := range seqSteps {
		if _, ok := expSeqMap[id]; !ok {
			return 0, 0, fmt.Errorf("unexpected sequence %s in message recording", id)
		}
	}

	var curSeq string
	var builder *KeyEventBuilder
	for _, st := range steps {
		if st.seqID != curSeq {
			curSeq = st.seqID
			builder = NewKeyEventBuilder()
		}
		l := layouts[st.klid]
		if l == nil {
			return 0, 0, fmt.Errorf("sequence %s references missing layout %s", st.seqID, st.klid)
		}
		stub.hkl = l.hkl
		stub.kbdState = st.kbdState
		for vk := uint16(0); vk < 256; vk++ {
			if st.async[vk]&0x80 != 0 {
				stub.asyncState[vk] = -32768
			} else {
				stub.asyncState[vk] = 0
			}
			if st.async[vk]&1 != 0 {
				stub.keyState[vk] = 1
			} else {
				stub.keyState[vk] = 0
			}
		}
		if st.hasPeek {
			stub.peekQueue = []MSG{{Message: st.peekMsg, LParam: st.peekLP}}
		} else {
			stub.peekQueue = nil
		}

		res := ProcResult{Kind: ProcResultDefWindowProc}
		evs := builder.ProcessMessage(0x100, st.msg, st.wparam, st.lparam, &res)
		gotRes := "DefWindowProc"
		if res.Kind == ProcResultValue {
			gotRes = fmt.Sprintf("Value(%d)", res.Value)
		}
		msgRows++
		if gotRes != st.procRes || len(evs) != st.wantCount {
			addDiff(fmt.Sprintf("MSG %s#%d (msg=%d): res/len got (%s,%d), want (%s,%d)",
				st.seqID, st.stepIdx, st.msg, gotRes, len(evs), st.procRes, st.wantCount))
			continue
		}
		for i := 0; i < st.wantCount; i++ {
			want := st.wantOuts[i]
			ev := evs[i]
			gotPhys := fmtGoKeyCode(ev.Event.PhysicalKey)
			gotLK, _, _ := fmtGoKey(ev.Event.LogicalKey)
			gotLoc := fmtGoLocation(ev.Event.Location)
			gotState := "Released"
			if ev.Event.State == tao.ElementStatePressed {
				gotState = "Pressed"
			}
			gotTxt := "NONE"
			if ev.Event.Text != nil {
				gotTxt = escCompare(*ev.Event.Text)
			}
			gotTxtAll := "NONE"
			if s, ok := ev.Event.TextWithAllModifiers(); ok {
				gotTxtAll = escCompare(s)
			}
			gotKWM, _, _ := fmtGoKey(ev.Event.KeyWithoutModifiers())
			msgRows++
			if gotPhys != want.physical || gotLK != want.logical || gotLoc != want.location ||
				gotState != want.state || ev.Event.Repeat != want.repeat ||
				gotTxt != want.text || gotTxtAll != want.textAll ||
				gotKWM != want.keyNoMod || ev.IsSynthetic != want.synthetic {
				addDiff(fmt.Sprintf("MSG_OUT %s#%d[%d]: got phys=%s lk=%s loc=%s st=%s rep=%v txt=%s all=%s kwm=%s syn=%v want phys=%s lk=%s loc=%s st=%s rep=%v txt=%s all=%s kwm=%s syn=%v",
					st.seqID, st.stepIdx, i,
					gotPhys, gotLK, gotLoc, gotState, ev.Event.Repeat, gotTxt, gotTxtAll, gotKWM, ev.IsSynthetic,
					want.physical, want.logical, want.location, want.state, want.repeat, want.text, want.textAll, want.keyNoMod, want.synthetic))
			}
		}
	}

	if layoutRows == 0 || msgRows == 0 {
		return layoutRows, msgRows, fmt.Errorf("empty comparison side: layoutRows=%d msgRows=%d", layoutRows, msgRows)
	}
	if len(diffMsgs) > 0 {
		limit := len(diffMsgs)
		if limit > 25 {
			limit = 25
		}
		return layoutRows, msgRows, fmt.Errorf("found %d total differences across %d layout rows and %d message rows:\n%s",
			len(diffMsgs), layoutRows, msgRows, strings.Join(diffMsgs[:limit], "\n"))
	}
	return layoutRows, msgRows, nil
}

func findCompareFile(dir, base string) string {
	if p := filepath.Join(dir, base+".tsv"); fileExists(p) {
		return p
	}
	if p := filepath.Join(dir, base+".tsv.gz"); fileExists(p) {
		return p
	}
	return ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func readAllMaybeGzip(t *testing.T, path string) string {
	t.Helper()
	rc, err := openMaybeGzip(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestUpstreamWindowsKeyboardCompare(t *testing.T) {
	dir := os.Getenv("W6_COMPARE_DIR")
	if dir == "" {
		dir = "testdata"
	}
	lp := findCompareFile(dir, "layouts")
	mp := findCompareFile(dir, "messages")
	if lp == "" || mp == "" {
		t.Fatalf("missing layouts/messages recordings in %s (layouts=%q messages=%q)", dir, lp, mp)
	}
	_ = utf16.IsSurrogate
	layoutRows, msgRows, err := compareLayoutsAndMessages(lp, mp)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("matched %d layout rows and %d message rows with 0 differences across %d layouts and %d sequences",
		layoutRows, msgRows, len(expectedWinKLIDs), len(expectedWinSequences))
}

func TestUpstreamCompareRejectsIncompleteAndCorrupted(t *testing.T) {
	lp := findCompareFile("testdata", "layouts")
	mp := findCompareFile("testdata", "messages")
	if lp == "" || mp == "" {
		t.Fatalf("missing committed fixtures in testdata")
	}
	origL := readAllMaybeGzip(t, lp)
	origM := readAllMaybeGzip(t, mp)
	linesL := strings.Split(strings.TrimSuffix(origL, "\n"), "\n")
	linesM := strings.Split(strings.TrimSuffix(origM, "\n"), "\n")

	runCase := func(name string, lText, mText string) {
		t.Run(name, func(t *testing.T) {
			d := t.TempDir()
			lf := filepath.Join(d, "layouts.tsv")
			mf := filepath.Join(d, "messages.tsv")
			if err := os.WriteFile(lf, []byte(lText), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(mf, []byte(mText), 0o644); err != nil {
				t.Fatal(err)
			}
			_, _, err := compareLayoutsAndMessages(lf, mf)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", name)
			}
			if errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected missing file error: %v", err)
			}
		})
	}

	// 1. Empty recordings.
	runCase("empty_files", "", "")

	// 2. Last event physical key Backquote -> KeyA.
	m1 := append([]string(nil), linesM...)
	mutated := false
	for i := len(m1) - 1; i >= 0; i-- {
		if strings.HasPrefix(m1[i], "MSG_OUT\t") && strings.Contains(m1[i], "\tBackquote\t") {
			m1[i] = strings.Replace(m1[i], "\tBackquote\t", "\tKeyA\t", 1)
			mutated = true
			break
		}
	}
	if !mutated {
		t.Fatal("could not find Backquote MSG_OUT row")
	}
	runCase("last_msg_out_physical_key_changed", origL, strings.Join(m1, "\n")+"\n")

	// 3. Last MSG_OUT deleted while MSG_RES still expects 1.
	m2 := append([]string(nil), linesM...)
	for i := len(m2) - 1; i >= 0; i-- {
		if strings.HasPrefix(m2[i], "MSG_OUT\t") {
			m2 = append(m2[:i], m2[i+1:]...)
			break
		}
	}
	runCase("last_msg_out_deleted", origL, strings.Join(m2, "\n")+"\n")

	// 4. Remove de_syskey_sequence.
	var m3 []string
	for _, ln := range linesM {
		if strings.Contains(ln, "\tde_syskey_sequence\t") {
			continue
		}
		m3 = append(m3, ln)
	}
	runCase("missing_de_syskey_sequence", origL, strings.Join(m3, "\n")+"\n")

	// 5. Last KEY row removed.
	l4 := append([]string(nil), linesL...)
	for i := len(l4) - 1; i >= 0; i-- {
		if strings.HasPrefix(l4[i], "KEY\t") {
			l4 = append(l4[:i], l4[i+1:]...)
			break
		}
	}
	runCase("last_key_removed", strings.Join(l4, "\n")+"\n", origM)

	// 6. Remove all 00011009 rows.
	var l5 []string
	for _, ln := range linesL {
		if strings.Contains(ln, "\t00011009\t") {
			continue
		}
		l5 = append(l5, ln)
	}
	runCase("missing_layout_00011009", strings.Join(l5, "\n")+"\n", origM)

	// 7. Removed row in the middle (KEY row).
	var l6 []string
	removedMid := false
	keyCount := 0
	for _, ln := range linesL {
		if strings.HasPrefix(ln, "KEY\t") {
			keyCount++
			if keyCount == 1000 {
				removedMid = true
				continue
			}
		}
		l6 = append(l6, ln)
	}
	if !removedMid {
		t.Fatal("failed to remove middle KEY row")
	}
	runCase("middle_key_row_removed", strings.Join(l6, "\n")+"\n", origM)

	// 8. Doubled row (KEY and MSG_OUT).
	var l7 []string
	doubledL := false
	for _, ln := range linesL {
		l7 = append(l7, ln)
		if !doubledL && strings.HasPrefix(ln, "KEY\t") {
			l7 = append(l7, ln)
			doubledL = true
		}
	}
	runCase("doubled_key_row", strings.Join(l7, "\n")+"\n", origM)

	var m7 []string
	doubledM := false
	for _, ln := range linesM {
		m7 = append(m7, ln)
		if !doubledM && strings.HasPrefix(ln, "MSG_OUT\t") {
			m7 = append(m7, ln)
			doubledM = true
		}
	}
	runCase("doubled_msg_out_row", origL, strings.Join(m7, "\n")+"\n")

	// 9. Swapped events (two consecutive MSG_OUT rows in us_focus_held_keys).
	m8 := append([]string(nil), linesM...)
	idx0, idx1 := -1, -1
	for i, ln := range m8 {
		if strings.HasPrefix(ln, "MSG_OUT\tus_focus_held_keys\t0\t0\t") {
			idx0 = i
		} else if strings.HasPrefix(ln, "MSG_OUT\tus_focus_held_keys\t0\t1\t") {
			idx1 = i
		}
	}
	if idx0 < 0 || idx1 < 0 {
		t.Fatal("could not find us_focus_held_keys MSG_OUT[0]/[1]")
	}
	m8[idx0], m8[idx1] = m8[idx1], m8[idx0]
	runCase("swapped_msg_out_events", origL, strings.Join(m8, "\n")+"\n")

	// 10. Swapped MSG_IN steps.
	m9 := append([]string(nil), linesM...)
	s0, s1 := -1, -1
	for i, ln := range m9 {
		if strings.HasPrefix(ln, "MSG_IN\tus_press_repeat_release\t0\t") {
			s0 = i
		} else if strings.HasPrefix(ln, "MSG_IN\tus_press_repeat_release\t1\t") {
			s1 = i
		}
	}
	if s0 < 0 || s1 < 0 {
		t.Fatal("could not find us_press_repeat_release MSG_IN[0]/[1]")
	}
	m9[s0], m9[s1] = m9[s1], m9[s0]
	runCase("swapped_msg_in_steps", origL, strings.Join(m9, "\n")+"\n")

	// 11. Skipped layout / skipped sequence / malformed line.
	runCase("layout_skip_row", "LAYOUT_SKIP\tus\t00000409\n"+origL, origM)
	runCase("seq_skip_row", origL, "SEQ_SKIP\tus_press_repeat_release\t00000409\n"+origM)
	var badBuf bytes.Buffer
	badBuf.WriteString(origL)
	badBuf.WriteString("BAD_KIND\t1\t2\n")
	runCase("malformed_unknown_row", badBuf.String(), origM)
}
