package migrate

import (
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/core"
)

func translatedBuild(t *testing.T, build string) (desktopadapter.Application, error) {
	t.Helper()
	_, out, _, err := TranslateConfigBytesWithJSON([]byte(`{"productName":"Notes","version":"1.0.0","identifier":"org.example.notes","build":`+build+`}`), "notes")
	if err != nil {
		return desktopadapter.Application{}, err
	}
	cfg, err := core.ParseConfig(out)
	if err != nil {
		t.Fatalf("generated config %s: %v", out, err)
	}
	app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: "windows"})
	if err != nil {
		t.Fatalf("converting %s: %v", out, err)
	}
	return app, nil
}

// Results from WindowsBuildConfig in tauri-utils 2.10.4. Tauri codegen
// carries this field into the runtime even for a non-MSVC build.
func TestWindowsBuildConfigAgainstTauri(t *testing.T) {
	for input, want := range map[string]bool{
		`{}`: true, `{"windows":{}}`: true, `{"windows":{"staticVCRuntime":true}}`: true,
		`{"windows":{"staticVCRuntime":false}}`:   false,
		`{"windows":{"static-vc-runtime":false}}`: false,
		`{"windows":{"staticVcRuntime":false}}`:   false,
		`{"windows":[]}`:                          true, `{"windows":[false]}`: false,
	} {
		app, err := translatedBuild(t, input)
		if err != nil {
			t.Errorf("%s: %v", input, err)
			continue
		}
		if app.Config.Build.Windows.StaticVCRuntime != want {
			t.Errorf("%s: want staticVCRuntime=%v", input, want)
		}
	}
	for _, invalid := range []string{
		`null`, `{"staticVCRuntime":null}`, `{"staticVCRuntime":"false"}`,
		`{"staticVCRuntime":0}`, `{"staticVCRuntime":false,"staticVcRuntime":true}`,
		`{"other":false}`, `[true,true]`, `[1]`,
	} {
		if _, err := translatedBuild(t, `{"windows":`+invalid+`}`); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
}

// tauri-utils 2.10.4 RunnerConfig is an untagged string or object. Its object
// variant skips null options, preserves an empty argument list and ignores
// unrelated keys. The containing BuildConfig accepts null as no runner.
func TestBuildRunnerAgainstTauri(t *testing.T) {
	for input, want := range map[string]string{
		`"cargo"`: `"cargo"`, `""`: `""`, `null`: `null`,
		`{"cmd":"hello"}`:                          `{"cmd":"hello"}`,
		`{"cmd":"hello","unused":false}`:           `{"cmd":"hello"}`,
		`{"cmd":"hello","cwd":null,"args":null}`:   `{"cmd":"hello"}`,
		`{"cmd":"hello","cwd":"subdir","args":[]}`: `{"cmd":"hello","cwd":"subdir","args":[]}`,
		`{"cmd":"go","args":["-p","1"]}`:           `{"cmd":"go","args":["-p","1"]}`,
	} {
		app, err := translatedBuild(t, `{"runner":`+input+`}`)
		if err != nil {
			t.Errorf("%s: %v", input, err)
			continue
		}
		got, err := json.Marshal(app.Config.Build.Runner)
		if err != nil || string(got) != want {
			t.Errorf("runner %s = %s, %v, want %s", input, got, err, want)
		}
	}
	for _, invalid := range []string{
		`{"cmd":false}`, `{"cmd":"go","args":true}`, `{"cmd":"go","args":[2]}`,
		`{"cmd":"go","cwd":2}`, `{}`, `false`, `["go"]`,
	} {
		if _, err := translatedBuild(t, `{"runner":`+invalid+`}`); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
}
