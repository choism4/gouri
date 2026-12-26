package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

func aclRouter(t *testing.T, capability string, plugins ...plugin.Plugin) *ipc.Router {
	t.Helper()
	capDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(capDir, "default.json"), []byte(capability), 0o644); err != nil {
		t.Fatal(err)
	}
	pol, err := ipc.ParseTauriCapabilitiesDir(capDir)
	if err != nil || pol == nil {
		t.Fatalf("capabilities: pol=%v err=%v", pol, err)
	}
	r := ipc.NewRouter()
	r.SetPolicy(pol)
	for _, p := range plugins {
		if err := plugin.RegisterOnRouter(r, p); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func localCtx() context.Context {
	return ipc.WithOrigin(ipc.WithNativeWindowLabel(context.Background(), "main"), "gouri://localhost")
}

func invokeOK(t *testing.T, r *ipc.Router, cmd string, args any) (core.InvokeResponse, bool) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	resp := r.Handle(localCtx(), core.InvokeRequest{ID: "1", Cmd: cmd, Args: raw})
	return resp, resp.OK
}

// Regression: capability fs scopes were ignored. Any fs command granted by a
// capability could reach every path on disk (no scope = whole filesystem),
// including traversal through "..", symlinks leaving the scope and dotfiles.
func TestFSPluginEnforcesCapabilityScope(t *testing.T) {
	root := t.TempDir()
	appData := filepath.Join(root, "appdata")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{appData, filepath.Join(appData, "private"), filepath.Join(appData, ".cache"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(appData, "notes.txt"), "ok")
	write(filepath.Join(appData, "private", "key.txt"), "private")
	write(filepath.Join(appData, ".cache", "c.txt"), "hidden")
	write(filepath.Join(outside, "secret.txt"), "secret")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(appData, "link.txt")); err != nil {
		t.Fatal(err)
	}

	fsPlugin := plugin.NewFSPlugin(plugin.WithFSBaseDirResolver(func(dir plugin.BaseDirectory) (string, error) {
		if dir == plugin.BaseDirAppData {
			return appData, nil
		}
		return "", errors.New("unsupported base dir")
	}))
	r := aclRouter(t, `{
	  "identifier": "default",
	  "windows": ["main"],
	  "permissions": [
	    "fs:allow-appdata-read-recursive",
	    {"identifier": "fs:allow-write-text-file", "allow": [{"path": "$APPDATA/out.txt"}]},
	    {"identifier": "fs:scope", "deny": [{"path": "$APPDATA/private/**"}]}
	  ]
	}`, fsPlugin)

	if resp, ok := invokeOK(t, r, "plugin:fs|read_text_file", map[string]any{"path": filepath.Join(appData, "notes.txt")}); !ok || resp.Data != "ok" {
		t.Fatalf("in-scope read failed: %+v", resp)
	}
	if resp, ok := invokeOK(t, r, "plugin:fs|readTextFile", map[string]any{"path": "notes.txt", "baseDir": int(plugin.BaseDirAppData)}); !ok || resp.Data != "ok" {
		t.Fatalf("baseDir read failed: %+v", resp)
	}
	if _, ok := invokeOK(t, r, "plugin:fs|write_text_file", map[string]any{"path": filepath.Join(appData, "out.txt"), "contents": "x"}); !ok {
		t.Fatal("write allowed by command scope failed")
	}

	denied := map[string]map[string]any{
		"outside scope":       {"path": filepath.Join(outside, "secret.txt")},
		"parent traversal":    {"path": appData + "/../outside/secret.txt"},
		"inner traversal":     {"path": appData + "/private/../notes.txt"},
		"baseDir traversal":   {"path": "../outside/secret.txt", "baseDir": int(plugin.BaseDirAppData)},
		"symlink escape":      {"path": filepath.Join(appData, "link.txt")},
		"denied subtree":      {"path": filepath.Join(appData, "private", "key.txt")},
		"hidden component":    {"path": filepath.Join(appData, ".cache", "c.txt")},
		"scope dir sibling":   {"path": appData + "-sibling/x.txt"},
		"camelCase alias too": {"path": filepath.Join(outside, "secret.txt"), "_cmd": "plugin:fs|readTextFile"},
	}
	if runtime.GOOS == "windows" {
		// Tauri's require_literal_leading_dot defaults to false on Windows.
		delete(denied, "hidden component")
	}
	for name, args := range denied {
		cmd := "plugin:fs|read_text_file"
		if c, ok := args["_cmd"].(string); ok {
			cmd = c
			delete(args, "_cmd")
		}
		resp, ok := invokeOK(t, r, cmd, args)
		if ok {
			t.Errorf("%s: read succeeded: %+v", name, resp)
			continue
		}
		if !strings.Contains(resp.Error, plugin.ErrCodePermissionDenied) {
			t.Errorf("%s: error %q is not a permission error", name, resp.Error)
		}
	}
	// Commands outside the granted set stay denied regardless of scope.
	if resp, ok := invokeOK(t, r, "plugin:fs|remove", map[string]any{"path": filepath.Join(appData, "notes.txt")}); ok {
		t.Fatalf("remove allowed without permission: %+v", resp)
	}
	if _, err := os.Stat(filepath.Join(appData, "notes.txt")); err != nil {
		t.Fatalf("file removed: %v", err)
	}
}

// Without capability scopes the fs plugin keeps its configured behaviour.
func TestFSPluginWithoutACLUsesConfiguredDirs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if err := plugin.RegisterOnRouter(r, plugin.NewFSPlugin(plugin.WithFSAllowedDirs(dir))); err != nil {
		t.Fatal(err)
	}
	if resp, ok := invokeOK(t, r, "plugin:fs|read_text_file", map[string]any{"path": filepath.Join(dir, "a.txt")}); !ok || resp.Data != "a" {
		t.Fatalf("read failed: %+v", resp)
	}
}

type recordingOpener struct{ urls, paths []string }

func (r *recordingOpener) OpenURL(_ context.Context, u, _ string) error {
	r.urls = append(r.urls, u)
	return nil
}
func (r *recordingOpener) OpenPath(_ context.Context, p, _ string) error {
	r.paths = append(r.paths, p)
	return nil
}
func (r *recordingOpener) RevealItemInDir(context.Context, string) error { return nil }

// Regression: opener capability scopes were ignored, so a capability granting
// opener:allow-open-path (or open_url) could launch any file or URL.
func TestOpenerPluginEnforcesCapabilityScope(t *testing.T) {
	root := t.TempDir()
	docs := filepath.Join(root, "docs")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(docs, "a.pdf"), filepath.Join(root, "evil.command")} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	backend := &recordingOpener{}
	op := plugin.NewOpenerPlugin(plugin.WithOpenerPluginBackend(backend), plugin.WithOpenerPluginAllowedSchemes("myapp"))
	r := aclRouter(t, `{
	  "identifier": "default",
	  "windows": ["main"],
	  "permissions": [
	    "opener:default",
	    {"identifier": "opener:allow-open-path", "allow": [{"path": "`+filepath.ToSlash(docs)+`/*"}]}
	  ]
	}`, op)

	for _, u := range []string{"https://example.com/a", "mailto:a@example.com"} {
		if resp, ok := invokeOK(t, r, "plugin:opener|open_url", map[string]any{"url": u}); !ok {
			t.Errorf("open_url %s denied: %+v", u, resp)
		}
	}
	if resp, ok := invokeOK(t, r, "plugin:opener|open_url", map[string]any{"url": "myapp://x"}); ok {
		t.Errorf("open_url outside the default url scope allowed: %+v", resp)
	}
	if resp, ok := invokeOK(t, r, "plugin:opener|open_url", map[string]any{"url": "https://example.com", "with": "firefox"}); ok {
		t.Errorf("open_url with a non-default app allowed by a scope without app: %+v", resp)
	}
	if resp, ok := invokeOK(t, r, "plugin:opener|open_path", map[string]any{"path": filepath.Join(docs, "a.pdf")}); !ok {
		t.Errorf("in-scope open_path denied: %+v", resp)
	}
	for _, p := range []string{filepath.Join(root, "evil.command"), docs + "/../evil.command"} {
		if resp, ok := invokeOK(t, r, "plugin:opener|open_path", map[string]any{"path": p}); ok {
			t.Errorf("open_path %s allowed: %+v", p, resp)
		}
	}
	if len(backend.paths) != 1 || len(backend.urls) != 2 {
		t.Fatalf("backend saw urls=%v paths=%v", backend.urls, backend.paths)
	}
}

// Regression (review of #12, findings 3 and 4): open_path accepted a path
// from one allow entry and the application from another, and URL deny
// entries were matched against the raw string ("EVIL.example", ":443").
func TestOpenerScopePairsPathWithAppAndNormalizesURLs(t *testing.T) {
	root := t.TempDir()
	docs := filepath.Join(root, "docs")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(docs, "a.pdf"), filepath.Join(root, "evil.command")} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	backend := &recordingOpener{}
	op := plugin.NewOpenerPlugin(plugin.WithOpenerPluginBackend(backend))
	rootSlash := filepath.ToSlash(root)
	r := aclRouter(t, `{
	  "identifier": "default",
	  "windows": ["main"],
	  "permissions": [
	    {"identifier": "opener:allow-open-path", "allow": [
	      {"path": "`+rootSlash+`/**"},
	      {"path": "`+rootSlash+`/docs/a.pdf", "app": "Preview"}
	    ]},
	    {"identifier": "opener:allow-open-url",
	     "allow": [{"url": "https://*"}],
	     "deny": [{"url": "https://evil.example/*"}]}
	  ]
	}`, op)

	if resp, ok := invokeOK(t, r, "plugin:opener|open_path", map[string]any{"path": filepath.Join(root, "evil.command"), "with": "Preview"}); ok {
		t.Errorf("path from one entry + app from another allowed: %+v", resp)
	}
	if resp, ok := invokeOK(t, r, "plugin:opener|open_path", map[string]any{"path": filepath.Join(docs, "a.pdf"), "with": "Preview"}); !ok {
		t.Errorf("path and app from the same entry denied: %+v", resp)
	}
	if resp, ok := invokeOK(t, r, "plugin:opener|open_path", map[string]any{"path": filepath.Join(root, "evil.command")}); !ok {
		t.Errorf("default-app open of an allowed path denied: %+v", resp)
	}
	for _, u := range []string{"https://evil.example/x", "https://EVIL.example/x", "https://evil.example:443/x", "HTTPS://Evil.Example/x"} {
		if resp, ok := invokeOK(t, r, "plugin:opener|open_url", map[string]any{"url": u}); ok {
			t.Errorf("denied url %s allowed: %+v", u, resp)
		}
	}
	if resp, ok := invokeOK(t, r, "plugin:opener|open_url", map[string]any{"url": "https://good.example/x"}); !ok {
		t.Errorf("allowed url denied: %+v", resp)
	}
	if len(backend.urls) != 1 || len(backend.paths) != 2 {
		t.Fatalf("backend saw urls=%v paths=%v", backend.urls, backend.paths)
	}
}

func TestScopedFileConsumers(t *testing.T) {
	root := t.TempDir()
	name := "Report.TXT"
	if runtime.GOOS == "linux" {
		name = "Report.txt"
	}
	file := filepath.Join(root, name)
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	backend := &recordingOpener{}
	op := plugin.NewOpenerPlugin(plugin.WithOpenerPluginBackend(backend))
	pattern, _ := json.Marshal(filepath.ToSlash(filepath.Join(root, "*.txt")))
	r := aclRouter(t, `{"identifier":"default","windows":["main"],"permissions":[
 {"identifier":"opener:allow-open-path","allow":[{"path":`+string(pattern)+`}]},
 {"identifier":"fs:allow-read-text-file","allow":[{"path":`+string(pattern)+`}]}
 ]}`, plugin.NewFSPlugin(), op)
	for _, cmd := range []string{"plugin:opener|open_path", "plugin:fs|read_text_file"} {
		if resp, ok := invokeOK(t, r, cmd, map[string]string{"path": file}); !ok {
			t.Errorf("%s: %+v", cmd, resp)
		}
	}
	if len(backend.paths) != 1 || filepath.Base(backend.paths[0]) != name {
		t.Fatalf("opened %q", backend.paths)
	}
}

func TestOpenerPassesResolvedName(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "note.txt")
	link := filepath.Join(root, "shortcut")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	backend := &recordingOpener{}
	pattern, _ := json.Marshal(filepath.ToSlash(file))
	r := aclRouter(t, `{"identifier":"default","windows":["main"],"permissions":[{"identifier":"opener:allow-open-path","allow":[{"path":`+string(pattern)+`}]}]}`, plugin.NewOpenerPlugin(plugin.WithOpenerPluginBackend(backend)))
	if resp, ok := invokeOK(t, r, "plugin:opener|open_path", map[string]string{"path": link}); !ok {
		t.Fatal(resp)
	}
	if len(backend.paths) != 1 || backend.paths[0] != file {
		t.Fatalf("opened %q", backend.paths)
	}
}

// create, truncate, size and readTextFileLines resolve through the same
// command and global fs scopes as upstream resolve_path.
func TestFSHandleAndSizeCommandsEnforceCapabilityScope(t *testing.T) {
	root := t.TempDir()
	appData := filepath.Join(root, "appdata")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{filepath.Join(appData, "private"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for p, s := range map[string]string{
		filepath.Join(appData, "notes.txt"):          "a\nb\n",
		filepath.Join(appData, "private", "key.txt"): "private",
		filepath.Join(outside, "secret.txt"):         "secret",
	} {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	scope := `"allow": [{"path": "$APPDATA/**"}]`
	r := aclRouter(t, `{"identifier": "default", "windows": ["main"], "permissions": [
	    {"identifier": "fs:allow-create", `+scope+`},
	    {"identifier": "fs:allow-truncate", `+scope+`},
	    {"identifier": "fs:allow-size", `+scope+`},
	    {"identifier": "fs:allow-read-text-file-lines", `+scope+`},
	    {"identifier": "fs:scope", "deny": [{"path": "$APPDATA/private/**"}]},
	    "core:resources:allow-close"
	  ]}`, plugin.NewFSPlugin(plugin.WithFSBaseDirResolver(func(dir plugin.BaseDirectory) (string, error) {
		if dir == plugin.BaseDirAppData {
			return appData, nil
		}
		return "", errors.New("unsupported base dir")
	})))

	if resp, ok := invokeOK(t, r, plugin.CmdFSSize, map[string]any{"path": "notes.txt", "options": map[string]any{"baseDir": int(plugin.BaseDirAppData)}}); !ok || resp.Data != uint64(4) {
		t.Fatalf("in-scope size (upstream payload shape): %+v", resp)
	}
	resp, ok := invokeOK(t, r, plugin.CmdFSReadTextFileLines, map[string]any{"path": filepath.Join(appData, "notes.txt")})
	if !ok {
		t.Fatalf("in-scope readTextFileLines: %+v", resp)
	}
	lines := resp.Data
	if resp, ok := invokeOK(t, r, plugin.CmdFSReadTextFileLinesNext, map[string]any{"rid": lines}); !ok {
		t.Fatalf("readTextFileLinesNext granted by allow-read-text-file-lines: %+v", resp)
	}
	// Open files cannot be removed on Windows: close what the test opens.
	if resp, ok := invokeOK(t, r, plugin.CmdFSClose, map[string]any{"rid": lines}); !ok {
		t.Fatalf("close the line reader: %+v", resp)
	}
	if _, ok := invokeOK(t, r, plugin.CmdFSTruncate, map[string]any{"path": filepath.Join(appData, "notes.txt"), "len": 1}); !ok {
		t.Fatal("in-scope truncate failed")
	}
	resp, ok = invokeOK(t, r, plugin.CmdFSCreate, map[string]any{"path": filepath.Join(appData, "new.txt")})
	if !ok {
		t.Fatalf("in-scope create: %+v", resp)
	}
	if resp, ok := invokeOK(t, r, plugin.CmdFSClose, map[string]any{"rid": resp.Data}); !ok {
		t.Fatalf("close the created file: %+v", resp)
	}

	for _, cmd := range []string{plugin.CmdFSCreate, plugin.CmdFSTruncate, plugin.CmdFSSize, plugin.CmdFSReadTextFileLines} {
		for name, p := range map[string]string{
			"outside":   filepath.Join(outside, "secret.txt"),
			"traversal": appData + "/../outside/secret.txt",
			"denied":    filepath.Join(appData, "private", "key.txt"),
		} {
			if resp, ok := invokeOK(t, r, cmd, map[string]any{"path": p}); ok || !strings.Contains(resp.Error, plugin.ErrCodePermissionDenied) {
				t.Errorf("%s %s: %+v", cmd, name, resp)
			}
		}
	}
	// ftruncate was not granted.
	if resp, ok := invokeOK(t, r, plugin.CmdFSFtruncate, map[string]any{"rid": 1}); ok {
		t.Fatalf("ftruncate allowed without permission: %+v", resp)
	}
	for p, want := range map[string]string{filepath.Join(outside, "secret.txt"): "secret", filepath.Join(appData, "private", "key.txt"): "private"} {
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Fatalf("%s changed to %q", p, got)
		}
	}
}
