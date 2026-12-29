package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

func TestMigratedAppCategories(t *testing.T) {
	for _, tc := range []struct{ category, linux, mac string }{
		{"DeveloperTool", "Development;", "developer-tools"},
		{"Public.App-Category.Developer-Tools", "Development;", "developer-tools"},
		{"RPG", "Game;RolePlaying;", "role-playing-games"},
		{"Graphics and Design", "Graphics;", "graphics-design"},
		{"News", "Network;News;", "news"},
		{"Music", "AudioVideo;Audio;Music;", "music"},
		{"Video", "AudioVideo;Video;", "video"},
		{"Utility", "Utility;", "utilities"},
		{"Education", "Education;", "education"},
	} {
		t.Run(tc.category, func(t *testing.T) {
			src := []byte(`{"productName":"Sample","version":"1.2.3","identifier":"org.example.sample","bundle":{"category":"` + tc.category + `"}}`)
			_, conf, warnings, err := migrate.TranslateConfigBytesWithJSON(src, "Sample")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(strings.Join(warnings, " "), "bundle.category") {
				t.Error(warnings)
			}
			cfg, err := core.ParseConfig(conf)
			if err != nil {
				t.Fatal(err)
			}
			installed, err := installedDesktopEntry("", cfg, "sample", "")
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range []string{installed, renderLinuxDesktopEntry(cfg, "/opt/sample", "")} {
				if !strings.Contains(entry, "\nCategories="+tc.linux+"\n") {
					t.Errorf("wrong category in %s", entry)
				}
			}
			plist, err := renderInfoPlist(cfg, "sample", false)
			if err != nil || !strings.Contains(plist, "<key>LSApplicationCategoryType</key>") || !strings.Contains(plist, "<string>public.app-category."+tc.mac+"</string>") {
				t.Errorf("wrong application category: %v\n%s", err, plist)
			}
		})
	}
}

func TestRejectUnknownApplicationCategory(t *testing.T) {
	dir := pageApp(t, "sample")
	var stdout, stderr bytes.Buffer
	writeFiles(t, dir, map[string]string{core.ConfigFileName: `{"productName":"Sample","version":"1.0.0","identifier":"org.example.sample","bundle":{"category":"Other\nExec=unwanted"}}`})
	if err := RunBuild([]string{"--dir", dir}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "bundle.category") {
		t.Fatalf("category validation: %v", err)
	}
}
