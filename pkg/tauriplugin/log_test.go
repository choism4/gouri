package tauriplugin

import "testing"

func TestLogOptionsPreserveTargetOrder(t *testing.T) {
	check := func(want []logKind, opts ...LogOption) {
		t.Helper()
		o := collect(opts)
		if o.targets == nil || len(*o.targets) != len(want) {
			t.Fatalf("wrong target list for %v", want)
		}
		for i, target := range *o.targets {
			if target.kind != want[i] {
				t.Errorf("destination %d = %d, want %d", i, target.kind, want[i])
			}
		}
	}
	check([]logKind{logStdout, logDir, logWebview}, AddLogTarget(LogWebview()))
	check([]logKind{logStderr}, LogTargets(), AddLogTarget(LogStderr()))
	check([]logKind{logDir}, AddLogTarget(LogWebview()), LogTargets(LogDir("daily")))
	// Applying an option more than once must not affect earlier lists or write
	// into spare capacity in the caller's slice.
	originals := []LogTarget{LogStdout(), LogStderr()}
	first := LogTargets(originals[:1]...)
	a := collect([]LogOption{first, AddLogTarget(LogFolder("test", "daily"))})
	check([]logKind{logStdout, logWebview}, first, AddLogTarget(LogWebview()))
	if originals[1].kind != logStderr || (*a.targets)[1].file != "daily" {
		t.Error("log targets were overwritten by a later builder")
	}
}

func TestLogOptionImplicitAndExplicitUTC(t *testing.T) {
	implicit := collect([]LogOption{})
	utc := collect([]LogOption{LogLocalTime(), LogUTC()})
	local := collect([]LogOption{LogUTC(), LogLocalTime()})
	if implicit.local != nil || utc.local == nil || *utc.local || local.local == nil || !*local.local {
		t.Fatal("timezone strategy lost")
	}
}
