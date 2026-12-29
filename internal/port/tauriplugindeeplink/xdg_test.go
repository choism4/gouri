//go:build (darwin && !ios) || (linux && !android)

package tauriplugindeeplink

import (
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/ini"
)

//go:embed testdata/lists.json
var lists []byte

// The answers are those of rust-ini 0.21.3 and of the functions of the plugin, compiled unchanged.
func TestListsAsUpstream(t *testing.T) {
	var cases []struct {
		In, Out, Err string
		Exec, Apps   *string
		Add, Remove  []any
	}
	if err := json.Unmarshal(lists, &cases); err != nil || len(cases) < 900 {
		t.Fatal(len(cases), err)
	}
	const mime, file = "x-scheme-handler/app", "app-handler.desktop"
	for _, c := range cases {
		apps, changed := removeMimeappsAssociation(c.In, mime, file)
		if changed != (c.Apps != nil) || changed && apps != *c.Apps {
			t.Errorf("mimeapps.list %q: %t %q", c.In, changed, apps)
		}
		i, err := ini.Parse(c.In)
		if c.Err != "" || err != nil {
			if err == nil || err.Error() != c.Err {
				t.Errorf("%q: %v, want %s", c.In, err, c.Err)
			}
			continue
		}
		if got := i.String(); got != c.Out {
			t.Errorf("%q: %q, want %q", c.In, got, c.Out)
		}
		for name, change := range map[string]func(s *ini.Section) bool{
			"add": func(s *ini.Section) bool {
				if v, ok := s.Get("Exec"); ok != (c.Exec != nil) || ok && v != *c.Exec {
					t.Errorf("%q: Exec %q", c.In, v)
				}
				change := addListEntry(s, mimeType, mime)
				if v, _ := s.Get("Exec"); v != `"x" %u` {
					s.Insert("Exec", `"x" %u`)
					return true
				}
				return change
			},
			"remove": func(s *ini.Section) bool { return removeListEntry(s, mimeType, mime) },
		} {
			i, _ := ini.Parse(c.In)
			want := map[string][]any{"add": c.Add, "remove": c.Remove}[name]
			s := i.Section(entryGroup)
			if (s != nil) != (want != nil) {
				t.Errorf("%q: section %v, want %v", c.In, s, want)
			}
			if s == nil {
				continue
			}
			if changed := change(s); changed != want[0] || i.String() != want[1] {
				t.Errorf("%s %q: %t %q, want %v", name, c.In, changed, i.String(), want)
			}
		}
	}
}

// programs makes the only programs that the test finds. Each writes its name and arguments to the file calls.
func programs(t *testing.T, dir string, scripts map[string]string) (calls func() string) {
	t.Helper()
	bin, log := t.TempDir(), filepath.Join(dir, "calls")
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho "+name+" \"$@\" >> '"+log+"'\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	return func() string {
		data, _ := os.ReadFile(log)
		_ = os.Remove(log)
		return strings.ReplaceAll(string(data), dir, "<dir>")
	}
}

func TestDesktopFile(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) func() (string, error) {
		return func() (string, error) { return filepath.Join(dir, name), nil }
	}
	name := "My App"
	x := xdg{exe: "/opt/my app/run", productName: &name, dataDir: at("data"), configDir: at("config")}
	file := filepath.Join(dir, "data/applications/run-handler.desktop")
	read := func(file string) string {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Error(err)
		}
		return string(data)
	}
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Error(err)
		}
	}
	calls := programs(t, dir, map[string]string{"xdg-mime": "", "update-desktop-database": ""})

	ok(x.register("one"))
	const entry = "[Desktop Entry]\nType=Application\nName=My App\nExec=\"/opt/my app/run\" %u\nTerminal=false\n"
	check("new", read(file), entry+"MimeType=x-scheme-handler/one\nNoDisplay=true\n")
	check("calls", calls(), "update-desktop-database <dir>/data/applications\nxdg-mime default run-handler.desktop x-scheme-handler/one\n")
	ok(x.register("two"))
	check("second scheme", read(file), entry+"NoDisplay=true\nMimeType=x-scheme-handler/two;x-scheme-handler/one;\n")
	x.appImage = "/home/a/My.AppImage"
	ok(x.register("two"))
	if !strings.Contains(read(file), "\nExec=\"/home/a/My.AppImage\" %u\n") {
		t.Error(read(file))
	}
	calls()

	apps := filepath.Join(dir, "config/mimeapps.list")
	ok(os.Mkdir(filepath.Dir(apps), 0o700))
	ok(os.WriteFile(apps, []byte("# mine\n[Default Applications]\nx-scheme-handler/two=run-handler.desktop\ntext/html=b.desktop\n"), 0o600))
	ok(x.unregister("two"))
	check("mimeapps.list", read(apps), "# mine\n[Default Applications]\ntext/html=b.desktop\n")
	if s := read(file); !strings.Contains(s, "\nMimeType=x-scheme-handler/one;\n") {
		t.Error(s)
	}
	check("calls", calls(), "update-desktop-database <dir>/data/applications\n")
	ok(x.unregister("two"))
	check("nothing to do", calls(), "")
	ok(os.WriteFile(filepath.Join(dir, "data/applications/mimeinfo.cache"), []byte("[MIME Cache]\nx-scheme-handler/two=a.desktop;run-handler.desktop;\n"), 0o600))
	ok(x.unregister("two"))
	check("the cache still has it", calls(), "update-desktop-database <dir>/data/applications\n")

	// Without a name the title is the one of the file.
	x.productName = nil
	ok(os.Remove(file))
	ok(x.register("one"))
	if !strings.Contains(read(file), "\nName=run-handler.desktop\n") {
		t.Error(read(file))
	}
}

func TestDesktopPrograms(t *testing.T) {
	dir := t.TempDir()
	folder := func() (string, error) { return dir, nil }
	x := xdg{exe: "/opt/run", dataDir: folder, configDir: folder}
	for script, want := range map[string]string{
		"echo ' run-handler.desktop '; echo more": "true",
		"echo other.desktop":                      "false",
		"":                                        "false",
		"exit 4":                                  "false",
		"exit 3":                                  "OS command `xdg-mime` failed: exit status: 3",
		"kill -9 $$":                              "OS command `xdg-mime` failed: signal: 9 (SIGKILL)",
	} {
		calls := programs(t, dir, map[string]string{"xdg-mime": script})
		on, err := x.isRegistered("one")
		got := map[bool]string{true: "true", false: "false"}[on]
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q: %s, want %s", script, got, want)
		}
		if got := calls(); got != "xdg-mime query default x-scheme-handler/one\n" {
			t.Error(got)
		}
	}

	// update-desktop-database may be missing. Without xdg-mime nothing is registered.
	const missing = "No such file or directory (os error 2)"
	programs(t, dir, nil)
	if _, err := x.isRegistered("one"); err == nil || err.Error() != missing {
		t.Error(err)
	}
	if err := x.register("one"); err == nil || err.Error() != missing {
		t.Error(err)
	}
	if err := x.unregister("one"); err != nil {
		t.Error(err)
	}
	programs(t, dir, map[string]string{"xdg-mime": "", "update-desktop-database": "exit 1"})
	if err := x.register("one"); err == nil || err.Error() != "OS command `update-desktop-database` failed: exit status: 1" {
		t.Error(err)
	}

	failed := errors.New("no folder")
	x.dataDir = func() (string, error) { return "", failed }
	if err := x.register("one"); !errors.Is(err, failed) {
		t.Error(err)
	}
}

func TestDesktopFileByPluginVersion(t *testing.T) {
	const (
		raw    = "/opt/My App/reader %u"
		quoted = `"/opt/My App/reader" %u`
		mime   = "x-scheme-handler/reading"
	)
	for _, tc := range []struct {
		version, command, argument               string
		repeated, declarationLeft, preservesList bool
	}{
		{"2.0.0", raw, "reading", true, true, false},
		{"2.4.1", raw, mime, false, true, false},
		{"2.4.6", raw, mime, false, true, false},
		{"2.4.7", quoted, mime, false, true, false},
		{"2.5.0", quoted, mime, false, false, false},
		{"2.6.1", quoted, mime, false, false, false},
		{"2.6.2", quoted, mime, false, false, true},
	} {
		t.Run(tc.version, func(t *testing.T) {
			dir := t.TempDir()
			folder := func() (string, error) { return dir, nil }
			x := xdg{linkAPI: apiForVersion(tc.version), exe: "/opt/My App/reader", dataDir: folder, configDir: folder}
			calls := programs(t, dir, map[string]string{"xdg-mime": "exit 0", "update-desktop-database": "exit 0"})
			entry := filepath.Join(dir, "applications", x.fileName())
			read := func(path string) string {
				t.Helper()
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			for range 2 {
				if err := x.register("reading"); err != nil {
					t.Fatal(err)
				}
				if got := calls(); got != "update-desktop-database <dir>/applications\nxdg-mime default reader-handler.desktop "+tc.argument+"\n" {
					t.Fatalf("register: %q", got)
				}
			}
			text := read(entry)
			if !strings.Contains(text, "\nExec="+tc.command+"\n") || strings.Contains(text, mime+";"+mime) != tc.repeated {
				t.Fatalf("repeated register: %q", text)
			}
			path := filepath.Join(dir, "mimeapps.list")
			before := "# preferred\n[Default Applications]\n" + mime + "=other.desktop;reader-handler.desktop;\n"
			if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := x.unregister("reading"); err != nil {
				t.Fatal(err)
			}
			if text := read(entry); strings.Contains(text, mime) != tc.declarationLeft {
				t.Errorf("after unregister: %q", text)
			}
			want := "[Default Applications]\n" + mime + "=other.desktop;reader-handler.desktop;\n"
			if tc.preservesList {
				want = "# preferred\n[Default Applications]\n" + mime + "=other.desktop;\n"
			}
			if got := read(path); got != want {
				t.Errorf("defaults: %q, want %q", got, want)
			}
		})
	}
}

func TestDesktopToolFailuresByPluginVersion(t *testing.T) {
	const missing = "No such file or directory (os error 2)"
	for _, tc := range []struct {
		version, missingUpdate string
		query                  bool
	}{
		{"2.4.1", missing, true},
		{"2.4.2", "Failed to run OS command `update-desktop-database`: " + missing, true},
		{"2.4.3", missing, true},
		{"2.6.1", missing, true},
		{"2.6.2", missing, false},
		{"2.6.3", "", false},
	} {
		t.Run(tc.version, func(t *testing.T) {
			dir := t.TempDir()
			folder := func() (string, error) { return dir, nil }
			x := xdg{linkAPI: apiForVersion(tc.version), exe: "/opt/reader", dataDir: folder, configDir: folder}
			programs(t, dir, map[string]string{"xdg-mime": "echo other.desktop; echo reader-handler.desktop; if [ \"$1\" = query ]; then exit 4; fi"})
			var msg string
			if err := x.register("reading"); err != nil {
				msg = err.Error()
			}
			if msg != tc.missingUpdate {
				t.Errorf("register: %q, want %q", msg, tc.missingUpdate)
			}
			if got, err := x.isRegistered("reading"); err != nil || got != tc.query {
				t.Errorf("query: %v, %v", got, err)
			}
		})
	}
}
