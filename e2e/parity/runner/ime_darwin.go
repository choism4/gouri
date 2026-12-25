//go:build darwin

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

const (
	koreanMethod = "com.apple.inputmethod.Korean"
	koreanTwoSet = koreanMethod + ".2SetKorean"
)

// koreanIME switches the input source before the app starts: one that is chosen
// from another process reaches an app that already has focus only sometimes.
//
// The Text Input Sources API wants the main thread, so another process of this
// program calls it.
func koreanIME(_ *hands, u *undo) error {
	list, err := sources("list")
	if err != nil {
		return constraint{"macOS does not list its input sources: " + err.Error()}
	}
	enabled := map[string]bool{}
	for _, line := range strings.Split(list, "\n") {
		id, state, _ := strings.Cut(line, " ")
		enabled[id] = state == "enabled"
	}
	if _, known := enabled[koreanTwoSet]; !known {
		return constraint{"macOS knows no input source " + koreanTwoSet}
	}
	before, err := sources("current")
	if err != nil {
		return constraint{"macOS does not name its current input source: " + err.Error()}
	}
	for _, id := range []string{koreanMethod, koreanTwoSet} {
		if enabled[id] {
			continue
		}
		u.push("the input source "+id, func() error { _, err := sources("disable", id); return err })
		if _, err := sources("enable", id); err != nil {
			return constraint{fmt.Sprintf("macOS does not enable the input source %s: %v", id, err)}
		}
	}
	u.push("the chosen input source", func() error { return choose(before) })
	if err := choose(koreanTwoSet); err != nil {
		return constraint{"macOS does not switch the input source: " + err.Error()}
	}
	return nil
}

func choose(id string) error {
	if _, err := sources("select", id); err != nil {
		return err
	}
	// Another process must see the switch, including when undo restores
	// the original source. Keep the old one-second grace period.
	deadline := time.Now().Add(time.Second)
	for {
		now, err := sources("current")
		if err == nil && now == id {
			return nil
		}
		if left := time.Until(deadline); left > 0 {
			time.Sleep(min(left, 100*time.Millisecond))
			continue
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("the input source is %s, want %s", now, id)
	}
}

// hangulOn has nothing to do: the source has no Latin mode.
func hangulOn(*hands) error { return nil }

// candidateKey asks for the Hanja of the syllable.
func candidateKey(in *hands) error { return in.Press(osinput.KeyReturn, osinput.Alt) }

// sources is replaced by the unit tests, which must not change the machine.
var sources = askSources

func askSources(args ...string) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	var stderr strings.Builder
	cmd := exec.Command(self, append([]string{inputSourceCommand}, args...)...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("input-source %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

func init() {
	if len(os.Args) > 1 && os.Args[1] == inputSourceCommand {
		runtime.LockOSThread() // the main goroutine keeps the main thread
	}
}

// inputSource is the other process: list, current, or select, enable and disable
// with the ID of an input source.
func inputSource(args []string) error {
	var id string
	switch {
	case len(args) == 1 && (args[0] == "list" || args[0] == "current"):
	case len(args) == 2 && (args[0] == "select" || args[0] == "enable" || args[0] == "disable"):
		id = args[1]
		if err := mayDrive(os.Getenv); err != nil {
			return err
		}
	default:
		return errors.New("usage: runner input-source list|current|select <id>|enable <id>|disable <id>")
	}
	t, err := loadTIS()
	if err != nil {
		return err
	}
	if args[0] == "current" {
		fmt.Println(t.id(t.current()))
		return nil
	}
	list := t.list(0, true)
	if list == 0 {
		return errors.New("macOS lists no input sources")
	}
	for i := range t.count(list) {
		source := t.item(list, i)
		if id == "" {
			state := "disabled"
			if t.boolean(t.property(source, t.isEnabled)) {
				state = "enabled"
			}
			fmt.Println(t.id(source), state)
			continue
		}
		if t.id(source) != id {
			continue
		}
		do := map[string]func(uintptr) int32{"select": t.choose, "enable": t.enable, "disable": t.disable}[args[0]]
		if status := do(source); status != 0 {
			return fmt.Errorf("%s %s: OSStatus %d", args[0], id, status)
		}
		return nil
	}
	if id != "" {
		return fmt.Errorf("macOS knows no input source %s", id)
	}
	return nil
}

// tis is the part of Text Input Sources and Core Foundation needed here. What
// it copies lives until the process ends, which is at once.
type tis struct {
	list                    func(filter uintptr, all bool) uintptr
	current                 func() uintptr
	property                func(source, key uintptr) uintptr
	choose, enable, disable func(source uintptr) int32
	count                   func(array uintptr) int
	item                    func(array uintptr, i int) uintptr
	text                    func(s uintptr, buf *byte, size int, encoding uint32) bool
	boolean                 func(b uintptr) bool
	sourceID, isEnabled     uintptr
}

func loadTIS() (*tis, error) {
	carbon, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	t := &tis{}
	for name, f := range map[string]any{
		"TISCreateInputSourceList": &t.list, "TISCopyCurrentKeyboardInputSource": &t.current, "TISGetInputSourceProperty": &t.property,
		"TISSelectInputSource": &t.choose, "TISEnableInputSource": &t.enable, "TISDisableInputSource": &t.disable,
		"CFArrayGetCount": &t.count, "CFArrayGetValueAtIndex": &t.item, "CFStringGetCString": &t.text, "CFBooleanGetValue": &t.boolean,
	} {
		purego.RegisterLibFunc(f, carbon, name)
	}
	for name, key := range map[string]*uintptr{"kTISPropertyInputSourceID": &t.sourceID, "kTISPropertyInputSourceIsEnabled": &t.isEnabled} {
		at, err := purego.Dlsym(carbon, name)
		if err != nil {
			return nil, err
		}
		*key = deref(at)
	}
	return t, nil
}

func (t *tis) id(source uintptr) string {
	const utf8 = 0x08000100
	if source == 0 {
		return ""
	}
	buf := make([]byte, 512)
	if s := t.property(source, t.sourceID); s == 0 || !t.text(s, &buf[0], len(buf), utf8) {
		return ""
	}
	text, _, _ := strings.Cut(string(buf), "\x00")
	return text
}

// deref reads the pointer a symbol of a library holds.
func deref(at uintptr) uintptr { return **(**uintptr)(unsafe.Pointer(&at)) }
