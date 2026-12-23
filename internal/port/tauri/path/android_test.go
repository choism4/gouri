// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package path

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

type androidPaths struct {
	command  string
	payload  any
	response string
	err      error
}

func (p *androidPaths) RunMobilePlugin(command string, payload, dst any) error {
	p.command, p.payload = command, payload
	if p.err != nil {
		return p.err
	}
	return json.Unmarshal([]byte(p.response), dst)
}
func TestAndroidDirectories(t *testing.T) {
	p := &androidPaths{response: `{"path":"/dir"}`}
	r := (&PathResolver{Android: p, Identifier: "id", Env: OSEnv{GOOS: "android", TempDir: func() string { return "/temp" }}}).Clone()
	for _, test := range []struct {
		fn      func() (string, error)
		command string
	}{
		{r.AudioDir, "getAudioDir"}, {r.CacheDir, "getExternalCacheDir"}, {r.ConfigDir, "getConfigDir"}, {r.DataDir, "getDataDir"}, {r.LocalDataDir, "getDataDir"}, {r.DocumentDir, "getDocumentDir"}, {r.DownloadDir, "getDownloadDir"}, {r.PictureDir, "getPictureDir"}, {r.PublicDir, "getPublicDir"}, {r.VideoDir, "getVideoDir"}, {r.ResourceDir, "getResourcesDir"}, {r.AppConfigDir, "getConfigDir"}, {r.AppDataDir, "getDataDir"}, {r.AppLocalDataDir, "getDataDir"}, {r.AppCacheDir, "getCacheDir"}, {r.HomeDir, "getHomeDir"},
	} {
		p.command = ""
		if v, err := test.fn(); v != "/dir" || err != nil || p.command != test.command || p.payload != nil {
			t.Errorf("%s got %s %q %v", test.command, p.command, v, err)
		}
	}
	if d, err := r.AppLogDir(); d != "/dir/logs" || err != nil || p.command != "getConfigDir" {
		t.Fatal(d, err)
	}
	p.command = ""
	if d, err := r.TempDir(); d != "/temp" || err != nil || p.command != "" {
		t.Fatal(d, err)
	}
	p.response = `{}`
	if _, err := r.HomeDir(); err == nil {
		t.Fatal("missing path accepted")
	}
	p.err = errors.New("unavailable")
	if _, err := r.AppCacheDir(); err != p.err {
		t.Fatal(err)
	}
	override := "/override"
	r.Override = &AppDirectoriesOverride{Directories: &AppDirectoryOverrides{Cache: &override}}
	if d, err := r.AppCacheDir(); err != nil || d != override {
		t.Fatal(d, err)
	}
	r.Android = nil
	if _, err := r.CacheDir(); err == nil {
		t.Fatal("missing bridge succeeded")
	}
}
func TestAndroidFileName(t *testing.T) {
	p := &androidPaths{response: `{"name":"record"}`}
	r := &PathResolver{Android: p, Env: OSEnv{GOOS: "android"}}
	for _, s := range []string{"file:///data/example", "content://documents/id"} {
		if v, ok := r.FileName(s); !ok || v != "record" || p.command != "getFileNameFromUri" || !reflect.DeepEqual(p.payload, map[string]string{"uri": s}) {
			t.Fatal(v, ok, p)
		}
	}
	p.command = ""
	if v, ok := r.FileName("data/example/"); !ok || v != "example" || p.command != "" {
		t.Fatal(v, ok, p)
	}
	p.response = "{}"
	if _, ok := r.FileName("content://item"); ok {
		t.Fatal("no name")
	}
}

func TestAndroidURIExtension(t *testing.T) {
	p := &androidPaths{response: `{"name":"photo.png"}`}
	r := &PathResolver{Android: p, Env: OSEnv{GOOS: "android"}}
	if ext, err := Extname(r, "content://pictures/37"); err != nil || ext != "png" || p.command != "getFileNameFromUri" {
		t.Fatal(ext, err, p)
	}
}

func TestAndroidDesktopVariables(t *testing.T) {
	p := &androidPaths{response: `{"path":"/dir"}`}
	r := &PathResolver{Android: p, Env: OSEnv{GOOS: "android", Getenv: func(string) (string, bool) { return "/desktop", true }, ReadFile: func(string) ([]byte, error) {
		return []byte("XDG_DESKTOP_DIR=\"/desktop\"\nXDG_TEMPLATES_DIR=\"/templates\"\n"), nil
	}}}
	for name, method := range map[string]func() (string, error){"$DESKTOP": r.DesktopDir, "$EXE": r.ExecutableDir, "$FONT": r.FontDir, "$RUNTIME": r.RuntimeDir, "$TEMPLATE": r.TemplateDir} {
		for _, raw := range []string{name, name + "/x"} {
			if got, err := r.Parse(raw); err != nil || got != raw {
				t.Errorf("Parse(%s) = %q, %v", raw, got, err)
			}
			var e *InvalidAppDirectoriesOverrideError
			if _, err := r.resolveOverridePath(raw); !errors.As(err, &e) || e.Reason != "unknown base directory variable `"+name+"`" {
				t.Errorf("override %s = %v", raw, err)
			}
		}
		if _, err := method(); !errors.Is(err, ErrUnknownPath) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if p.command != "" {
		t.Fatal("unexpected Android lookup", p.command)
	}
	if got, err := r.Parse("$HOME/x"); got != "/dir/x" || err != nil || p.command != "getHomeDir" {
		t.Fatal(got, err, p.command)
	}
}
