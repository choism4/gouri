//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// The Microsoft Korean input method, as the text services framework knows it.
var (
	koreanService = guid{0xA028AE76, 0x01B1, 0x46C2, [8]byte{0x99, 0xC4, 0xAC, 0xD9, 0x85, 0x8A, 0xE0, 0x2F}}
	koreanProfile = guid{0xB5FE1F02, 0xD5F2, 0x4445, [8]byte{0x9C, 0x03, 0xC5, 0x68, 0xF2, 0x3C, 0x99, 0xA1}}

	clsidProfiles  = guid{0x33C53A50, 0xF456, 0x4884, [8]byte{0xB0, 0x49, 0x85, 0xFD, 0x64, 0x3E, 0xCF, 0xED}}
	iidProfileMgr  = guid{0x71C6E74C, 0x0F28, 0x11D8, [8]byte{0xA8, 0x2A, 0x00, 0x06, 0x5B, 0x84, 0x43, 0x5C}}
	keyboardMethod = guid{0x34745C63, 0xB2F0, 0x4784, [8]byte{0x8B, 0x67, 0x5E, 0x12, 0xC8, 0x70, 0x1A, 0x31}}
)

const langKorean = 0x0412

const (
	vkHangul = 0x15
	vkHanja  = 0x19
)

type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}

// inputProfile is TF_INPUTPROCESSORPROFILE.
type inputProfile struct {
	kind                       uint32 // 1 is an input method, 2 a keyboard layout
	lang                       uint16
	service, profile, category guid
	substitute                 uintptr
	caps                       uint32
	layout                     uintptr
	flags                      uint32
}

var (
	ole32              = syscall.NewLazyDLL("ole32.dll")
	pCoInitializeEx    = ole32.NewProc("CoInitializeEx")
	pCoUninitialize    = ole32.NewProc("CoUninitialize")
	pCoCreateInstance  = ole32.NewProc("CoCreateInstance")
	pGetDefaultIMEWnd  = syscall.NewLazyDLL("imm32.dll").NewProc("ImmGetDefaultIMEWnd")
	pGetGUIThreadInfo  = user32.NewProc("GetGUIThreadInfo")
	pGetKeyboardLayout = user32.NewProc("GetKeyboardLayout")
	pKeybdEvent        = user32.NewProc("keybd_event")
	pMapVirtualKeyEx   = user32.NewProc("MapVirtualKeyExW")
	errNoProfile       = errors.New("the Korean input method is not registered")
	koreanInstall      bool // tried once in this process
	koreanInstallFail  error
)

// koreanIME makes the input method the one of the session before the app starts.
// The hosted Windows image has no Korean in its language list and may have no
// Korean input method at all; Windows Update then provides it.
func koreanIME(_ *hands, u *undo) error {
	if err := koreanLanguage(u); err != nil {
		return constraint{"Windows has no Korean input method to offer: " + err.Error()}
	}
	var before inputProfile
	err := withProfiles(func(m profileManager) error {
		var err error
		if before, err = m.active(); err != nil {
			return err
		}
		u.push("the input method", func() error {
			return withProfiles(func(m profileManager) error { return m.activate(before) })
		})
		return m.activate(korean)
	})
	if err != nil {
		return constraint{"Windows does not switch the input method: " + err.Error()}
	}
	time.Sleep(time.Second)
	return nil
}

var korean = inputProfile{kind: 1, lang: langKorean, service: koreanService, profile: koreanProfile}

// koreanLanguage installs the input method once and puts Korean into the
// language list of the user, without which Windows does not offer the profile.
func koreanLanguage(u *undo) error {
	registered := func() error { return withProfiles(func(m profileManager) error { return m.known(korean) }) }
	if registered() != nil {
		if !koreanInstall {
			koreanInstall = true
			koreanInstallFail = installKorean()
		}
		if koreanInstallFail != nil {
			return koreanInstallFail
		}
		if err := registered(); err != nil {
			return err
		}
	}
	out, err := powershell(time.Minute, `$l = Get-WinUserLanguageList
if (@($l | Where-Object { $_.LanguageTag -like 'ko*' }).Count) { 'there' } else { $l.Add('ko'); Set-WinUserLanguageList $l -Force; 'added' }`)
	if out == "added" || err != nil { // after a failure it may still be there
		u.push("the language list", func() error {
			_, err := powershell(time.Minute, `$l = Get-WinUserLanguageList
if ($l.RemoveAll({ $args[0].LanguageTag -like 'ko*' })) { Set-WinUserLanguageList $l -Force }`)
			return err
		})
	}
	return err
}

// installKorean downloads the input method. That is for a machine that is thrown
// away after the job, so nothing but a hosted runner does it.
func installKorean() error {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		return fmt.Errorf("%w, and only a GitHub-hosted runner installs it", errNoProfile)
	}
	start := time.Now()
	out, err := powershell(9*time.Minute, `Set-Service wuauserv -StartupType Manual
Start-Service wuauserv
$c = Get-WindowsCapability -Online -Name 'Language.Basic~~~ko-KR~0.0.1.0'
if ($c.State -ne 'Installed') { Add-WindowsCapability -Online -Name $c.Name | Out-Null }
(Get-WindowsCapability -Online -Name $c.Name).State`)
	fmt.Printf("Korean language feature: %s %v, after %s\n", out, err, time.Since(start).Round(time.Second))
	if err != nil {
		return fmt.Errorf("the Korean language feature was not installed: %w", err)
	}
	return nil
}

func powershell(limit time.Duration, script string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	out, err := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"$ErrorActionPreference = 'Stop'; $ProgressPreference = 'SilentlyContinue'\n"+script).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if ctx.Err() != nil {
		return "", fmt.Errorf("no answer from PowerShell within %s", limit)
	}
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, text[:min(len(text), 400)])
	}
	return text, nil
}

// profileManager is ITfInputProcessorProfileMgr.
type profileManager uintptr

// withProfiles runs do on a thread of its own, as COM wants it.
func withProfiles(do func(profileManager) error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		done <- func() error {
			const apartment, inProcess = 2, 1
			if err := hresult("CoInitializeEx", call(pCoInitializeEx, 0, apartment)); err != nil {
				return err
			}
			defer call(pCoUninitialize)
			var m *uintptr
			if err := hresult("CoCreateInstance", call(pCoCreateInstance, uintptr(unsafe.Pointer(&clsidProfiles)), 0, inProcess,
				uintptr(unsafe.Pointer(&iidProfileMgr)), uintptr(unsafe.Pointer(&m)))); err != nil {
				return err
			}
			defer profileManager(unsafe.Pointer(m)).method(2) // Release
			return do(profileManager(unsafe.Pointer(m)))
		}()
	}()
	return <-done
}

// method calls an entry of the virtual table.
//
//go:uintptrescapes
func (m profileManager) method(n uintptr, args ...uintptr) uintptr {
	table := **(***[11]uintptr)(unsafe.Pointer(&m))
	r, _, _ := syscall.SyscallN(table[n], append([]uintptr{uintptr(m)}, args...)...)
	return r
}

func hresult(what string, r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("%s: HRESULT 0x%08X", what, uint32(r))
	}
	return nil
}

func (m profileManager) activate(p inputProfile) error {
	// For the whole session, and also if the language is not the current one.
	const enable, anyLanguage, session = 1, 4, 0x20000000
	return hresult("ActivateProfile", m.method(3, uintptr(p.kind), uintptr(p.lang), uintptr(unsafe.Pointer(&p.service)),
		uintptr(unsafe.Pointer(&p.profile)), p.layout, enable|anyLanguage|session))
}

func (m profileManager) known(p inputProfile) error {
	var found inputProfile
	if err := hresult("GetProfile", m.method(5, uintptr(p.kind), uintptr(p.lang), uintptr(unsafe.Pointer(&p.service)),
		uintptr(unsafe.Pointer(&p.profile)), 0, uintptr(unsafe.Pointer(&found)))); err != nil {
		return fmt.Errorf("%w: %w", errNoProfile, err)
	}
	if found.profile != p.profile {
		return errNoProfile
	}
	return nil
}

func (m profileManager) active() (inputProfile, error) {
	var p inputProfile
	r := m.method(10, uintptr(unsafe.Pointer(&keyboardMethod)), uintptr(unsafe.Pointer(&p)))
	return p, hresult("GetActiveProfile", r)
}

// koreanFocus returns the window with the keyboard focus and the keyboard layout
// of its thread. The window of a WebView2 page belongs to another process.
func koreanFocus() (hwnd, layout uintptr, err error) {
	info := struct {
		size, flags                                 uint32
		active, focus, capture, menu, moving, caret uintptr
		place                                       winRect
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	if call(pGetGUIThreadInfo, 0, uintptr(unsafe.Pointer(&info))) == 0 || info.focus == 0 {
		return 0, 0, errors.New("no window has the keyboard focus")
	}
	layout = call(pGetKeyboardLayout, call(pGetWindowThreadPID, info.focus, 0))
	if lang := uint16(layout); lang != langKorean {
		return 0, 0, fmt.Errorf("the focused window has the keyboard language 0x%04X, want 0x%04X", lang, langKorean)
	}
	return info.focus, layout, nil
}

// hangulOn takes the input method out of its Latin mode, in which every new
// window starts.
func hangulOn(in *hands) error {
	return leaveLatin(hangulMode, func() error {
		err := pressVK(in, "Hangul", vkHangul)
		time.Sleep(500 * time.Millisecond)
		return err
	})
}

// hangulMode says whether the input method of the focused window composes.
func hangulMode() (bool, error) {
	hwnd, _, err := koreanFocus()
	if err != nil {
		return false, err
	}
	const control, getMode, native = 0x0283, 1, 1 // WM_IME_CONTROL, IMC_GETCONVERSIONMODE, IME_CMODE_NATIVE
	ime := call(pGetDefaultIMEWnd, hwnd)
	if ime == 0 {
		return false, fmt.Errorf("%w: no default IME window", errModeUnavailable)
	}
	mode, ok := sendTimeout(ime, control, getMode, 0)
	if !ok {
		return false, fmt.Errorf("%w: WM_IME_CONTROL failed", errModeUnavailable)
	}
	return mode&native != 0, nil
}

// candidateKey asks for the Hanja of the syllable.
func candidateKey(in *hands) error { return pressVK(in, "Hanja", vkHanja) }

// pressVK presses a key that only a Korean keyboard has. The page sees the scan
// code, so that comes from the layout of the focused window: the threads of the
// runner can have others, without the key. On a Korean keyboard with 101 keys,
// Hangul is the right Alt and Hanja the right Ctrl key, whose codes are extended:
// https://github.com/microsoft/win32metadata/blob/d6d7983138d82991cdaf76f855dc0ab3b70bb8a5/generation/WinSDK/RecompiledIdlHeaders/um/kbd.h#L1362-L1373
func pressVK(in *hands, name string, vk uintptr) error {
	const extended, up, toExtendedScanCode = 1, 2, 4
	_, layout, err := koreanFocus()
	if err != nil {
		return findingf("%v", err)
	}
	scan := call(pMapVirtualKeyEx, vk, toExtendedScanCode, layout)
	if scan == 0 {
		return fmt.Errorf("the keyboard layout 0x%X has no %s key", layout, name)
	}
	var flags uintptr
	if scan>>8 == 0xE0 {
		flags = extended
	}
	call(pKeybdEvent, vk, scan&0xFF, flags, 0)
	time.Sleep(30 * time.Millisecond)
	call(pKeybdEvent, vk, scan&0xFF, flags|up, 0)
	return in.did(nil, "press %s", name)
}

func inputSource([]string) error { return errors.New("input-source is for macOS") }
