package tauriplugindeeplink

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"testing"

	registry "github.com/choism4/gouri/internal/port/windowsregistry"
)

// The registry of the person, with a scheme that no program has.
func TestSchemesOnWindows(t *testing.T) {
	scheme := fmt.Sprintf("gouri-test-%d", os.Getpid())
	d := &DeepLink{goos: "windows"}
	_, p, err := start(t, d, `{"desktop":[{"schemes":["`+scheme+`"]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	args := `{"protocol":"` + scheme + `"}`
	t.Cleanup(func() { _ = d.Unregister(scheme) })
	expect := func(command, want string) {
		t.Helper()
		if got := call(t, p, command, args); got != want {
			t.Errorf("%s: %s, want %s", command, got, want)
		}
	}
	value := func(path, name string) string {
		t.Helper()
		key, err := registry.CurrentUser.Open(`Software\Classes\`+scheme+path, registry.Read)
		if err != nil {
			t.Error(path, err)
			return ""
		}
		defer key.Close()
		s, err := key.String(name)
		if err != nil {
			t.Error(path, name, err)
		}
		return s
	}
	expect("is_registered", "false")
	expect("unregister", "null") // nothing is there
	expect("register", "null")
	expect("is_registered", "true")
	exe, err := currentExe()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{
		{"", "", "URL:io.github.choism4.gouri.test protocol"}, {"", "URL Protocol", ""},
		{`\DefaultIcon`, "", exe + ",0"}, {`\shell\open\command`, "", `"` + exe + `" "%1"`},
	} {
		if got := value(c[0], c[1]); got != c[2] {
			t.Errorf("%q: %q", c, got)
		}
	}
	key, err := registry.CurrentUser.Create(`Software\Classes\` + scheme + `\shell\open\command`)
	if err != nil {
		t.Fatal(err)
	}
	if err := key.SetString("", "another program"); err != nil {
		t.Error(err)
	}
	key.Close()
	expect("is_registered", "false")
	expect("unregister", "null")
	if _, err := registry.CurrentUser.Open(`Software\Classes\`+scheme, registry.Read); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Error(err)
	}
	if err := d.RegisterAll(); err != nil {
		t.Error(err)
	}
	expect("is_registered", "true")
}

func TestPerUserDeepLink(t *testing.T) {
	scheme := fmt.Sprintf("gouri-per-user-%d", os.Getpid())
	d := &DeepLink{goos: "windows"}
	if _, _, err := startVersion(t, d, "2.2.0", ""); err != nil {
		t.Fatal(err)
	}
	if registered, err := d.IsRegistered(scheme); registered || !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Fatalf("before registration: %v, %v", registered, err)
	}
	t.Cleanup(func() { _ = registry.CurrentUser.RemoveTree(`Software\Classes\` + scheme) })
	if err := d.Register(scheme); err != nil {
		t.Fatal(err)
	}
	if registered, err := d.IsRegistered(scheme); !registered || err != nil {
		t.Fatalf("registered: %v, %v", registered, err)
	}
	if err := d.Unregister(scheme); err != nil {
		t.Fatal(err)
	}
	if err := d.Unregister(scheme); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Fatalf("already removed: %v", err)
	}
}
