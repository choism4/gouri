//go:build darwin && !ios

// Opt-in real Carbon/CoreFoundation ABI & retain-count test executed on the
// macOS CI runner with M5_REAL_CARBON=1. Never opens a window or sends input.

package macos

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/ebitengine/purego"
)

var (
	mainThreadRealErr error
	mainThreadRealLog string
	mainThreadRan     bool
)

func init() {
	runtime.LockOSThread()
}

func TestMain(m *testing.M) {
	if os.Getenv("M5_REAL_CARBON") == "1" {
		mainThreadRan = true
		mainThreadRealLog, mainThreadRealErr = runRealCarbonCurrentLayout()
	}
	os.Exit(m.Run())
}

func TestMacOSRealCarbonCurrentLayout(t *testing.T) {
	if os.Getenv("M5_REAL_CARBON") != "1" {
		t.Skip("M5_REAL_CARBON != 1")
	}
	if !mainThreadRan {
		t.Fatal("TestMain did not execute real Carbon check on main thread")
	}
	if mainThreadRealErr != nil {
		t.Fatal(mainThreadRealErr)
	}
	t.Log(mainThreadRealLog)
}

func runRealCarbonCurrentLayout() (string, error) {
	libc, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return "", fmt.Errorf("dlopen libSystem: %w", err)
	}
	var pthreadMainNP func() int32
	purego.RegisterLibFunc(&pthreadMainNP, libc, "pthread_main_np")
	if pthreadMainNP() != 1 {
		return "", fmt.Errorf("expected execution on macOS main thread (pthread_main_np() != 1)")
	}

	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return "", fmt.Errorf("dlopen CoreFoundation: %w", err)
	}
	var cfGetRetainCount func(uintptr) int64
	purego.RegisterLibFunc(&cfGetRetainCount, cf, "CFGetRetainCount")

	src := macKeySys.TISCopyCurrentKeyboardLayoutInputSource()
	if src == 0 {
		return "", fmt.Errorf("TISCopyCurrentKeyboardLayoutInputSource returned 0")
	}
	before := cfGetRetainCount(src)

	// Load runner's CURRENT_DISP rows emitted by the unmodified Rust probe.
	dir := os.Getenv("M5_COMPARE_DIR")
	if dir == "" {
		dir = "testdata"
	}
	path := findMacCompareFile(dir)
	if path == "" {
		macKeySys.CFRelease(src)
		return "", fmt.Errorf("missing macos_keyboard.tsv(.gz) in %s", filepath.Clean(dir))
	}
	rc, err := openMacMaybeGzip(path)
	if err != nil {
		macKeySys.CFRelease(src)
		return "", err
	}
	defer rc.Close()

	var checked, diffs int
	var firstDiff string
	sc := bufio.NewScanner(rc)
	for sc.Scan() {
		p := strings.Split(sc.Text(), "\t")
		if p[0] != "CURRENT_DISP" {
			continue
		}
		keyCode, _ := strconv.ParseUint(p[1], 10, 16)
		wantRC, _ := strconv.ParseInt(p[2], 10, 32)
		wantUnits := parseHexU16List(p[3])

		got := GetModifierlessChar(uint16(keyCode))
		checked++
		if wantRC != 0 || len(wantUnits) == 0 {
			if _, isUnid := got.(tao.KeyUnidentified); !isUnid {
				diffs++
				if firstDiff == "" {
					firstDiff = fmt.Sprintf("CURRENT_DISP sc=%d: got %v, want Unidentified", keyCode, got)
				}
			}
		} else {
			want := tao.KeyCharacter{Text: string(utf16.Decode(wantUnits))}
			if !got.Equal(want) {
				diffs++
				if firstDiff == "" {
					firstDiff = fmt.Sprintf("CURRENT_DISP sc=%d: got %v, want %v", keyCode, got, want)
				}
			}
		}
	}
	after := cfGetRetainCount(src)
	macKeySys.CFRelease(src)
	if checked == 0 {
		return "", fmt.Errorf("0 CURRENT_DISP rows checked")
	}
	if before != after {
		return "", fmt.Errorf("TISInputSourceRef retain count leaked across %d real Go purego calls: %d -> %d", checked, before, after)
	}
	if diffs != 0 {
		return "", fmt.Errorf("%d diffs across %d real Carbon CURRENT_DISP rows (first: %s)", diffs, checked, firstDiff)
	}
	return fmt.Sprintf("real purego Carbon matched %d CURRENT_DISP rows on %s main thread (pthread_main_np=1) with retain count %d -> %d", checked, runtime.GOARCH, before, after), nil
}
