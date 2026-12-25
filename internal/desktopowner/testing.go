package desktopowner

// ReleaseForTest lets a test construct an application although the process keeps its owner, and
// gives the process free again when the test ends. Only a test has a value to call it with.
func ReleaseForTest(t interface {
	Helper()
	Cleanup(func())
	Fatal(...any)
}) {
	t.Helper()
	if process.taken.Load() {
		t.Fatal(ErrOwnerExists)
	}
	t.Cleanup(func() {
		SetProcess(nil)
		SetDialog(nil)
		process.taken.Store(false)
	})
}
