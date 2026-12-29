// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

package tauripluginsql

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/port/plugincommand/plugintest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

var folders atomic.Int64

// folder is the config folder of an application of its own, which is gone after the test.
func folder(t *testing.T) (identifier, dir string) {
	t.Helper()
	home := t.TempDir()
	identifier = fmt.Sprintf("com.example.gouri.%d.%d", os.Getpid(), folders.Add(1))
	switch runtime.GOOS {
	case "windows": // It does not ask the environment.
		config, err := os.UserConfigDir()
		if err != nil {
			t.Fatal(err)
		}
		dir = filepath.Join(config, identifier)
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
	case "darwin":
		t.Setenv("HOME", home)
		dir = filepath.Join(home, "Library", "Application Support", identifier)
	default:
		t.Setenv("XDG_CONFIG_HOME", home)
		dir = filepath.Join(home, identifier)
	}
	return identifier, dir
}

// start builds an application with the plugin. A test calls it from one thread.
func start(t *testing.T, identifier, config string, b *Builder) (*plugintest.Page, *tauri.App, error) {
	t.Helper()
	return startVersion(t, identifier, config, b, "")
}

func startVersion(t *testing.T, identifier, config string, b *Builder, version string) (*plugintest.Page, *tauri.App, error) {
	t.Helper()
	p := b.Build()
	builder, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(p)
	if err != nil {
		t.Fatal(err)
	}
	c := &tauri.Context{PackageInfo: tauriutils.PackageInfo{Name: "App"}}
	c.Config.Identifier = identifier
	c.TauriPluginVersions = map[string]string{"sql": version}
	if config != "" {
		c.Config.Plugins = tauriutils.PluginConfig{"sql": json.RawMessage(config)}
	}
	app, err := builder.Build(c)
	t.Cleanup(func() { p.OnEvent(nil, tauri.RunEvent{Runtime: tauriruntime.RunEventExit{}}) }) // Windows keeps open files.
	return &plugintest.Page{Plugin: p}, app, err
}

func onOneThread(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
}

//go:embed testdata/answers.json
var answers []byte

// TestAnswers has answers of tauri-plugin-sql 2.6.0 with sqlx 0.8.6, in an application of Tauri 2.12.7 with the SQLite of
// Ubuntu 24.04. Each scenario is an application that is started once or more.
func TestAnswers(t *testing.T) {
	var scenarios []struct {
		Sessions []struct {
			Migrations map[string][]Migration
			Config     json.RawMessage
			Steps      [][2]json.RawMessage
		}
		Want  [][]map[string]string
		Files []string
	}
	if err := json.Unmarshal(answers, &scenarios); err != nil {
		t.Fatal(err)
	}
	onOneThread(t)
	plain := regexp.MustCompile(`"sqlite:[^"]*[^"a-z0-9. ][^"]*"|"sqlite:\.*"`)
	for i, s := range scenarios {
		text, _ := json.Marshal(s.Sessions)
		if runtime.GOOS == "windows" && plain.Match(text) {
			continue // Windows has other rules for the names of files, and SQLite another error for a folder there.
		}
		identifier, dir := folder(t)
		for j, session := range s.Sessions {
			b := &Builder{}
			for db, list := range session.Migrations {
				b.AddMigrations(db, list)
			}
			config := string(session.Config)
			if config == "null" {
				config = ""
			}
			page, app, err := start(t, identifier, config, b)
			if err != nil {
				if want := s.Want[j][0]["build"]; err.Error() != want {
					t.Errorf("scenario %d, start %d: %v, want %s", i, j, err, want)
				}
				continue
			}
			for k, step := range session.Steps {
				var command string
				var args map[string]any
				d := json.NewDecoder(bytes.NewReader(step[1]))
				d.UseNumber()
				if err := d.Decode(&args); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(step[0], &command); err != nil {
					t.Fatal(err)
				}
				want, failed := s.Want[j][k]["err"]
				if failed {
					want = "error " + want
				} else {
					want = s.Want[j][k]["ok"]
				}
				if got := page.Call(t, command, args); got != want {
					t.Errorf("scenario %d, start %d, step %d: %s %s:\n%s, want\n%s", i, j, k, command, step[1], got, want)
				}
			}
			page.Call(t, "close", nil)
			app.Close()
		}
		var files []string
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			files = append(files, e.Name())
		}
		if len(files)+len(s.Files) > 0 && !reflect.DeepEqual(files, s.Files) {
			t.Errorf("scenario %d leaves %q, want %q", i, files, s.Files)
		}
	}
}

func call(t *testing.T, page *plugintest.Page, command, query string, values ...any) string {
	t.Helper()
	if values == nil {
		values = []any{}
	}
	return page.Call(t, command, map[string]any{"db": "sqlite:a.db", "query": query, "values": values})
}

func expect(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// The statements that a connection has prepared get a new table without a new connection. In Tauri the thread of the
// connection ends then, and the page gets no rows, old names or no answer.
func TestTableChangesUnderAPreparedStatement(t *testing.T) {
	onOneThread(t)
	identifier, _ := folder(t)
	page, app, err := start(t, identifier, `{"preload": ["sqlite:a.db"]}`, &Builder{})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	expect(t, call(t, page, "execute", "CREATE TABLE t (a); INSERT INTO t VALUES (1)"), "[1,1]")
	expect(t, call(t, page, "select", "SELECT * FROM t"), `[{"a":1}]`)
	call(t, page, "execute", "ALTER TABLE t ADD COLUMN b DEFAULT 2")
	expect(t, call(t, page, "select", "SELECT * FROM t"), `[{"a":1,"b":2}]`)
	call(t, page, "execute", "ALTER TABLE t RENAME COLUMN a TO z")
	expect(t, call(t, page, "select", "SELECT * FROM t"), `[{"z":1,"b":2}]`)
	expect(t, call(t, page, "select", "SELECT $0", 1), "error encountered unexpected or invalid data: unsupported SQL parameter format: $0 (sqlx_sqlite::arguments:99)")
	expect(t, call(t, page, "select", "SELECT 1; \x00 SELECT 2"), `[{"1":1}]`)
}

// A page that waits for each answer has one connection, so what it begins it can commit. In Tauri a connection goes back to
// the pool in a task of its own, and the next query may get another one if it comes at once.
func TestTransactionOfAPage(t *testing.T) {
	onOneThread(t)
	identifier, dir := folder(t)
	page, app, err := start(t, identifier, `{"preload": ["sqlite:a.db"]}`, &Builder{})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	call(t, page, "execute", "CREATE TABLE t (a)")
	for i := range 200 {
		for _, query := range []string{"BEGIN", "INSERT INTO t VALUES (?)", "COMMIT"} {
			if got := call(t, page, "execute", query, []any{i}[:strings.Count(query, "?")]...); !strings.HasPrefix(got, "[") {
				t.Fatalf("%s %d: %s", query, i, got)
			}
		}
	}
	expect(t, call(t, page, "select", "SELECT count(*) AS n FROM t"), `[{"n":200}]`)

	// Many queries at once share ten connections.
	var all sync.WaitGroup
	for range 40 {
		all.Go(func() {
			expect(t, call(t, page, "select", "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 20000) SELECT max(i) AS n FROM n, (SELECT 1)"), `[{"n":20000}]`)
		})
	}
	all.Wait()

	// The end of the application closes the files.
	if _, err := os.Stat(filepath.Join(dir, "a.db-wal")); err != nil {
		t.Error(err)
	}
	page.Plugin.OnEvent(nil, tauri.RunEvent{Runtime: tauriruntime.RunEventExit{}})
	if _, err := os.Stat(filepath.Join(dir, "a.db-wal")); err == nil {
		t.Error("a.db-wal is still there")
	}
	expect(t, call(t, page, "select", "SELECT 1"), "error attempted to acquire a connection on a closed pool")
}

func TestLoadOptionsByVersion(t *testing.T) {
	for _, tc := range []struct {
		version string
		creates bool
	}{
		{"2.0.0", true}, {"2.5.0", true}, {"2.6.0", false}, {"2.7.0", false}, {"", false},
	} {
		t.Run(tc.version, func(t *testing.T) {
			onOneThread(t)
			id, dir := folder(t)
			page, app, err := startVersion(t, id, "", &Builder{}, tc.version)
			if err != nil {
				t.Fatal(err)
			}
			defer app.Close()
			db := "sqlite:adopted.db"
			args := map[string]any{"db": db, "options": map[string]any{"autoCreate": false}}
			first := page.Call(t, "load", args)
			_, statErr := os.Stat(filepath.Join(dir, "adopted.db"))
			if tc.creates {
				expect(t, first, `"sqlite:adopted.db"`)
				if statErr != nil {
					t.Fatal(statErr)
				}
			} else {
				expect(t, first, "error database sqlite:adopted.db does not exist")
				if !os.IsNotExist(statErr) {
					t.Fatalf("missing file was created: %v", statErr)
				}
				expect(t, page.Call(t, "load", map[string]any{"db": db}), `"sqlite:adopted.db"`)
			}
			expect(t, page.Call(t, "close", map[string]any{"db": db}), "true")
			expect(t, page.Call(t, "load", args), `"sqlite:adopted.db"`)
		})
	}
}

func TestLibrary(t *testing.T) {
	onOneThread(t)
	identifier, _ := folder(t)
	b := &Builder{}
	b.Library(filepath.Join(t.TempDir(), "no library"))
	page, app, err := start(t, identifier, "", b)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if got := page.Call(t, "load", map[string]any{"db": "sqlite:a.db"}); !strings.HasPrefix(got, "error SQLite cannot be loaded: ") {
		t.Error(got)
	}
	page, second, err := start(t, identifier, "", &Builder{})
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	expect(t, page.Call(t, "load", map[string]any{"db": "sqlite:a.db"}), `"sqlite:a.db"`)
	t.Log("SQLite", call(t, page, "select", "SELECT sqlite_version() AS version, sqlite_source_id() AS source"))
}
