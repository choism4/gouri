package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func appConfig(t *testing.T, cli string) core.Config {
	t.Helper()
	var cfg core.Config
	raw := `{"productName":"demo","version":"0.9.0","identifier":"x.y","plugins":{"cli":` + cli + `}}`
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func router(t *testing.T, p *Plugin, capability string) *ipc.Router {
	t.Helper()
	r := ipc.NewRouter()
	if capability != "" {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "default.json"), []byte(capability), 0o644); err != nil {
			t.Fatal(err)
		}
		pol, err := ipc.ParseTauriCapabilitiesDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		r.SetPolicy(pol)
	} else {
		r.SetPolicy(ipc.AllowAll())
	}
	if err := p.RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func invoke(r *ipc.Router) core.InvokeResponse {
	ctx := ipc.WithOrigin(ipc.WithNativeWindowLabel(context.Background(), "main"), "gouri://localhost")
	return r.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: CmdCliMatches, Args: json.RawMessage(`{}`)})
}

// plugins.cli from the app configuration drives cli_matches, and the
// command answers with the upstream Matches shape.
func TestCliMatchesFromAppConfig(t *testing.T) {
	p, err := FromAppConfig(appConfig(t, `{"args":[{"name":"verbose","short":"v"},{"name":"file","index":1,"takesValue":true}],
	  "subcommands":{"serve":{"args":[{"name":"port","takesValue":true}]}}}`),
		WithArgs([]string{"/opt/demo", "-vv", "in.txt", "serve", "--port", "80"}))
	if err != nil {
		t.Fatal(err)
	}
	resp := invoke(router(t, p, ""))
	if !resp.OK {
		t.Fatal(resp.Error)
	}
	want := `{"args":{"file":{"occurrences":1,"value":"in.txt"},"verbose":{"occurrences":2,"value":true}},"subcommand":{"matches":{"args":{"port":{"occurrences":1,"value":"80"}},"subcommand":null},"name":"serve"}}`
	if got := mustJSON(normalize(t, resp.Data)); got != want {
		t.Fatalf("matches\n got %s\nwant %s", got, want)
	}

	p, _ = FromAppConfig(appConfig(t, `{"args":[]}`), WithArgs([]string{"demo", "--nope"}))
	resp = invoke(router(t, p, ""))
	if resp.OK || !strings.Contains(resp.Error, "failed to parse arguments: error: unexpected argument '--nope' found") {
		t.Fatalf("unknown flag: %+v", resp)
	}

	p, _ = FromAppConfig(appConfig(t, `{"description":"Demo tool","args":[]}`), WithArgs([]string{"/opt/demo", "--help"}))
	m, err := p.Matches()
	if err != nil {
		t.Fatal(err)
	}
	help, _ := m.Args["help"].Value.(string)
	if len(m.Args) != 1 || !strings.HasPrefix(help, "Demo tool\n\nUsage: demo\n") {
		t.Fatalf("help matches %+v", m)
	}
}

// The upstream plugin cannot start without plugins.cli, and rejects
// unknown keys (deny_unknown_fields).
func TestCliConfigIsRequiredAndStrict(t *testing.T) {
	if _, err := FromAppConfig(core.Config{}); err == nil {
		t.Fatal("missing plugins.cli accepted")
	}
	if _, err := FromAppConfig(appConfig(t, `{"args":[{"name":"x","takesvalue":true}]}`)); err == nil || !strings.Contains(err.Error(), "unknown field `takesvalue`") {
		t.Fatalf("unknown field: %v", err)
	}
	if _, err := FromAppConfig(appConfig(t, `{"args":[{"name":"x","takes-value":true,"short":"x"}],"after-help":"bye"}`)); err != nil {
		t.Fatalf("kebab-case aliases rejected: %v", err)
	}
}

// cli:default grants cli_matches; cli:deny-cli-matches removes it.
func TestCliCommandFollowsUpstreamCapabilities(t *testing.T) {
	p, _ := New(&Config{}, WithArgs([]string{"demo"}))
	if resp := invoke(router(t, p, `{"identifier":"default","windows":["main"],"permissions":["cli:default"]}`)); !resp.OK {
		t.Fatalf("cli:default denied: %s", resp.Error)
	}
	if resp := invoke(router(t, p, `{"identifier":"default","windows":["main"],"permissions":["cli:allow-cli-matches","cli:deny-cli-matches"]}`)); resp.OK {
		t.Fatal("cli:deny-cli-matches did not deny")
	}
	if resp := invoke(router(t, p, `{"identifier":"default","windows":["main"],"permissions":["core:default"]}`)); resp.OK {
		t.Fatal("cli_matches allowed without a cli permission")
	}
}

// Configurations that make upstream panic (clap reads a value-taking arg
// with get_count): Gouri answers instead of failing the command.
func TestCliConfigsThatPanicUpstream(t *testing.T) {
	cfg, _ := ParseConfig(json.RawMessage(`{"args":[{"name":"m","multiple":true},{"name":"p","index":1}]}`))
	m, err := GetMatches(cfg, PackageInfo{Name: "app"}, []string{"app", "--m", "x", "--m", "y", "v"})
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(m); got != `{"args":{"m":{"value":["x","y"],"occurrences":2},"p":{"value":"v","occurrences":1}},"subcommand":null}` {
		t.Fatalf("matches = %s", got)
	}
}
