//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"runtime"
	"testing"
)

func TestJoinPath(t *testing.T) {
	base, relative, absolute := "/app/data", "/app/data/draft/../live", "/other/file"
	if runtime.GOOS == "windows" {
		base, relative, absolute = `C:\app\data`, `C:\app\data\draft\..\live`, `D:\other\file`
	}
	if got := JoinPath(base, "draft", "..", "live"); got != relative {
		t.Errorf("%q, want %q", got, relative)
	}
	if got := JoinPath(base, "old", absolute); got != absolute {
		t.Errorf("%q, want %q", got, absolute)
	}
	if got := JoinPath(base); got != base {
		t.Errorf("changed base to %q", got)
	}
}
