//go:build linux && !android

package tauripluginsingleinstance

import (
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dbus/dbustest"
)

func TestSecondInstance(t *testing.T) {
	dbustest.Session(t)
	name, path := dbusNameAndPath("com.example.my-app", nil)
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

	lock, second, err := acquire(name, path, []string{"app"}, "/", first)
	if lock == nil || second || err != nil {
		t.Fatal(lock, second, err)
	}
	other, second, err := acquire(name, path, []string{"app", "", "a b", "\xffü"}, "/home/me", never)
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
		if lock, second, err = acquire(name, path, []string{"app"}, "/", first); lock != nil || err != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if lock == nil {
		t.Fatal("the name is still taken", second, err)
	}
	lock.Close()
}

func TestWithoutBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(t.TempDir(), "none"))
	name, path := dbusNameAndPath("com.example.app", nil)
	if lock, second, err := acquire(name, path, nil, "", nil); lock != nil || second || err != nil {
		t.Error("an application without a bus must start:", lock, second, err)
	}
	custom := "com.1.x"
	name, path = dbusNameAndPath("com.example.app", &custom)
	if _, _, err := acquire(name, path, nil, "", nil); err == nil {
		t.Error("a name that the bus does not take must be an error")
	}
}
