package desktopowner

import "testing"

type fakeProcess struct {
	exitCode int
	restarts int
	cleanups int
}

func (f *fakeProcess) Exit(code int) error { f.exitCode = code; return nil }
func (f *fakeProcess) Restart() error      { f.restarts++; return nil }
func (f *fakeProcess) Cleanup()            { f.cleanups++ }

type fakeDialog struct {
	calls  int
	parent uintptr
}

func (f *fakeDialog) Call(fn func()) error { f.calls++; fn(); return nil }
func (f *fakeDialog) OnOwnerThread() bool  { return true }
func (f *fakeDialog) Parent(label string) uintptr {
	if label == "main" {
		return f.parent
	}
	return 0
}

func TestPluginServicesRegistry(t *testing.T) {
	t.Cleanup(func() { SetProcess(nil); SetDialog(nil) })
	if ProcessService() != nil || DialogService() != nil {
		t.Fatal("expected nil services before registration")
	}
	fp := &fakeProcess{}
	fd := &fakeDialog{parent: 0x42}
	SetProcess(fp)
	SetDialog(fd)
	if err := ProcessService().Exit(7); err != nil || fp.exitCode != 7 {
		t.Fatalf("Exit: err=%v code=%d", err, fp.exitCode)
	}
	if err := ProcessService().Restart(); err != nil || fp.restarts != 1 {
		t.Fatalf("Restart: err=%v restarts=%d", err, fp.restarts)
	}
	ProcessService().Cleanup()
	if fp.cleanups != 1 {
		t.Fatalf("Cleanup: got %d", fp.cleanups)
	}
	var got uintptr
	if err := DialogService().Call(func() { got = DialogService().Parent("main") }); err != nil || fd.calls != 1 || got != 0x42 {
		t.Fatalf("Dialog: err=%v calls=%d parent=%#x", err, fd.calls, got)
	}
	if got := DialogService().Parent("missing"); got != 0 {
		t.Fatalf("missing parent = %#x, want 0", got)
	}
	SetProcess(nil)
	SetDialog(nil)
	if ProcessService() != nil || DialogService() != nil {
		t.Fatal("expected nil services after clearing")
	}
}
