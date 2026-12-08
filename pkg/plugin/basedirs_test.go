package plugin

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeEnv(goos string, vars map[string]string) baseDirEnv {
	return baseDirEnv{
		goos:       goos,
		home:       "/h",
		getenv:     func(k string) string { return vars[k] },
		tempDir:    func() string { return "/tmp" },
		executable: func() (string, error) { return "/opt/app/bin/app", nil },
	}
}

// Regression: fs BaseDirectory.AppData/AppConfig/AppLocalData/AppCache resolved
// to the shared OS directory without the app identifier, so "$APPDATA/**"
// scopes covered every application's data, and Linux/Windows app data lived
// somewhere else than Tauri puts it.
func TestTauriBaseDirResolverMatchesUpstream(t *testing.T) {
	const id = "com.example.app"
	cases := []struct {
		goos string
		vars map[string]string
		dir  BaseDirectory
		want string
	}{
		{"darwin", nil, BaseDirAppData, "/h/Library/Application Support/" + id},
		{"darwin", nil, BaseDirAppConfig, "/h/Library/Application Support/" + id},
		{"darwin", nil, BaseDirAppCache, "/h/Library/Caches/" + id},
		{"darwin", nil, BaseDirAppLog, "/h/Library/Logs/" + id},
		{"darwin", nil, BaseDirVideo, "/h/Movies"},
		{"darwin", nil, BaseDirFont, "/h/Library/Fonts"},
		{"linux", nil, BaseDirAppData, "/h/.local/share/" + id},
		{"linux", nil, BaseDirAppConfig, "/h/.config/" + id},
		{"linux", nil, BaseDirAppCache, "/h/.cache/" + id},
		{"linux", nil, BaseDirAppLog, "/h/.local/share/" + id + "/logs"},
		{"linux", map[string]string{"XDG_DATA_HOME": "/x/data"}, BaseDirAppLocalData, "/x/data/" + id},
		{"linux", map[string]string{"XDG_DATA_HOME": "relative"}, BaseDirData, "/h/.local/share"},
		{"linux", map[string]string{"XDG_RUNTIME_DIR": "/run/user/1"}, BaseDirRuntime, "/run/user/1"},
		{"linux", nil, BaseDirExecutable, "/h/.local/bin"},
		{"windows", map[string]string{"APPDATA": `/h/AppData/Roaming`, "LOCALAPPDATA": `/h/AppData/Local`}, BaseDirAppData, "/h/AppData/Roaming/" + id},
		{"windows", map[string]string{"APPDATA": `/h/AppData/Roaming`, "LOCALAPPDATA": `/h/AppData/Local`}, BaseDirAppLocalData, "/h/AppData/Local/" + id},
		{"windows", map[string]string{"APPDATA": `/h/AppData/Roaming`, "LOCALAPPDATA": `/h/AppData/Local`}, BaseDirAppCache, "/h/AppData/Local/" + id},
		{"windows", map[string]string{"LOCALAPPDATA": `/h/AppData/Local`}, BaseDirAppLog, "/h/AppData/Local/" + id + "/logs"},
		{"darwin", nil, BaseDirTemp, "/tmp"},
		{"darwin", nil, BaseDirResource, "/opt/app/bin"},
	}
	for _, tc := range cases {
		got, err := resolveTauriBaseDir(fakeEnv(tc.goos, tc.vars), id, "", tc.dir)
		if err != nil {
			t.Errorf("%s dir %d: %v", tc.goos, tc.dir, err)
			continue
		}
		if filepath.ToSlash(got) != tc.want {
			t.Errorf("%s dir %d = %q, want %q", tc.goos, tc.dir, got, tc.want)
		}
	}
	for _, tc := range []struct {
		goos string
		dir  BaseDirectory
	}{{"darwin", BaseDirRuntime}, {"darwin", BaseDirExecutable}, {"windows", BaseDirFont}, {"linux", BaseDirRuntime}} {
		if _, err := resolveTauriBaseDir(fakeEnv(tc.goos, nil), id, "", tc.dir); err == nil || !strings.Contains(err.Error(), ErrCodeUnknownPath) {
			t.Errorf("%s dir %d: want unknown path error, got %v", tc.goos, tc.dir, err)
		}
	}
	for _, d := range []BaseDirectory{BaseDirAppData, BaseDirAppConfig, BaseDirAppLocalData, BaseDirAppCache, BaseDirAppLog} {
		if _, err := resolveTauriBaseDir(fakeEnv("darwin", nil), "", "", d); err == nil {
			t.Errorf("app dir %d resolved without identifier", d)
		}
	}
	if _, err := defaultBaseDirResolver(BaseDirAppData); err == nil {
		t.Error("default resolver must not map AppData onto the shared data directory")
	}
}

func TestScopeVariablesUseAppIdentifier(t *testing.T) {
	resolver := func(dir BaseDirectory) (string, error) {
		return resolveTauriBaseDir(fakeEnv("darwin", nil), "com.example.app", "", dir)
	}
	pats := scopePathPatterns(resolver, []json.RawMessage{[]byte(`{"path":"$APPDATA/**"}`)})
	if len(pats) == 0 || pats[0] != "/h/Library/Application Support/com.example.app/**" {
		t.Fatalf("patterns = %v", pats)
	}
	if fsGlobMatch(pats[0], "/h/Library/Application Support/other.app/Cookies", true) {
		t.Fatal("$APPDATA scope matched another application's data")
	}
}

// Regression: #47's installed Linux layout (.deb/AppImage resources in
// <prefix>/lib/<productName>) only reached the legacy resolve_resource, so
// resolve_directory(Resource), resourceDir() and the fs/opener Resource base resolved
// under /usr/bin.
func TestTauriResourceDirInstalledLinuxLayout(t *testing.T) {
	dirInfo, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := func(goos, product string, installed bool) baseDirEnv {
		e := fakeEnv(goos, nil)
		e.executable = func() (string, error) { return "/usr/bin/acme-app", nil }
		e.productName = product
		e.stat = func(p string) (os.FileInfo, error) {
			if installed && filepath.ToSlash(p) == "/usr/lib/Acme App" {
				return dirInfo, nil
			}
			return nil, errors.New("not found")
		}
		return e
	}
	for _, c := range []struct {
		goos, product string
		installed     bool
		want          string
	}{
		{"linux", "Acme App", true, "/usr/lib/Acme App"},
		{"linux", "Acme App", false, "/usr/bin"}, // portable folder or gouri dev
		{"linux", "", true, "/usr/bin"},
		{"windows", "Acme App", true, "/usr/bin"},
	} {
		got, err := resolveTauriBaseDir(env(c.goos, c.product, c.installed), "com.example.acme", "", BaseDirResource)
		if err != nil || filepath.ToSlash(got) != c.want {
			t.Errorf("%s product=%q installed=%v: Resource = %q, %v; want %q", c.goos, c.product, c.installed, got, err, c.want)
		}
	}
	// An explicit resource directory still wins.
	if got, _ := resolveTauriBaseDir(env("linux", "Acme App", true), "com.example.acme", "/custom", BaseDirResource); got != "/custom" {
		t.Errorf("resourceDir override = %q", got)
	}
}
