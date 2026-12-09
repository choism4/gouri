//go:build windows

package deep_link

import (
	"fmt"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	advapi32DLL          = syscall.NewLazyDLL("advapi32.dll")
	procRegCreateKeyExW  = advapi32DLL.NewProc("RegCreateKeyExW")
	procRegOpenKeyExW    = advapi32DLL.NewProc("RegOpenKeyExW")
	procRegSetValueExW   = advapi32DLL.NewProc("RegSetValueExW")
	procRegQueryValueExW = advapi32DLL.NewProc("RegQueryValueExW")
	procRegCloseKey      = advapi32DLL.NewProc("RegCloseKey")
	procRegDeleteTreeW   = advapi32DLL.NewProc("RegDeleteTreeW")
)

const (
	hkeyCurrentUser  uintptr = 0x80000001
	hkeyLocalMachine uintptr = 0x80000002
	keySetValue      uintptr = 0x0002
	keyRead          uintptr = 0x20019
	regSZ            uintptr = 1
	errFileNotFound  uintptr = 2
)

type windowsBackend struct{}

func defaultBackend() Backend {
	return &windowsBackend{}
}

func (b *windowsBackend) Register(scheme string, cfg RegistrationConfig) error {
	if cfg.ExecutablePath == "" {
		return fmt.Errorf("executable path is required for Windows URL scheme registration")
	}
	baseKey := `Software\Classes\` + scheme
	if err := regSetSZ(baseKey, "", fmt.Sprintf("URL:%s Protocol", scheme)); err != nil {
		return err
	}
	if err := regSetSZ(baseKey, "URL Protocol", ""); err != nil {
		return err
	}
	cmdKey := baseKey + `\shell\open\command`
	cmdVal := fmt.Sprintf(`"%s" "%%1"`, cfg.ExecutablePath)
	return regSetSZ(cmdKey, "", cmdVal)
}

func (b *windowsBackend) IsRegistered(scheme string, cfg RegistrationConfig) (bool, error) {
	cmdKey := `Software\Classes\` + scheme + `\shell\open\command`
	val, ok := regReadSZ(cmdKey, "")
	if !ok {
		return false, nil
	}
	if cfg.ExecutablePath == "" {
		return val != "", nil
	}
	return strings.Contains(strings.ToLower(val), strings.ToLower(cfg.ExecutablePath)), nil
}

func regSetSZ(subKey, valueName, data string) error {
	var hKey uintptr
	subKeyPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return err
	}
	r1, _, _ := procRegCreateKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKeyPtr)),
		0, 0, 0,
		keySetValue,
		0,
		uintptr(unsafe.Pointer(&hKey)),
		0,
	)
	if r1 != 0 {
		return fmt.Errorf("RegCreateKeyExW(%s) failed with code %d", subKey, r1)
	}
	defer procRegCloseKey.Call(hKey)

	var namePtr uintptr
	if valueName != "" {
		p, err := syscall.UTF16PtrFromString(valueName)
		if err != nil {
			return err
		}
		namePtr = uintptr(unsafe.Pointer(p))
	}
	encoded := append(utf16.Encode([]rune(data)), 0)
	r1, _, _ = procRegSetValueExW.Call(
		hKey,
		namePtr,
		0,
		regSZ,
		uintptr(unsafe.Pointer(&encoded[0])),
		uintptr(len(encoded)*2),
	)
	if r1 != 0 {
		return fmt.Errorf("RegSetValueExW(%s) failed with code %d", subKey, r1)
	}
	return nil
}

func regReadSZ(subKey, valueName string) (string, bool) {
	var hKey uintptr
	subKeyPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return "", false
	}
	r1, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKeyPtr)),
		0,
		keyRead,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 == errFileNotFound || r1 != 0 || hKey == 0 {
		return "", false
	}
	defer procRegCloseKey.Call(hKey)

	var namePtr uintptr
	if valueName != "" {
		p, err := syscall.UTF16PtrFromString(valueName)
		if err != nil {
			return "", false
		}
		namePtr = uintptr(unsafe.Pointer(p))
	}
	var typ uint32
	var cbData uint32
	r1, _, _ = procRegQueryValueExW.Call(
		hKey,
		namePtr,
		0,
		uintptr(unsafe.Pointer(&typ)),
		0,
		uintptr(unsafe.Pointer(&cbData)),
	)
	if r1 != 0 || typ != uint32(regSZ) || cbData < 2 {
		return "", false
	}
	buf := make([]uint16, (cbData+1)/2)
	r1, _, _ = procRegQueryValueExW.Call(
		hKey,
		namePtr,
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&cbData)),
	)
	if r1 != 0 {
		return "", false
	}
	for i, u := range buf {
		if u == 0 {
			buf = buf[:i]
			break
		}
	}
	return string(utf16.Decode(buf)), true
}

// Unregister removes Software\Classes\<scheme> like upstream: under HKLM
// when that key exists (an NSIS per-machine install registers it there,
// and removing it needs admin rights) and under HKCU, where Register writes.
// A scheme that is not registered is not an error.
func (b *windowsBackend) Unregister(scheme string, _ RegistrationConfig) error {
	subKey := `Software\Classes\` + scheme
	for _, root := range []struct {
		key  uintptr
		name string
	}{{hkeyLocalMachine, "HKEY_LOCAL_MACHINE"}, {hkeyCurrentUser, "HKEY_CURRENT_USER"}} {
		if !regKeyOpens(root.key, subKey) {
			continue
		}
		p, err := syscall.UTF16PtrFromString(subKey)
		if err != nil {
			return err
		}
		if r1, _, _ := procRegDeleteTreeW.Call(root.key, uintptr(unsafe.Pointer(p))); r1 != 0 && r1 != errFileNotFound {
			return fmt.Errorf("RegDeleteTreeW(%s\\%s) failed with code %d", root.name, subKey, r1)
		}
		// RegDeleteTreeW deletes the subkeys and values; the key itself
		// goes with RegDeleteKeyW.
		if r1, _, _ := procRegDeleteKeyW.Call(root.key, uintptr(unsafe.Pointer(p))); r1 != 0 && r1 != errFileNotFound {
			return fmt.Errorf("RegDeleteKeyW(%s\\%s) failed with code %d", root.name, subKey, r1)
		}
	}
	return nil
}

var procRegDeleteKeyW = advapi32DLL.NewProc("RegDeleteKeyW")

func regKeyOpens(root uintptr, subKey string) bool {
	p, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return false
	}
	var h uintptr
	if r1, _, _ := procRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(p)), 0, keyRead, uintptr(unsafe.Pointer(&h))); r1 != 0 || h == 0 {
		return false
	}
	procRegCloseKey.Call(h)
	return true
}
