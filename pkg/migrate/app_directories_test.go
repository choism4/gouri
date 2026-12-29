package migrate

import (
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func TestMigratedAppDirectories(t *testing.T) {
	for _, tc := range []struct{ name, app string }{
		{"unchanged", `{}`},
		{"null", `{"appDirectoriesOverride":null}`},
		{"root", `{"appDirectoriesOverride":"$DATA/example"}`},
		{"relative", `{"app-directories-override":"../profile"}`},
		{"empty root", `{"appDirectoriesOverride":""}`},
		{"empty map", `{"appDirectoriesOverride":{}}`},
		{"some", `{"appDirectoriesOverride":{"data":"$HOME/글","local_data":"$TEMP/one","log":null}}`},
		{"all", `{"app-directories-override":{"config":"config","data":"data","local-data":"local","cache":"$CACHE/temp","log":"logs"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `{"identifier":"org.example.app","app":` + tc.app + `}`
			want, err := tauriutils.UnmarshalConfigJSON(src)
			if err != nil {
				t.Fatal(err)
			}
			_, b, warnings, err := TranslateConfigBytesWithJSON([]byte(src), "Demo")
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range warnings {
				if strings.Contains(w, "ppDirectoriesOverride") || strings.Contains(w, "app-directories-override") {
					t.Fatal(w)
				}
			}
			cfg, err := core.ParseConfig(b)
			if err != nil {
				t.Fatal(err)
			}
			for _, goos := range []string{"linux", "windows", "darwin"} {
				got, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: goos})
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got.Config.App.AppDirectoriesOverride, want.App.AppDirectoriesOverride) {
					t.Errorf("%s: got %+v, want %+v", goos, got.Config.App.AppDirectoriesOverride, want.App.AppDirectoriesOverride)
				}
			}
		})
	}
}

func TestInvalidAppDirectories(t *testing.T) {
	for _, v := range []string{`"$APPDATA/cycle"`, `{"localData":"$UNKNOWN/a"}`, `{"logs":"/a"}`, `{"cache":true}`, `["$HOME/a"]`} {
		src := `{"identifier":"org.example.app","app":{"appDirectoriesOverride":` + v + `}}`
		if _, _, _, err := TranslateConfigBytesWithJSON([]byte(src), "demo"); err == nil || !strings.Contains(err.Error(), "app.appDirectoriesOverride") {
			t.Errorf("%s: %v", v, err)
		}
		cfg := core.Config{App: core.AppConfig{AppDirectoriesOverride: []byte(v)}}
		if _, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{}); err == nil || !strings.Contains(err.Error(), "app.appDirectoriesOverride") {
			t.Errorf("runtime %s: %v", v, err)
		}
	}
}
