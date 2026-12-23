//go:build darwin && !ios

package objc

import (
	"errors"
	"runtime"
	"testing"

	pureobjc "github.com/ebitengine/purego/objc"
)

func TestTry(t *testing.T) {
	if err := LoadFrameworks(); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	AutoreleasePool(func() {
		array := pureobjc.ID(Class("NSMutableArray")).Send(Sel("array"))
		count := func() uint { return pureobjc.Send[uint](array, Sel("count")) }
		if err := Try(array, "addObject:", NSString("a")); err != nil || count() != 1 {
			t.Errorf("%v, %d objects", err, count())
		}
		var e *Exception
		if err := Try(array, "addObject:", 0); !errors.As(err, &e) || e.Name != "NSInvalidArgumentException" || e.Reason == "" {
			t.Errorf("%v", err)
		}
		if err := Try(array, "noSuchMethod:", 0); !errors.As(err, &e) {
			t.Errorf("%v", err)
		}
		// Two arguments, no argument, and it still works after an exception.
		dictionary := pureobjc.ID(Class("NSMutableDictionary")).Send(Sel("dictionary"))
		if err := Try(dictionary, "setObject:forKey:", NSString("value"), NSString("key")); err != nil ||
			GoString(dictionary.Send(Sel("objectForKey:"), NSString("key"))) != "value" {
			t.Errorf("%v", err)
		}
		if err := Try(array, "removeAllObjects"); err != nil || count() != 0 {
			t.Errorf("%v, %d objects", err, count())
		}
		// Nothing is kept.
		object := pureobjc.ID(Class("NSObject")).Send(Sel("new"))
		AutoreleasePool(func() {
			_ = Try(array, "addObject:", object)
			_ = Try(object, "description")
			array.Send(Sel("removeAllObjects"))
		})
		if n := pureobjc.Send[uint](object, Sel("retainCount")); n != 1 {
			t.Errorf("%d references", n)
		}
		Release(object)
	})
}
