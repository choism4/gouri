// SPDX-License-Identifier: Apache-2.0
package android_test

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform"
	android "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
)

type spyEnv struct {
	android.WindowEnv
	gotParent android.Ref
	gotClass  string
	started   int
}

func (s *spyEnv) AppClass(parent android.Ref, name string) (android.Ref, error) {
	s.gotParent = parent
	s.gotClass = name
	return s.WindowEnv.AppClass(parent, name)
}

func (s *spyEnv) StartActivity(parent, cls android.Ref) (android.ActivityID, error) {
	s.started++
	s.gotParent = parent
	return s.WindowEnv.StartActivity(parent, cls)
}

func TestWindowBuilderAndroidBuild(t *testing.T) {
	target := tao.NewEventLoopWindowTarget(nil)

	t.Run("WithNamesAndParent", func(t *testing.T) {
		fb := android.NewFakeBackendForTest()
		if err := fb.Create(1, "Main", 1); err != nil {
			t.Fatal(err)
		}
		if err := fb.Create(3, "Parent", 4); err != nil {
			t.Fatal(err)
		}
		var spy *spyEnv
		fb.WrapNative(func(e android.WindowEnv) android.WindowEnv {
			spy = &spyEnv{WindowEnv: e}
			return spy
		})
		fb.SetLaunch(func() {
			if err := fb.Create(2, "Next", 7); err != nil {
				t.Fatal(err)
			}
		})
		w, err := platform.WindowBuilderAndroid{WindowBuilder: tao.NewWindowBuilder().WithTitle("shared")}.
			WithActivityName("Next").
			WithCreatedByActivityName("Parent").
			Build(fb.Backend, &target)
		if err != nil {
			t.Fatalf("Build failed: %v", err)
		}
		aw := w.Inner().(*android.Window)
		if spy.started != 1 || spy.gotClass != "org.example.Next" || spy.gotParent != 5 {
			t.Fatalf("unexpected launch: started=%d class=%q parent=%d", spy.started, spy.gotClass, spy.gotParent)
		}
		if aw.Id() != android.WindowId(2) || aw.ActivityName() != "Next" {
			t.Fatalf("unexpected window: id=%v name=%q", aw.Id(), aw.ActivityName())
		}
	})

	t.Run("MissingActivityName", func(t *testing.T) {
		fb := android.NewFakeBackendForTest()
		if err := fb.Create(1, "Main", 1); err != nil {
			t.Fatal(err)
		}
		var spy *spyEnv
		fb.WrapNative(func(e android.WindowEnv) android.WindowEnv {
			spy = &spyEnv{WindowEnv: e}
			return spy
		})
		w, err := platform.WindowBuilderAndroid{WindowBuilder: tao.NewWindowBuilder()}.Build(fb.Backend, &target)
		if err != nil {
			t.Fatalf("Build failed: %v", err)
		}
		aw := w.Inner().(*android.Window)
		if spy.started != 0 {
			t.Fatalf("expected NextAvailableActivity without starting an activity")
		}
		if aw.Id() != android.WindowId(1) || aw.ActivityName() != "Main" {
			t.Fatalf("unexpected window: id=%v name=%q", aw.Id(), aw.ActivityName())
		}
	})

	t.Run("ActivityNameWithoutCreatedByUsesLowestID", func(t *testing.T) {
		fb := android.NewFakeBackendForTest()
		if err := fb.Create(1, "Main", 1); err != nil {
			t.Fatal(err)
		}
		if err := fb.Create(3, "Other", 4); err != nil {
			t.Fatal(err)
		}
		var spy *spyEnv
		fb.WrapNative(func(e android.WindowEnv) android.WindowEnv {
			spy = &spyEnv{WindowEnv: e}
			return spy
		})
		fb.SetLaunch(func() {
			if err := fb.Create(2, "Next", 7); err != nil {
				t.Fatal(err)
			}
		})
		w, err := platform.WindowBuilderAndroid{WindowBuilder: tao.NewWindowBuilder()}.
			WithActivityName("Next").
			Build(fb.Backend, &target)
		if err != nil {
			t.Fatalf("Build failed: %v", err)
		}
		if spy.started != 1 || spy.gotParent != 2 || spy.gotClass != "org.example.Next" {
			t.Fatalf("unexpected launch: started=%d class=%q parent=%d", spy.started, spy.gotClass, spy.gotParent)
		}
		if w.Inner().(*android.Window).ActivityName() != "Next" {
			t.Fatalf("unexpected window name: %q", w.Inner().(*android.Window).ActivityName())
		}
	})

	t.Run("MissingCreatedByReturnsNoAvailableActivity", func(t *testing.T) {
		fb := android.NewFakeBackendForTest()
		if err := fb.Create(1, "Main", 1); err != nil {
			t.Fatal(err)
		}
		var spy *spyEnv
		fb.WrapNative(func(e android.WindowEnv) android.WindowEnv {
			spy = &spyEnv{WindowEnv: e}
			return spy
		})
		_, err := platform.WindowBuilderAndroid{WindowBuilder: tao.NewWindowBuilder()}.
			WithActivityName("Next").
			WithCreatedByActivityName("Missing").
			Build(fb.Backend, &target)
		if !errors.Is(err, android.ErrNoAvailableActivity) || spy.started != 0 {
			t.Fatalf("got err=%v started=%d, want ErrNoAvailableActivity without launch", err, spy.started)
		}
	})
}
