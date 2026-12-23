// Differential test against unmodified tao 0.37.3
// src/platform_impl/windows/keycode.rs compiled with rustc.

package windows

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
)

type stubKbdSys struct {
	hkl            HKL
	kbdState       [256]byte
	asyncState     map[uint16]int16
	keyState       map[uint16]int16
	vkToScancode   map[HKL]map[uint16]uint32
	scancodeToVK   map[HKL]map[uint32]uint16
	toUnicode      func(vkey, scancode uint32, state *[256]byte, buf []uint16, flags uint32, hkl HKL) int32
	peekQueue      []MSG
	onPeek         func()
	imeHimc        HIMC
	imeData        []byte
	imeSizeErr     bool
	imeReadErr     bool
	imeReleases    int
	imeCalls       []string
	toUnicodeCalls int
	toUnicodeFlags []uint32
	toUnicodeArgs  []struct {
		vkey, scancode, flags uint32
		hkl                   HKL
	}
	peekCalls []struct {
		hwnd                   HWND
		msgMin, msgMax, remove uint32
	}
}

func installStubKbd(t *testing.T, s *stubKbdSys) *stubKbdSys {
	t.Helper()
	if s.vkToScancode == nil {
		s.vkToScancode = make(map[HKL]map[uint16]uint32)
	}
	if s.scancodeToVK == nil {
		s.scancodeToVK = make(map[HKL]map[uint32]uint16)
	}
	if s.asyncState == nil {
		s.asyncState = make(map[uint16]int16)
	}
	if s.keyState == nil {
		s.keyState = make(map[uint16]int16)
	}
	old := kbdSys
	kbdSys = s
	globalLayoutCacheMu.Lock()
	globalLayoutCache.Clear()
	globalLayoutCacheMu.Unlock()
	t.Cleanup(func() {
		kbdSys = old
		globalLayoutCacheMu.Lock()
		globalLayoutCache.Clear()
		globalLayoutCacheMu.Unlock()
	})
	return s
}

func (s *stubKbdSys) GetKeyboardLayout(uint32) HKL { return s.hkl }
func (s *stubKbdSys) GetKeyboardState(state *[256]byte) bool {
	*state = s.kbdState
	return true
}
func (s *stubKbdSys) GetAsyncKeyState(vkey int32) int16 { return s.asyncState[uint16(vkey)] }
func (s *stubKbdSys) GetKeyState(vkey int32) int16      { return s.keyState[uint16(vkey)] }
func (s *stubKbdSys) MapVirtualKeyEx(code, mapType uint32, hkl HKL) uint32 {
	if mapType == MAPVK_VK_TO_VSC_EX {
		if m, ok := s.vkToScancode[hkl]; ok {
			return m[uint16(code)]
		}
		return 0
	}
	if mapType == MAPVK_VSC_TO_VK_EX {
		if m, ok := s.scancodeToVK[hkl]; ok {
			return uint32(m[code])
		}
		return 0
	}
	return 0
}
func (s *stubKbdSys) ToUnicodeEx(vkey, scancode uint32, state *[256]byte, buf []uint16, flags uint32, hkl HKL) int32 {
	s.toUnicodeCalls++
	s.toUnicodeFlags = append(s.toUnicodeFlags, flags)
	s.toUnicodeArgs = append(s.toUnicodeArgs, struct {
		vkey, scancode, flags uint32
		hkl                   HKL
	}{vkey, scancode, flags, hkl})
	if s.toUnicode == nil {
		return 0
	}
	return s.toUnicode(vkey, scancode, state, buf, flags, hkl)
}
func (s *stubKbdSys) PeekKeyMessage(hwnd HWND, msgMin, msgMax, removeMsg uint32) (MSG, bool) {
	s.peekCalls = append(s.peekCalls, struct {
		hwnd                   HWND
		msgMin, msgMax, remove uint32
	}{hwnd, msgMin, msgMax, removeMsg})
	if s.onPeek != nil {
		fn := s.onPeek
		s.onPeek = nil
		fn()
	}
	if len(s.peekQueue) == 0 {
		return MSG{}, false
	}
	m := s.peekQueue[0]
	s.peekQueue = s.peekQueue[1:]
	return m, true
}
func (s *stubKbdSys) ImmGetContext(HWND) HIMC {
	s.imeCalls = append(s.imeCalls, "ImmGetContext")
	return s.imeHimc
}
func (s *stubKbdSys) ImmGetCompositionString(_ HIMC, _ uint32, buf []byte) int32 {
	if buf == nil {
		s.imeCalls = append(s.imeCalls, "ImmGetSize")
		if s.imeSizeErr {
			return -1
		}
		return int32(len(s.imeData))
	}
	s.imeCalls = append(s.imeCalls, "ImmGetData")
	if s.imeReadErr {
		return -1
	}
	return int32(copy(buf, s.imeData))
}
func (s *stubKbdSys) ImmReleaseContext(HWND, HIMC) bool {
	s.imeReleases++
	s.imeCalls = append(s.imeCalls, "ImmReleaseContext")
	return true
}

func formatKeyCodeForOracle(k tao.KeyCode) string {
	if k.Kind() == tao.KeyCodeKindUnidentified {
		switch n := k.Native().(type) {
		case tao.NativeKeyCodeWindows:
			return fmt.Sprintf("Unidentified:Windows(%d)", n.Code)
		case tao.NativeKeyCodeMacOS:
			return fmt.Sprintf("Unidentified:MacOS(%d)", n.Code)
		default:
			return "Unidentified:Unidentified"
		}
	}
	return k.String()
}

func TestWindowsKeycodeMatchesCompiledUpstream(t *testing.T) {
	f, err := os.Open("testdata/upstream_windows_keycode.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	stub := installStubKbd(t, &stubKbdSys{})
	var backend ScancodeBackend

	// Build name -> KeyCode map from generated table.
	byName := make(map[string]tao.KeyCode, 200)
	for kind := tao.KeyCodeKind(1); kind < tao.KeyCodeKind(250); kind++ {
		kc := tao.NewKeyCode(kind)
		name := kc.String()
		if strings.HasPrefix(name, "KeyCode(") {
			break
		}
		byName[name] = kc
	}
	byName["Unidentified:Windows(4660)"] = tao.NewKeyCodeUnidentified(tao.NativeKeyCodeWindows{Code: 0x1234})
	byName["Unidentified:MacOS(18)"] = tao.NewKeyCodeUnidentified(tao.NativeKeyCodeMacOS{Code: 0x12})
	byName["Unidentified:Unidentified"] = tao.NewKeyCodeUnidentified(tao.NativeKeyCodeUnidentified{})

	sc := bufio.NewScanner(f)
	rows := 0
	diffs := 0
	for sc.Scan() {
		parts := strings.Split(sc.Text(), "\t")
		rows++
		switch parts[0] {
		case "FROM":
			val, err := strconv.ParseUint(parts[1], 0, 32)
			if err != nil {
				t.Fatalf("bad scancode %q: %v", parts[1], err)
			}
			got := formatKeyCodeForOracle(tao.KeyCodeFromScancode(backend, uint32(val)))
			if got != parts[2] {
				diffs++
				t.Errorf("FROM %s: got %s, want %s", parts[1], got, parts[2])
			}
		case "TO":
			hkl, err := strconv.ParseUint(parts[1], 0, 64)
			if err != nil {
				t.Fatalf("bad hkl %q: %v", parts[1], err)
			}
			stub.hkl = HKL(hkl)
			kc, ok := byName[parts[2]]
			if !ok {
				t.Fatalf("unknown keycode name %q", parts[2])
			}
			gotSc, gotOK := kc.ToScancode(backend)
			if parts[3] == "NONE" {
				if gotOK {
					diffs++
					t.Errorf("TO hkl=%s key=%s: got %#x, want NONE", parts[1], parts[2], gotSc)
				}
			} else {
				wantSc, err := strconv.ParseUint(parts[3], 0, 32)
				if err != nil {
					t.Fatalf("bad scancode %q: %v", parts[3], err)
				}
				if !gotOK || gotSc != uint32(wantSc) {
					diffs++
					t.Errorf("TO hkl=%s key=%s: got (%#x,%v), want %#x", parts[1], parts[2], gotSc, gotOK, wantSc)
				}
			}
		default:
			t.Fatalf("unknown row kind %q", parts[0])
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if rows != 1497 || diffs != 0 {
		t.Fatalf("compared %d rows with %d diffs (want 1497 rows, 0 diffs)", rows, diffs)
	}
}
