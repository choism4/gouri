package platform

import "testing"

func TestBuilderActivityNames(t *testing.T) {
	var base AndroidAttributes
	child := base.WithActivityName("Child").WithCreatedByActivityName("Parent")
	if base.ActivityName != nil || *child.ActivityName != "Child" || *child.CreatedByActivityName != "Parent" {
		t.Fatal(child)
	}
}
