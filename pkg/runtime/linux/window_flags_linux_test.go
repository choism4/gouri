//go:build linux

package linux

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestWMFunctionsDisableOnlyWhatIsOff(t *testing.T) {
	cases := []struct {
		max, min, closable bool
		want               int32
	}{
		{true, true, true, gdkFuncAll},
		{false, true, true, gdkFuncAll | gdkFuncMaximize},
		{true, false, true, gdkFuncAll | gdkFuncMinimize},
		{true, true, false, gdkFuncAll | gdkFuncClose},
		{false, false, false, gdkFuncAll | gdkFuncMaximize | gdkFuncMinimize | gdkFuncClose},
	}
	for _, c := range cases {
		if got := wmFunctions(c.max, c.min, c.closable); got != c.want {
			t.Errorf("wmFunctions(max=%v, min=%v, close=%v) = %#x, want %#x", c.max, c.min, c.closable, got, c.want)
		}
	}
}

func TestCreateBehaviourFlags(t *testing.T) {
	if got := createBehaviourFlags(core.WindowOptions{}); len(got) != 0 {
		t.Fatalf("a plain window needs %v", got)
	}
	no := false
	got := createBehaviourFlags(core.WindowOptions{Focus: &no, AlwaysOnBottom: true, ContentProtected: true, VisibleOnAllWorkspaces: true})
	want := []behaviourFlag{{windowFlagContentProtected, true}, {windowFlagFocusable, false}, {windowFlagAlwaysOnBottom, true}, {windowFlagVisibleOnAllWorkspaces, true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("flags = %v, want %v", got, want)
	}
}
