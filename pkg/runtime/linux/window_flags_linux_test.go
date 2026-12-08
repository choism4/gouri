//go:build linux

package linux

import "testing"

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
