package single_instance_test

import (
	"testing"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/plugin/single_instance"
)

// The runtime lets go of the lock before a restart starts the new process. The Close of the application,
// which comes later, must then leave the lock and the socket of the new one alone.
func TestCleanupReleasesTheLock(t *testing.T) {
	const id = "com.example.gouri.singleinstance.cleanup"
	dir := single_instance.WithDir(t.TempDir())
	old := single_instance.NewPlugin(id, dir)
	if primary, err := old.Acquire(); !primary || err != nil {
		t.Fatal(primary, err)
	}
	desktopowner.Cleanup()
	next := single_instance.NewPlugin(id, dir)
	if primary, err := next.Acquire(); !primary || err != nil {
		t.Fatalf("the lock is still held: %v, %v", primary, err)
	}
	defer next.Close()
	if err := old.Close(); err != nil {
		t.Error(err)
	}
	if primary, err := single_instance.NewPlugin(id, dir).Acquire(); primary || err != nil {
		t.Errorf("the second Close took the lock of the new instance: %v, %v", primary, err)
	}
}
