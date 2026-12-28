//go:build linux && !android

package tauripluginsingleinstance

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dbus"
	"github.com/choism4/gouri/internal/port/dbus/dbustest"
)

func TestSecondInstance(t *testing.T) {
	dbustest.Session(t)
	name, path := dbusNameAndPath("com.example.my-app", nil, "", false)
	if name != "com.example.my-app.SingleInstance" || path != "/com/example/my_app/SingleInstance" {
		t.Fatal(name, path)
	}
	type start struct {
		args []string
		cwd  string
	}
	started := make(chan start, 4)
	first := func(args []string, cwd string) { started <- start{args, cwd} }
	never := func([]string, string) { t.Error("the second instance was started") }

	lock, second, err := acquire(name, path, dbus.DoNotQueue, []string{"app"}, "/", first)
	if lock == nil || second || err != nil {
		t.Fatal(lock, second, err)
	}
	other, second, err := acquire(name, path, dbus.DoNotQueue, []string{"app", "", "a b", "\xffü"}, "/home/me", never)
	if other != nil || !second || err != nil {
		t.Fatal(other, second, err)
	}
	select {
	case got := <-started: // before the second one ends
		if want := (start{[]string{"app", "", "a b", "\uFFFDü"}, "/home/me"}); !reflect.DeepEqual(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	default:
		t.Error("the first instance does not know of the second one")
	}

	// Programs other than ours speak with it too, for example the same application made with Rust.
	if program, err := exec.LookPath("dbus-send"); err == nil {
		out, err := exec.Command(program, "--session", "--print-reply", "--dest="+name, path,
			"org.SingleInstance.DBus.ExecuteCallback", "array:string:x,y", "string:/z").CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if got := <-started; !reflect.DeepEqual(got, start{[]string{"x", "y"}, "/z"}) {
			t.Error(got)
		}
		if out, err := exec.Command(program, "--session", "--print-reply", "--dest="+name, path,
			"org.SingleInstance.DBus.ExecuteCallback", "string:x").CombinedOutput(); err == nil {
			t.Errorf("wrong arguments were taken: %s", out)
		}
	}

	lock.Close()
	for range 100 { // the bus releases the name when it sees the end of the connection
		if lock, second, err = acquire(name, path, dbus.DoNotQueue, []string{"app"}, "/", first); lock != nil || err != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if lock == nil {
		t.Fatal("the name is still taken", second, err)
	}
	lock.Close()
}

func TestSecondInstanceDBusDefaults(t *testing.T) {
	dbustest.Session(t)
	for i, tc := range []struct {
		plugin, zbus string
		replace      bool
	}{
		{"", "5.9.0", false},
		{"2.2.0", "4.4.0", false},
		{"2.2.0", "5.9.0", false},
		{"2.2.1", "", false},
		{"2.2.1", "5.8.0", false},
		{"2.2.1", "5.9.0", true},
		{"2.3.0", "5.19.0", true},
		{"2.3.1", "5.9.0", false},
		{"2.5.5", "5.19.0", false},
	} {
		t.Run(tc.plugin+"/zbus-"+tc.zbus, func(t *testing.T) {
			name, path := dbusNameAndPath(fmt.Sprintf("org.example.Test%d", i), nil, "", before(tc.plugin, 4, 0))
			flags := nameFlags(tc.plugin, tc.zbus)
			called := make(chan struct{}, 1)
			first, forwarded, err := acquire(name, path, flags, []string{"app"}, "/", func([]string, string) { called <- struct{}{} })
			if first == nil || forwarded || err != nil {
				t.Fatal(first, forwarded, err)
			}
			defer first.Close()
			next, forwarded, err := acquire(name, path, flags, []string{"app", "two"}, "/", func([]string, string) { t.Error("unexpected third instance") })
			if next != nil {
				defer next.Close()
			}
			if err != nil {
				t.Fatal(err)
			}
			replaced := next != nil
			notified := len(called) == 1
			if replaced != tc.replace || forwarded == replaced || notified != forwarded {
				t.Fatalf("second launch: lock=%v forwarded=%v callbacks=%d, want replacement=%v", replaced, forwarded, len(called), tc.replace)
			}
		})
	}
}

func TestWithoutBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(t.TempDir(), "none"))
	name, path := dbusNameAndPath("com.example.app", nil, "", false)
	if lock, second, err := acquire(name, path, dbus.DoNotQueue, nil, "", nil); lock != nil || second || err != nil {
		t.Error("an application without a bus must start:", lock, second, err)
	}
	custom := "com.1.x"
	name, path = dbusNameAndPath("com.example.app", &custom, "", false)
	if _, _, err := acquire(name, path, dbus.DoNotQueue, nil, "", nil); err == nil {
		t.Error("a name that the bus does not take must be an error")
	}
}

func TestDBusNamesByPluginVersion(t *testing.T) {
	custom := "org.example.shared-reader"
	const id = "org.example.test-reader"
	for _, tc := range []struct {
		plugin, suffix, name, path string
		custom                     *string
	}{
		{"2.0.0", "", "org.org_example_test_reader.SingleInstance", "/org/org_example_test_reader/SingleInstance", nil},
		{"2.3.7", "_1_x_x", "org.org_example_test_reader_1_x_x.SingleInstance", "/org/org_example_test_reader_1_x_x/SingleInstance", nil},
		{"2.4.0", "", "org.example.shared-reader.SingleInstance", "/org/example/shared_reader/SingleInstance", &custom},
		{"2.5.5", "_1_x_x", "org.example.test-reader.SingleInstance_1_x_x", "/org/example/test_reader/SingleInstance_1_x_x", nil},
	} {
		name, path := dbusNameAndPath(id, tc.custom, tc.suffix, before(tc.plugin, 4, 0))
		if name != tc.name || path != tc.path {
			t.Errorf("%s: %q and %q", tc.plugin, name, path)
		}
	}
}
