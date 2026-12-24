// SPDX-License-Identifier: Apache-2.0
package platform

import (
	"github.com/choism4/gouri/internal/port/tao"
	glue "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	"testing"
)

func TestBuilderActivityNames(t *testing.T) {
	var base AndroidAttributes
	child := base.WithActivityName("Child").WithCreatedByActivityName("Parent")
	if base.ActivityName != nil || *child.ActivityName != "Child" || *child.CreatedByActivityName != "Parent" {
		t.Fatal(child)
	}
}

func TestWindowBuilderAndroid(t *testing.T) {
	base := WindowBuilderAndroid{tao.NewWindowBuilder().WithTitle("shared")}
	parent := base.WithCreatedByActivityName("Parent")
	child := parent.WithActivityName("Child")
	a := child.PlatformSpecific.(AndroidAttributes)
	if base.PlatformSpecific != nil || parent.attributes().ActivityName != nil || child.Window.Title != "shared" || *a.ActivityName != "Child" || *a.CreatedByActivityName != "Parent" {
		t.Fatal(a)
	}
	id := glue.ActivityID(3)
	a.ActivityID = &id
	child.PlatformSpecific = a
	changed := child.WithActivityName("").WithCreatedByActivityName("Second").WindowBuilder
	next := changed.PlatformSpecific.(AndroidAttributes)
	if next.ActivityID != &id || *next.ActivityName != "" || *next.CreatedByActivityName != "Second" || *a.ActivityName != "Child" || *a.CreatedByActivityName != "Parent" {
		t.Fatal(next)
	}
	type foreignAttrs struct{}
	foreign := WindowBuilderAndroid{tao.WindowBuilder{
		Window:           tao.WindowAttributes{Title: "foreign"},
		PlatformSpecific: foreignAttrs{},
	}}.WithActivityName("AfterForeign")
	fa := foreign.PlatformSpecific.(AndroidAttributes)
	if foreign.Window.Title != "foreign" || fa.ActivityName == nil || *fa.ActivityName != "AfterForeign" || fa.CreatedByActivityName != nil {
		t.Fatalf("unexpected attributes after foreign PlatformSpecific: %+v title=%q", fa, foreign.Window.Title)
	}
}
