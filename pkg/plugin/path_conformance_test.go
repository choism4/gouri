package plugin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

// Regression: @tauri-apps/api/path resolves every directory through
// plugin:path|resolve_directory, which Gouri did not implement, so
// BaseDirectory-based getters (audioDir, cacheDir, appLogDir, resourceDir,
// ...) and isAbsolute/resolve had no backend. resolve_directory must agree
// with the BaseDirectory resolver the fs plugin applies to baseDir options.
func TestPathResolveDirectoryMatchesFSBaseDirResolver(t *testing.T) {
	resDir := t.TempDir()
	const identifier = "com.example.pathconf"
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r,
		plugin.WithAppConfig(core.Config{ProductName: "PathConf", Version: "1.0.0", Identifier: identifier}),
		plugin.WithResourceDir(resDir),
	); err != nil {
		t.Fatal(err)
	}
	resolver := plugin.NewTauriBaseDirResolver(identifier, resDir)
	call := func(cmd, args string) core.InvokeResponse {
		return r.Handle(context.Background(), core.InvokeRequest{ID: "x", Cmd: cmd, Args: json.RawMessage(args)})
	}

	for dir := plugin.BaseDirectory(1); dir <= 23; dir++ {
		want, wantErr := resolver(dir)
		resp := call(plugin.CmdPathResolveDirectory, fmt.Sprintf(`{"directory":%d}`, dir))
		if wantErr != nil {
			if resp.OK {
				t.Errorf("directory %d = %v, want error %v", dir, resp.Data, wantErr)
			}
			continue
		}
		if !resp.OK || resp.Data != want {
			t.Errorf("directory %d = %+v, want %q", dir, resp, want)
		}
	}

	appData, err := resolver(plugin.BaseDirAppData)
	if err != nil {
		t.Fatal(err)
	}
	// PathBuf::push leaves the separators of the path as they are, on Windows too.
	if resp := call(plugin.CmdPathResolveDirectory, `{"directory":14,"path":"db/main.sqlite"}`); !resp.OK || resp.Data != appData+string(filepath.Separator)+"db/main.sqlite" {
		t.Errorf("resolve_directory with path = %+v", resp)
	}
	if resp := call(plugin.CmdPathResolveDirectory, `{"directory":11,"path":"assets/a.png"}`); !resp.OK || resp.Data != filepath.Join(resDir, "assets", "a.png") {
		t.Errorf("resolve_directory resource = %+v", resp)
	}
	for _, bad := range []string{`{"directory":0}`, `{"directory":24}`, `{}`} {
		if resp := call(plugin.CmdPathResolveDirectory, bad); resp.OK {
			t.Errorf("resolve_directory %s = %+v, want error", bad, resp)
		}
	}

	abs := resDir
	if resp := call(plugin.CmdPathIsAbsolute, fmt.Sprintf(`{"path":%q}`, abs)); !resp.OK || resp.Data != true {
		t.Errorf("is_absolute(%q) = %+v", abs, resp)
	}
	if resp := call(plugin.CmdPathIsAbsolute, `{"path":"rel/x"}`); !resp.OK || resp.Data != false {
		t.Errorf("is_absolute(rel) = %+v", resp)
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if resp := call(plugin.CmdPathResolve, `{"paths":["a","..","b"]}`); !resp.OK || resp.Data != filepath.Join(cwd, "b") {
		t.Errorf("resolve(a,..,b) = %+v, want %q", resp, filepath.Join(cwd, "b"))
	}
	args, _ := json.Marshal(map[string]any{"paths": []string{"x", abs, "y"}})
	if resp := call(plugin.CmdPathResolve, string(args)); !resp.OK || resp.Data != filepath.Join(abs, "y") {
		t.Errorf("resolve with absolute segment = %+v, want %q", resp, filepath.Join(abs, "y"))
	}
}
