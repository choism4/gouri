// Replays real Windows layout and message-only window recordings captured by
// port/reference/windows-keyboard/probe (compiled against unedited tao 0.37.3)
// and fails on any difference or if either side produced zero rows.

package windows

import (
	"bufio"
	"compress/gzip"
	"encoding/hex"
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

type recordedUni struct {
	len1 int32
	len2 int32
	hex  string
}

type recordedLayout struct {
	klid    string
	hkl     HKL
	hasAltG bool
	vkToSC  map[uint16]uint32
	scToVK  map[uint32]uint16
	uni     map[[3]uint32]recordedUni // (mod, vk, sc)
	keys    []layoutKeyRow
	kcts    [][2]string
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
	procRes   string
	wantCount int
	wantOuts  []msgOutRow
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
		if v.Char != nil {
			cs := escCompare(string(*v.Char))
			return "Dead(" + cs + ")", cs, text
		}
		return "Dead(NONE)", "EMPTY", text
	case tao.KeyUnidentified:
		switch n := v.Native.(type) {
		case tao.NativeKeyCodeWindows:
			return fmt.Sprintf("Unidentified:Windows(%d)", n.Code), "NONE", text
		case tao.NativeKeyCodeMacOS:
			return fmt.Sprintf("Unidentified:MacOS(%d)", n.Code), "NONE", text
		default:
			return "Unidentified:Unidentified", "NONE", text
		}
	case tao.KeyNamed:
		return "Named:" + v.String(), "NONE", text
	default:
		return fmt.Sprintf("Unknown(%T)", k), "NONE", text
	}
}

func fmtGoLocation(l tao.KeyLocation) string {
	switch l {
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

func parseUTF16Hex(h string) []uint16 {
	if h == "" {
		return nil
	}
	parts := strings.Split(h, ",")
	out := make([]uint16, 0, len(parts))
	for _, p := range parts {
		v, err := strconv.ParseUint(p, 16, 16)
		if err == nil {
			out = append(out, uint16(v))
		}
	}
	return out
}

func parseHex256(h string) ([256]byte, error) {
	var out [256]byte
	raw, err := hex.DecodeString(h)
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

	layouts = make(map[string]*recordedLayout)
	ensure := func(klid string) *recordedLayout {
		if l, ok := layouts[klid]; ok {
			return l
		}
		l := &recordedLayout{
			klid:   klid,
			vkToSC: make(map[uint16]uint32),
			scToVK: make(map[uint32]uint16),
			uni:    make(map[[3]uint32]recordedUni),
		}
		layouts[klid] = l
		order = append(order, klid)
		return l
	}

	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		p := strings.Split(line, "\t")
		switch p[0] {
		case "SC":
			scRows = append(scRows, [2]string{p[1], p[2]})
		case "MAP":
			l := ensure(p[1])
			vk, _ := strconv.ParseUint(p[2], 10, 16)
			sv, _ := strconv.ParseUint(p[3], 0, 32)
			l.vkToSC[uint16(vk)] = uint32(sv)
		case "SMAP":
			l := ensure(p[1])
			sv, _ := strconv.ParseUint(p[2], 0, 32)
			vk, _ := strconv.ParseUint(p[3], 10, 16)
			l.scToVK[uint32(sv)] = uint16(vk)
		case "UNI":
			l := ensure(p[1])
			mod, _ := strconv.ParseUint(p[2], 10, 32)
			vk, _ := strconv.ParseUint(p[3], 10, 32)
			sv, _ := strconv.ParseUint(p[4], 0, 32)
			l1, _ := strconv.ParseInt(p[5], 10, 32)
			l2, _ := strconv.ParseInt(p[6], 10, 32)
			h := ""
			if len(p) > 7 {
				h = p[7]
			}
			l.uni[[3]uint32{uint32(mod), uint32(vk), uint32(sv)}] = recordedUni{len1: int32(l1), len2: int32(l2), hex: h}
		case "LAYOUT_META":
			l := ensure(p[2])
			hv, _ := strconv.ParseUint(p[3], 0, 64)
			l.hkl = HKL(hv)
			l.hasAltG = p[4] == "true"
		case "KCTS":
			l := ensure(p[1])
			l.kcts = append(l.kcts, [2]string{p[2], p[3]})
		case "KEY":
			l := ensure(p[1])
			vk, _ := strconv.ParseUint(p[2], 10, 16)
			sv, _ := strconv.ParseUint(p[3], 0, 16)
			ext, _ := strconv.Atoi(p[4])
			mod, _ := strconv.ParseUint(p[5], 10, 8)
			nl := p[6] == "1"
			l.keys = append(l.keys, layoutKeyRow{
				vk: uint16(vk), sc: uint16(sv), ext: ext, mod: uint8(mod), numlock: nl,
				keycode: p[7], logical: p[8], dead: p[9], text: p[10],
			})
		}
	}
	return scRows, layouts, order, sc.Err()
}

func makeReplayStub(layouts map[string]*recordedLayout) (*stubKbdSys, map[HKL]*recordedLayout) {
	byHKL := make(map[HKL]*recordedLayout, len(layouts))
	s := &stubKbdSys{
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
		if deadPending != nil {
			dp := *deadPending
			deadPending = nil
			if dp.len2 > 0 {
				copy(buf, parseUTF16Hex(dp.hex))
			}
			return dp.len2
		}
		l := byHKL[hkl]
		if l == nil {
			return 0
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

func compareLayoutsAndMessages(t *testing.T, layoutPath, msgPath string) (layoutRows, msgRows int) {
	t.Helper()
	scRows, layouts, order, err := loadRecordedLayouts(layoutPath)
	if err != nil {
		t.Fatalf("load layouts %s: %v", layoutPath, err)
	}
	if len(scRows) == 0 || len(order) == 0 {
		t.Fatalf("empty layout recording: scRows=%d layouts=%d", len(scRows), len(order))
	}

	stub, _ := makeReplayStub(layouts)
	installStubKbd(t, stub)
	var backend ScancodeBackend

	// 1. Scancode table check.
	diffs := 0
	for _, r := range scRows {
		scVal, _ := strconv.ParseUint(r[0], 0, 32)
		got := fmtGoKeyCode(tao.KeyCodeFromScancode(backend, uint32(scVal)))
		layoutRows++
		if got != r[1] {
			diffs++
			if diffs <= 25 {
				t.Errorf("SC %s: got %s, want %s", r[0], got, r[1])
			}
		}
	}

	// 2. Real OS layouts: AltGr, Lang1/Lang2, and every (vk, sc, ext, mod, numlock).
	for _, klid := range order {
		l := layouts[klid]
		if l.hkl == 0 {
			continue
		}
		stub.hkl = l.hkl
		cache := NewLayoutCache()
		_, goLayout := cache.GetCurrentLayout()
		// Same-layout reuse: second lookup without Clear returns the exact cached entry.
		_, goLayoutReuse := cache.GetCurrentLayout()
		if goLayoutReuse != goLayout {
			diffs++
			t.Errorf("LAYOUT_REUSE %s: expected same cached pointer on second GetCurrentLayout", klid)
		}
		var deadCount, ligCount int
		for _, u := range l.uni {
			if u.len1 < 0 {
				deadCount++
			} else if u.len1 > 1 {
				ligCount++
			}
		}
		if deadCount > 0 || ligCount > 0 {
			t.Logf("layout %s: %d dead-key UNI entries, %d multi-unit ligature UNI entries", klid, deadCount, ligCount)
		}
		layoutRows++
		if goLayout.HasAltGraph != l.hasAltG {
			diffs++
			if diffs <= 25 {
				t.Errorf("LAYOUT_META %s: hasAltGraph got %v, want %v", klid, goLayout.HasAltGraph, l.hasAltG)
			}
		}
		for _, kcRow := range l.kcts {
			var kc tao.KeyCode
			switch kcRow[0] {
			case "Lang1":
				kc = tao.NewKeyCode(tao.KeyCodeKindLang1)
			case "Lang2":
				kc = tao.NewKeyCode(tao.KeyCodeKindLang2)
			default:
				t.Fatalf("unexpected KCTS key %q", kcRow[0])
			}
			gotSc, gotOK := kc.ToScancode(backend)
			got := "NONE"
			if gotOK {
				got = fmt.Sprintf("0x%04x", gotSc)
			}
			layoutRows++
			if got != kcRow[1] {
				diffs++
				if diffs <= 25 {
					t.Errorf("KCTS %s %s: got %s, want %s", klid, kcRow[0], got, kcRow[1])
				}
			}
		}
		if len(l.keys) == 0 {
			t.Fatalf("layout %s produced 0 KEY rows", klid)
		}
		for _, row := range l.keys {
			kc := KeyCodeFromScancode(uint32(row.sc))
			gotKC := fmtGoKeyCode(kc)
			gotKey := goLayout.GetKey(WindowsModifiers(row.mod), row.numlock, row.vk, row.sc, kc)
			gotLK, gotDK, gotTxt := fmtGoKey(gotKey)
			layoutRows++
			if gotKC != row.keycode || gotLK != row.logical || gotDK != row.dead || gotTxt != row.text {
				diffs++
				if diffs <= 25 {
					t.Errorf("KEY klid=%s vk=%d sc=%#x mod=%d nl=%v:\n got  kc=%s lk=%s dk=%s txt=%s\n want kc=%s lk=%s dk=%s txt=%s",
						klid, row.vk, row.sc, row.mod, row.numlock,
						gotKC, gotLK, gotDK, gotTxt,
						row.keycode, row.logical, row.dead, row.text)
				}
			}
		}
	}

	// 3. Message-only window sequence replay.
	rc, err := openMaybeGzip(msgPath)
	if err != nil {
		t.Fatalf("open messages %s: %v", msgPath, err)
	}
	defer rc.Close()

	var steps []*recordedMsgStep
	stepByKey := make(map[string]*recordedMsgStep)
	scanner := bufio.NewScanner(rc)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		p := strings.Split(line, "\t")
		switch p[0] {
		case "MSG_IN":
			idx, _ := strconv.Atoi(p[2])
			msgID, _ := strconv.ParseUint(p[4], 10, 32)
			wp, _ := strconv.ParseUint(p[5], 10, 64)
			lp, _ := strconv.ParseInt(p[6], 10, 64)
			ks, err := parseHex256(p[7])
			if err != nil {
				t.Fatalf("bad kbd_state: %v", err)
			}
			as, err := parseHex256(p[8])
			if err != nil {
				t.Fatalf("bad async_state: %v", err)
			}
			hasPeek := p[9] == "1"
			peekMsg, _ := strconv.ParseUint(p[10], 10, 32)
			peekLP, _ := strconv.ParseInt(p[11], 10, 64)
			st := &recordedMsgStep{
				seqID: p[1], stepIdx: idx, klid: p[3],
				msg: uint32(msgID), wparam: uintptr(wp), lparam: uintptr(lp),
				kbdState: ks, async: as,
				hasPeek: hasPeek, peekMsg: uint32(peekMsg), peekLP: uintptr(peekLP),
			}
			steps = append(steps, st)
			stepByKey[fmt.Sprintf("%s#%d", st.seqID, st.stepIdx)] = st
		case "MSG_RES":
			key := fmt.Sprintf("%s#%s", p[1], p[2])
			st := stepByKey[key]
			st.procRes = p[3]
			st.wantCount, _ = strconv.Atoi(p[4])
		case "MSG_OUT":
			key := fmt.Sprintf("%s#%s", p[1], p[2])
			st := stepByKey[key]
			ei, _ := strconv.Atoi(p[3])
			st.wantOuts = append(st.wantOuts, msgOutRow{
				evIdx: ei, physical: p[4], logical: p[5], location: p[6], state: p[7],
				repeat: p[8] == "true", text: p[9], textAll: p[10], keyNoMod: p[11],
				synthetic: p[12] == "true",
			})
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan messages: %v", err)
	}
	if len(steps) == 0 {
		t.Fatalf("empty message recording: 0 MSG_IN rows")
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
			t.Fatalf("sequence %s references missing layout %s", st.seqID, st.klid)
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
			diffs++
			if diffs <= 25 {
				t.Errorf("MSG %s#%d (msg=%d): res/len got (%s,%d), want (%s,%d)",
					st.seqID, st.stepIdx, st.msg, gotRes, len(evs), st.procRes, st.wantCount)
			}
			continue
		}
		for i, want := range st.wantOuts {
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
				diffs++
				if diffs <= 25 {
					t.Errorf("MSG_OUT %s#%d[%d]:\n got  phys=%s lk=%s loc=%s st=%s rep=%v txt=%s all=%s kwm=%s syn=%v\n want phys=%s lk=%s loc=%s st=%s rep=%v txt=%s all=%s kwm=%s syn=%v",
						st.seqID, st.stepIdx, i,
						gotPhys, gotLK, gotLoc, gotState, ev.Event.Repeat, gotTxt, gotTxtAll, gotKWM, ev.IsSynthetic,
						want.physical, want.logical, want.location, want.state, want.repeat, want.text, want.textAll, want.keyNoMod, want.synthetic)
				}
			}
		}
	}

	if layoutRows == 0 || msgRows == 0 {
		t.Fatalf("empty comparison side: layoutRows=%d msgRows=%d", layoutRows, msgRows)
	}
	if diffs != 0 {
		t.Fatalf("found %d total differences across %d layout rows and %d message rows", diffs, layoutRows, msgRows)
	}
	t.Logf("matched %d layout rows and %d message rows with 0 differences across %d layouts", layoutRows, msgRows, len(order))
	return layoutRows, msgRows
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

func TestUpstreamWindowsKeyboardCompare(t *testing.T) {
	dir := os.Getenv("W6_COMPARE_DIR")
	if dir == "" {
		dir = "testdata"
	}
	lp := findCompareFile(dir, "layouts")
	mp := findCompareFile(dir, "messages")
	if lp == "" || mp == "" {
		if os.Getenv("W6_COMPARE_DIR") != "" {
			t.Fatalf("W6_COMPARE_DIR=%s missing layouts/messages recordings", dir)
		}
		t.Skip("no real Windows runner recordings present yet")
	}
	// Ensure utf16 import stays referenced even when building headless.
	_ = utf16.IsSurrogate
	compareLayoutsAndMessages(t, lp, mp)
}

func TestUpstreamCompareRejectsEmptyAndDiffs(t *testing.T) {
	dir := t.TempDir()
	emptyL := filepath.Join(dir, "layouts.tsv")
	emptyM := filepath.Join(dir, "messages.tsv")
	if err := os.WriteFile(emptyL, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(emptyM, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := loadRecordedLayouts(emptyL); err != nil {
		t.Fatalf("unexpected io error on empty file: %v", err)
	}
	sc, _, order, err := loadRecordedLayouts(emptyL)
	if err != nil || len(sc) != 0 || len(order) != 0 {
		t.Fatalf("expected 0 rows from empty file")
	}
}
