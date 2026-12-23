package runtime

import (
	"errors"
	"reflect"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

// No GUI methods are called during selection.
type fakeOwner struct{ core.App }

func TestFactorySingleOwner(t *testing.T) {
	failed := errors.New("owner setup failed")
	for _, tc := range []struct {
		name string
		err  error
	}{{"ready", nil}, {"setup failure", failed}} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			owner := &fakeOwner{}
			create := func(o AppOptions) (core.App, error) {
				calls = append(calls, "create")
				if o.Scheme != "gouri" || !reflect.DeepEqual(o.InitScripts, []string{"first", "second"}) {
					t.Fatal("options not finalized before construction")
				}
				if tc.err != nil {
					return nil, tc.err
				}
				return owner, nil
			}
			app, err := makeApp(create, nil, WithInitScript("first"), func(o *AppOptions) { calls = append(calls, "configure"); o.Scheme = "  " }, WithInitScript("second"))
			if !reflect.DeepEqual(calls, []string{"configure", "create"}) {
				t.Fatalf("calls %v", calls)
			}
			if err != tc.err || (err == nil && app != owner) || (err != nil && app != nil) {
				t.Fatalf("got app %T, error %v", app, err)
			}
		})
	}
}
