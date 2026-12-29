package migrate

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func TestMigratePacman(t *testing.T) {
	const source = `{"productName":"Demo","version":"1.2.3","identifier":"org.example.demo","app":{"windows":[{}]},"bundle":{"active":true,"targets":["pacman"],"linux":{"pacman":{"pkgname":"demo-bin","pkgrel":"3.2","epoch":0,"maintainer":"","depends":["x"],"optdepends":[],"provides":["demo"],"conflicts":["old"],"replaces":["prev"],"files":{"/etc/demo":"notes"},"desktopTemplate":"app.hbs","install":"demo.install","changelog":"changes","source":["https://example.org/$pkgver/$CARCH"]}}}}`
	raw, err := tauriutils.UnmarshalConfigJSON(source)
	if err != nil {
		t.Fatal(err)
	}
	if got := tauriutils.MarshalConfigJSON(raw); !strings.Contains(got, `"pacman":{"pkgname":"demo-bin","pkgrel":"3.2","epoch":0,"maintainer":"","depends":["x"],"optdepends":[]`) {
		t.Fatalf("lost fields: %s", got)
	}
	cfg, b, warnings, err := TranslateConfigBytesWithJSON([]byte(source), "Demo")
	if err != nil || len(warnings) > 0 {
		t.Fatalf("%v %v", err, warnings)
	}
	var saved core.Config
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	for _, conf := range []core.Config{cfg, saved} {
		if !slices.Equal(conf.Bundle.Targets, core.BundleTargets{"pacman"}) || conf.Bundle.Linux == nil || conf.Bundle.Linux.Pacman == nil {
			t.Fatalf("missing target: %s", b)
		}
		p := conf.Bundle.Linux.Pacman
		if p.Epoch == nil || *p.Epoch != 0 || p.Maintainer == nil || *p.Maintainer != "" || p.Pkgname == nil || *p.Pkgname != "demo-bin" {
			t.Errorf("wrong package fields %+v", p)
		}
		root := t.TempDir()
		ctx := translateContext{srcTauriDir: filepath.Join(root, "src-tauri"), projectRoot: root, outDir: filepath.Join(root, "port")}
		got := ctx.linuxBundleOrNil(conf.Bundle.Linux).Pacman
		for name, v := range map[string]string{"notes": got.Files["/etc/demo"], "app.hbs": got.DesktopTemplate, "demo.install": got.Install, "changes": got.Changelog} {
			if filepath.ToSlash(v) != "../src-tauri/"+name {
				t.Errorf("rebased %q to %q", name, v)
			}
		}
		if p.Files["/etc/demo"] != "notes" || !slices.Equal(got.Source, []string{"https://example.org/$pkgver/$CARCH"}) {
			t.Error("changed source configuration or template variables")
		}
	}
}
