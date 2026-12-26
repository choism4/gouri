//go:build !ios

package reqwest

import (
	"testing"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

func TestSystemProxy(t *testing.T) {
	objc.AutoreleasePool(func() {
		settings := pureobjc.ID(objc.Class("NSMutableDictionary")).Send(objc.Sel("dictionary"))
		set := func(key string, value any) {
			var object pureobjc.ID
			switch v := value.(type) {
			case int:
				object = pureobjc.ID(objc.Class("NSNumber")).Send(objc.Sel("numberWithInt:"), int32(v))
			case string:
				object = objc.NSString(v)
			}
			settings.Send(objc.Sel("setObject:forKey:"), object, objc.NSString(key))
		}
		expect := func(want string) {
			t.Helper()
			if got := proxySetting(settings, "HTTPEnable", "HTTPProxy", "HTTPPort"); got != want {
				t.Errorf("%q, want %q", got, want)
			}
		}
		expect("")
		set("HTTPProxy", "proxy.corp")
		set("HTTPEnable", 0)
		expect("")
		set("HTTPEnable", 1)
		expect("proxy.corp")
		set("HTTPPort", 3128)
		expect("proxy.corp:3128")
		set("HTTPPort", "x")
		expect("proxy.corp")
		set("HTTPProxy", 5)
		expect("")
	})
	var p proxies
	p.addSystem() // whatever this computer has
	if p.all != "" || p.no != "" || p.cgi {
		t.Errorf("%+v", p)
	}
}
