//go:build windows

package deep_link

import (
	"fmt"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func regKeyExists(root uintptr, subKey string) bool {
	p, _ := syscall.UTF16PtrFromString(subKey)
	var h uintptr
	if r1, _, _ := procRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(p)), 0, keyRead, uintptr(unsafe.Pointer(&h))); r1 != 0 {
		return false
	}
	procRegCloseKey.Call(h)
	return true
}

// Against the real registry: Register writes HKCU\Software\Classes\<scheme>,
// Unregister removes the whole tree there and, like upstream, a per-machine
// registration under HKLM (as an NSIS per-machine install writes) when one
// exists. Unregistering again is a no-op.
func TestWindowsUnregisterRemovesRegistration(t *testing.T) {
	scheme := fmt.Sprintf("gouri-test-%d", time.Now().UnixNano())
	key := `Software\Classes\` + scheme
	cfg := RegistrationConfig{Identifier: "com.example.app", AppName: "App", ExecutablePath: `C:\Program Files\App\app.exe`}
	b := defaultBackend()
	t.Cleanup(func() { _ = b.(Unregisterer).Unregister(scheme, cfg) })
	if err := b.Register(scheme, cfg); err != nil {
		t.Fatal(err)
	}
	if ok, err := b.IsRegistered(scheme, cfg); err != nil || !ok {
		t.Fatalf("IsRegistered after Register = %v, %v", ok, err)
	}
	machine := false
	if p, err := syscall.UTF16PtrFromString(key + `\shell\open\command`); err == nil {
		var h uintptr
		if r1, _, _ := procRegCreateKeyExW.Call(hkeyLocalMachine, uintptr(unsafe.Pointer(p)), 0, 0, 0, keySetValue, 0, uintptr(unsafe.Pointer(&h)), 0); r1 == 0 {
			procRegCloseKey.Call(h)
			machine = true
		} else {
			t.Logf("no HKLM write access (code %d): the per-machine part is not exercised", r1)
		}
	}

	if err := b.(Unregisterer).Unregister(scheme, cfg); err != nil {
		t.Fatalf("Unregister: %v", err)
	}
	if regKeyExists(hkeyCurrentUser, key) {
		t.Fatalf("HKCU\\%s still exists", key)
	}
	if machine && regKeyExists(hkeyLocalMachine, key) {
		t.Fatalf("HKLM\\%s still exists", key)
	}
	if ok, _ := b.IsRegistered(scheme, cfg); ok {
		t.Fatal("IsRegistered after Unregister")
	}
	if err := b.(Unregisterer).Unregister(scheme, cfg); err != nil {
		t.Fatalf("second Unregister: %v", err)
	}
}
