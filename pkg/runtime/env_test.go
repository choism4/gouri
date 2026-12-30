//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"os"
	goruntime "runtime"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
)

func TestAppEnvironment(t *testing.T) {
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	t.Setenv("APPIMAGE", "/mnt/테스트 앱.AppImage")
	t.Setenv("APPDIR", "")
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{GOOS: goruntime.GOOS}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	a, err := AppHandleFor(app)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPIMAGE", "different")
	t.Setenv("APPDIR", "later")
	got := a.Env()
	linux := goruntime.GOOS == "linux"
	if !slices.Equal(got.ArgsOS, os.Args) || got.AppImageSet != linux || got.AppDirSet != linux || got.AppDir != "" {
		t.Fatal("launch environment not captured")
	}
	if linux && got.AppImage != "/mnt/테스트 앱.AppImage" || !linux && got.AppImage != "" {
		t.Fatal("unexpected AppImage value")
	}
	got.ArgsOS[0] += ".snapshot"
	got.AppImage = "updated"
	fromNative := app.Handle().Env()
	if !slices.Equal(fromNative.ArgsOS, os.Args) {
		t.Fatal("manager shares the returned arguments")
	}
	fromNative.ArgsOS[0] += ".native"
	for _, src := range []any{a, app, app.Handle()} {
		snapshot, err := EnvFor(src)
		if err != nil || !slices.Equal(snapshot.ArgsOS, os.Args) || snapshot.AppImage == got.AppImage {
			t.Fatalf("environment was mutated through %T: %v", src, err)
		}
		snapshot.ArgsOS[0] += ".copy"
	}
	if _, err := EnvFor(nil); err == nil {
		t.Fatal("nil source accepted")
	}
	if _, ok := Unmanage[Env](a); !ok {
		t.Fatal("missing launch state")
	}
	if _, err := EnvFor(a); err == nil {
		t.Fatal("read process environment again after unmanage")
	}
	custom := Env{ArgsOS: []string{"program", "--option", ""}}
	if !Manage(a, custom) || !slices.Equal(a.Env().ArgsOS, custom.ArgsOS) {
		t.Fatal("managed override ignored")
	}
}
